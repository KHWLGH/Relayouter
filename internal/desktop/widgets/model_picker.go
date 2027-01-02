package widgets

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// ModelOption.Value belongs to the caller. Key is the stable, source-qualified
// identity for favorites and history, empty for commands like "use default".
// The caller supplies only valid candidates for this field, agent or group.
type ModelOption struct {
	Value, Key, Label, Name       string
	Group, GroupName, Icon        string
	Source, Badge, Info, Keywords string
}

const (
	modelStars  = "@favorites"
	modelRecent = "@recent"
	ModelRoutes = "@routes"
	ModelDirect = "@direct"
)

type modelSection struct {
	id, name, icon string
	n              int
}

type ModelPicker struct {
	Open, Focus                                 bool
	Search                                      string
	Visible                                     []int
	Rows                                        []ModelOption
	searchable                                  []string
	Cursor                                      int
	list, rail                                  ui.ListState
	sections                                    []modelSection
	path, group, filter, filteredGroup, current string
	prefs                                       *modelPreferences
	selected                                    []string
	failed                                      bool
}

type ModelView struct {
	Name, Current               string
	SearchName, ClearName       string
	Width, Height               float32
	Inline, Blocked, EscReturns bool
	Choose                      func(int)
	Empty                       func(*ui.Context, string)
}

func (p *ModelPicker) Bind(rows []ModelOption, current string) {
	var previous ModelOption
	reset := p.Rows == nil || p.current != current
	hadCursor := p.Cursor >= 0 && p.Cursor < len(p.Visible)
	if !reset && hadCursor {
		previous = p.Rows[p.Visible[p.Cursor]]
	}
	p.Rows, p.path = rows, modelPreferencesPath()
	p.sections = []modelSection{{name: i18n.T("全部模型")}, {id: modelStars, name: i18n.T("收藏模型")}, {id: modelRecent, name: i18n.T("最近使用")}}
	byGroup := make(map[string]int)
	p.searchable = make([]string, len(rows))
	for i := range rows {
		row := &rows[i]
		p.searchable[i] = strings.ToLower(strings.Join([]string{row.Value, row.Name, row.GroupName, row.Source, row.Badge, row.Keywords}, "\n"))
		if row.Group == "" {
			continue
		}
		if _, found := byGroup[row.Group]; !found {
			byGroup[row.Group] = len(p.sections)
			p.sections = append(p.sections, modelSection{id: row.Group, name: row.GroupName, icon: row.Icon})
		}
		p.sections[byGroup[row.Group]].n++
	}
	if p.group != modelStars && p.group != modelRecent && byGroup[p.group] == 0 {
		p.group = ""
	}
	p.current, p.prefs = current, nil
	p.filterRows()
	if !reset && !hadCursor && len(p.Visible) > 0 {
		p.Cursor = -1
	} else if !reset && hadCursor {
		// A refresh can reassign an identical spelling to another source.
		// In that case Enter must wait for an explicit new selection.
		p.Cursor = -1
		for i, idx := range p.Visible {
			if rows[idx].Value == previous.Value && rows[idx].Key == previous.Key && rows[idx].Group == previous.Group {
				p.Cursor = i
				break
			}
		}
		if p.Cursor >= 0 {
			p.list.ScrollIntoView(p.Cursor)
		}
	}
}

func (p *ModelPicker) filterRows() {
	prefs := pickerPreferences(p.path)
	if p.filter == p.Search && p.filteredGroup == p.group && p.prefs == prefs {
		return
	}
	if p.prefs != nil && p.filter == p.Search && p.filteredGroup == p.group && p.group != modelStars && p.group != modelRecent {
		// Starring a row must not scroll a long catalog back to the top.
		p.prefs = prefs
		return
	}
	p.prefs, p.filter, p.filteredGroup = prefs, p.Search, p.group
	p.Visible, p.Cursor = p.Visible[:0], 0
	words := strings.Fields(strings.ToLower(p.Search))
	// Keep the source's catalog order, with a single exact search result
	// or the active model first. Recents have their own order.
	at := -1
	for i := range p.Rows {
		row := &p.Rows[i]
		switch p.group {
		case "":
		case modelStars:
			if !prefs.Favorites[row.Key] {
				continue
			}
		case modelRecent:
			if !slices.Contains(prefs.Recent, row.Key) {
				continue
			}
		default:
			if row.Group != p.group {
				continue
			}
		}
		keep := true
		for _, word := range words {
			if !strings.Contains(p.searchable[i], word) {
				keep = false
				break
			}
		}
		if !keep {
			continue
		}
		current := len(words) == 0 && row.Value == p.current
		exact := len(words) > 0 && at < 0 && (strings.EqualFold(row.Value, p.Search) || strings.EqualFold(row.Key, p.Search) || strings.EqualFold(row.Name, p.Search))
		if current || exact {
			at = len(p.Visible)
		}
		p.Visible = append(p.Visible, i)
	}
	if p.group == modelRecent {
		slices.SortStableFunc(p.Visible, func(a, b int) int {
			return slices.Index(prefs.Recent, p.Rows[a].Key) - slices.Index(prefs.Recent, p.Rows[b].Key)
		})
	} else if at > 0 && (p.group == "" || len(words) > 0) {
		cur := p.Visible[at]
		copy(p.Visible[1:at+1], p.Visible[:at])
		p.Visible[0] = cur
	}
	p.list.ScrollTo(0, ui.Start)
}

func (p *ModelPicker) selectGroup(group string) {
	p.group, p.Focus = group, true
	p.filterRows()
}

func (p *ModelPicker) searchField(c *ui.Context, v ModelView, page int) {
	fieldName := Fallback(v.SearchName, i18n.F("查找%s", i18n.T(v.Name)))
	field := Flex(SearchField(c, fieldName, &p.Search, i18n.F("搜索 %d 个模型", len(p.Rows)))).Label(i18n.T(fieldName))
	if p.Focus || c.Shortcut(ui.Cmd, ui.KeyF) {
		p.Focus = false
		field.Focus()
	}
	clearSearch := func() { p.Search = ""; p.Focus = true; p.filterRows() }
	if p.Search != "" {
		Quick(c, "close", Fallback(v.ClearName, "清除搜索"), clearSearch).KeepFocus()
		if !v.EscReturns {
			field.OnShortcut(0, ui.KeyEscape, clearSearch)
		}
	}
	move := func(to int) {
		p.filterRows()
		if len(p.Visible) == 0 {
			return
		}
		p.Cursor = min(max(to, 0), len(p.Visible)-1)
		p.list.ScrollIntoView(p.Cursor)
	}
	field.OnShortcut(0, ui.KeyDown, func() { move(p.Cursor + 1) })
	field.OnShortcut(0, ui.KeyUp, func() { move(p.Cursor - 1) })
	// A single-line editor consumes Home and End before OnShortcut.
	field.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 || k.Key != ui.KeyHome && k.Key != ui.KeyEnd {
			return false
		}
		if k.Key == ui.KeyEnd {
			move(len(p.Rows))
		} else {
			move(0)
		}
		return true
	})
	field.OnShortcut(0, ui.KeyPageUp, func() { move(p.Cursor - page) })
	field.OnShortcut(0, ui.KeyPageDown, func() { move(p.Cursor + page) })
	field.OnSubmit(func() {
		// A single input event may also have changed the last character.
		p.filterRows()
		if !v.Blocked && p.Cursor >= 0 && p.Cursor < len(p.Visible) {
			v.Choose(p.Visible[p.Cursor])
		}
	})
}

var outlineStar = Symbol("M12 2 15 8.7 22 9.6 16.8 14.4 18.2 21.5 12 18 5.8 21.5 7.2 14.4 2 9.6 9 8.7Z")
var filledStar = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"><path d="M12 2 15 8.7 22 9.6 16.8 14.4 18.2 21.5 12 18 5.8 21.5 7.2 14.4 2 9.6 9 8.7Z" fill="currentColor"/></svg>`))
var allModels = Symbol("M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7Z")

func modelIcon(c *ui.Context, group, icon string) {
	switch group {
	case "":
		ui.Icon(c, allModels).Size(16, 16).TextColor(Body)
	case modelStars:
		ui.Icon(c, outlineStar).Size(17, 17).TextColor(Body)
	case modelRecent:
		Icon(c, "clock", 16, Body)
	case ModelDirect:
		Icon(c, "switch", 16, Body)
	case ModelRoutes:
		Icon(c, "路由组", 17, Body)
	default:
		Brand(c, group, icon, 19)
	}
}

func (p *ModelPicker) renderRail(c *ui.Context) {
	ui.List(c.Key("model-groups"), &p.rail, len(p.sections), func(i int) {
		group := p.sections[i]
		name := group.name
		if group.n != 0 {
			name += "  " + Number(group.n)
		}
		button := RawTip(c, Action(c, "model-group "+group.id, func() { p.selectGroup(group.id) }).Label(group.name).Size(30, 30).KeepFocus(), name)
		if p.group == group.id {
			button.Background(Shade).Border(1, Line)
		}
		button.Children(func() { modelIcon(c, group.id, group.icon) })
	}).Width(38).FillHeight()
}

func (p *ModelPicker) row(c *ui.Context, v ModelView, height float32, index int) {
	at := p.Visible[index]
	m := p.Rows[at]
	checked := m.Value == v.Current
	if p.selected != nil {
		checked = slices.Contains(p.selected, m.Value)
	}
	title := m.Label
	if title == "" {
		title = i18n.F("选择%s", i18n.T(v.Name)) + " " + m.Value
	}
	tip := m.Name
	for _, text := range []string{m.Source, m.Value, m.Badge, m.Info} {
		if text != "" && text != m.Name {
			tip += "\n" + text
		}
	}
	Row(c.Key(m.Value), height).Gap(2).Children(func() {
		button := RawTip(c, Flex(Action(c, "pick "+m.Value, func() {
			if !v.Blocked && p.filter == p.Search && index < len(p.Visible) && p.Rows[p.Visible[index]].Value == m.Value {
				v.Choose(at)
			}
		})).Label(title).Height(height-1).Gap(6).PaddingX(5).KeepFocus().Disabled(v.Blocked), tip)
		if checked {
			button.Background(Shade)
		}
		if p.Cursor == index {
			button.Background(SelectedFill).Border(1, Line)
		}
		button.Children(func() {
			if m.Group != "" {
				modelIcon(c, m.Group, m.Icon)
			}
			if height >= 41 {
				Flex(ui.Column(c)).Gap(2).Children(func() {
					RawLabel(c, m.Name, 14, Ink).TruncateMiddle().FontWeight(600)
					if m.Source != "" {
						RawLabel(c, m.Source, 12, Body).TruncateMiddle()
					}
				})
			} else {
				Flex(RawLabel(c, m.Name, 13, Ink)).TruncateMiddle()
				if m.Source != "" {
					RawLabel(c, m.Source, 12, Body).MaxWidthPercent(37).TruncateMiddle()
				}
			}
			if m.Badge != "" && height >= 41 && v.Width >= 320 {
				RawLabel(c, m.Badge, 12, Body).MaxWidthPercent(29)
			}
			if checked {
				Icon(c, "ok", 15, Ink)
			}
		})
		if m.Key != "" {
			icon, label := outlineStar, "收藏模型"
			if p.prefs.Favorites[m.Key] {
				icon, label = filledStar, "取消收藏"
			}
			name := i18n.T(label) + " " + m.Value
			RawTip(c, Action(c, "star "+m.Value, func() {
				p.failed = editModelPreferences(p.path, m.Key, true) != nil
			}).Label(name).Size(24, min(26, height)).KeepFocus(), name).Children(func() {
				ui.Icon(c, icon).Size(16, 16).TextColor(Body)
			})
		}
	})
}

// View shares grouping, search, favorites and selection between the wide
// inline panel, compact popovers and the tray. The list remains virtual.
func (p *ModelPicker) View(c *ui.Context, v ModelView) {
	p.filterRows()
	height := float32(46)
	if v.Height > 0 && v.Height < 220 {
		height = min(36, max(24, float32(int(v.Height-40)/max(1, min(5, len(p.Rows))))))
	}
	page := max(1, int((v.Height-40)/height))
	if v.Height == 0 {
		_, h := c.Size()
		page = max(1, int((h-220)/height))
	}
	Row(c, 39).Gap(6).Children(func() {
		if v.Inline {
			Heading(c, v.Name)
		} else {
			Icon(c, "search", 15, Body)
		}
		p.searchField(c, v, page)
	})
	if p.failed {
		Label(c, "收藏保存失败", 13, Body)
	}
	body := ui.Row(c).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(4)
	if v.Height > 0 {
		body.Height(max(30, v.Height-40))
	} else {
		Flex(body)
	}
	body.Children(func() {
		p.renderRail(c)
		Flex(ui.Column(c)).MinHeight(0).Children(func() {
			if len(p.Visible) == 0 {
				if v.Empty != nil && p.group == "" {
					v.Empty(c, p.Search)
				} else {
					Empty(c, "没有匹配的模型")
				}
				return
			}
			list := ui.List(c.Key("model-results"), &p.list, len(p.Visible), func(i int) { p.row(c, v, height, i) })
			Flex(list).PaddingRight(ScrollGutter).FillWidth().MinHeight(0)
		})
	})
}

func (p *ModelPicker) Popup(c *ui.Context, anchor ui.Element, v ModelView, add func([]string)) {
	ui.PopoverBase(c, anchor, &p.Open, func(panel ui.Element) {
		w, h := c.Size()
		b := anchor.Bounds()
		reserve := float32(0)
		if add != nil {
			reserve = 40
		}
		v.Width = min(490, w-20)
		v.Height = min(40+float32(min(max(4, len(p.Rows)), 7))*46, max(90, max(b.Y, h-b.Y-b.H)-24-reserve))
		panel.Width(v.Width).Background(Paper).Border(1, Line).Radius(5).Padding(7).MarginTop(4).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .15))
		choose := v.Choose
		v.Choose = func(idx int) {
			if add == nil {
				p.Open = false
				choose(idx)
				return
			}
			id := p.Rows[idx].Value
			if at := slices.Index(p.selected, id); at >= 0 {
				p.selected = slices.Delete(p.selected, at, at+1)
			} else {
				p.selected = append(p.selected, id)
			}
		}
		p.View(c, v)
		if add != nil {
			Row(c, 40).Gap(8).Children(func() {
				Label(c, i18n.F("已选 %d 个", len(p.selected)), 13, Body)
				ui.Spacer(c)
				Button(c, "添加", true, func() {
					p.Open = false
					add(slices.Clone(p.selected))
				}).Disabled(len(p.selected) == 0 || v.Blocked)
			})
		}
	})
}
