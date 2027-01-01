package history

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func familyItems(ids ...string) []widgets.Item {
	rows := make([]widgets.Item, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, widgets.Item{ID: id, Name: "同名会话", Note: "hit-" + id})
	}
	return rows
}

func TestSessionFamilyIdentity(t *testing.T) {
	book := &Conversations{ByID: map[string]sessions.Session{
		"desktop":         {Agent: "claude", App: "claude-desktop", ID: "shared"},
		"other-agent":     {Agent: "codex", ID: "shared"},
		"gateway":         {Agent: "claude", Gateway: true, ID: "shared"},
		"wsl":             {Agent: "claude", WSL: "Ubuntu", ID: "shared"},
		"local-child":     {Agent: "claude", ID: "thread", Role: "branch", ParentSession: "shared"},
		"codex-child":     {Agent: "codex", ID: "thread", Role: "subagent", ParentSession: "shared", RootSession: "shared"},
		"gateway-child":   {Agent: "claude", Gateway: true, ID: "thread", ParentSession: "shared"},
		"wsl-child":       {Agent: "claude", WSL: "Ubuntu", ID: "thread", ParentSession: "shared"},
		"missing-agent":   {Agent: "qoder", ID: "thread", ParentSession: "shared"},
		"missing-wsl":     {Agent: "claude", WSL: "Debian", ID: "thread", ParentSession: "shared"},
		"missing-gateway": {Agent: "codex", Gateway: true, ID: "thread", ParentSession: "shared"},
	}}
	rows := familyItems("local-child", "missing-wsl", "codex-child", "gateway-child", "wsl-child", "desktop", "gateway", "wsl", "other-agent", "missing-agent", "missing-gateway")
	before := slices.Clone(rows)
	tree := buildSessionFamily(book, rows)
	want := map[string]string{"local-child": "desktop", "gateway-child": "gateway", "codex-child": "other-agent", "wsl-child": "wsl"}
	if !maps.Equal(tree.Parent, want) {
		t.Fatalf("parent keys: %v", tree.Parent)
	}
	for child, parent := range want {
		if !slices.Equal(tree.Children[parent], familyItems(child)) {
			t.Fatalf("%s lost row data", child)
		}
	}
	if !slices.Equal(tree.Roots, familyItems("missing-wsl", "desktop", "gateway", "wsl", "other-agent", "missing-agent", "missing-gateway")) {
		t.Fatalf("root order: %v", tree.Roots)
	}
	if tree.Kind["desktop"] != "" || tree.Kind["local-child"] != "分支" || tree.Kind["codex-child"] != "子 Agent" || tree.Kind["missing-wsl"] != "子会话" {
		t.Fatalf("unexpected relationship kinds: %v", tree.Kind)
	}
	if !slices.Equal(rows, before) {
		t.Fatal("changed filtered input")
	}
}

func TestSessionFamilyFilteredParentAndOrder(t *testing.T) {
	at := func(n int64) time.Time { return time.Unix(n, 0) }
	book := &Conversations{ByID: map[string]sessions.Session{
		"head":        {Agent: "codex", ID: "a", Role: "main", RootSession: "a"},
		"parent":      {Agent: "codex", ID: "b", Role: "subagent", ParentSession: "a", RootSession: "a"},
		"late":        {Agent: "codex", ID: "c", Role: "subagent", ParentSession: "b", RootSession: "a", Start: at(5)},
		"early":       {Agent: "codex", ID: "d", Role: "subagent", ParentSession: "b", RootSession: "a", Last: at(1)},
		"tie-two":     {Agent: "codex", ID: "e", ParentSession: "b", Start: at(2), Last: at(9)},
		"tie-one":     {Agent: "codex", ID: "f", ParentSession: "b", Start: at(2), Last: at(8)},
		"last-resort": {Agent: "codex", ID: "g", Role: "subagent", RootSession: "a"},
	}}
	rows := familyItems("late", "tie-two", "early", "tie-one", "last-resort", "head", "parent")
	book.Items = rows
	tree := buildSessionFamily(book, rows)
	if !slices.Equal(tree.Children["parent"], familyItems("early", "tie-two", "tie-one", "late")) || tree.Parent["last-resort"] != "head" || tree.Kind["head"] != "" {
		t.Fatalf("chronological ordering or fallback: %+v", tree)
	}
	// The full catalog knows b but it isn't part of this search result.
	filtered := buildSessionFamily(book, familyItems("late", "head", "last-resort"))
	if !slices.Equal(filtered.Roots, familyItems("late", "head")) || filtered.Parent["late"] != "" || filtered.Kind["late"] != "子 Agent" {
		t.Fatalf("jumped across hidden parent: %+v", filtered)
	}
	// Once b is the top visible ancestor, its own children still nest.
	orphan := buildSessionFamily(book, familyItems("early", "parent"))
	if !slices.Equal(orphan.Roots, familyItems("parent")) || orphan.Parent["early"] != "parent" {
		t.Fatalf("lost orphan family: %+v", orphan)
	}
}

func TestSessionFamilyBranchesAndForks(t *testing.T) {
	book := &Conversations{ByID: map[string]sessions.Session{
		"file-a":     {Agent: "claude", ID: "same", Path: "C:/projects/a/session.jsonl"},
		"file-b":     {Agent: "claude", ID: "same", Path: "C:/projects/b/session.jsonl"},
		"path":       {Agent: "claude", ID: "one", BranchOf: "c:\\projects\\a\\SESSION.jsonl"},
		"both":       {Agent: "claude", ID: "two", ParentSession: "same", BranchOf: "C:/projects/b/session.jsonl"},
		"ambiguous":  {Agent: "claude", ID: "three", ParentSession: "same"},
		"wrong-file": {Agent: "claude", ID: "four", ParentSession: "missing", BranchOf: "C:/projects/a/session.jsonl"},
		"linux":      {Agent: "claude", ID: "linux", WSL: "Ubuntu", Path: "/home/User/session.jsonl"},
		"case":       {Agent: "claude", ID: "case", WSL: "Ubuntu", BranchOf: "/home/user/session.jsonl"},
		"dsh":        {Agent: "dsh", ID: "src"},
		"fork":       {Agent: "dsh", ID: "dest", ForkOf: "src"},
	}}
	rows := familyItems("file-a", "file-b", "path", "both", "ambiguous", "wrong-file", "linux", "case", "dsh", "fork", "fork", "no-metadata")
	tree := buildSessionFamily(book, rows)
	if !maps.Equal(tree.Parent, map[string]string{"path": "file-a", "both": "file-b", "fork": "dsh"}) {
		t.Fatal(tree.Parent)
	}
	if tree.Kind["fork"] != "分支" || tree.Kind["path"] != "分支" || len(tree.Children["dsh"]) != 1 || !slices.Equal(tree.Roots, familyItems("file-a", "file-b", "ambiguous", "wrong-file", "linux", "case", "dsh", "no-metadata")) {
		t.Fatalf("lossy ambiguous rows: %+v", tree)
	}
}

func TestSessionFamilyMalformedChains(t *testing.T) {
	book := &Conversations{ByID: map[string]sessions.Session{}}
	for id, parent := range map[string]string{"a": "b", "b": "a", "leaf": "a", "self": "self", "orphan": "missing"} {
		book.ByID[id] = sessions.Session{Agent: "codex", ID: id, ParentSession: parent}
	}
	rows := familyItems("b", "self", "leaf", "a", "orphan")
	tree := buildSessionFamily(book, rows)
	if len(tree.Parent) != 0 || len(tree.Children) != 0 || !slices.Equal(tree.Roots, rows) {
		t.Fatal("cycle or dangling link hid a row")
	}
	const total = 12000
	rows = make([]widgets.Item, 0, total)
	for i := total - 1; i >= 0; i-- {
		id := strconv.Itoa(i)
		book.ByID[id] = sessions.Session{Agent: "codex", ID: id, ParentSession: strconv.Itoa(i - 1)}
		rows = append(rows, widgets.Item{ID: id})
	}
	tree = buildSessionFamily(book, rows)
	if len(tree.Roots) != total-8 || tree.Parent["8"] != "7" || tree.Parent["9"] != "" || len(tree.Parent) != 8 {
		t.Fatalf("bounded parent traversal: %d roots, %d parents", len(tree.Roots), len(tree.Parent))
	}
	if got := buildSessionFamily(nil, rows[:2]); !slices.Equal(got.Roots, rows[:2]) {
		t.Fatal("missing book dropped rows")
	}
}

func TestOrderedSubagents(t *testing.T) {
	subs := []sessions.Subagent{
		{ID: "left", Parent: "right", Title: "同名任务"},
		{ID: "grandchild", Parent: "first", Kind: "Explore"},
		{ID: "first", Parent: "main", Title: "同名任务", Path: "original"},
		{ID: "orphan", Parent: "missing"},
		{ID: "self", Parent: "self"},
		{ID: "main"},
		{ID: "second", Parent: "main", Title: "同名任务"},
		{ID: "right", Parent: "left"},
		{ID: "first", Title: "duplicate"},
		{Title: "missing transcript ID", Parent: "main"},
	}
	before := slices.Clone(subs)
	got := orderedSubagents(subs)
	want := []subagentEntry{
		{Sub: subs[3]}, {Sub: subs[4]}, {Sub: subs[5]},
		{Sub: subs[2], Depth: 1, Parent: "main"},
		{Sub: subs[1], Depth: 2, Parent: "first"},
		{Sub: subs[6], Depth: 1, Parent: "main"},
		{Sub: subs[0]}, {Sub: subs[7], Depth: 1, Parent: "left"},
	}
	if !reflect.DeepEqual(got, want) || !slices.Equal(subs, before) {
		t.Fatalf("subagent tree: %+v", got)
	}
	if len(orderedSubagents(nil)) != 0 {
		t.Fatal("empty list acquired rows")
	}
}

func TestOrderedSubagentsDeep(t *testing.T) {
	const n = 15000
	subs := make([]sessions.Subagent, n)
	for i := range subs {
		subs[n-1-i] = sessions.Subagent{ID: strconv.Itoa(i), Parent: strconv.Itoa(i - 1)}
	}
	rows := orderedSubagents(subs)
	if len(rows) != n {
		t.Fatalf("lost rows in deep chain: %d", len(rows))
	}
	for i, row := range rows {
		if row.Sub.ID != strconv.Itoa(i) || row.Depth != min(i, 8) || i == 0 && row.Parent != "" || i > 0 && row.Parent != strconv.Itoa(i-1) {
			t.Fatalf("bad depth or parent at %d: %+v", i, row)
		}
	}
}
