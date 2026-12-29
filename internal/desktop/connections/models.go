package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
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
		widgets.Tip(c, widgets.Label(c, item.Name, 14, widgets.Ink).FontWeight(600), item.Name)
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
		name := item.ID + "   ·   " + item.Note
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
	p.picks, p.patterns = source.PicksOf(available), slices.Clone(source.Match)
	p.Mode, p.listsOff = providerMode(source), source.ListsOff()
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
	item := func(m catalog.Model) widgets.Item {
		name := widgets.Fallback(cfg.ModelNames[p.ID+"/"+m.ID], m.ID)
		var detail []string
		window := source.WindowIn(m, cfg)
		if window > 0 {
			detail = append(detail, widgets.ShortNum(window)+" 上下文")
		}
		if output := provider.OutputWithin(window, source.ReplyLimitIn(m, cfg)); output > 0 {
			detail = append(detail, widgets.ShortNum(output)+" 输出")
		}
		if m.Name != "" && m.Name != m.ID && m.Name != name {
			detail = append(detail, m.Name)
		}
		return widgets.Item{ID: m.ID, Name: name, Note: strings.Join(detail, " · ")}
	}
	listed := make(map[string]widgets.Item, len(available))
	noAPI := source.NoAPI()
	for _, m := range available {
		if noAPI(m.ID) {
			p.noAPI[m.ID] = true
		}
		v := item(m)
		p.AllModels = append(p.AllModels, v)
		listed[m.ID] = v
	}
	for _, m := range source.ExposedOf(available) {
		v, ok := listed[m.ID]
		if !ok {
			v = item(m)
			p.AllModels = append(p.AllModels, v)
		}
		p.Models = append(p.Models, v)
		p.Allowed[m.ID] = true
	}
}

// An explicitly empty selection must not silently restore all models.
func saveSelection(p ProviderInfo, mode string, ids, patterns []string) error {
	current, err := provider.Find(p.ID)
	if err != nil {
		return err
	}
	if current.ID != p.ID || current.Hidden || current.Forgot || current.Host() != p.Host ||
		providerMode(current) != p.Mode || !slices.Equal(current.Picks(), p.picks) || !slices.Equal(current.Match, p.patterns) {
		return core.ErrChanged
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
	return provider.SavePicks(*current)
}

func (d *Manager) OpenProviderModel(id, model string) {
	d.selectAccount(id, "")
	d.ProviderTab, d.modelQuery = "可用模型", model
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

// Preserve manual IDs that aren't currently served and rules that can
// still be applied. Only excluding a rule match requires a fixed list.
func (p ProviderInfo) toggleModel(id string, enabled bool) ([]string, []string) {
	ids, patterns := p.selection(), p.patterns
	if !enabled && p.matched[id] {
		patterns = nil
		for _, m := range p.Models {
			if !slices.Contains(ids, m.ID) {
				ids = append(ids, m.ID)
			}
		}
	}
	if !enabled {
		ids = slices.DeleteFunc(ids, func(v string) bool { return v == id })
	} else if !slices.Contains(ids, id) {
		ids = append(ids, id)
	}
	return ids, patterns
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
	if query == "" && !selected {
		return p.AllModels
	}
	var shown []widgets.Item
	for _, m := range p.AllModels {
		if selected && !p.Allowed[m.ID] || !widgets.Matches(query, m.ID, m.Name, m.Note) {
			continue
		}
		shown = append(shown, m)
		if m.ID == query && len(shown) > 1 {
			copy(shown[1:], shown)
			shown[0] = m
		}
	}
	return shown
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
	toolbar := widgets.Row(c.Key(p.ID), 45).Gap(6)
	onlySelected := ui.Local(toolbar, "已选模型", func() bool { return false })
	toolbar.Children(func() {
		hint := fmt.Sprintf("搜索 %d 个模型", len(p.AllModels))
		search := widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "模型查找", &d.modelQuery, hint)).Label("模型查找"), "搜索模型   Ctrl F")
		if d.focusModels {
			*onlySelected = false
			search.Focus()
			d.focusModels = false
		}
		if d.modelQuery != "" {
			widgets.Quick(c, "close", "清除模型搜索", func() { d.modelQuery = "" })
		}
		if p.listsOff {
			widgets.Tip(c, widgets.Button(c, "拉取已关", false, func() { d.editAddresses(p.ID) }), "编辑配置以启用模型列表拉取").Disabled(busy)
		} else {
			identityAction(c, width < 410 || d.modelQuery != "", "refresh", "拉取模型", func() { d.refetchModels(p) }).Disabled(busy)
		}
		widgets.Button(c, "批量编辑", false, func() { d.editModels(p) }).Disabled(busy)
		widgets.IconButton(c, "plus", "添加", true, func() { d.addModel(p) }).Label("添加模型").Disabled(busy)
	})
	widgets.Row(c, 38).Gap(5).Children(func() {
		choose := func(mode string) { d.changeModelMode(p, mode) }
		if width < 340 {
			widgets.SelectValue(c, "模型范围", p.Mode, modelModes, choose).Width(135).Disabled(busy)
		} else {
			widgets.Tip(c, widgets.ChoiceBar(c, "模型范围", p.Mode, modelModes, busy, choose),
				"默认使用 Magpie 推荐范围，选择「仅统计」停用全部模型")
		}
		ui.Spacer(c)
		count := fmt.Sprintf("%d / %d", len(p.Models), len(p.AllModels))
		if width > 390 {
			count = "已选 " + count
		}
		widgets.Tip(c, widgets.Segment(c, "仅看已选模型", count, *onlySelected, func() {
			*onlySelected = !*onlySelected
		}), "仅看已选模型，再次点击显示全部")
	})
	widgets.Rule(c)
	shown := p.filterModels(d.modelQuery, *onlySelected)
	if len(shown) == 0 {
		message := "没有匹配的模型"
		if *onlySelected {
			message = "没有已选模型，点击数量显示全部"
		} else if len(p.AllModels) == 0 {
			message = "暂无模型，可按 ID 添加"
		}
		widgets.Empty(c, message)
		return
	}
	listKey := fmt.Sprintf("%t/%s", *onlySelected, d.modelQuery)
	ui.List(c.Key(listKey), nil, len(shown), func(i int) {
		m := shown[i]
		d.providerModelRow(c.Key(m.ID), p, m, width)
		widgets.Rule(c)
	}).FillWidth().Grow(1).Basis(0).MinHeight(0)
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
		if menu.Item("复制模型 ID").Chosen() {
			d.CopyText(m.ID)
		}
		if menu.Item("复制网关模型 ID").Chosen() {
			d.CopyText(ref)
		}
		if menu.Item("复制显示名称").Chosen() {
			d.CopyText(m.Name)
		}
		menu.Separator()
		if menu.Item("查看模型请求").Chosen() {
			requests()
		}
		if menu.Item("设置模型别名").Disabled(busy || !on).Chosen() {
			d.modelAlias(p, m)
		}
		if menu.Item("模型 API 协议").Disabled(busy || !on).Chosen() {
			d.modelProtocol(p, m)
		}
		if menu.Item("上下文窗口").Disabled(busy || !on).Chosen() {
			d.modelLimit(p, m, false)
		}
		if menu.Item("最大输出").Disabled(busy || !on).Chosen() {
			d.modelLimit(p, m, true)
		}
		if p.Mode == "selected" && (on || slices.Contains(p.picks, m.ID)) {
			menu.Separator()
			if menu.Item("从自选模型中移除").Disabled(busy || fixed).Chosen() {
				d.setModelEnabled(p, m.ID, false)
			}
		}
	}
	widgets.Row(c, 48).Gap(4).PaddingX(3).Children(func() {
		checked := on
		ui.Checkbox(c.Key(m.ID), &checked, "").Label("提供 " + m.ID).
			Disabled(busy || fixed || !on && p.noAPI[m.ID]).OnChange(func() {
			d.setModelEnabled(p, m.ID, checked)
		})
		note := m.Note
		switch {
		case fixed:
			note = "由账号或密钥单独添加"
		case !on && p.noAPI[m.ID]:
			note = "缺少对应 API 地址"
		case m.Name != m.ID:
			note = m.ID
		case p.matched[m.ID]:
			note = "自动匹配"
		}
		copyModel := widgets.Flex(widgets.Action(c, "复制模型 "+m.ID, func() { d.CopyText(m.ID) })).PopoverMenu(menu).Height(44)
		widgets.Tip(c, copyModel, strings.TrimSpace("复制 "+m.ID+"   "+m.Note)).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Label(c, m.Name, 14, widgets.Ink).FontWeight(600)
				if note != "" && note != m.Name {
					widgets.Tip(c, widgets.Label(c, note, 12, widgets.Body), note)
				}
			})
		})
		if width >= 420 {
			widgets.Quick(c, "copy", "复制网关模型 ID", func() { d.CopyText(ref) })
		}
		if p.Ready && on {
			d.assignModel(c, ref)
		}
		widgets.Quick(c, "02-Requests", "查看模型请求", requests)
		widgets.Quick(c, "edit", "设置模型别名", func() { d.modelAlias(p, m) }).Disabled(busy || !on)
		widgets.Quick(c, "test", "测试此模型", func() {
			one := p
			one.Models = []widgets.Item{m}
			d.testModel(one)
		}).Disabled(busy || !p.Ready || !on)
		widgets.MoreMenu(c, "模型操作 "+m.ID, menu)
	})
}

func (d *Manager) addModel(p ProviderInfo) {
	id := d.modelQuery
	d.Host.PromptSheet(&core.Sheet{Title: "添加模型", Submit: "添加模型", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "供应商", p.Name)
		widgets.Input(c, "上游模型 ID", "输入供应商提供的完整模型 ID", &id)
		widgets.Paragraph(c, "添加后使用自选范围，保留当前模型和自动匹配条件。")
	}, Apply: func(context.Context) (string, error) {
		model := strings.TrimSpace(id)
		if model == "" || strings.ContainsAny(model, "\r\n,，") {
			return "", errors.New("请填写一个模型 ID，多个模型请使用批量编辑")
		}
		if p.Allowed[model] || slices.Contains(p.picks, model) {
			return "", errors.New("已选择该模型")
		}
		if p.noAPI[model] {
			return "", errors.New("请先为此模型配置对应的 API 地址")
		}
		ids, patterns := p.toggleModel(model, true)
		return model, saveSelection(p, "selected", ids, patterns)
	}, Success: func(model string) {
		d.modelQuery = model
		d.Tell("已添加模型")
	}})
}

func (d *Manager) editModels(p ProviderInfo) {
	ids, patterns := strings.Join(p.selection(), "\n"), strings.Join(p.patterns, "\n")
	matches := p.filterModels(d.modelQuery, false)
	d.Host.PromptSheet(&core.Sheet{Title: "批量编辑模型", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "每行填写一个模型 ID 或匹配条件。全部清空后仅保留用量监控。")
		widgets.Row(c, 36).Gap(8).Children(func() {
			widgets.Button(c, "填入全部", false, func() { ids = strings.Join(modelIDs(p.AllModels), "\n") })
			if d.modelQuery != "" {
				widgets.Button(c, fmt.Sprintf("追加搜索结果 (%d)", len(matches)), false, func() {
					ids = strings.Join(widgets.SplitList(ids+"\n"+strings.Join(modelIDs(matches), "\n")), "\n")
				}).Disabled(len(matches) == 0)
			}
			widgets.Button(c, "清空", false, func() { ids, patterns = "", "" })
		})
		widgets.Area(c, "模型 ID", &ids, 152)
		widgets.Area(c, "自动匹配条件   /   如 gpt-*、free:* 或 re:^claude-.*", &patterns, 94)
	}, Apply: func(context.Context) (string, error) {
		// A comma can be part of a regular expression, e.g. {1,3}.
		return "", saveSelection(p, "selected", widgets.SplitList(ids), strings.Split(patterns, "\n"))
	}})
}

func (d *Manager) modelProtocol(p ProviderInfo, m widgets.Item) {
	d.Host.Prepare("模型 API 协议", func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.requestTarget()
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
				widgets.KeyValue(c, "模型", m.ID)
				widgets.Paragraph(c, "此供应商由 Magpie 自动选择协议。配置多个可选的 API 地址后可按模型指定协议。")
			}}, ctx.Err()
		}
		return &core.Sheet{Title: "模型 API 协议", Body: func(c *ui.Context) {
			widgets.KeyValue(c, "模型", m.ID)
			widgets.NamedChoice(c, "请求协议", &choice, options)
		}, Apply: func(context.Context) (string, error) {
			latest, err := p.requestTarget()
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
