package connections

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type chipModel struct {
	item         widgets.Item
	label, badge string
	width        float32
}

type chipSection struct {
	name, icon string
	models     []chipModel
}

type chipLine struct {
	group *chipSection
	items []chipModel
}

// Pack by measured text width only when the model set or available space
// changes. The virtual list paints just the lines visible in the viewport.
type modelChips struct {
	draft               *providerModelDraft
	revision            uint64
	width               float32
	lang, query, filter string
	font, latin         string
	lines               []chipLine
	hidden, pinned      map[string]bool
	scroll              ui.ListState
}

// The window inherits Inter for Latin text, while RawLabel switches to
// the theme font for Han characters. Measure and draw the same face even
// when a chip is embedded in a sheet with a different inherited font.
func chipFont(c *ui.Context, text string) string {
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return c.Theme().Font
	}
	return widgets.Tokens.Font.En
}

func chipWidth(c *ui.Context, label, badge string, available float32) (float32, string) {
	name, _ := c.MeasureText(0, ui.Span{Text: label, Font: chipFont(c, label), Size: 13, Weight: 550})
	// Two borders, padding, check, menu and two gaps. Round each text run
	// up separately so fractional display scaling can't clip the last glyph.
	w := float32(math.Ceil(float64(name))) + 2 + 7 + 4 + 12 + 20 + 2*4 + 3
	if badge != "" {
		size, _ := c.MeasureText(0, ui.Span{Text: badge, Font: chipFont(c, badge), Size: 11, Weight: 400})
		if full := w + 6 + float32(math.Ceil(float64(size))); full <= available {
			w = full
		} else {
			badge = ""
		}
	}
	return min(available, max(68, w)), badge
}

func modelBadge(p ProviderInfo, m widgets.Item) string {
	if badge := p.modelStatus(m.ID); badge != "" {
		return badge
	}
	for part := range strings.SplitSeq(m.Note, "，") {
		if size, ok := strings.CutSuffix(part, " 上下文"); ok {
			return size
		}
	}
	return ""
}

func (p ProviderInfo) modelStatus(id string) string {
	switch {
	case p.away[id]:
		return i18n.T("暂时下架")
	case p.noAPI[id]:
		return i18n.T("缺少 API")
	case p.matched[id]:
		return i18n.T("自动匹配")
	case p.hand[id]:
		return i18n.T("手动添加")
	case p.fresh[id]:
		return i18n.T("新增")
	case p.free[id]:
		return i18n.T("免费")
	}
	return ""
}

// Batch operations use catalog order. A collapsed section isn't part of
// the visible results even when it matches the current search.
func (e modelEditor) batchRows() []widgets.Item {
	shown := e.list.rows(e.draft.view, *e.search)
	if len(e.chips.hidden) == 0 {
		return shown
	}
	hidden := make(map[string]bool)
	for _, line := range e.chips.lines {
		if g := line.group; g != nil && e.chips.hidden[g.name] {
			for _, m := range g.models {
				hidden[m.item.ID] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(shown), func(m widgets.Item) bool { return hidden[m.ID] })
}

func (e modelEditor) chipRows(c *ui.Context, shown []widgets.Item) []chipLine {
	l := &e.chips
	w := max(120, e.width-widgets.ScrollGutter-6)
	p := e.draft.view
	if l.pinned == nil || l.query != *e.search || l.filter != e.list.filter {
		// Pin once per query so successive clicks change the checkmarks
		// immediately without moving the next target under the pointer.
		l.hidden = make(map[string]bool)
		l.pinned = make(map[string]bool)
		for _, m := range shown {
			if p.Allowed[m.ID] {
				l.pinned[m.ID] = true
			}
		}
		if len(l.pinned) == len(shown) {
			clear(l.pinned) // a fully selected directory still has maker groups
		}
		l.scroll.ScrollTo(0, ui.Start)
	} else if l.draft == e.draft && l.width == w && l.revision == e.draft.revision && l.lang == i18n.Lang() &&
		l.font == c.Theme().Font && l.latin == widgets.Tokens.Font.En {
		return l.lines
	}
	l.font, l.latin = c.Theme().Font, widgets.Tokens.Font.En
	l.query, l.filter, l.width, l.lang = *e.search, e.list.filter, w, i18n.Lang()
	l.draft, l.revision = e.draft, e.draft.revision
	sections := map[string]*chipSection{}
	var groups []*chipSection
	first := &chipSection{}
	var draftNames map[string]int
	if len(p.preferences) > 0 {
		draftNames = make(map[string]int, len(p.AllModels))
		for _, m := range p.AllModels {
			draftNames[strings.ToLower(p.chipLabel(m))]++
		}
	}
	meta := p.modelState.presentation
	q := strings.TrimSpace(l.query)
	if len(meta) > 0 {
		shown = slices.Clone(shown)
		rank := func(id string) int {
			if q == id || q == p.ID+"/"+id {
				return -1
			}
			return meta[id].rank
		}
		slices.SortStableFunc(shown, func(a, b widgets.Item) int { return cmp.Compare(rank(a.ID), rank(b.ID)) })
	}
	for _, m := range shown {
		info := meta[m.ID]
		icon := p.makers[m.ID]
		if p.makers == nil {
			icon = makerOf(m.ID, m.Name)
		}
		name := modelMakerName(icon)
		if name == "" {
			name = i18n.T("其他")
			icon = ""
		}
		if info.route {
			name, icon = i18n.T("路由组"), ""
		} else if info.local != "" {
			name, icon = info.server, info.local
		}
		if p.away[m.ID] {
			name = i18n.T("暂时下架")
			icon = ""
		}
		g := sections[name]
		if g == nil {
			g = &chipSection{name: name, icon: icon}
			sections[name] = g
			groups = append(groups, g)
		}
		if l.pinned[m.ID] || q == m.ID || q == p.ID+"/"+m.ID {
			g = first
		}
		label := p.chipLabel(m)
		if draftNames != nil {
			info.duplicate = draftNames[strings.ToLower(label)] > 1
		}
		if info.duplicate && label != m.ID {
			label += "  ·  " + m.ID
		}
		width, badge := chipWidth(c, label, p.modelStatus(m.ID), w)
		g.models = append(g.models, chipModel{m, label, badge, width})
	}
	l.lines = nil
	// Pinning changes order, not how many makers the search matched.
	if len(groups) == 1 {
		clear(l.hidden)
		if len(first.models) > 0 {
			groups[0].models = append(first.models, groups[0].models...)
		}
		first = groups[0]
	} else if len(first.models) > 0 {
		groups = append([]*chipSection{first}, groups...)
	}
	for _, g := range groups {
		if len(g.models) == 0 {
			continue
		}
		if g != first {
			l.lines = append(l.lines, chipLine{group: g})
		}
		if l.hidden[g.name] {
			continue
		}
		var line chipLine
		var x float32
		for _, m := range g.models {
			if x > 0 && x+m.width > w {
				l.lines = append(l.lines, line)
				x, line = 0, chipLine{}
			}
			line.items = append(line.items, m)
			x += m.width + 5
		}
		if len(line.items) > 0 {
			l.lines = append(l.lines, line)
		}
	}
	return l.lines
}

const chipRowHeight = 32

func (e modelEditor) renderChips(c *ui.Context, shown []widgets.Item) {
	lines := e.chipRows(c, shown)
	if len(lines) == 0 {
		text := "没有匹配的模型"
		if len(e.draft.view.AllModels) == 0 {
			text = "暂无模型，可按 ID 添加"
			if n := e.mediaCount(); n > 0 {
				widgets.Row(c, 40).Children(func() { widgets.Button(c, i18n.F("非聊天模型 (%d)", n), false, e.editMedia).Disabled(e.busy) })
				return
			}
		}
		if e.form == nil {
			if e.list.filter != "" || *e.search != "" {
				widgets.Flex(ui.Column(c)).FillWidth().MinHeight(0).Center().Gap(4).Children(func() {
					widgets.Label(c, text, 13, widgets.Body)
					widgets.Button(c, "清除搜索和筛选", false, func() { *e.search, e.list.filter = "", "" })
				})
			} else {
				widgets.Empty(c, text)
			}
		} else {
			widgets.Label(c, text, 13, widgets.Body).MarginTop(6).MarginBottom(6)
		}
		return
	}
	rows := ui.List(c.Key("provider-chips"), &e.chips.scroll, len(lines), func(i int) {
		line := lines[i]
		if g := line.group; g != nil {
			e.section(c.Key(g.name), g)
			return
		}
		widgets.Row(c, chipRowHeight).Gap(5).Children(func() {
			for _, m := range line.items {
				e.chip(c.Key(m.item.ID), m)
			}
		})
	}).FillWidth().PaddingRight(widgets.ScrollGutter)
	if e.form != nil {
		rows.Height(float32(min(len(lines), 6) * chipRowHeight)).Shrink(0)
	} else {
		rows.Height(float32(len(lines) * chipRowHeight)).Shrink(1).MinHeight(0)
	}
}

func (e modelEditor) section(c *ui.Context, g *chipSection) {
	collapsed := e.chips.hidden[g.name]
	widgets.Action(c, i18n.T("展开或折叠")+" "+g.name, func() {
		if collapsed {
			delete(e.chips.hidden, g.name)
		} else {
			e.chips.hidden[g.name] = true
		}
		e.chips.draft = nil
	}).FillWidth().Height(chipRowHeight).Gap(5).Children(func() {
		icon := widgets.DownIcon
		if collapsed {
			icon = foldedModelIcon
		}
		ui.Icon(c, icon).Size(13, 13).TextColor(widgets.Body)
		if g.icon != "" {
			widgets.Brand(c, g.icon, "", 16)
		}
		widgets.Flex(widgets.RawLabel(c, g.name, 13, widgets.Ink)).FontWeight(600)
	})
}

func (e modelEditor) chip(c *ui.Context, chip chipModel) {
	p, m := e.draft.view, chip.item
	id := m.ID
	on := p.Allowed[id]
	fixed := p.fixedModel(id)
	auto := on && p.Mode != "selected" && !fixed
	tip := id
	if name := p.chipLabel(m); name != id {
		tip = name + "\n" + id
	}
	if _, ok := p.preferences[id]; ok {
		tip += "\n" + i18n.T("模型设置") + " · " + i18n.T("未保存")
	}
	if note := p.modelNote(m); note != "" {
		tip += "\n" + note
	}
	switch {
	case p.accountAdded[id]:
		tip += "\n" + i18n.T("由账号或密钥单独添加")
	case p.matched[id]:
		tip += "\n" + i18n.T("由匹配规则选中，点击编辑规则")
	case auto:
		tip += "\n" + i18n.T("默认提供，点击切换到自选")
	}
	if count := p.modelState.presentation[id].keys; count > 0 {
		tip += "\n" + i18n.F("%d 把密钥", count)
	}
	if test, ok := e.tests[id]; ok {
		tip += "\n" + i18n.T(test.summary)
	}
	if on && e.creating == nil {
		tip += e.modelVisibilityHint(id)
	}
	menu := func(menu *ui.Menu) {
		if menu.Item(i18n.T("测试此模型")).Disabled(e.busy || p.away[id] || p.noAPI[id]).Chosen() {
			if e.creating == nil && e.draft.base.Allowed[id] {
				e.testProviderModels(e.draft.base, []string{id})
			} else {
				e.testDraftAs(id, "")
			}
		}
		e.probeMenu(menu, id)
		if menu.Item(i18n.T("模型设置")).Disabled(e.busy || id == "*" || p.away[id]).Chosen() {
			e.editModelPreferences(id)
		}
		if e.creating != nil {
			e.draftOptionsMenu(menu, m)
			if menu.Item(i18n.T("复制模型 ID")).Chosen() {
				e.CopyText(id)
			}
		} else {
			e.providerModelMenu(menu, m)
		}
		if p.hand[id] || p.away[id] {
			if menu.Item(i18n.T("移除模型记录")).Disabled(e.busy).Chosen() {
				e.removeModel(id)
			}
		}
	}
	btn := widgets.Action(c, i18n.T("提供")+" "+id, func() {
		if p.matched[id] && !e.busy {
			e.batchEdit()
			return
		}
		if !fixed {
			e.toggleModels([]string{id}, !on)
		}
	}).Height(28).Width(chip.width).Radius(14).PaddingLeft(7).PaddingRight(4).Gap(4).Border(1, widgets.Line).PopoverMenu(menu).Disabled(e.selectionBusy())
	color := widgets.Body
	if on {
		color = widgets.SelectedInk
		btn.BorderColor(widgets.Body).Background(widgets.SelectedFill)
	}
	widgets.RawTip(c, btn.Description(tip), tip).Children(func() {
		if on {
			widgets.Icon(c, "ok", 12, color)
		} else {
			ui.Box(c).Width(12)
		}
		widgets.Flex(widgets.RawLabel(c, chip.label, 13, color)).Font(chipFont(c, chip.label)).FontWeight(550).TruncateMiddle()
		if chip.badge != "" {
			badgeColor := widgets.Body
			if on {
				badgeColor = widgets.SelectedInk.Mix(widgets.SelectedFill, .25)
			}
			widgets.RawLabel(c, chip.badge, 11, badgeColor).Font(chipFont(c, chip.badge)).FontWeight(400).MarginLeft(2).Shrink(0)
		}
		more := widgets.Action(c, i18n.T("模型操作")+" "+id, nil).Size(20, 20).Shrink(0).Radius(10).PopoverMenuButton(menu)
		if more.Hovered() {
			more.Background(color.Alpha(.10))
		}
		more.Children(func() {
			if btn.Hovered() || more.Hovered() {
				ui.Row(c).Gap(2).Children(func() {
					for range 3 {
						ui.Box(c).Size(3, 3).Radius(1.5).Background(color)
					}
				})
			} else if test, ok := e.tests[id]; ok {
				dot := ui.Hex("#24966d")
				if test.failed {
					dot = ui.Hex("#d3504c")
				}
				if test.queued {
					dot = widgets.Dim
				}
				ui.Box(c).Size(7, 7).Radius(4).Background(dot)
			}
		})
	})
}
