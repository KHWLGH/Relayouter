package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
)

// A single popup owns the search and keyboard cursor. Build the choices
// only while it is open: a history can contain thousands of folders.
type usagePicker struct {
	key, search string
	open, focus bool
	cursor      int
	list        ui.ListState
	options     []item
	visible     []item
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

func (p *usagePicker) field(c *ui.Context, kind, current, title string, multi bool, choices func() []item, choose func(string)) {
	key := "全部" + kind
	if kind == "Agent" {
		key = "全部 Agent"
	}
	title = fallback(title, key)
	tip := title
	if multi {
		if n := strings.Count(current, usage.PickSep) + 1; n > 1 {
			title = kind + " · " + strconv.Itoa(n)
			tip = strings.ReplaceAll(current, usage.PickSep, "、")
		}
		tip += "   ·   可多选"
	}
	anchor := flex(action(c, key, func() {
		if p.key == key && p.open {
			p.open = false
			return
		}
		*p = usagePicker{key: key, open: true, focus: true}
	})).Height(35).PaddingX(8).Gap(5).Tooltip(tip)
	anchor.Border(1, line)
	if p.key == key && p.open || current != "" {
		anchor.Border(1, body)
	} else if !multi {
		anchor.MaxWidth(120)
	}
	anchor.Children(func() {
		flex(label(c, title, 14, ink))
		ui.Icon(c, downIcon).Size(14, 14).Shrink(0).TextColor(body)
	})
	if p.key != key || !p.open {
		return
	}
	if p.options == nil {
		p.options = slices.DeleteFunc(choices(), func(opt item) bool { return opt.id == "" })
		p.visible = slices.Clone(p.options)
	}
	p.popup(c, anchor, kind, current, multi, false, choose)
}

// A single missing price goes straight to its editor. For several models
// the same searchable list as the filters shows the largest spenders first.
func (d *desktop) pricePicker(c *ui.Context, anchor ui.Element, counts func() map[string]int) {
	const key = "未计价模型"
	anchor.Cursor(ui.CursorPointer).OnClick(func() {
		if d.picker.key == key && d.picker.open {
			d.picker = usagePicker{}
			return
		}
		usage := counts()
		options := make([]item, 0, len(usage))
		for model, n := range usage {
			if model != "" {
				options = append(options, item{model, model, shortNum(n) + " Token"})
			}
		}
		switch len(options) {
		case 0:
			d.tell("未记录可设置价格的模型名称")
		case 1:
			d.modelPrice(options[0].id)
		default:
			slices.SortFunc(options, func(a, b item) int {
				return cmp.Or(cmp.Compare(usage[b.id], usage[a.id]), cmp.Compare(a.id, b.id))
			})
			d.picker = usagePicker{key: key, open: true, focus: true, options: options, visible: slices.Clone(options)}
		}
	})
	if d.picker.key == key && d.picker.open {
		d.picker.popup(c, anchor, key, "", false, true, d.modelPrice)
	}
}

func (p *usagePicker) popup(c *ui.Context, anchor ui.Element, kind, current string, multi, required bool, choose func(string)) {
	ui.PopoverBase(c, anchor, &p.open, func(panel ui.Element) {
		panel.Width(308).Background(paper).Border(1, line).Radius(5).Padding(8).MarginTop(5).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .15))
		if required {
			panel.Width(346)
		}
		if p.needle != p.search {
			p.needle = p.search
			p.visible = p.visible[:0]
			for _, opt := range p.options {
				if opt.id != "" && matches(p.search, opt.id, opt.name) {
					p.visible = append(p.visible, opt)
				}
			}
		}
		visible := p.visible
		picked := strings.Split(current, usage.PickSep)
		pick := func(id string) {
			if !multi {
				p.open = false
			} else {
				id = togglePick(current, id)
			}
			if id != current {
				choose(id)
			}
		}
		if !required || len(p.options) > 8 {
			row(c, 39).Gap(7).Children(func() {
				field := flex(searchField(c, "查找"+kind, &p.search, "搜索"+kind)).Label("查找" + kind)
				if p.focus {
					p.focus = false
					field.Focus()
				}
				field.OnChange(func() {
					p.cursor = 0
					p.list.ScrollTo(0, ui.Start)
				}).OnSubmit(func() {
					if p.cursor >= 0 && p.cursor < len(visible) {
						pick(visible[p.cursor].id)
					}
				})
				if !required {
					action(c, "清除"+kind, func() { pick("") }).PaddingX(9).Height(34).KeepFocus().Children(func() { label(c, "全部", 14, ink) })
				}
			})
		}
		if len(visible) == 0 {
			empty(c, "没有匹配项")
			return
		}
		was := p.cursor
		if panel.OverlayShortcut(0, ui.KeyDown) {
			p.cursor++
		}
		if panel.OverlayShortcut(0, ui.KeyUp) {
			p.cursor--
		}
		p.cursor = min(max(p.cursor, 0), len(visible)-1)
		if p.cursor != was {
			p.list.ScrollIntoView(p.cursor)
		}
		ui.List(c.Key("选项"+kind), &p.list, len(visible), func(i int) {
			opt := visible[i]
			on := slices.Contains(picked, opt.id)
			b := action(c, "选择"+kind+" "+opt.id, func() { pick(opt.id) }).KeepFocus().FillWidth().Height(37).Gap(8).PaddingX(7).Tooltip(opt.name)
			if i == p.cursor && (p.search != "" || p.cursor != 0) {
				b.Background(shade)
			}
			b.Children(func() {
				if on {
					icon(c, "ok", 16, ink)
				} else if !required {
					ui.Box(c).Size(16, 16)
				}
				flex(label(c, opt.name, 14, ink))
				if opt.note != "" {
					label(c, opt.note, 13, body)
				}
			})
		}).FillWidth().Height(float32(min(len(visible), 6)) * 37).MarginTop(6)
	})
}
