package connections

import (
	"fmt"
	"maps"

	"github.com/egoist/mygo/ui"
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
}

func (e modelEditor) editMedia() {
	draft, revision := e.draft, e.draft.revision
	v := mediaSheet{providerMedia: draft.view.media}
	v.changes = maps.Clone(v.changes)
	s := &core.Sheet{Title: "非聊天模型", Width: 580, Submit: "应用到草稿", Back: true, Transient: true}
	s.Dirty = func() bool { return !maps.Equal(v.changes, draft.view.media.changes) }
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
					v.chip(row.Key(key.id), key, chip, e.CopyText)
				}
			})
		}).FillWidth().PaddingRight(widgets.ScrollGutter).MarginTop(6).Height(min(float32(len(v.lines)*34), max(120, height-250)))
	}
	s.SubmitLocal = func() {
		if draft != e.draft || revision != draft.revision ||
			e.form == nil && e.modelPanels[e.info.ID] != e.providerModelPanel {
			s.Issue = core.ErrChanged.Error()
			return
		}
		if s.Dirty() {
			draft.view.media = v.providerMedia
			draft.view.media.changes = maps.Clone(v.changes)
			draft.revision++
		}
		e.Host.PromptSheet(e.form)
	}
	e.Host.PromptSheet(s)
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
			chips = append(chips, mediaChip{m, min(width, w+40)})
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

func (v *mediaSheet) chip(c *ui.Context, key mediaKey, chip mediaChip, copyID func(string)) {
	on := v.visible(key)
	tip := key.id
	if name := chip.item.Name; name != "" && name != key.id {
		tip = name + "\n" + tip
	}
	btn := widgets.Action(c, i18n.T("列出")+" "+key.id, func() { v.setVisible(key, !on) }).
		Description(tip).Width(chip.width).Height(27).Radius(14).PaddingX(9).Gap(4).Border(1, widgets.Line).
		PopoverMenu(func(menu *ui.Menu) {
			if menu.Item(i18n.T("复制模型 ID")).Chosen() {
				copyID(key.id)
			}
		})
	color := widgets.Body
	if on {
		color = widgets.SelectedInk
		btn.Background(widgets.SelectedFill).BorderColor(widgets.Body)
	}
	widgets.RawTip(c, btn, tip).Justify(ui.Center).Children(func() {
		if on {
			widgets.Icon(c, "ok", 12, color)
		}
		widgets.RawLabel(c, key.id, 13, color).FontWeight(550).Shrink(1).MinWidth(0).TruncateMiddle()
	})
}
