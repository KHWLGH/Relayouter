package connections

import (
	"context"
	"errors"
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
	case p.Picking() || len(p.PicksAway()) > 0:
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
	p.readModelCatalog(source, cfg, available)
	p.attachModelState(source, cfg, available)
	p.media = readProviderMedia(source, available)
}

func (p *ProviderInfo) readModelCatalog(source *provider.Provider, cfg *settings.Settings, available []catalog.Model) {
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
	p.fresh = recent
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
			listed[m.ID] = index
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
	if !p.sameModelState(fresh) {
		return nil, core.ErrChanged
	}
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
		return p.hand[id] || p.accountAdded[id]
	case "away":
		return p.away[id]
	case "fresh":
		return p.fresh[id]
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
		if !exact && !widgets.Matches(query, m.ID, m.Name, m.Note, modelMakerName(p.makers[m.ID]), p.catalogNames[m.ID]) && !widgets.Matches(query, p.modelNote(m)) {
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
	{Value: "match", Name: "自动匹配"}, {Value: "noAPI", Name: "缺少 API"}, {Value: "added", Name: "单独添加"}, {Value: "away", Name: "暂时下架"}, {Value: "fresh", Name: "新发现"},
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

func (d *Manager) providerModelMenu(menu *ui.Menu, p ProviderInfo, m widgets.Item, busy bool) {
	on := p.Allowed[m.ID]
	ref := p.ID + "/" + m.ID
	menu.Submenu(i18n.T("复制"), func(copy *ui.Menu) {
		if copy.Item(i18n.T("复制模型 ID")).Chosen() {
			d.CopyText(m.ID)
		}
		if copy.Item(i18n.T("复制网关模型 ID")).Chosen() {
			d.CopyText(ref)
		}
		if copy.Item(i18n.T("复制显示名称")).Chosen() {
			d.CopyText(p.chipLabel(m))
		}
	})
	if menu.Item(i18n.T("模型设置")).Disabled(busy || m.ID == "*" || p.away[m.ID] || !on && (p.modelState == nil || !p.modelState.vendor[m.ID])).Chosen() {
		d.editModelPreferences(p, m.ID)
	}
	if d.Providers.Data != nil {
		if !d.DisabledPages.Groups {
			menu.Submenu(i18n.T("添加到路由组"), func(groups *ui.Menu) {
				d.modelGroupMenu(groups, ref)
			}).Disabled(busy || !on || m.ID == "*")
		}
		if menu.Item(i18n.T("前往网关模型列表")).Disabled(!on).Chosen() {
			d.OpenGatewayModels(ref)
		}
	}
	if menu.Item(i18n.T("查看模型请求")).Chosen() {
		q := d.Base()
		q.Provider, q.Model = p.ID, m.ID
		d.Host.Requests(q)
	}
	menu.Separator()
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
		options := modelProtocolOptions(live)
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
