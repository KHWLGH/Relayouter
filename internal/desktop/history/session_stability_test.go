package history

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Build a repeatable, in-memory catalog. Never inspect the caller's client
// directories, permissions, usage ledger or conversation transcripts.
func largeSessionCatalog(t testing.TB) (*Browser, *Conversations) {
	t.Helper()
	const size = 10_000
	start := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	list := make([]sessions.Session, size)
	for i := range list {
		agent := "codex"
		if i%8 >= 4 {
			agent = "claude"
		}
		list[i] = sessions.Session{
			Agent: agent, ID: fmt.Sprintf("fixture-%05d", i), Title: fmt.Sprintf("Review local project %05d", i),
			Last: start.Add(-time.Duration(i) * time.Minute), Cwd: fmt.Sprintf("C:/Users/Tester/Work/Repo%03d/Tools/Client%02d", i/80, (i/4)%20),
			Models: []sessions.Model{{Model: "Model-Alpha"}},
		}
		if i%4 == 1 {
			list[i].ParentSession = list[i-1].ID
			list[i].Role = "subagent"
		}
	}
	book := &Conversations{ByID: make(map[string]sessions.Session, size), aliases: map[string]string{}, more: true, limit: size}
	if err := book.addRows(t.Context(), list); err != nil {
		t.Fatal(err)
	}
	book.family()
	d := &Browser{Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Options.GroupByFolder = true
	d.Books.Data = book
	return d, book
}

func TestSessionLargeCatalogNavigation(t *testing.T) {
	d, book := largeSessionCatalog(t)
	rows := d.BookRows(book)
	parent, child := rows[0].ID, rows[1].ID
	visible := d.catalogRows(book, rows)
	tree := book.tree
	if len(rows) != 10_000 || tree.family.Parent[child] != parent || len(tree.dirs) < 2500 || book.position(visible, child) >= 0 {
		t.Fatalf("initial catalog: %d sessions, %d directories, %d visible", len(rows), len(tree.dirs), len(visible))
	}
	if allocs := testing.AllocsPerRun(20, func() {
		d.catalogRows(book, d.BookRows(book))
		book.searchScope("codex")
	}); allocs != 0 {
		t.Errorf("unchanged catalog needed %.1f allocations per frame", allocs)
	}
	leaf := tree.home[parent]
	ancestor := tree.upper[leaf]
	if leaf == "" || ancestor == "" {
		t.Fatal("missing nested project")
	}
	for i := range 25 {
		closed := d.projectFolds(tree)
		closed[leaf], closed[ancestor] = true, true
		book.Grouped = nil
		visible = d.catalogRows(book, rows)
		if book.position(visible, parent) >= 0 || tree.depth[child] != 0 {
			t.Fatalf("fold %d retained a hidden row", i)
		}
		d.revealThread(book, sessionLocation{id: child})
		visible = d.catalogRows(book, rows)
		if closed[leaf] || closed[ancestor] || book.position(visible, child) < 0 || tree.depth[child] != tree.depth[parent]+1 {
			t.Fatalf("reveal %d lost an ancestor or child", i)
		}
	}
	d.selectProject(tree, tree.dirs[leaf], true)
	if len(d.BookSelection) != 4 || !d.BookSelection[child] {
		t.Fatalf("selected unrelated sessions or skipped a child: %v", d.BookSelection)
	}
	d.BookSelection = nil
	d.SessionMenu.Selected = parent
	d.selectBookRow(visible, rows[3].ID, true, true)
	if len(d.BookSelection) != 4 || !d.BookSelection[child] {
		t.Fatal("range selection did not follow the visible rows")
	}
	d.BookSelection = nil
	d.projectFolds(tree)[leaf] = true
	for range 3 {
		for _, tc := range []struct {
			phrase, app string
			want        int
		}{
			{" Model-ALPHA ", "claude", 5000},
			{"model-alpha", "codex", 5000},
			{"Fixture-099", "", 100},
			{"00000codex", "", 0}, // Cannot concatenate title and client.
			{"fixture-0000", "", 10},
		} {
			d.Phrase, d.SessionAgent = tc.phrase, tc.app
			found := d.BookRows(book)
			if len(found) != tc.want {
				t.Fatalf("filter %q (%s) gave %d rows, want %d", tc.phrase, tc.app, len(found), tc.want)
			}
		}
		visible = d.catalogRows(book, d.BookRows(book))
		if book.position(visible, child) < 0 {
			t.Fatal("a normal fold hid a matching child")
		}
		searchTree := book.tree
		d.setFamilyOpen(searchTree, parent, false)
		book.Grouped = nil
		d.Phrase = "fixture-0000 "
		d.catalogRows(book, d.BookRows(book))
		d.Phrase = "FIXTURE-0000"
		visible = d.catalogRows(book, d.BookRows(book))
		if book.tree != searchTree || book.position(visible, child) < 0 {
			t.Fatal("unchanged results lost their indexes or retained a search fold")
		}
		d.BookHits.Data = &SessionHits{Matches: map[string]sessions.Hit{child: {Match: "snippet"}}}
		visible = d.catalogRows(book, d.BookRows(book))
		if i := book.position(visible, child); i < 0 || visible[i].Note != "snippet" {
			t.Fatal("unchanged IDs hid a new body match")
		}
		d.BookHits.Data = nil
		d.Phrase = ""
		visible = d.catalogRows(book, d.BookRows(book))
		if book.position(visible, parent) >= 0 || !d.ClosedProjects[leaf] || book.Items[0].ID != parent {
			t.Fatal("search changed the normal fold or source list")
		}
	}
}

func TestSessionSearchSnapshotRefresh(t *testing.T) {
	d, book := largeSessionCatalog(t)
	prev := book.searchScope("codex")
	linked := sessions.Session{Agent: "codex", ID: "linked", Title: "New\u00b7Project"}
	key := stats.SessionID(linked.Agent, linked.ID)
	d.Phrase = linked.Title
	if len(d.BookRows(book)) != 0 {
		t.Fatal("unexpected match")
	}
	book.IncludeLinked(&linked, key)
	now := book.searchScope("codex")
	if prev.known[key] || !now.known[key] || !now.own[key] || book.searchScope("claude").own[key] {
		t.Fatal("linked session leaked into an earlier snapshot or another app")
	}
	if rows := d.BookRows(book); len(rows) != 1 || rows[0].Name != linked.Title {
		t.Fatal("link did not refresh the filtered rows or changed user text")
	}
	extra := sessions.Session{Agent: "codex", ID: "older", Title: "Earlier", ParentSession: linked.ID, Role: "branch"}
	id := stats.SessionID(extra.Agent, extra.ID)
	pending := &SessionHits{Matches: map[string]sessions.Hit{id: {Match: "body"}}, pending: &olderMatches{source: book, rows: []sessions.Session{extra, extra}}}
	d.Phrase, d.BookHits.Data = "body", pending
	book.IncludeSearchHits(pending)
	if now.known[id] || !book.searchScope("codex").known[id] || book.family().Parent[id] != key || len(book.Items) != 10_002 {
		t.Fatal("older sessions did not refresh search and family snapshots exactly once")
	}
	if rows := d.BookRows(book); len(rows) != 1 || rows[0].ID != id || book.olderHits != 1 || rows[0].Note != "body" {
		t.Fatal("older hit is not searchable")
	}
	d.BookHits.Data = nil
	if rows := d.BookRows(book); len(rows) != 0 {
		t.Fatal("body excerpt polluted the metadata cache")
	}
	fresh := &Conversations{}
	pending.pending = &olderMatches{source: book, rows: []sessions.Session{extra}}
	fresh.IncludeSearchHits(pending)
	if pending.pending != nil || len(fresh.Items) != 0 || fresh.searchScope("codex").own[id] {
		t.Fatal("stale results crossed a permission refresh")
	}
}

func TestSessionAgentHistoryWSL(t *testing.T) {
	const ubuntu = "codex@wsl:Ubuntu"
	const profile = "codex#work@wsl:Ubuntu"
	list := []sessions.Session{
		{Agent: "codex", ID: "windows"},
		{Agent: "codex", ID: "linux", WSL: "Ubuntu"},
		{Agent: "codex", ID: "other", WSL: "Debian"},
		{Agent: ubuntu, ID: "gateway", Gateway: true},
		{Agent: "codex#work", ID: "work", WSL: "Ubuntu"},
		{Agent: profile, ID: "gateway-work", Gateway: true},
		{Agent: "codex", ID: "app", App: "cindy", WSL: "Ubuntu"},
	}
	book := &Conversations{ByID: map[string]sessions.Session{}, aliases: map[string]string{}, empty: list}
	if err := book.addRows(t.Context(), list); err != nil {
		t.Fatal(err)
	}
	host := &sessionTestHost{t: t}
	d := Browser{Host: host, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Books.Data = book
	for _, tc := range []struct {
		client string
		want   []string
	}{
		{ubuntu, []string{"linux", "gateway"}},
		{"codex", []string{"windows"}},
		{"codex@wsl:Debian", []string{"other"}},
		{profile, []string{"work", "gateway-work"}},
		{"cindy@wsl:Ubuntu", []string{"app"}},
	} {
		d.OpenAgentHistory(tc.client)
		rows := d.BookRows(book)
		var got []string
		for _, item := range rows {
			got = append(got, book.ByID[item.ID].ID)
		}
		if host.section != "Sessions" || !slices.Contains(book.agents, tc.client) || !slices.Equal(got, tc.want) || len(book.maintenanceFor(rows).empty) != len(got) {
			t.Fatalf("%s opened %v; expected %v", tc.client, got, tc.want)
		}
	}
}

func TestSessionRefreshDiscardsEarlierExcerpts(t *testing.T) {
	d := Browser{Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Phrase, d.LocatedID = "shared", "same-id"
	d.Books.Busy = true
	stopped := 0
	for _, dataset := range []*core.Dataset[SessionHits]{&d.BookHits, &d.OtherHits} {
		dataset.Data = &SessionHits{Matches: map[string]sessions.Hit{"same-id": {Match: "stale excerpt"}}}
		dataset.Stop = func() { stopped++ }
	}
	d.LoadConversations(true)
	if stopped != 2 || d.BookHits.Data != nil || d.OtherHits.Data != nil || d.LocatedID != "" || d.SearchDue.IsZero() {
		t.Fatal("an old search or excerpt survived a forced refresh")
	}
}

func BenchmarkLargeSessionCatalog(b *testing.B) {
	d, book := largeSessionCatalog(b)
	b.Run("Query", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			d.Phrase = []string{"Model-Beta", "Fixture-099", "不存在的会话"}[i%3]
			d.BookRows(book)
		}
	})
	b.Run("Scope", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			book.searchScope("codex")
		}
	})
	b.Run("GroupedSearch", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			d.Phrase = []string{"Model", "Model-Alpha", "Model-Al"}[i%3]
			d.catalogRows(book, d.BookRows(book))
		}
	})
	d.Phrase = ""
	rows := d.BookRows(book)
	d.catalogRows(book, rows)
	b.Run("Cached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			d.catalogRows(book, d.BookRows(book))
		}
	})
	b.Run("Fold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			d.setFamilyOpen(book.tree, rows[0].ID, i%2 == 0)
			book.Grouped = nil
			d.catalogRows(book, rows)
		}
	})
}
