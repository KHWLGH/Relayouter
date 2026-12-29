package history

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

// A session id is a digest, so these headings cannot alias a real row.
const projectPrefix = "project/"

const otherAgentsHeader = "other-agents/"

func (book *Conversations) projects(rows []widgets.Item, closed map[string]bool) []widgets.Item {
	if book.Grouped != nil {
		return book.Grouped
	}
	var order []string
	byFolder := make(map[string][]widgets.Item)
	for _, entry := range rows {
		dir := book.ByID[entry.ID].Cwd
		if _, found := byFolder[dir]; !found {
			order = append(order, dir)
		}
		byFolder[dir] = append(byFolder[dir], entry)
	}
	book.Grouped = make([]widgets.Item, 0, len(rows)+len(order))
	for _, dir := range order {
		entries := byFolder[dir]
		book.Grouped = append(book.Grouped, widgets.Item{ID: projectPrefix + dir, Name: sessionstats.PlaceName(dir), Note: widgets.Number(len(entries))})
		if !closed[dir] {
			book.Grouped = append(book.Grouped, entries...)
		}
	}
	return book.Grouped
}

func (d *Browser) BookRows(book *Conversations) []widgets.Item {
	return book.Rows(ConversationFilter{
		Agent: d.SessionAgent, Folder: d.sessionFolder, Label: d.sessionLabel,
		Search: strings.TrimSpace(d.Phrase), Hits: d.BookHits.Data,
	})
}

// The extra matches are navigation targets. Keep them outside bookRows
// so project selection, shift-click and batch actions use the chosen agent.
func (d *Browser) catalogRows(book *Conversations, rows []widgets.Item) []widgets.Item {
	grouped := d.Options.GroupByFolder && d.sessionFolder == ""
	if grouped {
		rows = book.projects(rows, d.ClosedProjects)
	}
	other := d.OtherHits.Data
	if d.BookSelection != nil || d.SessionAgent == "" || other == nil || len(other.Ordered) == 0 {
		return rows
	}
	if book.catalog != nil && book.suggested == other && book.withProjects == grouped {
		return book.catalog
	}
	book.withProjects, book.suggested = grouped, other
	book.catalog = make([]widgets.Item, len(rows), len(rows)+1+len(other.Ordered))
	copy(book.catalog, rows)
	for _, id := range other.Ordered {
		s, ok := book.ByID[id]
		if !ok || widgets.Fallback(s.App, s.Agent) == d.SessionAgent ||
			d.sessionFolder != "" && s.Cwd != d.sessionFolder ||
			d.sessionLabel != "" && !slices.Contains(book.Tags[id], d.sessionLabel) {
			continue
		}
		if len(book.catalog) == len(rows) {
			book.catalog = append(book.catalog, widgets.Item{ID: otherAgentsHeader})
		}
		hit := other.Matches[id]
		book.catalog = append(book.catalog, widgets.Item{ID: id, Name: widgets.SessionName(s), Note: hit.Before + hit.Match + hit.After})
	}
	return book.catalog
}

// A live catalog may contain tens of thousands of sessions. Check the
// previous position first, including after a re-filter or a group fold.
func (book *Conversations) position(rows []widgets.Item, id string) int {
	if id == "" {
		return -1
	}
	if book.cursor < len(rows) && rows[book.cursor].ID == id {
		return book.cursor
	}
	if i := slices.IndexFunc(rows, func(e widgets.Item) bool { return e.ID == id }); i >= 0 {
		book.cursor = i
		return i
	}
	return -1
}

func (d *Browser) stepBook(book *Conversations, delta int) {
	rows := d.catalogRows(book, d.BookRows(book))
	selected := book.position(rows, d.SessionMenu.Selected)
	if selected < 0 && delta < 0 {
		selected = len(rows)
	}
	for i := selected + delta; i >= 0 && i < len(rows); i += delta {
		e := rows[i]
		if e.ID != otherAgentsHeader && !strings.HasPrefix(e.ID, projectPrefix) {
			d.selectSession(book, i, e.ID)
			return
		}
	}
}

func (d *Browser) selectSession(book *Conversations, index int, id string) {
	book.cursor = index
	d.SessionSub = ""
	d.SessionMenu.Selected = id
	d.SessionMenu.Revealed = ""
	d.readTranscript(id, book.ByID[id])
}

// Keep the catalog's visible order, including hits under other agents.
// A title-only result or a folded project has no message to jump to.
func (d *Browser) StepSessionHit(delta int) {
	book := d.Books.Data
	if book == nil || d.Phrase == "" || (delta != 1 && delta != -1) {
		return
	}
	rows := d.catalogRows(book, d.BookRows(book))
	index := book.position(rows, d.SessionMenu.Selected)
	if index < 0 && delta < 0 {
		index = 0
	}
	for range rows {
		index = (index + delta + len(rows)) % len(rows)
		id := rows[index].ID
		if _, ok := d.bookHit(id); !ok {
			continue
		}
		if id == d.ReadingID && d.SessionSub == "" {
			d.ReaderList.StepMatch(0)
		} else {
			d.selectSession(book, index, id)
		}
		return
	}
}

func (d *Browser) bookPane(c *ui.Context, book *Conversations, width float32, open, detail func(string)) {
	menu := &d.SessionMenu
	ui.Row(c.Key("会话或项目")).FillWidth().MinHeight(0).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
		chosen := ""
		ui.Column(c).Width(width).PaddingTop(9).PaddingBottom(6).Gap(6).Children(func() {
			d.bookFilters(c, book)
			rows := d.BookRows(book)
			visible := d.catalogRows(book, rows)
			grouped := d.Options.GroupByFolder && d.sessionFolder == ""
			if len(rows) > 0 {
				chosen = rows[0].ID
			} else if len(visible) > 1 && visible[0].ID == otherAgentsHeader {
				chosen = visible[1].ID
			}
			if menu.Selected != "" {
				if i := book.position(visible, menu.Selected); i >= 0 {
					chosen = menu.Selected
					if menu.Revealed != chosen {
						menu.Lists.ScrollIntoView(i)
						menu.Revealed = chosen
					}
				} else if grouped && book.position(rows, menu.Selected) >= 0 {
					chosen = menu.Selected
				}
			}
			if chosen != "" && d.SearchDue.IsZero() && !d.BookHits.Busy {
				menu.Selected = chosen
			}
			ui.List(c.Key("会话目录"), &menu.Lists, len(visible), func(i int) {
				e := visible[i]
				if e.ID == otherAgentsHeader {
					widgets.Row(c, 39).Gap(7).PaddingX(6).Children(func() {
						widgets.Tip(c, widgets.Label(c, "其他 Agent", 13, widgets.Body).FontWeight(610), d.OtherHits.Data.Status)
						widgets.Label(c, widgets.Number(len(visible)-i-1), 13, widgets.Body)
					})
					return
				}
				if folder, ok := strings.CutPrefix(e.ID, projectPrefix); ok {
					d.bookProject(c, book, e, folder)
					return
				}
				d.bookEntry(c, book, e, chosen == e.ID, visible, func() {
					book.cursor = i
					menu.Selected, menu.Revealed = e.ID, e.ID
					open(e.ID)
				})
			}).Grow(1).Basis(0).FillWidth().MinHeight(0)
			d.bookFooter(c, book, rows, visible)
		})
		ui.Box(c).Width(1).Background(widgets.Line).MarginLeft(11).MarginRight(12)
		widgets.Flex(ui.Column(c.Key(chosen))).PaddingTop(10).Children(func() { detail(chosen) })
	})
}

func (d *Browser) bookProject(c *ui.Context, book *Conversations, e widgets.Item, folder string) {
	closed := d.ClosedProjects[folder]
	widgets.Tip(c, widgets.Action(c, "折叠项目 "+folder, func() {
		if d.ClosedProjects == nil {
			d.ClosedProjects = map[string]bool{}
		}
		d.ClosedProjects[folder] = !closed
		book.Grouped, book.catalog = nil, nil
	}).FillWidth().Height(28).Gap(6).PaddingX(6), folder).PopoverMenu(func(m *ui.Menu) {
		if m.Item("选择项目中的会话").Chosen() {
			d.BookSelection = make(map[string]bool)
			d.selectionAnchor = ""
			d.smallPick = smallSelection{}
			for _, row := range d.BookRows(book) {
				if book.ByID[row.ID].Cwd == folder {
					d.BookSelection[row.ID] = true
				}
			}
		}
		if folder != "" && m.Item("复制项目路径").Chosen() {
			d.CopyText(folder)
		}
	}).Children(func() {
		if closed {
			widgets.Icon(c, "folder", 16, widgets.Body)
		} else {
			ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
		}
		widgets.Flex(widgets.Label(c, e.Name, 14, widgets.Ink)).FontWeight(660)
		widgets.Label(c, e.Note, 13, widgets.Body)
	})
}

func (d *Browser) selectBookRow(visible []widgets.Item, id string, on, span bool) {
	d.smallPick = smallSelection{}
	if d.BookSelection == nil {
		d.BookSelection = make(map[string]bool)
		d.selectionAnchor = d.SessionMenu.Selected
		if i := slices.IndexFunc(visible, func(row widgets.Item) bool { return row.ID == otherAgentsHeader }); i >= 0 {
			visible = visible[:i]
		}
	}
	set := func(key string) {
		if on {
			d.BookSelection[key] = true
		} else {
			delete(d.BookSelection, key)
		}
	}
	if span && d.selectionAnchor != "" {
		a := slices.IndexFunc(visible, func(row widgets.Item) bool { return row.ID == d.selectionAnchor })
		b := slices.IndexFunc(visible, func(row widgets.Item) bool { return row.ID == id })
		if a >= 0 && b >= 0 {
			for _, row := range visible[min(a, b) : max(a, b)+1] {
				if row.ID != otherAgentsHeader && !strings.HasPrefix(row.ID, projectPrefix) {
					set(row.ID)
				}
			}
			return
		}
	}
	set(id)
	d.selectionAnchor = id
}

func (d *Browser) bookEntry(c *ui.Context, book *Conversations, e widgets.Item, active bool, visible []widgets.Item, open func()) {
	s := book.ByID[e.ID]
	tags := book.Tags[e.ID]
	client := widgets.Fallback(s.App, s.Agent)
	other := d.SessionAgent != "" && client != d.SessionAgent
	menu := func(m *ui.Menu) {
		if m.Item("打开会话").Chosen() {
			open()
		}
		d.conversationMenu(m, s, tags)
	}
	height := float32(52)
	if other {
		height += 18
	}
	widgets.Row(c, height).Gap(4).Children(func() {
		if d.BookSelection != nil {
			on := d.BookSelection[e.ID]
			ui.Checkbox(c.Key("选中 "+e.ID), &on, "").Label("选中 " + e.ID).OnChange(func() {
				d.selectBookRow(visible, e.ID, on, c.Modifiers()&ui.Shift != 0)
			})
		}
		b := widgets.Flex(widgets.Action(c, "选择 "+e.ID, func() {
			mods := c.Modifiers()
			if !other && (d.BookSelection != nil || mods&(ui.Cmd|ui.Shift) != 0) {
				d.selectBookRow(visible, e.ID, !d.BookSelection[e.ID], mods&ui.Shift != 0)
			} else {
				open()
			}
		})).Height(height - 4).PaddingX(10).Gap(5).PopoverMenu(menu)
		if active {
			b.Background(widgets.Shade)
		}
		b.Children(func() {
			if active {
				ui.Box(c).Absolute().Left(0).Width(3).Height(21).Radius(2).Background(widgets.Ink)
			}
			if client != "" && d.ContentWidth >= 760 && d.BookSelection == nil {
				widgets.Brand(c, client, d.Clients.Icons[client], 18)
			}
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				if other {
					widgets.Tip(c, widgets.Label(c, widgets.ContextAgentName(client)+"  ·  "+widgets.SessionLast(s.Last), 12, widgets.Body), s.Cwd)
				}
				widgets.Tip(c, widgets.Label(c, e.Name, 14, widgets.Ink).FontWeight(640), e.Name)
				if h, hit := d.bookHit(e.ID); hit && h.Match != "" {
					before := []rune(h.Before)
					if len(before) > 5 {
						before = append([]rune{'…'}, before[len(before)-5:]...)
					}
					widgets.Tip(c, ui.RichText(c, ui.Span{Text: string(before)}, ui.Span{Text: h.Match, Weight: 700, Underline: true}, ui.Span{Text: h.After}).
						FontSize(13).Font(c.Theme().Font).TextColor(widgets.Body).SingleLine(), e.Note)
					return
				}
				note := e.Note
				if len(tags) > 0 {
					note = strings.Join(tags, " · ") + "  ·  " + note
				}
				widgets.Tip(c, widgets.Label(c, note, 12, widgets.Body), note)
			})
		})
	})
	if reading := d.SessionRates.forSession(&s); reading != nil && d.BookSelection == nil {
		d.SessionRates.button(c, e.ID, reading)
	}
	widgets.Rule(c)
}

func (d *Browser) bookFooter(c *ui.Context, book *Conversations, rows, visible []widgets.Item) {
	if d.BookSelection != nil {
		d.bookBulk(c, book, rows)
		return
	}
	d.maintenanceActions(c, book.maintenanceFor(rows))
	widgets.Row(c, 32).Gap(3).Children(func() {
		start := len(rows)
		if d.Options.GroupByFolder && d.sessionFolder == "" {
			start = len(book.Grouped)
		}
		if start < len(visible) && visible[start].ID == otherAgentsHeader {
			n := len(visible) - start - 1
			widgets.Tip(c, widgets.Flex(widgets.Action(c, "定位其他 Agent", func() {
				d.SessionMenu.Lists.ScrollTo(start, ui.Start)
			})).Height(32).Justify(ui.Start), fmt.Sprintf("当前 Agent %d 个会话，其他 Agent %d 个匹配结果", len(rows), n)).Children(func() {
				widgets.Label(c, fmt.Sprintf("%d + %d 其他", len(rows), n), 13, widgets.Body)
			})
		} else {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("%s 个会话", widgets.Number(len(rows))), 13, widgets.Body))
		}
		if len(book.Marked.Counts()) > 0 {
			widgets.Tip(c, ui.ButtonBase(c.Key("按标签筛选")).Size(29, 31).Label("按标签筛选"), "按标签筛选").Cursor(ui.CursorPointer).PopoverMenuButton(func(m *ui.Menu) {
				for _, tag := range book.Marked.Counts() {
					on := d.sessionLabel == tag.Name
					if m.Item(tag.Name).Checked(on).Chosen() {
						d.sessionLabel = tag.Name
						if on {
							d.sessionLabel = ""
						}
						d.SessionMenu = core.Collection{}
					}
				}
			}).Children(func() { widgets.Icon(c, "tag", 16, widgets.Body) })
		}
		iconName, tip := "folder", "按项目分组"
		if d.Options.GroupByFolder {
			iconName, tip = "02-Requests", "按最近活动排列"
		}
		widgets.Tip(c, widgets.Action(c, tip, func() {
			d.Options.GroupByFolder = !d.Options.GroupByFolder
			d.SessionMenu.Lists = ui.ListState{}
			d.SessionMenu.Revealed = ""
			d.Host.SavePreferences()
		}).Size(29, 31), tip).Children(func() { widgets.Icon(c, iconName, 17, widgets.Body) })
		widgets.Tip(c, widgets.Action(c, "多选会话", func() {
			d.BookSelection = make(map[string]bool)
			d.selectionAnchor = ""
			d.smallPick = smallSelection{}
		}).Height(32).PaddingX(4), "Ctrl 点选，Shift 连选").Children(func() { widgets.Label(c, "多选", 13, widgets.Ink) })
	})
}

type smallSelection struct {
	limit     int
	withCache bool
}

var smallLimits = [...]int{10000, 20000, 50000, 100000}

func idleSince(last, now time.Time) bool {
	return !last.IsZero() && now.Sub(last) >= sessions.ActiveWindow
}

// Count all thresholds in one pass. Each row needs only one lookup of
// its whole conversation and its potentially many live gateway aliases.
func (d *Browser) smallSessions(book *Conversations, rows []widgets.Item, now time.Time) [len(smallLimits)][]string {
	var matches [len(smallLimits)][]string
	for _, row := range rows {
		s := book.ByID[row.ID]
		if !idleSince(s.Last, now) {
			continue
		}
		if speed := d.SessionRates.forSession(&s); speed != nil && speed.Live {
			continue
		}
		tokens := d.sessionTokens(s.Conversation().Tokens)
		for i, limit := range smallLimits {
			if tokens < limit {
				matches[i] = append(matches[i], row.ID)
			}
		}
	}
	return matches
}

func (d *Browser) tokenSelectionMenu(c *ui.Context, book *Conversations, rows []widgets.Item) {
	label := "按 Token 选择"
	if d.smallPick.limit > 0 {
		label = fmt.Sprintf("低于 %dk Token", d.smallPick.limit/1000)
	}
	widgets.Tip(c, ui.ButtonBase(c.Key("按 Token 选择会话")).Label("按 Token 选择会话").FillWidth().Height(27).Gap(5),
		"选择筛选范围内低于指定用量的会话，跳过正在生成和最近一分钟活跃的会话").Cursor(ui.CursorPointer).PopoverMenuButton(func(m *ui.Menu) {
		matches := d.smallSessions(book, rows, time.Now())
		for i, limit := range smallLimits {
			pick := smallSelection{limit, d.Options.WithCache}
			ids := matches[i]
			title := fmt.Sprintf("低于 %dk Token · %d 个会话", limit/1000, len(ids))
			if m.Item(title).Checked(pick == d.smallPick).Chosen() {
				d.BookSelection = make(map[string]bool, len(ids))
				for _, id := range ids {
					d.BookSelection[id] = true
				}
				d.selectionAnchor, d.smallPick = "", pick
			}
		}
	}).Children(func() {
		widgets.Label(c, label, 13, widgets.Ink)
		ui.Icon(c, widgets.DownIcon).Size(13, 13).TextColor(widgets.Body)
	})
}

func (d *Browser) bookBulk(c *ui.Context, book *Conversations, rows []widgets.Item) {
	// A filter can narrow asynchronously while full-text results arrive.
	// Keep every checked row still in scope, including collapsed projects.
	if !book.selectionChecked && len(d.BookSelection) > 0 {
		selected := make(map[string]bool, min(len(rows), len(d.BookSelection)))
		for _, e := range rows {
			if d.BookSelection[e.ID] {
				selected[e.ID] = true
			}
		}
		d.BookSelection = selected
	}
	book.selectionChecked = true
	d.tokenSelectionMenu(c, book, rows)
	widgets.Row(c, 32).Gap(3).Children(func() {
		all := len(rows) > 0 && len(d.BookSelection) == len(rows)
		widgets.Tip(c, ui.Checkbox(c.Key("全选会话"), &all, widgets.Number(len(d.BookSelection))).Label("全选会话"), "全选当前筛选结果").OnChange(func() {
			clear(d.BookSelection)
			d.selectionAnchor = ""
			d.smallPick = smallSelection{}
			if all {
				for _, e := range rows {
					d.BookSelection[e.ID] = true
				}
			}
		})
		ui.Spacer(c)
		none := len(d.BookSelection) == 0
		widgets.Tip(c, widgets.Action(c, "导出所选会话", func() {
			d.exportSessions(d.checkedSessions(book, rows))
		}).Size(24, 32).Disabled(none || d.SessionWorking), "导出所选会话为 Markdown 压缩包").Children(func() {
			widgets.Icon(c, "export", 16, widgets.Body)
		})
		widgets.Action(c, "批量标签", func() {
			d.EditLabels(d.checkedSessions(book, rows), "")
		}).Disabled(none).Height(32).PaddingX(4).Children(func() { widgets.Label(c, "标签", 14, widgets.Ink) })
		widgets.Action(c, "批量删除会话", func() {
			d.planSessionDelete(d.checkedSessions(book, rows), d.smallPick)
		}).Disabled(none || d.Saving).Height(32).PaddingX(4).Children(func() { widgets.Label(c, "删除", 14, widgets.Ink) })
		widgets.Action(c, "结束多选", func() { d.BookSelection = nil }).Height(32).PaddingX(4).Children(func() { widgets.Label(c, "取消", 14, widgets.Body) })
	})
}

func (d *Browser) checkedSessions(book *Conversations, rows []widgets.Item) []sessions.Session {
	list := make([]sessions.Session, 0, len(d.BookSelection))
	for _, e := range rows {
		if d.BookSelection[e.ID] {
			list = append(list, book.ByID[e.ID])
		}
	}
	return list
}
