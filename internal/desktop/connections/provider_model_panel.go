package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var modelModes = []widgets.NamedValue{
	{Value: "listed", Name: "供应商列表"}, {Value: "selected", Name: "仅所选"}, {Value: "best", Name: "每系最新"},
	{Value: "free", Name: "仅免费"}, {Value: "none", Name: "仅看用量"},
}
var modelListings = []widgets.NamedValue{
	{Name: "显示全部模型"}, {Name: "隐藏已入组的模型", Value: "grouped"}, {Name: "仅通过路由组使用", Value: "only"},
}

// A page switch (including an implicit switch caused by filtering the
// directory) must not discard a partially edited model list.
type providerModelPanel struct {
	draft        *providerModelDraft
	input, query string
	parkedInput  string
	open         bool
	source       *modelState
	list         modelList
	chips        modelChips
	tests        map[string]modelCheck // last model-wide result, sanitized
}

func (p *providerModelPanel) pending() bool {
	return strings.TrimSpace(p.input) != "" || p.draft.dirty()
}

func (p *providerModelPanel) chooseMode(mode string) {
	if p.draft.view.Mode == mode {
		return
	}
	if mode != "selected" {
		if strings.TrimSpace(p.input) != "" {
			p.parkedInput, p.input = p.input, ""
		}
	} else if p.input == "" {
		p.input, p.parkedInput = p.parkedInput, ""
	}
	p.draft.mode(mode)
}

func (p *providerModelPanel) inputToCommit() string {
	// Usage only always wins, including when the last chip was unchecked.
	// Pressing Add or Enter explicitly switches back to a selection.
	if p.draft.view.Mode == "none" {
		return ""
	}
	return strings.TrimSpace(p.input)
}

func (d *Manager) PendingProviderModels() bool {
	for _, v := range d.modelPanels {
		if v.pending() {
			return true
		}
	}
	return false
}

func (d *Manager) DiscardProviderModels() { clear(d.modelPanels) }

func (d *Manager) modelPanel(info ProviderInfo) *providerModelPanel {
	if d.modelPanels == nil {
		d.modelPanels = map[string]*providerModelPanel{}
	}
	prev := d.modelPanels[info.ID]
	if prev != nil {
		unchanged := prev.source == info.modelState
		if info.modelState == nil { // synthetic catalogs have no provider metadata
			a, b := info.AllModels, prev.draft.base.AllModels
			unchanged = len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
		}
		if unchanged || prev.pending() {
			return prev
		}
	}
	for id, panel := range d.modelPanels {
		// An ID parked outside selection mode must survive navigation,
		// but must never count as a change to save in the active mode.
		if !panel.pending() && panel.parkedInput == "" {
			delete(d.modelPanels, id)
		}
	}
	panel := &providerModelPanel{draft: newProviderModelDraft(info), source: info.modelState}
	if prev != nil {
		panel.list.filter = prev.list.filter
		panel.parkedInput = prev.parkedInput
		if info.Mode == "selected" {
			panel.input, panel.parkedInput = panel.parkedInput, ""
		}
	}
	d.modelPanels[info.ID] = panel
	return panel
}

type modelEditor struct {
	optionParent *core.Sheet
	optionRow    *preferenceRow
	*Manager
	*providerModelPanel
	info     ProviderInfo
	form     *core.Sheet
	creating *providerEditor
	search   *string
	width    float32
	busy     bool
}

func (d *Manager) providerModels(c *ui.Context, p ProviderInfo) {
	width := d.DetailWidth()
	if width >= parallelModelsWidth && !d.modelsExpanded {
		width -= d.credentialWidth() + 33
	}
	panel := d.modelPanel(p)
	edit := modelEditor{Manager: d, providerModelPanel: panel, info: p, search: &d.modelQuery, width: width, busy: d.Saving || d.Providers.Busy}
	if d.focusModels {
		panel.list.filter = ""
		panel.chips.revealed = true
	}
	if d.mediaQuery != "" && !edit.busy && d.ProviderMenu.Selected == p.ID {
		query := d.mediaQuery
		d.mediaQuery, d.focusModels = "", false
		edit.editMediaQuery(query)
	}
	edit.view(c.Key(p.ID))
}

func (d *Manager) newProviderModels(c *ui.Context, form *core.Sheet, v *providerEditor) {
	if v.modelPanel == nil {
		v.modelPanel = &providerModelPanel{draft: newProviderModelDraft(ProviderInfo{ID: v.id, Mode: "listed"})}
	}
	panel := v.modelPanel
	width, _ := c.Size()
	edit := modelEditor{Manager: d, providerModelPanel: panel, creating: v, form: form, search: &panel.query, width: min(form.Width-50, width-78), busy: form.Working}
	widgets.Row(c, 39).Gap(6).Children(func() {
		icon := "next"
		if panel.open {
			icon = "down"
		}
		widgets.TextAction(c, "选择可用模型", func() { panel.open = !panel.open }).Gap(5).Height(30).Children(func() {
			widgets.Icon(c, icon, 14, widgets.Body)
			widgets.Label(c, "可用模型", 14, widgets.Ink).FontWeight(600)
		})
		p := panel.draft.view
		if panel.open {
			ui.Spacer(c)
		} else {
			label := i18n.T(widgets.NameOf(modelModes, p.Mode))
			if len(p.AllModels) > 0 {
				label = fmt.Sprintf("%s  %d / %d", label, len(p.Models), len(p.AllModels))
			}
			if n := p.media.count(); n > 0 {
				label += "  ·  " + i18n.F("非聊天模型 (%d)", n)
			}
			widgets.Flex(widgets.RawLabel(c, label, 13, widgets.Body)).TruncateMiddle()
		}
		if panel.pending() {
			widgets.IconButton(c, "close", "取消模型修改", false, func() {
				v.modelPanel = nil
				panel.open = false
				form.Issue = ""
			}).Disabled(edit.busy)
		}
		if !panel.open {
			if !v.listOff {
				widgets.IconButton(c, "refresh", "拉取模型", false, edit.fetch).Disabled(edit.busy)
			}
			widgets.Button(c, "添加", false, func() { panel.open = true }).Disabled(edit.busy)
		}
	})
	if panel.open {
		edit.view(c.Key("new-models"))
	}
	widgets.Rule(c)
}

func (e modelEditor) view(c *ui.Context) {
	p := e.draft.view
	list := &e.list
	compact := e.width < 415
	_, height := c.Size()
	short := height < 520 && e.form == nil
	actions := func() {
		discard := func() { delete(e.modelPanels, e.info.ID) }
		if short && e.width-widgets.LabelWidth(c, "取消")-widgets.LabelWidth(c, "保存") < 280 {
			widgets.Quick(c, "close", "取消模型修改", discard).Disabled(e.busy)
		} else {
			widgets.Button(c, "取消", false, discard).Label(i18n.T("取消模型修改")).Disabled(e.busy)
		}
		widgets.Button(c, "保存", true, e.commit).Label(i18n.T("保存模型修改")).Disabled(e.busy || e.draft.emptySelection() && strings.TrimSpace(e.input) == "")
	}
	modes := modelModes
	if len(p.free) == 0 && p.Mode != "free" {
		modes = []widgets.NamedValue{modelModes[0], modelModes[1], modelModes[2], modelModes[4]}
	}
	widgets.Row(c, 35).Gap(5).Children(func() {
		choose := func(mode string) {
			e.chooseMode(mode)
			// A scope switch may reveal a previously unpicked model.
			list.filter = ""
			e.chips.revealed = false
			e.chips.scroll.ScrollTo(0, ui.Start)
		}
		count := fmt.Sprintf("%d / %d", len(p.Models), len(p.AllModels))
		available := e.width - widgets.LabelWidth(c, count) - 135
		media := e.mediaCount()
		if len(p.AllModels) == 0 {
			media = 0
		}
		mediaCompact := available < widgets.LabelWidth(c, "非聊天模型")+165
		if media > 0 {
			if mediaCompact {
				available -= 33
			} else {
				available -= widgets.LabelWidth(c, "非聊天模型") + 48
			}
		}
		if widgets.FitsChoices(c, modes, available) {
			widgets.ChoiceBar(c, "模型范围", p.Mode, modes, e.busy, choose).PaddingX(0)
		} else {
			widgets.SelectValue(c, "模型范围", p.Mode, modes, choose).Width(min(162, max(80, available))).Disabled(e.busy)
		}
		ui.Spacer(c)
		if media > 0 {
			identityAction(c, mediaCompact, "media", "非聊天模型", e.editMedia).Disabled(e.busy)
		}
		widgets.Tip(c, widgets.Segment(c, "仅看已选模型", count, list.filter == "on", func() {
			e.chips.revealed = true
			if list.filter == "on" {
				list.filter = ""
			} else {
				list.filter = "on"
			}
		}), "仅看已选模型")
		filterName := widgets.NameOf(modelFilters, list.filter)
		if e.foldOthers() {
			filterName = "已选与新增"
		}
		widgets.PickValue(c, "模型筛选", "sort", filterName, list.filter, modelFilters, func(next string) { list.filter = next; e.chips.revealed = true }).Width(106)
	})
	widgets.Row(c, 35).Gap(5).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "模型查找", e.search, i18n.F("搜索 %d 个模型", len(p.AllModels)))).Label(i18n.T("模型查找"))
		if e.form == nil && e.focusModels {
			search.Focus()
			e.focusModels = false
		}
		if *e.search != "" {
			clear := func() { *e.search = ""; search.Focus() }
			search.OnShortcut(0, ui.KeyEscape, clear)
			widgets.Quick(c, "close", "清除模型搜索", clear)
		}
		off := p.listsOff
		if e.creating != nil {
			off = e.creating.listOff
		}
		if off {
			identityAction(c, true, "edit", "拉取已关", func() {
				if e.creating != nil {
					e.creating.tab = "api"
				} else {
					e.OpenProviderSettings(p.ID, "api")
				}
			}).Disabled(e.busy)
		} else {
			refresh := identityAction(c, compact || *e.search != "", "refresh", "拉取模型", e.fetch).Disabled(e.busy || p.refreshOnly && e.pending())
			if p.refreshOnly && e.pending() {
				widgets.Tip(c, refresh, "请先保存或取消模型修改")
			} else if at := p.modelState.listedAt; !at.IsZero() {
				widgets.RawTip(c, refresh, i18n.T("拉取模型")+"\n"+i18n.T("上次拉取")+"  "+at.Local().Format("2006-01-02 15:04"))
			}
		}
		widgets.Button(c, "批量", false, nil).Label(i18n.T("模型批量操作")).Disabled(e.busy).PopoverMenuButton(func(menu *ui.Menu) {
			e.batchMenu(menu, list.rows(p, *e.search))
		})
		space := e.width - 145 - widgets.LabelWidth(c, "批量") - widgets.LabelWidth(c, "拉取模型") - 74
		if e.creating != nil {
			space -= widgets.LabelWidth(c, "测试模型") + 44
		}
		if *e.search != "" {
			space -= 30
		}
		selectAll, deselect := "全选结果", "取消选择当前结果"
		both := widgets.LabelWidth(c, selectAll) + widgets.LabelWidth(c, deselect)
		if space >= both+50 && len(p.AllModels) > 1 {
			widgets.Button(c, selectAll, false, func() { e.draft.toggleBatch(modelIDs(list.rows(p, *e.search)), true) }).Disabled(e.busy)
			widgets.Button(c, deselect, false, func() { e.draft.toggleBatch(modelIDs(list.rows(p, *e.search)), false) }).Disabled(e.busy)
		}
		if space >= both+widgets.LabelWidth(c, "只选可用")+80 && len(e.tests) > 0 {
			failed := e.failedPicks()
			widgets.Button(c, "只选可用", false, func() { e.draft.toggle(failed, false) }).Disabled(e.busy || len(failed) == 0)
		}
		if e.creating != nil {
			identityAction(c, compact, "test", "测试模型", func() { e.testDraft("") }).Disabled(e.busy || len(p.Models) == 0)
		}
	})
	if e.chips.revision != e.draft.revision || e.chips.draft != e.draft {
		list.source = nil
	}
	shown := list.rows(p, *e.search)
	widgets.Rule(c)
	e.renderChips(c, shown)
	widgets.Rule(c)
	widgets.Row(c, 35).Gap(5).Children(func() {
		add := func() {
			if e.busy {
				return
			}
			if err := e.addInput(); err != nil {
				e.issue(err)
			}
		}
		widgets.Flex(providerInput(c, "模型 ID", "添加模型 ID…", &e.input)).Height(29).Disabled(e.busy).OnSubmit(add)
		identityAction(c, compact, "plus", "添加", add).Label(i18n.T("添加模型")).Disabled(e.busy || strings.TrimSpace(e.input) == "")
		settings := func(iconOnly bool) {
			if len(p.Models)+len(p.preferences) > 0 {
				identityAction(c, iconOnly, "Advanced", "模型设置", func() { e.editModelPreferences("") }).Disabled(e.busy)
			}
		}
		if short {
			widgets.IconAction(c, "Agents", "在客户端列表中", nil).PopoverMenuButton(func(menu *ui.Menu) {
				for _, opt := range modelListings {
					if menu.Item(i18n.T(opt.Name)).Checked(opt.Value == p.listing).Chosen() {
						e.draft.setListing(opt.Value)
					}
				}
			}).Disabled(e.busy)
			if e.pending() {
				if e.width >= 356 {
					widgets.Quick(c, "edit", "自动匹配条件", e.batchEdit).Disabled(e.busy)
				}
				settings(true)
				actions()
				return
			}
		}
		label := "匹配规则"
		if n := len(p.patterns); n > 0 {
			label = fmt.Sprintf("%s %d", i18n.T(label), n)
		}
		widgets.Button(c, label, false, e.batchEdit).Label(i18n.T("自动匹配条件")).Disabled(e.busy)
		settings(e.width < 435)
	})
	if short {
		return
	}
	widgets.Row(c, 36).Gap(6).Children(func() {
		if !compact || !e.pending() || e.form != nil {
			widgets.Label(c, "在客户端列表中", 13, widgets.Body).MaxWidthPercent(35)
		}
		widgets.Flex(widgets.PickValue(c, "在客户端列表中", "Agents", widgets.NameOf(modelListings, p.listing), p.listing, modelListings, e.draft.setListing)).Disabled(e.busy).MaxWidth(260)
		ui.Spacer(c)
		if e.form == nil && e.pending() {
			actions()
		} else if len(p.away) > 0 {
			widgets.Button(c, i18n.F("下架 %d", len(p.away)), false, func() { list.filter = "away"; *e.search = "" })
		}
	})
}

func (d *providerModelDraft) addInput(input string) error {
	p := d.view
	ids := widgets.SplitList(input)
	for i, value := range ids {
		if id, ok := strings.CutPrefix(value, p.ID+"/"); ok && p.ID != "" {
			known := func(s string) bool {
				return slices.ContainsFunc(p.AllModels, func(m widgets.Item) bool { return m.ID == s })
			}
			if known(id) && !known(value) {
				ids[i] = id
			}
		}
	}
	return d.add(ids)
}

func (e modelEditor) addInput() error {
	if err := e.draft.addInput(e.input); err != nil {
		return err
	}
	e.input, *e.search, e.list.filter = "", "", ""
	if e.form != nil {
		e.form.Issue = ""
	}
	return nil
}

func (e modelEditor) issue(err error) {
	if e.form != nil {
		e.form.Issue = core.ErrorText(err)
	} else {
		e.ReportError(err)
	}
}

func (e modelEditor) commit() {
	if e.inputToCommit() != "" {
		if err := e.addInput(); err != nil {
			e.issue(err)
			return
		}
	}
	snapshot := e.draft.clone()
	rev := e.draft.revision
	done := func() {
		for _, change := range snapshot.view.preferences {
			if change.before.price != change.after.price {
				e.Host.RepriceUsage()
				break
			}
		}
		if e.modelPanels[e.info.ID] == e.providerModelPanel && e.draft.revision == rev {
			delete(e.modelPanels, e.info.ID)
		}
	}
	if snapshot.view.Mode == "none" && len(snapshot.base.Models) > 0 {
		e.Host.PromptSheet(&core.Sheet{Title: "仅看用量", Submit: "保存", Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("供应商"), snapshot.base.Name)
			widgets.Paragraph(c, "停用后将切换到「仅看用量」，所有模型停止提供。")
		}, Apply: func(ctx context.Context) (string, error) { return "", snapshot.save(ctx) }, Success: func(string) { done(); e.Tell("已更新可用模型") }})
		return
	}
	e.Host.ChangeAfter("已更新可用模型", func() error { return snapshot.save(e.Ctx) }, done)
}

func (e modelEditor) fetch() {
	p := e.draft.view
	if p.refreshOnly && e.creating == nil {
		if e.pending() {
			return
		}
		var note string
		e.Host.ChangeAfter("已更新可用模型", func() error {
			var err error
			note, err = p.refreshModels(e.Ctx)
			return err
		}, func() { e.Tell(note) })
		return
	}
	var target *provider.Provider
	if e.creating != nil {
		live, err := e.creating.proposedProvider(false)
		if err != nil {
			e.issue(err)
			return
		}
		target = &live
		e.form.Issue = ""
	}
	draft, rev := e.draft, e.draft.revision
	snapshot := draft.clone()
	e.Host.Prepare("拉取模型", func(ctx context.Context) (*core.Sheet, error) {
		next, err := snapshot.preview(ctx, target)
		if err != nil {
			return nil, err
		}
		s := &core.Sheet{Title: "模型列表变更", Submit: "应用到草稿", Back: true, Transient: true}
		s.Body = func(c *ui.Context) {
			widgets.KeyValue(c, "模型总数", fmt.Sprint(len(next.fetched)))
			if plan := next.partitions; plan != nil && plan.unread > 0 {
				widgets.Paragraph(c, i18n.F("%d/%d 把密钥未读，已保留上次的模型。", plan.unread, plan.keys))
			}
			if n := next.view.media.count(); n > 0 {
				widgets.KeyValue(c, "非聊天模型", fmt.Sprint(n))
			}
			for _, diff := range []struct {
				name string
				ids  []string
			}{{"新发现", next.added}, {"暂时下架", next.missing}} {
				widgets.KeyValue(c, diff.name, fmt.Sprint(len(diff.ids)))
				if len(diff.ids) > 0 {
					modelReviewList(c.Key(diff.name), diff.ids)
				}
			}
			widgets.Paragraph(c, "保存后使用这次拉取的列表。暂时下架的自选模型会保留恢复记录。")
		}
		s.SubmitLocal = func() {
			if e.draft != draft || draft.revision != rev {
				s.Issue = core.ErrChanged.Error()
				return
			}
			e.draft = next
			e.chips.revealed = false
			e.tests = nil
			e.open = true
			*e.search, e.list.filter = "", ""
			e.Host.PromptSheet(e.form)
			e.Tell(next.fetchNote())
		}
		// Prepare runs the fetch off-thread. Opened applies a routine result
		// on the UI thread without a second click. Show the comparison when
		// the list lost entries or an unavailable key used its old list.
		if len(next.missing) == 0 && next.partitions.unread == 0 {
			s.Opened = s.SubmitLocal
		}
		return s, nil
	})
}
