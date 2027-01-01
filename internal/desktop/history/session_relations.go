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
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A subagent ID is local to its containing transcript. The same ID may
// occur in another branch, or be the native ID of an independent session.
type relationRow struct {
	target                     sessionLocation
	title, role, agent, native string
	last                       time.Time
	parent, depth              int
	branch, folded, matched    bool
}

type sessionRelations struct {
	rows                    []relationRow
	visible                 []int
	current, owner, matches int
	list                    ui.ListState
	query, issue            string
	open                    func(sessionLocation)
}

func (d *Browser) showSessionRelations(book *Conversations, id string, navigate func(id, sub string)) {
	r := newSessionRelations(book, id, d.location(id).sub)
	r.open = func(target sessionLocation) {
		// A catalog refresh can finish while the sheet is open.
		latest := book
		if d.Books.Data != nil {
			latest = d.Books.Data
		}
		s, ok := latest.ByID[target.id]
		if !ok || target.sub != "" && !slices.ContainsFunc(s.Subagents, func(sub sessions.Subagent) bool { return sub.ID == target.sub }) {
			r.issue = "该会话已不可用，请重新打开会话关系。"
			return
		}
		d.Host.PromptSheet(nil)
		navigate(target.id, target.sub)
	}
	d.Host.PromptSheet(&core.Sheet{Title: "会话关系", Width: 536, FullBody: r.body})
}

func relationTime(last, start time.Time) time.Time {
	if last.IsZero() {
		return start
	}
	return last
}

// Flatten just the selected family in pre-order. The catalog can be
// filtered by project, label or text while a relative is outside the filter.
func newSessionRelations(book *Conversations, id, sub string) *sessionRelations {
	r := &sessionRelations{current: -1, owner: -1}
	if book == nil || id == "" {
		return r
	}
	if _, ok := book.ByID[id]; !ok {
		return r
	}
	tree := book.family()
	root := id
	for tree.Parent[root] != "" {
		root = tree.Parent[root]
	}
	if tree.Kind[root] != "" {
		r.issue = "找不到完整的上级关系，仅显示可用会话。"
	}
	// The cached family bounds the depth and breaks cycles. Inline agents
	// follow the independent children of their own session, as in Magpie.
	var walk func(widgets.Item, int)
	walk = func(item widgets.Item, parent int) {
		s, ok := book.ByID[item.ID]
		if !ok {
			return
		}
		role := tree.Kind[item.ID]
		switch role {
		case "":
			role = "主会话"
		case "子 Agent":
			role = "独立子 Agent"
		}
		title := item.Name
		if title == "" {
			title = widgets.SessionName(s)
		}
		n := r.append(relationRow{target: sessionLocation{id: item.ID}, native: s.ID, title: title,
			role: role, agent: clientOf(&s).name(), last: relationTime(s.Last, s.Start), parent: parent})
		if item.ID == id {
			r.owner = n
			if sub == "" {
				r.current = n
			}
		}
		for _, child := range tree.Children[item.ID] {
			walk(child, n)
		}
		if len(s.Subagents) == 0 {
			return
		}
		positions := make(map[string]int, len(s.Subagents))
		for _, entry := range book.inner(item.ID) {
			sa := entry.Sub
			if sa.ID == "" {
				continue
			}
			up, ok := positions[entry.Parent]
			if !ok {
				up = n
			}
			row := relationRow{target: sessionLocation{item.ID, sa.ID}, native: sa.ID, role: "内嵌子 Agent", agent: sa.Kind,
				title: subagentTitle(sa), last: relationTime(sa.Last, sa.Start), parent: up}
			positions[sa.ID] = r.append(row)
			if item.ID == id && sa.ID == sub {
				r.current = positions[sa.ID]
				if sa.Parent != "" && sa.Parent != entry.Parent {
					r.issue = "找不到上级子 Agent，可返回所属会话。"
				}
			}
		}
	}
	walk(widgets.Item{ID: root}, -1)
	if r.owner >= 0 && r.current < 0 {
		r.issue = "当前子 Agent 已不可用，可返回所属会话。"
	}
	r.list.Key = func(i int) any { return r.visible[i] }
	r.locate()
	return r
}

func (r *sessionRelations) append(row relationRow) int {
	if row.parent >= 0 {
		parent := &r.rows[row.parent]
		parent.branch = true
		row.depth = parent.depth + 1
	}
	r.rows = append(r.rows, row)
	return len(r.rows) - 1
}

// Propagate matches toward the root once. A search temporarily opens
// matching paths and leaves the user's folds untouched.
func (r *sessionRelations) filter() {
	q := strings.TrimSpace(r.query)
	r.visible = r.visible[:0]
	r.matches = 0
	if q == "" {
		hidden := -1
		for i, row := range r.rows {
			if hidden >= 0 && row.depth > hidden {
				continue
			}
			hidden = -1
			r.visible = append(r.visible, i)
			if row.folded {
				hidden = row.depth
			}
		}
		return
	}
	keep := make([]bool, len(r.rows))
	for i := len(r.rows) - 1; i >= 0; i-- {
		row := &r.rows[i]
		row.matched = widgets.Matches(q, row.title, row.role, row.agent, row.native)
		if row.matched {
			r.matches++
			keep[i] = true
		}
		if keep[i] && row.parent >= 0 {
			keep[row.parent] = true
		}
	}
	for i, on := range keep {
		if on {
			r.visible = append(r.visible, i)
		}
	}
}

func (r *sessionRelations) locate() {
	i := r.current
	if i < 0 {
		i = r.owner
	}
	if i < 0 {
		return
	}
	r.query = ""
	for up := r.rows[i].parent; up >= 0; up = r.rows[up].parent {
		r.rows[up].folded = false
	}
	r.filter()
	if j := slices.Index(r.visible, i); j >= 0 {
		r.list.ScrollTo(j, ui.Center)
	}
}

func (r *sessionRelations) searchChanged() {
	r.filter()
	if strings.TrimSpace(r.query) == "" {
		r.list.ScrollTo(max(0, slices.Index(r.visible, r.current)), ui.Center)
		return
	}
	for i, n := range r.visible {
		if r.rows[n].matched {
			r.list.ScrollTo(i, ui.Center)
			break
		}
	}
}

// Enter opens the first match, skipping ancestor rows kept for context.
func (r *sessionRelations) openMatch() {
	if strings.TrimSpace(r.query) == "" {
		return
	}
	for _, n := range r.visible {
		if r.rows[n].matched {
			r.open(r.rows[n].target)
			return
		}
	}
}

func (r *sessionRelations) body(c *ui.Context) {
	if r.owner < 0 {
		widgets.DetailHeader(c, "alert", "会话已不可用", "请刷新会话列表后重试", "")
		return
	}
	if r.issue != "" {
		widgets.Row(c, 44).Gap(8).Children(func() {
			widgets.Icon(c, "alert", 16, widgets.Body)
			widgets.Flex(ui.Text(c, i18n.T(r.issue))).MaxLines(2).Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body)
		})
	}
	if len(r.rows) == 1 && r.current == 0 {
		widgets.DetailHeader(c, "Sessions", r.rows[0].title, r.rows[0].role, "当前")
		if r.issue == "" {
			widgets.Empty(c, "暂无相关会话、分支或子 Agent")
		}
		return
	}
	widgets.Row(c, 50).Gap(6).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "查找会话关系", &r.query, "搜索标题、类型或 ID")).
			Label(i18n.T("查找会话关系")).OnChange(r.searchChanged).OnSubmit(r.openMatch)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		if r.query != "" {
			widgets.Quick(c, "close", "清除关系搜索", func() { r.query = ""; r.searchChanged() })
		}
		widgets.Tip(c, widgets.Button(c, "定位当前", false, r.locate), "清除搜索并显示当前位置")
	})
	searching := strings.TrimSpace(r.query) != ""
	widgets.Row(c, 39).Gap(7).Children(func() {
		parent := r.owner
		if r.current >= 0 {
			parent = r.rows[r.current].parent
		}
		if parent >= 0 {
			label := "返回父会话"
			if r.rows[parent].target.sub != "" {
				label = "返回上级"
			} else if parent == r.owner {
				label = "所属会话"
			}
			widgets.Tip(c, widgets.IconButton(c, "prev", label, false, func() { r.open(r.rows[parent].target) }), r.rows[parent].title)
			if r.owner != r.current && parent != r.owner {
				widgets.Tip(c, widgets.Button(c, "所属会话", false, func() { r.open(r.rows[r.owner].target) }), r.rows[r.owner].title)
			} else if parent != 0 {
				widgets.Tip(c, widgets.Button(c, "主会话", false, func() { r.open(r.rows[0].target) }), r.rows[0].title)
			}
		}
		stat := fmt.Sprintf("共 %d 项", len(r.rows))
		if searching {
			stat = fmt.Sprintf("%d 项匹配", r.matches)
		}
		widgets.Flex(widgets.Label(c, stat, 13, widgets.Body)).TextAlign(ui.End)
	})
	widgets.Rule(c)
	if len(r.visible) == 0 {
		widgets.Empty(c, "没有匹配的会话或子 Agent")
		return
	}
	widgets.List(c.Key("会话关系树"), &r.list, len(r.visible), func(i int) { r.row(c, r.visible[i], searching) })
}

func (r *sessionRelations) row(c *ui.Context, n int, searching bool) {
	node := r.rows[n]
	c = c.Key(n)
	const h = 60
	row := widgets.Row(c, h).PaddingLeft(4 + float32(min(node.depth, sessionFamilyDepth))*11).PaddingRight(5).Gap(4).Radius(6)
	if n == r.current {
		row.Background(widgets.Shade)
	}
	row.Children(func() {
		if n == r.current {
			widgets.SelectionMark(c, h)
		}
		if node.branch && !searching {
			label := "折叠 " + node.title
			if node.folded {
				label = "展开 " + node.title
			}
			widgets.Action(c, label, func() { r.rows[n].folded = !node.folded; r.filter() }).Size(26, 32).Center().Children(func() {
				if node.folded {
					widgets.Icon(c, "next", 15, widgets.Body)
				} else {
					ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
				}
			})
		} else {
			icon := "Sessions"
			if node.target.sub != "" || node.role == "独立子 Agent" {
				icon = "子 Agent"
			} else if node.role == "分支" {
				icon = "switch"
			}
			ui.Box(c).Size(26, 32).Center().Children(func() { widgets.Icon(c, icon, 16, widgets.Body) })
		}
		info := node.role
		if node.agent != "" && node.agent != node.title {
			info += "（" + node.agent + "）"
		}
		detail := info
		if !node.last.IsZero() {
			detail += "\n" + node.last.In(widgets.DisplayZone()).Format("2006/01/02 15:04:05")
		}
		btn := widgets.Flex(widgets.Action(c, "打开 "+node.title, func() { r.open(node.target) })).Height(h - 4).Gap(4).PaddingX(4)
		btn.Children(func() {
			widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
				title := widgets.RawTip(c, widgets.RawLabel(c, node.title, 14, widgets.Ink), node.title)
				if n == r.current || searching && node.matched {
					title.FontWeight(700)
				}
				widgets.Row(c, 18).Gap(5).Children(func() {
					widgets.Tip(c, widgets.Flex(widgets.Label(c, info, 13, widgets.Body)), detail+"\n"+node.native)
					if !node.last.IsZero() {
						widgets.Label(c, widgets.SessionLast(node.last), 12, widgets.Body)
					}
				})
			})
			ui.Row(c).Width(30).Shrink(0).Justify(ui.Center).Children(func() {
				if n == r.current {
					widgets.Label(c, "当前", 13, widgets.Ink).FontWeight(600)
				} else {
					widgets.Icon(c, "next", 15, widgets.Body)
				}
			})
		})
	})
}
