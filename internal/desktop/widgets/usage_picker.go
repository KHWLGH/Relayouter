package widgets

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A single popup owns the search and keyboard cursor. Build the choices
// only while it is open: a history can contain thousands of folders.
type UsagePicker struct {
	Key, Search string
	Open, Focus bool
	Cursor      int
	List        ui.ListState
	Options     []Item
	Visible     []Item
	needle      string
}

func togglePick(current, value string) string {
	if value == "" || current == "" {
		return value
	}
	values := strings.Split(current, usage.PickSep)
	if at := slices.Index(values, value); at >= 0 {
		values = slices.Delete(values, at, at+1)
	} else {
		values = append(values, value)
	}
	return strings.Join(values, usage.PickSep)
}

// User-defined names can coincide with UI text. Keep their original
// spelling in the field, the popup and its hover text.
func pickerUsesNames(kind string) bool {
	switch kind {
	case "项目", "Agent", "供应商", "标签", "账号", "模型":
		return true
	}
	return false
}

func (p *UsagePicker) Field(c *ui.Context, kind, current, title string, multi bool, choices func() []Item, choose func(string)) {
	key := "全部" + kind
	if kind == "Agent" {
		key = "全部 Agent"
	}
	title = Fallback(title, key)
	if current == "" || !pickerUsesNames(kind) {
		title = i18n.T(title)
	}
	tip := title
	if multi {
		if n := strings.Count(current, usage.PickSep) + 1; n > 1 {
			title = i18n.T(kind + "（" + strconv.Itoa(n) + "）")
			tip = strings.ReplaceAll(current, usage.PickSep, "、")
		}
		tip += i18n.T("（可多选）")
	}
	anchor := RawTip(c, Flex(Action(c, key, func() {
		if p.Key == key && p.Open {
			p.Open = false
			return
		}
		*p = UsagePicker{Key: key, Open: true, Focus: true}
	})).Height(30).PaddingX(7).Gap(4), tip)
	anchor.Background(Soft)
	if p.Key == key && p.Open || current != "" {
		anchor.Background(Shade).Border(1, Line)
	} else if !multi {
		anchor.MaxWidth(120)
	}
	anchor.Children(func() {
		Flex(RawLabel(c, title, 13, Ink))
		ui.Icon(c, DownIcon).Size(14, 14).Shrink(0).TextColor(Body)
	})
	if p.Key != key || !p.Open {
		return
	}
	if p.Options == nil {
		p.Options = slices.DeleteFunc(choices(), func(opt Item) bool { return opt.ID == "" })
		p.Visible = slices.Clone(p.Options)
	}
	p.Popup(c, anchor, kind, current, multi, false, choose)
}

func (p *UsagePicker) Popup(c *ui.Context, anchor ui.Element, kind, current string, multi, required bool, choose func(string)) {
	ui.PopoverBase(c, anchor, &p.Open, func(panel ui.Element) {
		panel.Width(308).Background(Paper).Border(1, Line).Radius(5).Padding(8).MarginTop(5).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .15))
		if required {
			panel.Width(290)
		}
		if p.needle != p.Search {
			p.needle = p.Search
			p.Visible = p.Visible[:0]
			for _, opt := range p.Options {
				if (required || opt.ID != "") && Matches(p.Search, opt.ID, opt.Name) {
					p.Visible = append(p.Visible, opt)
				}
			}
		}
		visible := p.Visible
		compact := required && len(p.Options) <= 8
		picked := strings.Split(current, usage.PickSep)
		pick := func(id string) {
			if !multi {
				p.Open = false
				if compact {
					anchor.Focus(ui.FocusOptions{PreventScroll: true})
				}
			} else {
				id = togglePick(current, id)
			}
			if id != current {
				choose(id)
			}
		}
		if !compact {
			Row(c, 39).Gap(7).Children(func() {
				field := Flex(SearchField(c, "查找"+kind, &p.Search, "搜索"+kind)).Label(i18n.T("查找" + kind))
				if p.Focus {
					p.Focus = false
					field.Focus()
				}
				field.OnChange(func() {
					p.Cursor = 0
					p.List.ScrollTo(0, ui.Start)
				}).OnSubmit(func() {
					if p.Cursor >= 0 && p.Cursor < len(visible) {
						pick(visible[p.Cursor].ID)
					}
				})
				if !required {
					Action(c, "清除"+kind, func() { pick("") }).PaddingX(9).Height(34).KeepFocus().Children(func() { Label(c, "全部", 14, Ink) })
				}
			})
		}
		if len(visible) == 0 {
			Empty(c, "没有匹配项")
			return
		}
		if compact && p.Focus {
			p.Cursor = max(0, slices.IndexFunc(visible, func(opt Item) bool { return opt.ID == current }))
		}
		was := p.Cursor
		if panel.OverlayShortcut(0, ui.KeyDown) {
			p.Cursor++
		}
		if panel.OverlayShortcut(0, ui.KeyUp) {
			p.Cursor--
		}
		if compact && panel.OverlayShortcut(0, ui.KeyHome) {
			p.Cursor = 0
		}
		if compact && panel.OverlayShortcut(0, ui.KeyEnd) {
			p.Cursor = len(visible) - 1
		}
		p.Cursor = min(max(p.Cursor, 0), len(visible)-1)
		if !compact && p.Cursor != was {
			p.List.ScrollIntoView(p.Cursor)
		}
		if compact && panel.OverlayShortcut(0, ui.KeyEnter) {
			pick(visible[p.Cursor].ID)
		}
		rowHeight := float32(37)
		if compact {
			// MyGo flips the popup to the larger side of its anchor and
			// limits the panel there. Account for its padding and margins
			// when sizing the rows too, including at the minimum window size.
			_, height := c.Size()
			r := anchor.Bounds()
			available := max(r.Y, height-r.Y-r.H) - 26
			rowHeight = min(33, max(20, float32(int(available)/len(visible))))
		}
		row := func(i int) {
			opt := visible[i]
			on := slices.Contains(picked, opt.ID)
			name := opt.Name
			if !pickerUsesNames(kind) {
				name = i18n.T(name)
			}
			b := RawTip(c, Action(c, "选择"+kind+" "+opt.ID, func() { pick(opt.ID) }).KeepFocus().FillWidth().Height(rowHeight).Gap(8).PaddingX(7), name)
			if i18n.Lang() != "zh" {
				b.Label(i18n.F("选择%s", i18n.T(kind)) + " " + name)
			}
			// With no search field, put keyboard focus on the choice so
			// Enter selects it instead of clicking the anchor again.
			if compact && i == p.Cursor && (p.Focus || p.Cursor != was) {
				p.Focus = false
				b.Focus()
			}
			if i == p.Cursor && (p.Search != "" || p.Cursor != 0 || compact) {
				b.Background(Shade)
			}
			b.Children(func() {
				if on {
					Icon(c, "ok", 16, Ink)
				} else {
					ui.Box(c).Size(16, 16)
				}
				Flex(RawLabel(c, name, 14, Ink))
				if opt.Note != "" {
					if pickerUsesNames(kind) {
						RawLabel(c, opt.Note, 13, Body)
					} else {
						Label(c, opt.Note, 13, Body)
					}
				}
			})
		}
		if compact {
			// Keep every choice mounted so Home/End can move focus directly
			// to the first or last item without waiting for a scroll frame.
			panel.Padding(5)
			ui.Column(c.Key("选项" + kind)).FillWidth().Children(func() {
				for i := range visible {
					row(i)
				}
			})
		} else {
			ui.List(c.Key("选项"+kind), &p.List, len(visible), row).PaddingRight(ScrollGutter).FillWidth().Height(float32(min(len(visible), 6)) * 37).MarginTop(6)
		}
	})
}
