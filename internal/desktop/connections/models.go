package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func catalogItem(e provider.Entry) widgets.Item {
	source := "路由组"
	if e.Group == "" {
		source = e.Provider.Shown()
	}
	return widgets.Item{ID: e.ID, Name: widgets.Fallback(e.Name, e.ID), Note: source}
}

func catalogLabel(c *ui.Context, item widgets.Item) {
	widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
		widgets.RawTip(c, widgets.RawLabel(c, item.Name, 14, widgets.Ink).FontWeight(600), item.Name)
		widgets.Tip(c, widgets.Label(c, item.Note, 12, widgets.Body), item.Note)
	})
}

// Build picker labels once on the worker. The ID is the value sent to
// Magpie, even when several providers use the same display name.
func modelTargets(ctx context.Context, allowed func(string) bool) ([]widgets.NamedValue, map[string]widgets.Item, error) {
	var choices []widgets.NamedValue
	items := make(map[string]widgets.Item)
	for _, entry := range provider.Catalog() {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if allowed != nil && !allowed(entry.ID) {
			continue
		}
		item := catalogItem(entry)
		items[item.ID] = item
		name := item.ID + "（" + item.Note + "）"
		if item.Name != item.ID && item.Name != entry.Model {
			name += "   " + item.Name
		}
		choices = append(choices, widgets.NamedValue{Value: item.ID, Name: name})
	}
	return choices, items, ctx.Err()
}

func providerMode(p *provider.Provider) string {
	switch {
	case p.ServesNone():
		return "none"
	case p.Picking():
		return "selected"
	case p.BestInFamily:
		return "best"
	case p.FreeOnly:
		return "free"
	default:
		return "listed"
	}
}

func (p *ProviderInfo) readModels(source *provider.Provider, cfg *settings.Settings) {
	available := source.Available()
	p.catalogNames = nil
	p.picks, p.patterns = source.PicksOf(available), slices.Clone(source.Match)
	p.Mode, p.listsOff = providerMode(source), source.ListsOff()
	p.marksKinds = source.MarksKinds()
	p.contexts, p.outputs = source.Contexts, cfg.ModelOutputs
	p.Allowed, p.matched = map[string]bool{}, map[string]bool{}
	p.noAPI, p.accountAdded = map[string]bool{}, map[string]bool{}
	for _, id := range source.MatchedOf(available, nil) {
		p.matched[id] = true
	}
	for _, ids := range source.AccountAdded {
		for _, id := range ids {
			p.accountAdded[id] = true
		}
	}
	recent := modelIDSet(source.RecentIDs(available, time.Now()))
	originals := source.ModelIDs()
	wires := cfg.Wires()
	item := func(m catalog.Model) widgets.Item {
		ref := p.ID + "/" + m.ID
		name := widgets.Fallback(cfg.ModelNames[ref], m.ID)
		var detail []string
		if kind := cfg.ModelKinds[ref]; p.marksKinds && kind != "" {
			detail = append(detail, widgets.NameOf(outputKinds, kind))
		}
		if recent[m.ID] {
			detail = append(detail, "近 7 天新增")
		}
		if price, ok := cfg.ModelPrices[ref]; ok {
			if price.Input != nil && price.Output != nil {
				detail = append(detail, "单独定价 $"+modelRate(*price.Input)+" / $"+modelRate(*price.Output))
			} else {
				detail = append(detail, "单价待修正")
			}
		}
		if choice := strings.TrimSpace(cfg.ModelProxies[ref]); choice != "" {
			switch choice {
			case "direct":
				detail = append(detail, "模型直连")
			case provider.ModelProxyGlobal:
				detail = append(detail, "使用全局代理")
			default:
				detail = append(detail, "独立模型代理")
			}
		}
		if original := originals[m.ID]; original != "" && original != m.ID {
			detail = append(detail, "原始 ID "+original)
		}
		if len(wires) != 0 {
			sent := provider.UpstreamNameIn(wires, p.ID, m.ID)
			if sent != m.ID && sent != originals[m.ID] {
				detail = append(detail, "请求 ID "+sent)
			}
		}
		if api := cfg.ModelAPIs[ref]; api != "" {
			detail = append(detail, widgets.NameOf(keyProtocols, api))
		}
		if tier := cfg.ModelTiers[ref]; tier != "" {
			detail = append(detail, widgets.NameOf(modelSpeeds, tier))
		}
		if cfg.ModelSystemPrompts[ref] != "" {
			detail = append(detail, "独立系统提示词")
		}
		if len(cfg.ModelHeaders[ref]) != 0 {
			detail = append(detail, "独立请求头")
		}
		if images, ok := cfg.ModelImages[ref]; ok {
			detail = append(detail, "图片输入"+widgets.EnabledText(images))
		}
		if cfg.ModelReasonless[ref] {
			detail = append(detail, "禁用推理")
		} else if levels := cfg.ModelEfforts[ref]; len(levels) > 0 {
			detail = append(detail, "推理 "+strings.Join(levels, "/"))
		}
		if by := cfg.ModelEffortDeciders[ref]; by != "" {
			detail = append(detail, "由 "+by+" 按轮决定推理强度")
		}
		window := source.WindowIn(m, cfg)
		if window > 0 {
			detail = append(detail, widgets.ShortNum(window)+" 上下文")
		}
		if output := provider.OutputWithin(window, source.ReplyLimitIn(m, cfg)); output > 0 {
			detail = append(detail, widgets.ShortNum(output)+" 输出")
		}
		if m.Name != "" && m.Name != m.ID && m.Name != name {
			if p.catalogNames == nil {
				p.catalogNames = make(map[string]string)
			}
			p.catalogNames[m.ID] = m.Name
			detail = append(detail, m.Name)
		}
		return widgets.Item{ID: m.ID, Name: name, Note: strings.Join(detail, "，")}
	}
	p.AllModels = make([]widgets.Item, 0, len(available))
	listed := make(map[string]int, len(available))
	noAPI := source.NoAPI()
	for _, m := range available {
		if noAPI(m.ID) {
			p.noAPI[m.ID] = true
		}
		listed[m.ID] = len(p.AllModels)
		p.AllModels = append(p.AllModels, item(m))
	}
	exposed := source.ExposedOf(available)
	p.Models = make([]widgets.Item, 0, len(exposed))
	for _, m := range exposed {
		index, ok := listed[m.ID]
		if !ok {
			index = len(p.AllModels)
			p.AllModels = append(p.AllModels, item(m))
		}
		p.Models = append(p.Models, p.AllModels[index])
		p.Allowed[m.ID] = true
	}
}

// A refresh can change a filtered selection even when the saved IDs did
// not move. Compare the same projection the user reviewed, off the UI thread.
func (p ProviderInfo) currentModels(ctx context.Context) (*provider.Provider, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	current, err := p.requestTarget()
	if err != nil {
		return nil, err
	}
	if providerMode(current) != p.Mode || !slices.Equal(current.Match, p.patterns) {
		return nil, core.ErrChanged
	}
	if p.Allowed == nil {
		// A caller with only the saved selection has no catalog to compare.
		if !slices.Equal(current.Picks(), p.picks) {
			return nil, core.ErrChanged
		}
		return current, ctx.Err()
	}
	cfg, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	fresh := ProviderInfo{ID: current.ID}
	fresh.readModels(current, &cfg)
	if fresh.listsOff != p.listsOff || !slices.Equal(fresh.picks, p.picks) || !slices.Equal(fresh.AllModels, p.AllModels) ||
		!maps.Equal(fresh.Allowed, p.Allowed) || !maps.Equal(fresh.matched, p.matched) ||
		!maps.Equal(fresh.noAPI, p.noAPI) || !maps.Equal(fresh.accountAdded, p.accountAdded) {
		return nil, core.ErrChanged
	}
	if current.Account != nil {
		fresh.readAccounts(current)
		if fresh.login != p.login || fresh.plugin != p.plugin || !slices.EqualFunc(fresh.accounts, p.accounts, sameModelAccount) {
			return nil, core.ErrChanged
		}
	} else if !slices.EqualFunc(current.KeyList(), p.Keys, sameKey) {
		return nil, core.ErrChanged
	}
	return current, ctx.Err()
}

func sameModelAccount(a, b provider.Login) bool {
	return a.User == b.User && a.Active == b.Active && a.On == b.On && a.Paused == b.Paused &&
		a.Lapsed == b.Lapsed && a.Plan == b.Plan && a.Own == b.Own && sameExpiry(a.OffUntil, b.OffUntil)
}

func saveSelection(p ProviderInfo, mode string, ids, patterns []string) error {
	return p.saveModels(context.Background(), mode, ids, patterns)
}

// An explicitly empty selection must not silently restore all models.
func (p ProviderInfo) saveModels(ctx context.Context, mode string, ids, patterns []string) error {
	// SavePicks rewrites the provider, including its endpoints and keys.
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	current, err := p.currentModels(ctx)
	if err != nil {
		return err
	}
	switch mode {
	case "selected":
		patterns, err = provider.CleanPatterns(patterns)
		if err != nil {
			return fmt.Errorf("自动匹配条件无效，%w", err)
		}
		if len(ids)+len(patterns) == 0 {
			mode = "none"
		}
		if err := p.validateModelIDs(ids, current.ModelIDs()); err != nil {
			return err
		}
	case "listed", "none", "best", "free":
		ids, patterns = nil, nil
	default:
		return errors.New("请选择有效的模型范围")
	}
	current.Models, current.Match = ids, patterns
	current.NoModels, current.BestInFamily, current.FreeOnly = mode == "none", mode == "best", mode == "free"
	if mode != "selected" {
		current.DropAway()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return provider.SavePicks(*current)
}

func (d *Manager) OpenProviderModel(id, model string) {
	d.selectAccount(id, "")
	d.ProviderTab, d.modelQuery, d.focusModels = "可用模型", model, true
	d.Host.Visit("03-Providers", "")
}

func modelIDs(models []widgets.Item) []string {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	return ids
}

func (p ProviderInfo) selection() []string {
	if p.Mode == "selected" {
		return slices.Clone(p.picks)
	}
	return modelIDs(p.Models)
}

func (p ProviderInfo) toggleModel(id string, enabled bool) ([]string, []string) {
	return p.toggleModels([]string{id}, enabled)
}

func (d *Manager) setModelEnabled(p ProviderInfo, id string, enabled bool) {
	ids, patterns := p.toggleModel(id, enabled)
	save := func() error { return saveSelection(p, "selected", ids, patterns) }
	if len(p.patterns) != 0 && len(patterns) == 0 {
		d.Host.Confirm("移除自动匹配的模型", "将其余匹配结果保存为固定列表，并移除自动匹配条件。", "保存", save)
	} else {
		d.Host.Change("已更新可用模型", save)
	}
}

func (p ProviderInfo) filterModels(query string, selected bool) []widgets.Item {
	if selected {
		return p.modelsIn(query, "on")
	}
	return p.modelsIn(query, "")
}

func (p ProviderInfo) matchesModelFilter(id, filter string) bool {
	switch filter {
	case "on":
		return p.Allowed[id]
	case "off":
		return !p.Allowed[id]
	case "match":
		return p.matched[id]
	case "noAPI":
		return p.noAPI[id]
	case "added":
		return p.accountAdded[id]
	default:
		return true
	}
}

// AllModels is also the snapshot used to detect concurrent changes when
// saving. Localize its generated labels only for display and search. Keep
// the catalog's original name intact even if it contains a separator.
func (p ProviderInfo) modelNote(m widgets.Item) string {
	if i18n.Lang() == "zh" || m.Note == "" {
		return m.Note
	}
	name := p.catalogNames[m.ID]
	note := strings.TrimSuffix(m.Note, name)
	if note == "" {
		return name
	}
	parts := strings.Split(strings.TrimSuffix(note, "，"), "，")
	for i, part := range parts {
		parts[i] = modelLabel(part)
	}
	if name != "" {
		parts = append(parts, name)
	}
	return strings.Join(parts, i18n.T("，"))
}

func modelLabel(part string) string {
	head, tail, ok := strings.Cut(part, " ")
	if !ok {
		return i18n.T(part)
	}
	switch head {
	case "推理":
		return i18n.T(head) + " " + tail
	case "单独定价":
		return i18n.F("单独定价 %s", tail)
	case "由":
		if by, ok := strings.CutSuffix(tail, " 按轮决定推理强度"); ok {
			return i18n.F("由 %s 按轮决定推理强度", by)
		}
	}
	for _, label := range []string{"原始 ID", "请求 ID"} {
		if id, ok := strings.CutPrefix(part, label+" "); ok {
			return i18n.T(label) + " " + id
		}
	}
	if tail == "上下文" || tail == "输出" {
		return i18n.F("%s "+tail, head)
	}
	return i18n.T(part)
}

func (p ProviderInfo) modelsIn(query, filter string) []widgets.Item {
	query = strings.TrimSpace(query)
	if query == "" && filter == "" {
		return p.AllModels
	}
	id, qualified := strings.CutPrefix(query, p.ID+"/")
	var shown []widgets.Item
	for _, m := range p.AllModels {
		if !p.matchesModelFilter(m.ID, filter) {
			continue
		}
		exact := m.ID == query || qualified && m.ID == id
		if !exact && !widgets.Matches(query, m.ID, m.Name, m.Note) && !widgets.Matches(query, p.modelNote(m)) {
			continue
		}
		shown = append(shown, m)
		if exact && len(shown) > 1 {
			copy(shown[1:], shown)
			shown[0] = m
		}
	}
	return shown
}

var modelFilters = []widgets.NamedValue{
	{Value: "", Name: "显示全部"}, {Value: "on", Name: "仅看已选"}, {Value: "off", Name: "仅看未选"},
	{Value: "match", Name: "自动匹配"}, {Value: "noAPI", Name: "缺少 API"}, {Value: "added", Name: "单独添加"},
}

// The worker replaces the catalog on reload. Keep filtering out of the
// frame loop, including while scrolling a list of thousands of models.
type modelList struct {
	source                       *widgets.Item
	query, filter, applied, lang string
	shown                        []widgets.Item
}

func (v *modelList) rows(p ProviderInfo, query string) []widgets.Item {
	if len(p.AllModels) == 0 {
		v.source, v.shown = nil, nil
		return nil
	}
	if v.source != &p.AllModels[0] || v.query != query || v.applied != v.filter || v.lang != i18n.Lang() {
		v.lang = i18n.Lang()
		v.source, v.query, v.applied = &p.AllModels[0], query, v.filter
		v.shown = p.modelsIn(query, v.filter)
	}
	return v.shown
}

var modelModes = []widgets.NamedValue{
	{Value: "listed", Name: "默认"}, {Value: "selected", Name: "自选"},
	{Value: "best", Name: "系列最新"}, {Value: "free", Name: "免费"}, {Value: "none", Name: "仅统计"},
}

func (d *Manager) changeModelMode(p ProviderInfo, mode string) {
	if mode == "selected" {
		d.editModels(p)
		return
	}
	save := func() error { return saveSelection(p, mode, nil, nil) }
	if p.Mode == "selected" {
		d.Host.Confirm("切换到「"+widgets.NameOf(modelModes, mode)+"」", "切换范围会清除自选模型 ID 和自动匹配条件。", "切换", save)
		return
	}
	d.Host.Change("已更新模型范围", save)
}

func (d *Manager) providerModels(c *ui.Context, p ProviderInfo) {
	width := d.DetailWidth()
	if width >= parallelModelsWidth {
		width -= d.credentialWidth() + 33
	}
	busy := d.Saving || d.Providers.Busy
	toolbar := widgets.Row(c.Key(p.ID), 45).Gap(5)
	list := &d.modelList
	toolbar.Children(func() {
		hint := fmt.Sprintf("搜索 %d 个模型", len(p.AllModels))
		search := widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "模型查找", &d.modelQuery, hint)).Label(i18n.T("模型查找")), "搜索模型   Ctrl F")
		if d.focusModels {
			search.Focus()
			d.focusModels = false
		}
		if d.modelQuery != "" {
			widgets.Quick(c, "close", "清除模型搜索", func() { d.modelQuery = "" })
		}
		if p.listsOff {
			widgets.Tip(c, identityAction(c, width < 370, "edit", "拉取已关", func() { d.editAddresses(p.ID) }), "编辑配置以启用模型列表拉取").Disabled(busy)
		} else {
			identityAction(c, width < 410 || d.modelQuery != "", "refresh", "拉取模型", func() { d.refetchModels(p) }).Disabled(busy)
		}
		widgets.Button(c, "批量", false, nil).Label(i18n.T("模型批量操作")).Disabled(busy).PopoverMenuButton(func(menu *ui.Menu) {
			d.modelBatchMenu(menu, p, list.rows(p, d.modelQuery), list.filter)
		})
		icon := "plus"
		if width < 330 {
			icon = ""
		}
		widgets.IconButton(c, icon, "添加", true, func() { d.addModel(p) }).Label(i18n.T("添加模型")).Disabled(busy)
	})
	widgets.Row(c, 38).Gap(5).Children(func() {
		choose := func(mode string) {
			if mode == "selected" && list.filter != "" {
				d.editModelSelection(p, list.rows(p, d.modelQuery))
				return
			}
			d.changeModelMode(p, mode)
		}
		count := fmt.Sprintf("已选 %d / %d", len(p.Models), len(p.AllModels))
		countTip := i18n.T(count) + i18n.T("，点击切换仅看已选模型")
		if width < 345 {
			count = fmt.Sprintf("已选 %d", len(p.Models))
		}
		countWidth, _ := c.MeasureText(0, ui.Span{Text: i18n.T(count), Size: 13, Font: c.Theme().Font, Weight: 650})
		const pickerWidth = 96
		// Reserve the filter, three gaps and the count button's padding.
		if !widgets.FitsChoices(c, modelModes, width-pickerWidth-15-countWidth-16) {
			widgets.SelectValue(c, "模型范围", p.Mode, modelModes, choose).Width(pickerWidth).Disabled(busy)
		} else {
			widgets.Tip(c, widgets.ChoiceBar(c, "模型范围", p.Mode, modelModes, busy, choose),
				"默认使用内核推荐范围，选择「仅统计」停用全部模型")
		}
		ui.Spacer(c)
		widgets.PickValue(c, "模型筛选", "sort", widgets.NameOf(modelFilters, list.filter), list.filter, modelFilters,
			func(next string) { list.filter = next }).Width(pickerWidth)
		widgets.Tip(c, widgets.Segment(c, "仅看已选模型", count, list.filter == "on", func() {
			if list.filter == "on" {
				list.filter = ""
			} else {
				list.filter = "on"
			}
		}), countTip)
	})
	widgets.Rule(c)
	shown := list.rows(p, d.modelQuery)
	if len(shown) == 0 {
		if len(p.AllModels) == 0 {
			widgets.Empty(c, "暂无模型，可按 ID 添加")
			return
		}
		if list.filter == "" {
			widgets.Empty(c, "没有匹配的模型")
			return
		}
		widgets.Flex(ui.Column(c)).FillWidth().Center().Gap(8).Children(func() {
			widgets.Label(c, "没有匹配的模型", 15, widgets.Body)
			widgets.Button(c, "清除搜索和筛选", false, func() {
				d.modelQuery, list.filter = "", ""
			})
		})
		return
	}
	listKey := p.ID + "/" + list.filter + "/" + d.modelQuery
	widgets.List(c.Key(listKey), nil, len(shown), func(i int) {
		m := shown[i]
		d.providerModelRow(c.Key(m.ID), p, m, width)
		widgets.Rule(c)
	})
}

func (d *Manager) providerModelRow(c *ui.Context, p ProviderInfo, m widgets.Item, width float32) {
	busy := d.Saving || d.Providers.Busy
	on := p.Allowed[m.ID]
	fixed := on && p.accountAdded[m.ID]
	ref := p.ID + "/" + m.ID
	requests := func() {
		q := d.Base()
		q.Provider, q.Model = p.ID, m.ID
		d.Host.Requests(q)
	}
	menu := func(menu *ui.Menu) {
		menu.Submenu(i18n.T("复制"), func(copy *ui.Menu) {
			if copy.Item(i18n.T("复制模型 ID")).Chosen() {
				d.CopyText(m.ID)
			}
			if copy.Item(i18n.T("复制网关模型 ID")).Chosen() {
				d.CopyText(ref)
			}
			if copy.Item(i18n.T("复制显示名称")).Chosen() {
				d.CopyText(m.Name)
			}
		})
		if menu.Item(i18n.T("查看模型请求")).Chosen() {
			requests()
		}
		menu.Separator()
		if menu.Item(i18n.T("单模型价格")).Disabled(busy || m.ID == "*").Chosen() {
			d.modelPrice(p, m)
		}
		if menu.Item(i18n.T("模型代理")).Disabled(busy || m.ID == "*").Chosen() {
			d.OpenModelProxy(p, m)
		}
		menu.Submenu(i18n.T("模型参数"), func(options *ui.Menu) {
			if options.Item(i18n.T("系统提示词")).Chosen() {
				d.modelText(p, m, false)
			}
			if p.login == "" && options.Item(i18n.T("模型请求头")).Chosen() {
				d.modelHeaders(p, m)
			}
			if options.Item(i18n.T("服务速度")).Chosen() {
				d.modelSpeed(p, m)
			}
			if options.Item(i18n.T("模型备注")).Chosen() {
				d.modelText(p, m, true)
			}
		}).Disabled(busy || !on || m.ID == "*")
		if menu.Item(i18n.T("设置模型别名")).Disabled(busy || !on).Chosen() {
			d.modelAlias(p, m)
		}
		if menu.Item(i18n.T("模型 ID 映射")).Disabled(busy || m.ID == "*").Chosen() {
			d.modelMapping(p, m)
		}
		menu.Submenu(i18n.T("协议与能力"), func(options *ui.Menu) {
			if options.Item(i18n.T("模型 API 协议")).Chosen() {
				d.modelProtocol(p, m)
			}
			if options.Item(i18n.T("图片输入")).Chosen() {
				d.modelImages(p, m)
			}
			if p.marksKinds && options.Item(i18n.T("模型用途")).Disabled(m.ID == "*").Chosen() {
				d.modelKind(p, m)
			}
			if options.Item(i18n.T("推理等级")).Chosen() {
				d.modelReasoning(p, m)
			}
			if options.Item(i18n.T("按轮选择推理强度")).Disabled(m.ID == "*").Chosen() {
				d.modelEffortBy(p, m)
			}
			if options.Item(i18n.T("上下文窗口")).Chosen() {
				d.modelLimit(p, m, false)
			}
			if options.Item(i18n.T("最大输出")).Chosen() {
				d.modelLimit(p, m, true)
			}
		}).Disabled(busy || !on)
		if p.Mode == "selected" && (on || slices.Contains(p.picks, m.ID)) {
			menu.Separator()
			if menu.Item(i18n.T("从自选模型中移除")).Disabled(busy || fixed).Chosen() {
				d.setModelEnabled(p, m.ID, false)
			}
		}
	}
	ui.Row(c).FillWidth().MinHeight(52).Shrink(0).AlignItems(ui.Center).Gap(4).Padding(3, 2).Children(func() {
		checked := on
		ui.Checkbox(c.Key(m.ID), &checked, "").Label(i18n.T("提供") + " " + m.ID).
			Disabled(busy || fixed || !on && p.noAPI[m.ID]).OnChange(func() {
			d.setModelEnabled(p, m.ID, checked)
		})
		detail := p.modelNote(m)
		note := detail
		switch {
		case fixed:
			note = i18n.T("由账号或密钥单独添加")
		case !on && p.noAPI[m.ID]:
			note = i18n.T("缺少对应 API 地址")
		case p.matched[m.ID]:
			note = i18n.T("自动匹配")
		case m.Name != m.ID:
			note = ""
		}
		hint := i18n.T("复制") + " " + m.ID
		if m.Name != m.ID {
			hint += "\n" + m.Name
		}
		copyModel := widgets.Flex(widgets.TextAction(c, "复制模型 "+m.ID, func() { d.CopyText(m.ID) })).PopoverMenu(menu).PaddingY(5)
		widgets.RawTip(c, copyModel, strings.TrimSpace(hint+"\n"+detail)).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				ui.Text(c, m.Name).FillWidth().FontSize(14).FontWeight(600).LineHeight(1.27).TextColor(widgets.Ink).MaxLines(2).TruncateMiddle()
				if m.Name != m.ID {
					widgets.RawLabel(c, m.ID, 12, widgets.Body).FillWidth().TruncateMiddle()
				}
				if note != "" && note != m.Name {
					providerText(c, note, 12, 400, widgets.Body)
				}
			})
		})
		if p.Ready && on {
			d.assignModel(c, ref)
		}
		if width >= 490 {
			widgets.Quick(c, "copy", "复制网关模型 ID", func() { d.CopyText(ref) })
		}
		if width >= 350 {
			widgets.Quick(c, "02-Requests", "查看模型请求", requests)
		}
		widgets.Quick(c, "test", "测试此模型", func() {
			d.testProviderModels(p, []string{m.ID})
		}).Disabled(busy || !p.Ready || !on)
		widgets.MoreMenu(c, "模型操作 "+m.ID, menu)
	})
}

func (d *Manager) addModel(p ProviderInfo) {
	initial := strings.TrimSpace(d.modelQuery)
	// Search also accepts gateway references. Prefer a literal upstream
	// ID when the vendor itself uses the provider's namespace.
	if id, ok := strings.CutPrefix(initial, p.ID+"/"); ok {
		known := func(id string) bool {
			return slices.ContainsFunc(p.AllModels, func(m widgets.Item) bool { return m.ID == id })
		}
		if known(id) && !known(initial) {
			initial = id
		}
	}
	input := initial
	d.Host.PromptSheet(&core.Sheet{Title: "添加模型", Submit: "添加模型", Dirty: func() bool { return input != initial }, Body: func(c *ui.Context) {
		widgets.RawKeyValue(c, i18n.T("供应商"), p.Name)
		widgets.Area(c, "上游模型 ID   /   每行一个或以逗号分隔", &input, 105)
		widgets.Paragraph(c, "添加后使用自选范围，保留当前模型和自动匹配条件。")
	}, Apply: func(ctx context.Context) (string, error) {
		typed := widgets.SplitList(input)
		if len(typed) == 0 {
			return "", errors.New("请填写模型 ID")
		}
		picked := modelIDSet(p.picks)
		add := slices.DeleteFunc(typed, func(id string) bool { return p.Allowed[id] || picked[id] })
		if len(add) == 0 {
			return "", errors.New("所填模型均已选择")
		}
		ids, patterns := p.toggleModels(add, true)
		if err := p.saveModels(ctx, "selected", ids, patterns); err != nil {
			return "", err
		}
		return strings.Join(add, "\n"), nil
	}, Success: func(added string) {
		d.modelQuery, d.focusModels = "", true
		if !strings.Contains(added, "\n") {
			d.modelQuery = added
		}
		d.Tell(fmt.Sprintf("已添加 %d 个模型", strings.Count(added, "\n")+1))
	}})
}

func (d *Manager) editModels(p ProviderInfo) {
	d.editModelSelection(p, p.filterModels(d.modelQuery, false))
}

func (d *Manager) editModelSelection(p ProviderInfo, matches []widgets.Item) {
	ids, patterns := strings.Join(p.selection(), "\n"), strings.Join(p.patterns, "\n")
	filtered := d.modelQuery != "" || len(matches) != len(p.AllModels)
	selectable := func(models []widgets.Item) []string {
		var out []string
		for _, m := range models {
			if !p.noAPI[m.ID] {
				out = append(out, m.ID)
			}
		}
		return out
	}
	candidates := selectable(matches)
	initialIDs, initialPatterns := ids, patterns
	d.Host.PromptSheet(&core.Sheet{Title: "批量编辑模型", Dirty: func() bool {
		return ids != initialIDs || patterns != initialPatterns
	}, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "每行填写一个模型 ID 或匹配条件。全部清空后仅保留用量监控。")
		widgets.Row(c, 36).Gap(8).Children(func() {
			widgets.Button(c, "填入全部", false, func() { ids = strings.Join(selectable(p.AllModels), "\n") })
			if filtered {
				widgets.Button(c, fmt.Sprintf("追加筛选结果 (%d)", len(candidates)), false, func() {
					ids = strings.Join(widgets.SplitList(ids+"\n"+strings.Join(candidates, "\n")), "\n")
				}).Disabled(len(candidates) == 0)
			}
			widgets.Button(c, "清空", false, func() { ids, patterns = "", "" })
		})
		widgets.Area(c, "模型 ID", &ids, 152)
		widgets.Area(c, "自动匹配条件   /   如 gpt-*、free:* 或 re:^claude-.*", &patterns, 94)
	}, Apply: func(ctx context.Context) (string, error) {
		// A comma can be part of a regular expression, e.g. {1,3}.
		return "", p.saveModels(ctx, "selected", widgets.SplitList(ids), strings.Split(patterns, "\n"))
	}})
}

func (d *Manager) modelProtocol(p ProviderInfo, m widgets.Item) {
	d.Host.Prepare("模型 API 协议", func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		ref := p.ID + "/" + m.ID
		current := settings.Shared().ModelAPIs[ref]
		choice := current
		options := []widgets.NamedValue{{Name: "自动选择"}}
		if speaks := live.Speaks(); len(speaks) > 1 && !live.IsVertex() {
			for _, protocol := range speaks {
				options = append(options, widgets.NamedValue{Value: string(protocol), Name: widgets.NameOf(keyProtocols, string(protocol))})
			}
		}
		if live.TakesDecideAPI() {
			options = append(options, widgets.NamedValue{Value: string(provider.DecideAPI), Name: "System One"})
		}
		if len(options) == 1 && current == "" {
			return &core.Sheet{Title: "模型 API 协议", Body: func(c *ui.Context) {
				widgets.RawKeyValue(c, i18n.T("模型"), m.ID)
				widgets.Paragraph(c, "此供应商由网关自动选择协议。配置多个可选的 API 地址后可按模型指定协议。")
			}}, ctx.Err()
		}
		return &core.Sheet{Title: "模型 API 协议", Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("模型"), m.ID)
			widgets.NamedChoice(c, "请求协议", &choice, options)
		}, Apply: func(ctx context.Context) (string, error) {
			latest, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			if addresses(live) != addresses(latest) || settings.Shared().ModelAPIs[ref] != current {
				return "", core.ErrChanged
			}
			return "", provider.SetModelAPI(ref, choice)
		}}, ctx.Err()
	})
}

func (d *Manager) modelAlias(p ProviderInfo, m widgets.Item) {
	name := ""
	if m.Name != m.ID {
		name = m.Name
	}
	d.Host.EditText("模型别名   /   "+m.ID, "显示名称，留空恢复默认", name, false, func(v string) error {
		if _, err := p.requestTarget(); err != nil {
			return err
		}
		old, _ := provider.ModelName(p.ID, m.ID)
		if widgets.Fallback(old, m.ID) != m.Name {
			return core.ErrChanged
		}
		return provider.SetModelName(p.ID+"/"+m.ID, v)
	})
}

// A window lives on the provider, an output limit in settings. Each
// editor submits one change through the corresponding Magpie setter.
func (d *Manager) modelLimit(p ProviderInfo, m widgets.Item, output bool) {
	ref := p.ID + "/" + m.ID
	title, before := "上下文窗口", p.contexts[m.ID]
	if output {
		title, before = "最大输出", p.outputs[ref]
	}
	value := ""
	if before > 0 {
		value = strconv.Itoa(before)
	}
	d.Host.EditText(title+"   /   "+m.ID, "Token 数，支持 128k、1m，留空恢复默认", value, false, func(v string) error {
		n := 0
		if v != "" {
			var err error
			n, err = provider.ParseTokens(v)
			if err != nil || n < 1 {
				return errors.New("请填写正数或留空恢复默认")
			}
		}
		live, err := p.requestTarget()
		if err != nil {
			return err
		}
		if output {
			if settings.Shared().ModelOutputs[ref] != before {
				return core.ErrChanged
			}
			return provider.SetModelOutput(ref, n)
		}
		if live.Contexts[m.ID] != before {
			return core.ErrChanged
		}
		return provider.SetContext(*live, m.ID, n)
	})
}
