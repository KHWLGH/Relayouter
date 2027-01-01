package history

import (
	"path"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Magpie's Sessions plugin uses this limit for both nest and subTree.
// Session chains beyond it stay on top. Inline children keep their actual
// parent and traversal order, with only the displayed depth capped.
const sessionFamilyDepth = 8

type sessionFamily struct {
	Roots    []widgets.Item
	Parent   map[string]string
	Children map[string][]widgets.Item
	Kind     map[string]string
}

// App describes where an agent ran. Session links refer to the agent
// that owns the files, on the same computer or WSL distribution.
type familyRef struct {
	agent, wsl, value string
	gateway           bool
}

func familyKey(s *sessions.Session, value string) familyRef {
	return familyRef{s.Agent, s.WSL, value, s.Gateway}
}

// Only Claude-format branches name a file. Compare the entire main path
// lexically without opening files, resolving symlinks or folding WSL case.
func branchKey(s *sessions.Session, filename string) familyRef {
	name := strings.ReplaceAll(filename, "\\", "/")
	if s.WSL == "" && (len(name) > 1 && name[1] == ':' || strings.HasPrefix(name, "//")) {
		name = strings.ToLower(name)
	}
	return familyKey(s, path.Clean(name))
}

func addFamilyRef(index map[familyRef]string, key familyRef, id string) {
	if previous, ok := index[key]; ok && previous != id {
		// An ambiguous raw ID or path cannot identify a unique parent.
		id = ""
	}
	index[key] = id
}

func familyKind(s *sessions.Session) string {
	switch {
	case s.Role == "subagent":
		return "子 Agent"
	case s.Role == "branch" || s.BranchOf != "" || s.ForkOf != "":
		return "分支"
	case s.ParentSession != "" || s.RootSession != "" && s.RootSession != s.ID:
		return "子会话"
	}
	return ""
}

// Build from the matching rows alone. Missing parents leave their
// children on top, retaining search snippets and all catalog IDs.
func buildSessionFamily(book *Conversations, rows []widgets.Item) *sessionFamily {
	tree := &sessionFamily{Parent: map[string]string{}, Children: map[string][]widgets.Item{}, Kind: map[string]string{}}
	if book == nil {
		tree.Roots = slices.Clone(rows)
		return tree
	}
	first := make(map[string]int, len(rows))
	ids := make(map[familyRef]string, len(rows))
	var paths map[familyRef]string
	for i, row := range rows {
		if _, ok := first[row.ID]; ok {
			continue
		}
		first[row.ID] = i
		s, ok := book.ByID[row.ID]
		if !ok || row.ID == "" {
			continue
		}
		if kind := familyKind(&s); kind != "" {
			tree.Kind[row.ID] = kind
		}
		if s.Agent == "" {
			continue
		}
		if s.ID != "" {
			addFamilyRef(ids, familyKey(&s, s.ID), row.ID)
		}
		if s.BranchOf != "" && paths == nil {
			paths = map[familyRef]string{}
		}
	}
	if paths != nil {
		for id := range first {
			if s := book.ByID[id]; s.Path != "" {
				addFamilyRef(paths, branchKey(&s, s.Path), id)
			}
		}
	}
	direct := make(map[string]string, len(tree.Kind))
	for id := range tree.Kind {
		s := book.ByID[id]
		if s.Agent == "" {
			continue
		}
		// A root is a last resort only when there was no direct link.
		// Never jump past a parent omitted by a filter.
		switch {
		case s.ParentSession != "":
			parent := ids[familyKey(&s, s.ParentSession)]
			if parent == "" && s.BranchOf != "" {
				if candidate := paths[branchKey(&s, s.BranchOf)]; candidate != "" && book.ByID[candidate].ID == s.ParentSession {
					parent = candidate
				}
			}
			direct[id] = parent
		case s.BranchOf != "":
			direct[id] = paths[branchKey(&s, s.BranchOf)]
		case s.ForkOf != "":
			direct[id] = ids[familyKey(&s, s.ForkOf)]
		case s.RootSession != "" && s.RootSession != s.ID:
			direct[id] = ids[familyKey(&s, s.RootSession)]
		}
	}
	for i, row := range rows {
		if first[row.ID] != i {
			continue
		}
		parent := direct[row.ID]
		// Walk the original links, not the output built so far. A cycle
		// or an over-deep chain must not depend on which row came first.
		up := parent
		for n := 0; up != "" && n < sessionFamilyDepth; n++ {
			up = direct[up]
		}
		if parent == "" || up != "" {
			tree.Roots = append(tree.Roots, row)
			continue
		}
		tree.Parent[row.ID] = parent
		tree.Children[parent] = append(tree.Children[parent], row)
	}
	start := func(id string) time.Time {
		if t := book.ByID[id].Start; !t.IsZero() {
			return t
		}
		return book.ByID[id].Last
	}
	for _, children := range tree.Children {
		slices.SortStableFunc(children, func(a, b widgets.Item) int { return start(a.ID).Compare(start(b.ID)) })
	}
	return tree
}

type subagentEntry struct {
	Sub    sessions.Subagent
	Depth  int
	Parent string
}

// A subagent's ID belongs only to the session containing it. Preserve the
// native order of siblings. Visit natural roots first, then break each
// remaining cycle by emitting its first unvisited row as a root.
func orderedSubagents(subs []sessions.Subagent) []subagentEntry {
	if len(subs) == 0 {
		return nil
	}
	index := make(map[string]int, len(subs))
	seen := make([]bool, len(subs))
	for i := range subs {
		id := subs[i].ID
		// An empty sub-ID addresses the owning session itself. It has no
		// separate transcript and would duplicate the owner's row key.
		if _, ok := index[id]; id == "" || ok {
			seen[i] = true
			continue
		}
		index[id] = i
	}
	const top = -1
	under := map[int][]int{}
	for i := range subs {
		if seen[i] {
			continue
		}
		p := subs[i].Parent
		parent, ok := index[p]
		if p == "" || !ok || parent == i {
			parent = top
		}
		under[parent] = append(under[parent], i)
	}
	out := make([]subagentEntry, 0, len(index))
	type step struct{ index, depth int }
	var stack []step
	walk := func(root int) {
		stack = append(stack, step{root, 0})
		for len(stack) > 0 {
			at := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[at.index] {
				continue
			}
			seen[at.index] = true
			entry := subagentEntry{Sub: subs[at.index], Depth: at.depth}
			if at.depth != 0 {
				entry.Parent = entry.Sub.Parent
			}
			out = append(out, entry)
			children := under[at.index]
			for i := len(children) - 1; i >= 0; i-- {
				stack = append(stack, step{children[i], min(at.depth+1, sessionFamilyDepth)})
			}
		}
	}
	for _, i := range under[top] {
		walk(i)
	}
	for i := range subs {
		if !seen[i] {
			walk(i)
		}
	}
	return out
}
