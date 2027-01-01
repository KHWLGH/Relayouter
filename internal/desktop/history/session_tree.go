package history

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

const embeddedPrefix = "embedded/"

// Only real session IDs are eligible for selection or any operation that
// changes the underlying data. A subagent transcript belongs to its owner.
func sessionRow(id string) bool {
	return id != otherAgentsHeader && !strings.HasPrefix(id, projectPrefix) && !strings.HasPrefix(id, embeddedPrefix)
}

type sessionLocation struct{ id, sub string }

func (p sessionLocation) key() string {
	if p.sub == "" {
		return p.id
	}
	return embeddedPrefix + p.id + "/" + p.sub
}

func locationOf(key string) sessionLocation {
	if tail, ok := strings.CutPrefix(key, embeddedPrefix); ok {
		id, sub, _ := strings.Cut(tail, "/")
		return sessionLocation{id, sub}
	}
	return sessionLocation{id: key}
}

func (d *Browser) location(id string) sessionLocation {
	p := sessionLocation{id: id}
	if id == d.ReadingID {
		p.sub = d.SessionSub
	}
	return p
}

type sessionTree struct {
	family *sessionFamily
	// The maps for directory navigation are populated only in project mode.
	projects []*projectNode
	dirs     map[string]*projectNode
	upper    map[string]string
	home     map[string]string
	depth    map[string]int
	outline  []widgets.Item
	// Filtered results start expanded, without changing the user's normal folds.
	searching        bool
	folded, closed   map[string]bool
	grouped, picking bool
	allClosed        bool
	conversations    int
	hiddenID         string
}

func (book *Conversations) clearTree() {
	book.tree = nil
	book.Grouped, book.catalog = nil, nil
}

func (book *Conversations) sessionTree(rows []widgets.Item, grouped bool) *sessionTree {
	if book.tree == nil {
		var family *sessionFamily
		if book.filter == (ConversationFilter{}) {
			family = book.family()
		} else {
			family = buildSessionFamily(book, rows)
		}
		book.tree = &sessionTree{family: family, searching: book.filter.Search != "", folded: map[string]bool{}, closed: map[string]bool{}}
		book.tree.conversations = len(rows)
		for id := range family.Parent {
			if family.Kind[id] == "子 Agent" {
				book.tree.conversations--
			}
		}
	}
	t := book.tree
	if grouped && t.dirs == nil {
		t.projects = buildProjectTree(book, t.family.Roots)
		t.dirs = map[string]*projectNode{}
		t.upper = map[string]string{}
		t.home = map[string]string{}
		var walk func(*projectNode)
		walk = func(p *projectNode) {
			t.dirs[p.Key] = p
			p.heading = widgets.Item{ID: projectPrefix + p.Key, Name: p.Name, Note: widgets.Number(p.Count)}
			for _, item := range p.Items {
				t.home[item.ID] = p.Key
			}
			for _, child := range p.Children {
				t.upper[child.Key] = p.Key
				walk(child)
			}
		}
		for _, p := range t.projects {
			walk(p)
		}
	}
	return t
}

func (d *Browser) groupProjects() bool { return d.Options.GroupByFolder && d.sessionFolder == "" }

func (d *Browser) projectFolds(t *sessionTree) map[string]bool {
	if t.searching {
		return t.closed
	}
	if d.ClosedProjects == nil {
		d.ClosedProjects = map[string]bool{}
	}
	return d.ClosedProjects
}

func (d *Browser) familyOpen(t *sessionTree, id string) bool {
	if t.searching {
		return !t.folded[id]
	}
	return d.expandedThreads[id]
}

func (d *Browser) setFamilyOpen(t *sessionTree, id string, open bool) {
	if t.searching {
		if open {
			delete(t.folded, id)
		} else {
			t.folded[id] = true
		}
		return
	}
	if d.expandedThreads == nil {
		d.expandedThreads = map[string]bool{}
	}
	if open {
		d.expandedThreads[id] = true
	} else {
		delete(d.expandedThreads, id)
	}
}

// Opening a linked session unfolds its exact path. Manual folds only change
// the visible outline and never invalidate the transcript on the right.
func (d *Browser) revealThread(book *Conversations, p sessionLocation) {
	t := book.sessionTree(d.BookRows(book), d.groupProjects())
	id := p.id
	if p.sub != "" {
		d.setFamilyOpen(t, id, true)
	}
	for t.family.Parent[id] != "" {
		id = t.family.Parent[id]
		d.setFamilyOpen(t, id, true)
	}
	if folder, found := t.home[id]; found && d.groupProjects() {
		closed := d.projectFolds(t)
		for ok := true; ok; folder, ok = t.upper[folder] {
			delete(closed, folder)
		}
	}
	d.SessionMenu.Revealed = ""
	book.Grouped, book.catalog = nil, nil
}

func (book *Conversations) inner(id string) []subagentEntry {
	if v, ok := book.embedded[id]; ok {
		return v
	}
	if book.embedded == nil {
		book.embedded = map[string][]subagentEntry{}
	}
	v := orderedSubagents(book.ByID[id].Subagents)
	book.embedded[id] = v
	return v
}

func subagentTitle(sub sessions.Subagent) string {
	return widgets.Fallback(strings.Join(strings.Fields(sub.Title), " "), widgets.Fallback(sub.Kind, sub.ID))
}

// Flatten only expanded branches for MyGo's virtual list. Cache separately
// from the immutable filtered session set used for tags, export and removal.
func (d *Browser) outline(book *Conversations, rows []widgets.Item) []widgets.Item {
	grouped, picking := d.groupProjects(), d.BookSelection != nil
	t := book.sessionTree(rows, grouped)
	if book.Grouped != nil && t.grouped == grouped && t.picking == picking {
		return book.Grouped
	}
	t.grouped, t.picking = grouped, picking
	t.hiddenID = ""
	book.catalog = nil
	// The visible list is disposable when a fold changes, but its backing
	// storage and depth table can be reused for the same filtered tree.
	out := t.outline[:0]
	if out == nil {
		out = make([]widgets.Item, 0, len(rows)+len(t.dirs))
	}
	if t.depth == nil {
		t.depth = make(map[string]int)
	} else {
		clear(t.depth)
	}
	add := func(e widgets.Item, depth int) {
		if depth > 0 {
			t.depth[e.ID] = depth
		}
		out = append(out, e)
	}
	var thread func(widgets.Item, int)
	thread = func(e widgets.Item, depth int) {
		add(e, depth)
		if !d.familyOpen(t, e.ID) {
			return
		}
		for _, kid := range t.family.Children[e.ID] {
			thread(kid, depth+1)
		}
		if picking || len(book.ByID[e.ID].Subagents) == 0 {
			return
		}
		for _, entry := range book.inner(e.ID) {
			sub := entry.Sub
			title := subagentTitle(sub)
			note := "子 Agent"
			if sub.Kind != "" && sub.Kind != title {
				note = sub.Kind + " 子 Agent"
			}
			if !sub.Last.IsZero() {
				note += "  " + widgets.SessionLast(sub.Last)
			}
			add(widgets.Item{ID: sessionLocation{e.ID, sub.ID}.key(), Name: title, Note: note}, depth+entry.Depth+1)
		}
	}
	if grouped {
		closed := d.projectFolds(t)
		t.allClosed = len(t.projects) > 0
		var project func(*projectNode, int)
		project = func(p *projectNode, depth int) {
			add(p.heading, depth)
			if closed[p.Key] {
				return
			}
			for _, child := range p.Children {
				project(child, depth+1)
			}
			for _, e := range p.Items {
				thread(e, depth+1)
			}
		}
		for _, p := range t.projects {
			t.allClosed = t.allClosed && closed[p.Key]
			project(p, 0)
		}
	} else {
		for _, e := range t.family.Roots {
			thread(e, 0)
		}
	}
	if len(out) < len(t.outline) {
		clear(t.outline[len(out):])
	}
	t.outline, book.Grouped = out, out
	return out
}

func (d *Browser) selectProject(t *sessionTree, node *projectNode, recursive bool) {
	selected := make(map[string]bool)
	var include func(widgets.Item)
	include = func(e widgets.Item) {
		selected[e.ID] = true
		for _, child := range t.family.Children[e.ID] {
			include(child)
		}
	}
	var walk func(*projectNode)
	walk = func(p *projectNode) {
		for _, e := range p.Items {
			include(e)
		}
		if recursive {
			for _, child := range p.Children {
				walk(child)
			}
		}
	}
	walk(node)
	d.BookSelection = selected
	d.selectionAnchor = ""
	d.smallPick = smallSelection{}
	d.Tell(fmt.Sprintf("已选中 %d 条会话记录", len(selected)))
}
