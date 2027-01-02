package widgets

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// ModelOption.Value belongs to the caller. Key is the stable, source-qualified
// identity for favorites and history, empty for commands like "use default".
// The caller supplies only valid candidates for this field, agent or group.
type ModelOption struct {
	Value, Key, Label, Name         string
	Group, GroupName, Icon          string
	Source, Badge, Info, Keywords   string
	Alias, Detail, Speed, Tag, Load string
	Vendor, Account                 string // original provider group and same-account caption
	Reset, Disabled                 bool
	Same                            bool // gateway option on the Agent's own sign-in
	Tier                            ModelTier
	ReplyTime                       float64 // estimated seconds for a 200-token reply, zero if unknown
	Order                           int     // used only when browsing, ties keep the original order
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
	searchable                                  []modelIndex
	order                                       []int
	hidden                                      map[int]bool
	fold                                        modelFold
	unfold                                      bool
	confirmTier                                 *tierRequest
	pointerX, pointerY                          float32
	Cursor                                      int
	list, rail                                  ui.ListState
	sections                                    []modelSection
	path, group, filter, filteredGroup, current string
	prefs                                       *modelPreferences
	selected                                    []string
	failed, tiers                               bool
}

type ModelView struct {
	Name, Current               string
	SearchName, ClearName       string
	Width, Height               float32
	Inline, Blocked, EscReturns bool
	Choose                      func(int)
	SaveTier                    func(int, string)
	Typed                       func(string) func()
	Empty                       func(*ui.Context, string)
	ManageList                  func()
}

func (p *ModelPicker) Bind(rows []ModelOption, current string) {
	var previous ModelOption
	reset := p.Rows == nil || p.current != current
	hadCursor := p.Cursor >= 0 && p.Cursor < p.lineCount()
	wasFold := p.isFold(p.Cursor)
	if !reset && hadCursor && !wasFold {
		previous = p.Rows[p.optionAt(p.Cursor)]
	}
	if req := p.confirmTier; req != nil && (reset || !req.valid(rows)) {
		p.CancelTier()
	}
	p.Rows, p.path = rows, ModelPreferencesPath()
	p.sections = []modelSection{{name: i18n.T("全部模型")}, {id: modelStars, name: i18n.T("收藏模型")}, {id: modelRecent, name: i18n.T("最近使用")}}
	byGroup := make(map[string]int)
	p.searchable = make([]modelIndex, len(rows))
	p.order = make([]int, len(rows))
	p.tiers = false
	hasAliases := false
	for i := range rows {
		p.tiers = p.tiers || rows[i].Tier.Agent != ""
		p.order[i] = i
		p.searchable[i] = indexModel(rows[i])
		hasAliases = hasAliases || rows[i].Alias != ""
	}
	p.current, p.hidden = current, nil
	if hasAliases {
		p.hidden = p.hiddenAliases(pickerPreferences(p.path))
	}
	slices.SortStableFunc(p.order, func(a, b int) int { return cmp.Compare(rows[a].Order, rows[b].Order) })
	for _, i := range p.order {
		row := &rows[i]
		if row.Group == "" {
			continue
		}
		if _, found := byGroup[row.Group]; !found {
			byGroup[row.Group] = len(p.sections)
			p.sections = append(p.sections, modelSection{id: row.Group, name: row.GroupName, icon: row.Icon})
		}
		if !p.hidden[i] {
			p.sections[byGroup[row.Group]].n++
		}
	}
	if p.group != modelStars && p.group != modelRecent && byGroup[p.group] == 0 {
		p.group = ""
	}
	p.prefs = nil
	p.filterRows()
	if !reset && !hadCursor && p.lineCount() > 0 {
		p.Cursor = -1
	} else if !reset && hadCursor {
		// A refresh can reassign an identical spelling to another source.
		// In that case Enter must wait for an explicit new selection.
		p.Cursor = -1
		if wasFold {
			if len(p.fold.models) > 0 {
				p.Cursor = p.fold.at
			}
		} else {
			for i, idx := range p.Visible {
				if rows[idx].Value == previous.Value && rows[idx].Key == previous.Key && rows[idx].Group == previous.Group {
					p.Cursor = p.lineOf(i)
					break
				}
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
	aliasesChanged := false
	if p.prefs != nil && p.prefs != prefs && p.hidden != nil {
		next := p.hiddenAliases(prefs)
		aliasesChanged = !maps.Equal(next, p.hidden)
		p.hidden = next
	}
	if !aliasesChanged && p.prefs != nil && p.filter == p.Search && p.filteredGroup == p.group && p.group != modelStars && p.group != modelRecent {
		// Starring a row must not scroll a long catalog back to the top.
		p.prefs = prefs
		return
	}
	p.prefs, p.filter, p.filteredGroup = prefs, p.Search, p.group
	p.Visible, p.Cursor = p.Visible[:0], 0
	query := strings.ToLower(strings.TrimSpace(p.Search))
	words := strings.Fields(query)
	var hidden map[int]bool
	if query == "" && p.group != modelStars && p.group != modelRecent {
		hidden = p.hidden
	}
	at := -1
	for _, i := range p.order {
		row := &p.Rows[i]
		if hidden[i] {
			continue
		}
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
			if !row.Reset && row.Group != p.group {
				continue
			}
		}
		if query != "" {
			p.searchable[i].score = p.searchable[i].rank(query, words)
			if p.searchable[i].score == 0 {
				continue
			}
		}
		if row.Value == p.current {
			at = len(p.Visible)
		}
		p.Visible = append(p.Visible, i)
	}
	if p.group == modelRecent {
		slices.SortStableFunc(p.Visible, func(a, b int) int {
			return slices.Index(prefs.Recent, p.Rows[a].Key) - slices.Index(prefs.Recent, p.Rows[b].Key)
		})
	}
	if query != "" {
		p.sortMatches()
	} else if at > 0 && p.group == "" {
		cur := p.Visible[at]
		copy(p.Visible[1:at+1], p.Visible[:at])
		p.Visible[0] = cur
	}
	p.foldSame(query)
	p.list.ScrollTo(0, ui.Start)
}

func (p *ModelPicker) selectGroup(group string) {
	p.group, p.Focus = group, true
	p.filterRows()
}

func (p *ModelPicker) searchField(c *ui.Context, v ModelView, page int) {
	fieldName := Fallback(v.SearchName, i18n.F("查找%s", i18n.T(v.Name)))
	field := Flex(SearchField(c, fieldName, &p.Search, i18n.F("搜索 %d 个模型", len(p.Rows)-len(p.hidden)))).Label(i18n.T(fieldName))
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
		if p.lineCount() == 0 {
			return
		}
		p.Cursor = min(max(to, 0), p.lineCount()-1)
		p.list.ScrollIntoView(p.Cursor)
	}
	step := func(by int) func() {
		return func() {
			p.filterRows()
			if n := p.lineCount(); n != 0 {
				at := p.Cursor
				if at < 0 && by < 0 {
					at = 0
				}
				move((at + by + n) % n)
			}
		}
	}
	field.OnShortcut(0, ui.KeyDown, step(1))
	field.OnShortcut(0, ui.KeyUp, step(-1))
	field.OnShortcut(ui.Ctrl, ui.KeyN, step(1))
	field.OnShortcut(ui.Ctrl, ui.KeyP, step(-1))
	// A single-line editor consumes Home and End before OnShortcut.
	field.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 || k.Key != ui.KeyHome && k.Key != ui.KeyEnd {
			return false
		}
		if k.Key == ui.KeyEnd {
			move(p.lineCount())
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
		if p.isFold(p.Cursor) {
			p.toggleFold()
		} else if !v.Blocked && p.Cursor >= 0 && p.Cursor < p.lineCount() {
			if i := p.optionAt(p.Cursor); !p.Rows[i].Disabled {
				v.Choose(i)
			}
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

const modelGroupHeight = 30

func (p *ModelPicker) renderRail(c *ui.Context, width, available float32) {
	wide := width >= 116
	height := float32(modelGroupHeight)
	// Share spare pixels across visible groups instead of showing a
	// sliver of the next icon at the bottom of a short list.
	if n := int(available) / modelGroupHeight; n > 0 && n < len(p.sections) {
		height = available / float32(n)
	}
	ui.List(c.Key("model-groups"), &p.rail, len(p.sections), func(i int) {
		group := p.sections[i]
		name := group.name
		if group.n != 0 {
			name += "  " + Number(group.n)
		}
		button := RawTip(c, Action(c, "model-group "+group.id, func() { p.selectGroup(group.id) }).Label(group.name).Size(width-ScrollGutter, height).KeepFocus(), name)
		if wide {
			button.PaddingX(6).Gap(5)
		}
		if p.group == group.id {
			button.Background(Shade)
		}
		button.Children(func() {
			if p.group == group.id {
				SelectionMark(c, height)
			}
			ui.Box(c).Size(19, 20).Center().Children(func() { modelIcon(c, group.id, group.icon) })
			if wide {
				Flex(RawLabel(c, group.name, 13, Ink)).TruncateMiddle()
				if group.n != 0 {
					RawLabel(c, Number(group.n), 12, Body)
				}
			}
		})
	}).Width(width).FillHeight()
	PaneDivider(c).MarginY(0)
}

// A stationary pointer must not fight keyboard navigation or steal the
// selection when the list scrolls underneath it.
func (p *ModelPicker) hover(row ui.Element, index int) {
	if x, y, over := row.PointerPosition(); over {
		r := row.Bounds()
		x, y = x+r.X, y+r.Y
		if p.pointerX != x || p.pointerY != y {
			p.pointerX, p.pointerY, p.Cursor = x, y, index
		}
	}
}

func (p *ModelPicker) row(c *ui.Context, v ModelView, width, height float32, index int) {
	if index >= p.lineCount() { // a preceding fold can close in this frame
		return
	}
	if p.isFold(index) {
		p.foldRow(c, height)
		return
	}
	at := p.optionAt(index)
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
			if !v.Blocked && !m.Disabled && p.filter == p.Search && index < p.lineCount() && !p.isFold(index) && p.optionAt(index) == at && p.Rows[at].Value == m.Value && p.Rows[at].Key == m.Key {
				v.Choose(at)
			}
		})).Label(title).Height(height-1).Gap(6).PaddingX(5).KeepFocus().Disabled(v.Blocked || m.Disabled), tip)
		p.hover(button, index)
		if checked {
			button.Background(Shade)
		}
		if p.Cursor == index {
			button.Background(SelectedFill).Border(1, Line)
		}
		button.Children(func() {
			ui.Box(c).Size(19, 20).Center().Children(func() {
				if m.Group == "" {
					Icon(c, "model", 16, Body)
				} else {
					modelIcon(c, m.Group, m.Icon)
				}
			})
			name := m.Name
			if m.Detail != "" {
				name += " · " + m.Detail
			}
			badge := m.Badge
			if m.Speed != "" && (p.Search != "" || badge == "" || width >= 620) {
				if badge != "" {
					badge += " · "
				}
				badge += m.Speed
			}
			Flex(ui.Column(c)).Gap(2).Children(func() {
				Row(c, 18).Gap(5).Children(func() {
					Flex(RawLabel(c, name, 14, Ink)).TruncateMiddle().FontWeight(600)
					if m.Tag != "" {
						RawLabel(c, m.Tag, 12, Body).MaxWidthPercent(24).TruncateMiddle()
					}
					if m.Load != "" {
						RawLabel(c, m.Load, 12, Body).MaxWidthPercent(24)
					}
				})
				if m.Source != "" || badge != "" {
					Row(c, 16).Gap(6).Children(func() {
						Flex(RawLabel(c, m.Source, 12, Body)).TruncateMiddle()
						if badge != "" {
							RawLabel(c, badge, 12, Body).MaxWidthPercent(50).TruncateMiddle()
						}
					})
				}
			})
			if checked {
				Icon(c, "ok", 15, Ink)
			} else {
				ui.Box(c).Width(15)
			}
		})
		if m.Key != "" {
			icon, label := outlineStar, "收藏模型"
			starred := p.prefs.Favorites[m.Key]
			if starred {
				icon, label = filledStar, "取消收藏"
			}
			name := i18n.T(label) + " " + m.Value
			RawTip(c, Action(c, "star "+m.Value, func() {
				p.failed = setModelFavorite(p.path, m.Key, !starred) != nil
			}).Label(name).Size(24, min(26, height)).KeepFocus(), name).Children(func() {
				ui.Icon(c, icon).Size(16, 16).TextColor(Body)
			})
		}
		if p.tiers && v.SaveTier != nil {
			if m.Tier.Agent != "" {
				p.tierButton(c, v, at, m, height)
			} else {
				ui.Box(c).Width(24)
			}
		}
	})
}

// View shares grouping, search, favorites and selection between the wide
// inline panel, compact popovers and the tray. The list remains virtual.
func (p *ModelPicker) View(c *ui.Context, v ModelView) {
	if req := p.confirmTier; req != nil {
		p.tierConfirmation(c, v, req)
		return
	}
	p.filterRows()
	rail := float32(30 + ScrollGutter)
	if v.Width >= 490 {
		rail = min(204, max(164, v.Width*.29))
	}
	width := v.Width - rail - ScrollGutter - 9
	height := float32(ModelRowHeight)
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
		if v.ManageList != nil && p.Search == "" {
			Tip(c, Button(c, "模型列表", false, v.ManageList).Label(i18n.T("模型列表设置")), "当前 Agent 已隐藏")
		}
	})
	extra := float32(0)
	if p.failed {
		Label(c, "收藏保存失败", 13, Body).Height(20)
		extra += 20
	}
	var typed func()
	query := strings.TrimSpace(p.Search)
	if v.Typed != nil && query != "" && (p.lineCount() > 0 || p.group != "") {
		typed = v.Typed(query)
	}
	if typed != nil {
		extra += 30
	}
	body := ui.Row(c).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(4)
	available := float32(0)
	if v.Height > 0 {
		available = max(30, v.Height-40-extra)
		body.Height(available)
	} else {
		Flex(body)
	}
	body.Children(func() {
		p.renderRail(c, rail, available)
		Flex(ui.Column(c)).MinHeight(0).Children(func() {
			if p.lineCount() == 0 {
				if v.Empty != nil && p.group == "" {
					v.Empty(c, p.Search)
				} else {
					Empty(c, "没有匹配的模型")
				}
				return
			}
			list := ui.List(c.Key("model-results"), &p.list, p.lineCount(), func(i int) {
				p.row(c, v, width, height, i)
			})
			Flex(list).PaddingRight(ScrollGutter).FillWidth().MinHeight(0)
		})
	})
	if typed != nil {
		RawTip(c, Button(c, "使用输入的模型 ID", false, func() {
			if !v.Blocked && strings.TrimSpace(p.Search) == query {
				typed()
			}
		}).Disabled(v.Blocked).Height(28).FillWidth(), query)
	}
}

// ModelRowHeight includes a second line for source, context and speed.
const ModelRowHeight = 44

const (
	pickerPadding = 6
	pickerInset   = 2 * (pickerPadding + 1) // padding and border on each side
	pickerGap     = 4
)

// Keep the field visible. Prefer opening below it and let both lists
// scroll when neither side can show all the models and groups.
func (p *ModelPicker) popupSize(w, h float32, anchor ui.Rect, multi bool) (width, height float32, above bool) {
	width = min(600, w-24, max(510, w*.68))
	reserve := float32(pickerInset + pickerGap)
	if multi {
		reserve += 40
	}
	const titleBar, bottom = 34, 4
	topRoom := anchor.Y - titleBar - reserve
	room := h - bottom - anchor.Y - anchor.H - reserve
	groups := (len(p.sections)*modelGroupHeight + ModelRowHeight - 1) / ModelRowHeight
	count := min(6, max(len(p.Rows), groups))
	if room < 40+float32(count*ModelRowHeight) && topRoom > room {
		above = true
		room = topRoom
	}
	rows := max(1, min(count, int(room-40)/ModelRowHeight))
	return width, 40 + float32(rows*ModelRowHeight), above
}

func (p *ModelPicker) Popup(c *ui.Context, anchor ui.Element, v ModelView, add func([]string)) {
	ui.PopoverBase(c, anchor, &p.Open, func(panel ui.Element) {
		if p.ConfirmingTier() && panel.OverlayShortcut(0, ui.KeyEscape) {
			p.CancelTier()
		}
		w, h := c.Size()
		width, height, above := p.popupSize(w, h, anchor.Bounds(), add != nil)
		v.Width, v.Height = width-pickerInset, height
		panel.Width(width).Background(Paper).Border(1, Line).Radius(8).Padding(pickerPadding).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .15))
		if above {
			panel.AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart).MarginBottom(pickerGap)
		} else {
			panel.MarginTop(pickerGap)
		}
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
