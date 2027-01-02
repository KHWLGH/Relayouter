package connections

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type mediaChip struct {
	item  widgets.Item
	width float32
}

type mediaLine struct {
	kind   int
	header bool
	items  []mediaChip
}

type mediaSheet struct {
	providerMedia
	query, lastQuery, lang string
	width                  float32
	lines                  []mediaLine
	scroll                 ui.ListState
	editor                 modelEditor
	sheet                  *core.Sheet
	input, revealDecision  string
	checks                 map[mediaKey]modelCheck
}

func (e modelEditor) editMedia() { e.editMediaQuery("") }

func (e modelEditor) editMediaQuery(query string) {
	draft, revision := e.draft, e.draft.revision
	v := mediaSheet{providerMedia: draft.view.media.clone(), editor: e, query: query}
	if e.creating != nil && draft.fetched == nil && len(v.groups[gateway.KindDecision]) == 0 {
		// The built-in Decisions endpoint works even before the first fetch.
		if p := e.mediaTarget(); takesDecisionIDs(&p) {
			v.listed = map[string][]widgets.Item{gateway.KindDecision: {{ID: provider.OpenAIDecision}}}
			v.regroup()
		}
	}
	s := &core.Sheet{Title: "非聊天模型", Width: 580, Submit: "应用到草稿", Back: true, Transient: true}
	v.sheet = s
	s.Dirty = func() bool { return strings.TrimSpace(v.input) != "" || !v.sameEdits(draft.view.media) }
	s.Validate = func() string {
		if strings.TrimSpace(v.input) != "" {
			return "请先添加或清空输入的模型 ID"
		}
		return ""
	}
	s.Body = func(c *ui.Context) {
		widgets.Row(c, 34).Gap(5).Children(func() {
			search := widgets.Flex(widgets.SearchField(c, "搜索模型", &v.query, i18n.F("搜索 %d 个模型", v.count()))).Label(i18n.T("搜索模型"))
			if v.query != "" {
				clear := func() { v.query = ""; search.Focus() }
				search.OnShortcut(0, ui.KeyEscape, clear)
				widgets.Quick(c, "close", "清除模型搜索", clear)
			}
		})
		providerHint(c, "取消勾选后，模型将从对应的选择列表中隐藏。")
		width, height := c.Size()
		if !e.DisabledPages.Groups && (e.creating != nil || e.pending() || s.Dirty()) {
			providerHint(c, "请先保存供应商和模型修改，再添加到路由组。")
			height -= 32
		}
		if len(v.groups[gateway.KindDecision]) > 0 {
			v.decisionInput(c)
			height -= 40
		}
		v.layout(c, min(width, s.Width)-52-widgets.ScrollGutter)
		if len(v.lines) == 0 {
			widgets.Empty(c, "没有匹配的模型")
			return
		}
		ui.List(c.Key("media"), &v.scroll, len(v.lines), func(i int) {
			line := v.lines[i]
			kind := mediaKinds[line.kind]
			row := c.Key(kind.kind)
			if line.header {
				v.header(row, line)
				return
			}
			widgets.Row(row, 34).Gap(5).Children(func() {
				for _, chip := range line.items {
					key := mediaKey{kind.field, chip.item.ID}
					v.chip(row.Key(key.id), key, chip, kind.kind)
				}
			})
		}).FillWidth().PaddingRight(widgets.ScrollGutter).MarginTop(6).Height(min(float32(len(v.lines)*34), max(120, height-250)))
	}
	s.SubmitLocal = func() {
		if s.Problem() != "" {
			return
		}
		if draft != e.draft || revision != draft.revision ||
			e.form == nil && e.modelPanels[e.info.ID] != e.providerModelPanel {
			s.Issue = core.ErrChanged.Error()
			return
		}
		if s.Dirty() {
			draft.view.media = v.providerMedia.clone()
			draft.revision++
		}
		e.Host.PromptSheet(e.form)
	}
	e.Host.PromptSheet(s)
}

func (v *mediaSheet) decisionInput(c *ui.Context) {
	add := func() {
		ids := widgets.SplitList(v.input)
		if len(ids) == 0 {
			return
		}
		for _, id := range ids {
			if strings.Contains(id, "*") || strings.IndexFunc(id, unicode.IsControl) >= 0 {
				v.sheet.Issue = "请输入具体模型 ID，不能使用通配符或控制字符"
				return
			}
		}
		v.appendDecisions(ids)
		v.revealDecision = ids[len(ids)-1]
		v.input, v.sheet.Issue, v.query, v.width = "", "", "", 0
	}
	widgets.Row(c, 40).Gap(5).Children(func() {
		widgets.Flex(providerInput(c, "决策模型 ID", "添加决策模型 ID…", &v.input)).
			Height(29).OnSubmit(add).OnChange(func() { v.sheet.Issue = "" })
		widgets.IconButton(c, "plus", "添加", false, add).Label(i18n.T("添加决策模型")).Disabled(strings.TrimSpace(v.input) == "")
	})
}

// Measure on resize or search only. Keep a chip's width stable when its
// checkmark toggles, and target only the matches for a group's bulk edit.
func (v *mediaSheet) layout(c *ui.Context, width float32) {
	if v.query != v.lastQuery {
		v.scroll.ScrollTo(0, ui.Start)
	} else if v.width == width && v.lang == i18n.Lang() {
		return
	}
	v.width, v.lastQuery, v.lang = width, v.query, i18n.Lang()
	v.lines = v.lines[:0]
	for i, kind := range mediaKinds {
		var chips []mediaChip
		for _, m := range v.groups[kind.kind] {
			if !widgets.Matches(v.query, m.ID, m.Name, kind.title, kind.path) {
				continue
			}
			w, _ := c.MeasureText(0, ui.Span{Text: m.ID, Font: c.Theme().Font, Size: 13, Weight: 550})
			chips = append(chips, mediaChip{m, min(width, w+54)})
		}
		if len(chips) == 0 {
			continue
		}
		v.lines = append(v.lines, mediaLine{kind: i, header: true, items: chips})
		for len(chips) > 0 {
			w, n := chips[0].width, 1
			for n < len(chips) && w+5+chips[n].width <= width {
				w += 5 + chips[n].width
				n++
			}
			if kind.kind == gateway.KindDecision && v.revealDecision != "" {
				for _, chip := range chips[:n] {
					if chip.item.ID == v.revealDecision {
						v.scroll.ScrollIntoView(len(v.lines))
						v.revealDecision = ""
						break
					}
				}
			}
			v.lines = append(v.lines, mediaLine{kind: i, items: chips[:n]})
			chips = chips[n:]
		}
	}
}

func (v *mediaSheet) header(c *ui.Context, line mediaLine) {
	kind := mediaKinds[line.kind]
	count := 0
	for _, m := range line.items {
		if v.visible(mediaKey{kind.field, m.item.ID}) {
			count++
		}
	}
	widgets.Row(c, 34).Gap(6).Children(func() {
		widgets.Label(c, kind.title, 13, widgets.Ink).FontWeight(600).MaxWidthPercent(36)
		widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, kind.path, 12, widgets.Body)).TruncateMiddle(), kind.path)
		widgets.RawLabel(c, fmt.Sprintf("%d / %d", count, len(line.items)), 12, widgets.Body)
		if len(line.items) > 1 {
			bulk := func(label string, show, disabled bool) {
				widgets.Button(c, label, false, func() {
					for _, m := range line.items {
						v.setVisible(mediaKey{kind.field, m.item.ID}, show)
					}
				}).Height(25).Label(i18n.T(label) + " " + i18n.T(kind.title)).Disabled(disabled)
			}
			bulk("全选", true, count == len(line.items))
			bulk("全不选", false, count == 0)
		}
	})
}

func (v *mediaSheet) chip(c *ui.Context, key mediaKey, chip mediaChip, kind string) {
	on := v.visible(key)
	tip := key.id
	if name := chip.item.Name; name != "" && name != key.id {
		tip = name + "\n" + tip
	}
	if chosen := v.currentKind(key.id); chosen != "" && mediaOutput(kind) {
		tip += "\n" + i18n.T(widgets.NameOf(outputKinds, chosen))
	}
	if result, ok := v.checks[key]; ok {
		tip += "\n" + i18n.T(result.summary)
	}
	menu := func(menu *ui.Menu) {
		if _, pending := v.kinds[key.id]; pending && mediaOutput(kind) {
			if menu.Item(i18n.T("撤销用途修改")).Chosen() {
				delete(v.kinds, key.id)
				v.regroup()
				v.width, v.sheet.Issue = 0, ""
				delete(v.checks, key)
			}
		}
		if v.testable(kind) && menu.Item(i18n.T("测试此模型")).Chosen() {
			v.test(key, kind)
		}
		if menu.Item(i18n.T("复制模型 ID")).Chosen() {
			v.editor.CopyText(key.id)
		}
		if e := v.editor; kind != gateway.KindDecision && e.creating == nil && e.Providers.Data != nil && !e.DisabledPages.Groups {
			// A group editor saves immediately. Keep an unfinished media
			// sheet or provider draft intact until the model is published.
			menu.Submenu(i18n.T("添加到路由组"), func(groups *ui.Menu) {
				e.modelGroupMenu(groups, e.info.ID+"/"+key.id)
			}).Disabled(e.busy || e.pending() || v.sheet.Dirty() || !on)
		}
		if v.marksKinds && mediaOutput(kind) && menu.Item(i18n.T("模型用途")).Chosen() {
			v.editor.kindSheet(key.id, v.currentKind(key.id), v.sheet, func(next string) error {
				v.setKind(key.id, next)
				v.width = 0
				delete(v.checks, key)
				return nil
			})
		}
	}
	btn := widgets.Action(c, i18n.T("列出")+" "+key.id, func() { v.setVisible(key, !on) }).
		Description(tip).Width(chip.width).Height(27).Radius(14).PaddingLeft(7).PaddingRight(3).Gap(3).Border(1, widgets.Line).
		PopoverMenu(menu)
	color := widgets.Body
	if on {
		color = widgets.SelectedInk
		btn.Background(widgets.SelectedFill).BorderColor(widgets.Body)
	}
	widgets.RawTip(c, btn, tip).Justify(ui.Center).Children(func() {
		if on {
			widgets.Icon(c, "ok", 12, color)
		}
		widgets.Flex(widgets.RawLabel(c, key.id, 13, color)).FontWeight(550).TruncateMiddle()
		more := widgets.Action(c, i18n.T("模型操作")+" "+key.id, nil).Size(18, 22).PopoverMenuButton(menu)
		more.Children(func() {
			if result, ok := v.checks[key]; ok && !btn.Hovered() && !more.Hovered() {
				dot := ui.Hex("#24966d")
				if result.failed {
					dot = ui.Hex("#d3504c")
				} else if result.skipped || result.queued {
					dot = widgets.Dim
				}
				ui.Box(c).Size(7, 7).Radius(4).Background(dot)
			} else {
				widgets.RawLabel(c, "•••", 10, color)
			}
		})
	})
}
