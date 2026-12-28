package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
)

func sessionLast(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.Local()
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(day) && t.Before(day.AddDate(0, 0, 1)):
		return t.Format("15:04")
	case !t.Before(day.AddDate(0, 0, -1)) && t.Before(day):
		return "昨天 " + t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("01/02 15:04")
	default:
		return t.Format("2006/01/02")
	}
}

// A session id is a digest, so these headings cannot alias a real row.
const projectPrefix = "project/"
const otherAgentsHeader = "other-agents/"

func (book *conversations) projects(rows []item, closed map[string]bool) []item {
	if book.grouped != nil {
		return book.grouped
	}
	var order []string
	byFolder := make(map[string][]item)
	for _, entry := range rows {
		dir := book.byID[entry.id].Cwd
		if _, found := byFolder[dir]; !found {
			order = append(order, dir)
		}
		byFolder[dir] = append(byFolder[dir], entry)
	}
	book.grouped = make([]item, 0, len(rows)+len(order))
	for _, dir := range order {
		entries := byFolder[dir]
		book.grouped = append(book.grouped, item{projectPrefix + dir, placeName(dir), number(len(entries))})
		if !closed[dir] {
			book.grouped = append(book.grouped, entries...)
		}
	}
	return book.grouped
}

func (d *desktop) bookRows(book *conversations) []item {
	return book.rows(conversationFilter{
		agent: d.sessionAgent, folder: d.sessionFolder, label: d.sessionLabel,
		search: strings.TrimSpace(d.phrase), hits: d.bookHits.data,
	})
}

// The extra matches are navigation targets. Keep them outside bookRows
// so project selection, shift-click and batch actions use the chosen agent.
func (d *desktop) catalogRows(book *conversations, rows []item) []item {
	grouped := d.options.GroupByFolder && d.sessionFolder == ""
	if grouped {
		rows = book.projects(rows, d.closedProjects)
	}
	other := d.otherHits.data
	if d.bookSelection != nil || d.sessionAgent == "" || other == nil || len(other.ordered) == 0 {
		return rows
	}
	if book.catalog != nil && book.suggested == other && book.withProjects == grouped {
		return book.catalog
	}
	book.withProjects, book.suggested = grouped, other
	book.catalog = make([]item, len(rows), len(rows)+1+len(other.ordered))
	copy(book.catalog, rows)
	for _, id := range other.ordered {
		s, ok := book.byID[id]
		if !ok || fallback(s.App, s.Agent) == d.sessionAgent ||
			d.sessionFolder != "" && s.Cwd != d.sessionFolder ||
			d.sessionLabel != "" && !slices.Contains(book.tags[id], d.sessionLabel) {
			continue
		}
		if len(book.catalog) == len(rows) {
			book.catalog = append(book.catalog, item{id: otherAgentsHeader})
		}
		hit := other.matches[id]
		book.catalog = append(book.catalog, item{id, sessionName(s), hit.Before + hit.Match + hit.After})
	}
	return book.catalog
}

// A live catalog may contain tens of thousands of sessions. Check the
// previous position first, including after a re-filter or a group fold.
func (book *conversations) position(rows []item, id string) int {
	if id == "" {
		return -1
	}
	if book.cursor < len(rows) && rows[book.cursor].id == id {
		return book.cursor
	}
	if i := slices.IndexFunc(rows, func(e item) bool { return e.id == id }); i >= 0 {
		book.cursor = i
		return i
	}
	return -1
}

func (d *desktop) stepBook(book *conversations, delta int) {
	rows := d.catalogRows(book, d.bookRows(book))
	selected := book.position(rows, d.sessionMenu.selected)
	if selected < 0 && delta < 0 {
		selected = len(rows)
	}
	for i := selected + delta; i >= 0 && i < len(rows); i += delta {
		e := rows[i]
		if e.id != otherAgentsHeader && !strings.HasPrefix(e.id, projectPrefix) {
			book.cursor = i
			d.sessionSub = ""
			d.sessionMenu.selected = e.id
			d.sessionMenu.revealed = ""
			d.readTranscript(e.id, book.byID[e.id])
			return
		}
	}
}

func (d *desktop) bookPane(c *ui.Context, book *conversations, width float32, open, detail func(string)) {
	menu := &d.sessionMenu
	ui.Row(c.Key("会话或项目")).FillWidth().MinHeight(0).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
		chosen := ""
		ui.Column(c).Width(width).PaddingTop(15).PaddingBottom(9).Gap(9).Children(func() {
			d.bookFilters(c, book)
			rows := d.bookRows(book)
			visible := d.catalogRows(book, rows)
			grouped := d.options.GroupByFolder && d.sessionFolder == ""
			if len(rows) > 0 {
				chosen = rows[0].id
			} else if len(visible) > 1 && visible[0].id == otherAgentsHeader {
				chosen = visible[1].id
			}
			if menu.selected != "" {
				if i := book.position(visible, menu.selected); i >= 0 {
					chosen = menu.selected
					if menu.revealed != chosen {
						menu.lists.ScrollIntoView(i)
						menu.revealed = chosen
					}
				} else if grouped && book.position(rows, menu.selected) >= 0 {
					chosen = menu.selected
				}
			}
			if chosen != "" && d.searchDue.IsZero() && !d.bookHits.busy {
				menu.selected = chosen
			}
			ui.List(c.Key("会话目录"), &menu.lists, len(visible), func(i int) {
				e := visible[i]
				if e.id == otherAgentsHeader {
					row(c, 39).Gap(7).PaddingX(6).Children(func() {
						label(c, "其他 Agent", 13, body).FontWeight(610).Tooltip(d.otherHits.data.status)
						label(c, number(len(visible)-i-1), 13, body)
					})
					return
				}
				if folder, ok := strings.CutPrefix(e.id, projectPrefix); ok {
					d.bookProject(c, book, e, folder)
					return
				}
				d.bookEntry(c, book, e, chosen == e.id, visible, func() {
					book.cursor = i
					menu.selected, menu.revealed = e.id, e.id
					open(e.id)
				})
			}).Grow(1).Basis(0).FillWidth().MinHeight(0)
			d.bookFooter(c, book, rows, visible)
		})
		ui.Box(c).Width(1).Background(line).MarginLeft(14).MarginRight(18)
		flex(ui.Column(c.Key(chosen))).PaddingTop(10).Children(func() { detail(chosen) })
	})
}

func (d *desktop) bookProject(c *ui.Context, book *conversations, e item, folder string) {
	closed := d.closedProjects[folder]
	action(c, "折叠项目 "+folder, func() {
		if d.closedProjects == nil {
			d.closedProjects = map[string]bool{}
		}
		d.closedProjects[folder] = !closed
		book.grouped, book.catalog = nil, nil
	}).FillWidth().Height(44).Gap(8).PaddingX(7).Tooltip(folder).PopoverMenu(func(m *ui.Menu) {
		if m.Item("选择项目中的会话").Chosen() {
			d.bookSelection = make(map[string]bool)
			d.selectionAnchor = ""
			for _, row := range d.bookRows(book) {
				if book.byID[row.id].Cwd == folder {
					d.bookSelection[row.id] = true
				}
			}
		}
		if folder != "" && m.Item("复制项目路径").Chosen() {
			d.copyText(folder)
		}
	}).Children(func() {
		if closed {
			icon(c, "folder", 16, body)
		} else {
			ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
		}
		flex(label(c, e.name, 14, ink)).FontWeight(660)
		label(c, e.note, 13, body)
	})
}

func (d *desktop) selectBookRow(visible []item, id string, on, span bool) {
	if d.bookSelection == nil {
		d.bookSelection = make(map[string]bool)
		d.selectionAnchor = d.sessionMenu.selected
		if i := slices.IndexFunc(visible, func(row item) bool { return row.id == otherAgentsHeader }); i >= 0 {
			visible = visible[:i]
		}
	}
	set := func(key string) {
		if on {
			d.bookSelection[key] = true
		} else {
			delete(d.bookSelection, key)
		}
	}
	if span && d.selectionAnchor != "" {
		a := slices.IndexFunc(visible, func(row item) bool { return row.id == d.selectionAnchor })
		b := slices.IndexFunc(visible, func(row item) bool { return row.id == id })
		if a >= 0 && b >= 0 {
			for _, row := range visible[min(a, b) : max(a, b)+1] {
				if row.id != otherAgentsHeader && !strings.HasPrefix(row.id, projectPrefix) {
					set(row.id)
				}
			}
			return
		}
	}
	set(id)
	d.selectionAnchor = id
}

func (d *desktop) bookEntry(c *ui.Context, book *conversations, e item, active bool, visible []item, open func()) {
	s := book.byID[e.id]
	tags := book.tags[e.id]
	other := d.sessionAgent != "" && fallback(s.App, s.Agent) != d.sessionAgent
	menu := func(m *ui.Menu) {
		if m.Item("打开会话").Chosen() {
			open()
		}
		d.conversationMenu(m, s, tags)
	}
	height := float32(70)
	if other {
		height += 21
	}
	row(c, height).Gap(4).Children(func() {
		if d.bookSelection != nil {
			on := d.bookSelection[e.id]
			ui.Checkbox(c.Key("选中 "+e.id), &on, "").Label("选中 " + e.id).OnChange(func() {
				d.selectBookRow(visible, e.id, on, c.Modifiers()&ui.Shift != 0)
			})
		}
		b := flex(action(c, "选择 "+e.id, func() {
			mods := c.Modifiers()
			if !other && (d.bookSelection != nil || mods&(ui.Cmd|ui.Shift) != 0) {
				d.selectBookRow(visible, e.id, !d.bookSelection[e.id], mods&ui.Shift != 0)
			} else {
				open()
			}
		})).Height(height - 4).PaddingX(10).Gap(5).PopoverMenu(menu)
		col, sub := ink, body
		if active {
			b.Background(ink)
			col, sub = reverse, reverse
		}
		b.Children(func() {
			flex(ui.Column(c)).Gap(6).Children(func() {
				if other {
					label(c, contextAgentName(fallback(s.App, s.Agent))+"  ·  "+sessionLast(s.Last), 12, sub).Tooltip(s.Cwd)
				}
				label(c, e.name, 15, col).FontWeight(640).Tooltip(e.name)
				if h, hit := d.bookHit(e.id); hit && h.Match != "" {
					before := []rune(h.Before)
					if len(before) > 5 {
						before = append([]rune{'…'}, before[len(before)-5:]...)
					}
					ui.RichText(c, ui.Span{Text: string(before)}, ui.Span{Text: h.Match, Weight: 700, Underline: true}, ui.Span{Text: h.After}).
						FontSize(13).Font("Noto Sans SC").TextColor(sub).SingleLine().Tooltip(e.note)
					return
				}
				note := e.note
				if len(tags) > 0 {
					note = strings.Join(tags, " · ") + "  ·  " + note
				}
				label(c, note, 12, sub).Tooltip(note)
			})
			if active && d.bookSelection == nil && d.phrase == "" {
				label(c, "///", 16, col).LetterSpacing(-1)
			}
		})
	})
	if reading := d.sessionRates.forSession(&s); reading != nil && d.bookSelection == nil {
		d.sessionRates.button(c, e.id, reading)
	}
	rule(c)
}

func (d *desktop) bookFooter(c *ui.Context, book *conversations, rows, visible []item) {
	if d.bookSelection != nil {
		d.bookBulk(c, book, rows)
		return
	}
	row(c, 32).Gap(3).Children(func() {
		start := len(rows)
		if d.options.GroupByFolder && d.sessionFolder == "" {
			start = len(book.grouped)
		}
		if start < len(visible) && visible[start].id == otherAgentsHeader {
			n := len(visible) - start - 1
			flex(action(c, "定位其他 Agent", func() {
				d.sessionMenu.lists.ScrollTo(start, ui.Start)
			})).Height(32).Justify(ui.Start).Tooltip(fmt.Sprintf("当前 Agent %d 个会话，其他 Agent %d 个匹配结果", len(rows), n)).Children(func() {
				label(c, fmt.Sprintf("%d + %d 其他", len(rows), n), 13, body)
			})
		} else {
			flex(label(c, fmt.Sprintf("%s 个会话", number(len(rows))), 13, body))
		}
		if len(book.marked.Counts()) > 0 {
			ui.ButtonBase(c.Key("按标签筛选")).Size(29, 31).Label("按标签筛选").Tooltip("按标签筛选").Cursor(ui.CursorPointer).PopoverMenuButton(func(m *ui.Menu) {
				for _, tag := range book.marked.Counts() {
					on := d.sessionLabel == tag.Name
					if m.Item(tag.Name).Checked(on).Chosen() {
						d.sessionLabel = tag.Name
						if on {
							d.sessionLabel = ""
						}
						d.sessionMenu = collection{}
					}
				}
			}).Children(func() { icon(c, "tag", 16, body) })
		}
		iconName, tip := "folder", "按项目分组"
		if d.options.GroupByFolder {
			iconName, tip = "02-Requests", "按最近活动排列"
		}
		action(c, tip, func() {
			d.options.GroupByFolder = !d.options.GroupByFolder
			d.sessionMenu.lists = ui.ListState{}
			d.sessionMenu.revealed = ""
			d.savePreferences()
		}).Size(29, 31).Tooltip(tip).Children(func() { icon(c, iconName, 17, body) })
		action(c, "多选会话", func() {
			d.bookSelection = make(map[string]bool)
			d.selectionAnchor = ""
		}).Height(32).PaddingX(4).Tooltip("Ctrl 点选，Shift 连选").Children(func() { label(c, "多选", 13, ink) })
	})
}

func (d *desktop) bookBulk(c *ui.Context, book *conversations, rows []item) {
	// A filter can narrow asynchronously while full-text results arrive.
	// Keep every checked row still in scope, including collapsed projects.
	if !book.selectionChecked && len(d.bookSelection) > 0 {
		selected := make(map[string]bool, min(len(rows), len(d.bookSelection)))
		for _, e := range rows {
			if d.bookSelection[e.id] {
				selected[e.id] = true
			}
		}
		d.bookSelection = selected
	}
	book.selectionChecked = true
	row(c, 32).Gap(3).Children(func() {
		all := len(rows) > 0 && len(d.bookSelection) == len(rows)
		ui.Checkbox(c.Key("全选会话"), &all, number(len(d.bookSelection))).Label("全选会话").Tooltip("全选当前筛选结果").OnChange(func() {
			clear(d.bookSelection)
			d.selectionAnchor = ""
			if all {
				for _, e := range rows {
					d.bookSelection[e.id] = true
				}
			}
		})
		ui.Spacer(c)
		none := len(d.bookSelection) == 0
		action(c, "批量标签", func() {
			d.editLabels(d.checkedSessions(book, rows), "")
		}).Disabled(none).Height(32).PaddingX(4).Children(func() { label(c, "标签", 14, ink) })
		action(c, "批量删除会话", func() {
			d.planSessionDelete(d.checkedSessions(book, rows))
		}).Disabled(none || d.saving).Height(32).PaddingX(4).Children(func() { label(c, "删除", 14, ink) })
		action(c, "结束多选", func() { d.bookSelection = nil }).Height(32).PaddingX(4).Children(func() { label(c, "取消", 14, body) })
	})
}

func (d *desktop) checkedSessions(book *conversations, rows []item) []sessions.Session {
	list := make([]sessions.Session, 0, len(d.bookSelection))
	for _, e := range rows {
		if d.bookSelection[e.id] {
			list = append(list, book.byID[e.id])
		}
	}
	return list
}
