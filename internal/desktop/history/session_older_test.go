package history

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestOlderSessionIndexAndApp(t *testing.T) {
	root := isolatedHistory(t)
	const cli = "05555555-2222-3333-4444-555555555551"
	const desktop = "05555555-2222-3333-4444-555555555552"
	const other = "05555555-2222-3333-4444-555555555553"
	claudeHistory(t, root, cli, "cli")
	claudeHistory(t, root, desktop, "claude-desktop-3p")
	claudeHistory(t, root, other, "cli")
	if err := sessions.SaidReady(t.Context(), 10*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	recent := sessions.Session{Agent: "claude", ID: "recent", Title: "新会话", Last: time.Now()}
	book, err := catalogPage(t.Context(), []sessions.Session{recent, {ID: "more", Agent: "claude"}}, 1)
	if err != nil || !book.more {
		t.Fatal(err)
	}
	// Both the app-specific search and other-app suggestions see just
	// the new CLI row at the time their snapshots are taken.
	desktopHits, err := book.searchScope("claude-desktop").find(t.Context(), "共享正文", true, false)
	if err != nil || len(desktopHits.Matches) != 1 || desktopHits.Matches[stats.SessionID("claude", desktop)].Match == "" {
		t.Fatal("a CLI-only first page hid the older Desktop conversation", err, desktopHits)
	}
	scope := book.searchScope("claude")
	own, err := scope.find(t.Context(), "共享正文", true, false)
	if err != nil || len(own.Matches) != 2 || len(book.Items) != 1 {
		t.Fatal("search mutated the catalog or leaked Desktop results", err, own)
	}
	others, err := scope.find(t.Context(), "共享正文", true, true)
	if err != nil || !slices.Equal(others.Ordered, []string{stats.SessionID("claude", desktop)}) {
		t.Fatal("missing desktop suggestion", err, others)
	}
	t.Run("truncated shared source", func(t *testing.T) {
		before := magpieapi.Local
		t.Cleanup(func() { magpieapi.Local = before })
		magpieapi.Local.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("agent") == "claude" {
				fmt.Fprintf(w, `{"cut":true,"hits":[{"id":"%s","match":"共享正文"}]}`, cli)
				return
			}
			fmt.Fprint(w, `{"hits":[]}`)
		})
		h, err := book.searchScope("claude-desktop").find(t.Context(), "共享正文", true, false)
		if err != nil || len(h.Matches) != 1 || h.Matches[stats.SessionID("claude", desktop)].Match == "" {
			t.Fatal("CLI hits filled the page before older Desktop files", err, h)
		}
	})
	book.IncludeSearchHits(own)
	book.IncludeSearchHits(others)
	book.IncludeSearchHits(own)
	rows := book.Rows(ConversationFilter{Agent: "claude", Search: "共享正文", Hits: own})
	if len(rows) != 2 || book.olderHits != 2 || len(book.Items) != 4 || book.Items[0].Name != "新会话" {
		t.Fatal("wrong filtered rows or order", book.Items, rows)
	}
	more, err := book.CatalogSearch()(t.Context(), "共享正文", false)
	if err != nil || more.pending != nil || len(more.Matches) != 3 {
		t.Fatal("already loaded records were read again", err, more)
	}
	tr, err := ReadSessionTranscript(t.Context(), rows[0].ID, book.ByID[rows[0].ID], 0, "共享正文", "")
	if err != nil || !strings.Contains(fmt.Sprint(tr.Parts), "共享正文") {
		t.Fatal("could not open old match", err)
	}
}

func TestOlderSessionWSLSearch(t *testing.T) {
	root := isolatedHistory(t)
	const hostID = "08888888-2222-3333-4444-555555555551"
	const ubuntuID = "08888888-2222-3333-4444-555555555552"
	const debianID = "08888888-2222-3333-4444-555555555553"
	const desktopID = "08888888-2222-3333-4444-555555555554"
	ubuntu, debian := filepath.Join(root, "Ubuntu"), filepath.Join(root, "Debian")
	claudeHistory(t, root, hostID, "cli")
	claudeHistory(t, ubuntu, ubuntuID, "cli")
	claudeHistory(t, debian, debianID, "cli")
	claudeHistory(t, ubuntu, desktopID, "claude-desktop-3p")
	homes, off, running := sessions.WSLHomes, sessions.WSLOff, sessions.WSLRunning
	t.Cleanup(func() {
		sessions.Reset()
		sessions.WSLHomes, sessions.WSLOff, sessions.WSLRunning = homes, off, running
	})
	sessions.WSLOff, sessions.WSLRunning = nil, nil
	sessions.WSLHomes = func() []sessions.WSLHome {
		return []sessions.WSLHome{{Distro: "Ubuntu", Home: ubuntu, Running: true}, {Distro: "Debian", Home: debian, Running: true}}
	}
	if err := sessions.SaidReady(t.Context(), 10*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	book, err := catalogPage(t.Context(), []sessions.Session{{Agent: "claude", ID: hostID}, {Agent: "claude", ID: "more"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ client, want string }{
		{"claude@wsl:Ubuntu", ubuntuID}, {"claude", hostID}, {"claude@wsl:Debian", debianID}, {"claude-desktop@wsl:Ubuntu", desktopID},
	} {
		scope := book.searchScope(tc.client)
		hits, err := scope.find(t.Context(), "共享正文", true, false)
		if err != nil || len(hits.Matches) != 1 || hits.Matches[stats.SessionID("claude", tc.want)].Match == "" {
			t.Fatalf("%s selected wrong native files: %v %+v", tc.client, err, hits)
		}
		other, err := scope.find(t.Context(), "共享正文", true, true)
		if _, found := other.Lookup(stats.SessionID("claude", tc.want)); err != nil || found || len(other.Ordered) != 3 {
			t.Fatalf("%s leaked or lost other clients: %v %+v", tc.client, err, other)
		}
		book.IncludeSearchHits(hits)
		rows := book.Rows(ConversationFilter{Agent: tc.client, Search: "共享正文", Hits: hits})
		if len(rows) != 1 || rows[0].ID != stats.SessionID("claude", tc.want) {
			t.Fatal("file identity changed or selection leaked", tc.client, rows)
		}
	}
}

func TestOlderSessionCatalogSearch(t *testing.T) {
	root := isolatedHistory(t)
	const wanted = "06666666-2222-3333-4444-555555555551"
	const sibling = "06666666-2222-3333-4444-555555555552"
	claudeHistory(t, root, wanted, "cli")
	claudeHistory(t, root, sibling, "cli")
	if err := sessions.SaidReady(t.Context(), 10*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	book, err := catalogPage(t.Context(), []sessions.Session{{Agent: "codex", ID: "today"}, {Agent: "codex", ID: "old"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	search := book.CatalogSearch()
	h, err := search(t.Context(), "555555555551", false)
	if err != nil || h.pending == nil || len(h.pending.rows) != 1 || h.pending.rows[0].ID != wanted {
		t.Fatal("expected exactly one older match", h, err)
	}
	stale, err := search(t.Context(), "555555555551", true)
	if err != nil {
		t.Fatal(err)
	}
	book.IncludeSearchHits(h)
	if len(book.Items) != 2 || book.ResolveID(stats.SessionID("claude", sibling)) != "" || book.ResolveID(stats.SessionID("claude", wanted)) == "" {
		t.Fatal("an unrelated record was imported", book.Items)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := olderSessions(ctx, nil); err != context.Canceled {
		t.Fatal("ignored cancellation", err)
	}
	if err := sessions.SetReads(nil, map[string]bool{"claude": false}); err != nil {
		t.Fatal(err)
	}
	next, err := catalogPage(t.Context(), nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	next.IncludeSearchHits(stale)
	if len(next.Items) != 0 || stale.pending != nil {
		t.Fatal("stale response crossed catalogs")
	}
	rows, err := olderSessions(t.Context(), map[sessionRef]string{{"claude", wanted}: "old"})
	if err != nil || len(rows) != 0 {
		t.Fatal("old hit bypassed revoked permissions", err)
	}
}

func TestOlderSessionGateway(t *testing.T) {
	root := isolatedHistory(t)
	const local = "07777777-2222-3333-4444-555555555551"
	claudeHistory(t, root, local, "cli")
	if rel, err := filepath.Rel(filepath.Dir(settings.Dir()), usage.Path()); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("unsafe usage fixture")
	}
	var log strings.Builder
	for i, id := range []string{local, "gateway"} {
		err := json.NewEncoder(&log).Encode(usage.Record{Time: time.Now().Add(-time.Duration(i+1) * time.Hour), Agent: "claude", Session: id, Provider: "example", Model: "example", Input: 23, Status: 200})
		if err != nil {
			t.Fatal(err)
		}
	}
	historyFile(t, usage.Path(), log.String())
	before := magpieapi.Local
	t.Cleanup(func() { magpieapi.Local = before })
	magpieapi.Local.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"hits":[{"agent":"claude","id":"gateway","match":"样本"},{"agent":"claude","id":"%s","match":"样本"},{"agent":"claude","id":"gone","match":"样本"}]}`, local)
	})
	book := &Conversations{more: true, ByID: map[string]sessions.Session{}}
	h, err := book.CatalogSearch()(t.Context(), "样本", false)
	if err != nil || h.missing != 1 || len(h.Matches) != 2 {
		t.Fatal("stale hit counted", err, h)
	}
	book.IncludeSearchHits(h)
	gateway := stats.SessionID("claude", "gateway")
	if id := book.ResolveID(gateway); id != "gateway-"+gateway || !book.ByID[id].ReadOnly || !book.ByID[id].Gateway {
		t.Fatal("gateway lost its identity", id)
	}
	if id := book.ResolveID(stats.SessionID("claude", local)); id == "" || book.ByID[id].Gateway || len(book.Items) != 2 {
		t.Fatal("native file did not take precedence", book.Items)
	}
}

func TestOlderSessionSidebar(t *testing.T) {
	d, book := treeReader(t)
	d.Phrase = "索引"
	d.ContentWidth = 880
	current := book.ByID["second"]
	current.Title, current.Last = "用量页加载优化", time.Now()
	book.ByID["second"], book.Items[3].Name = current, current.Title
	d.ReadingID, d.LocatedID = "second", "second"
	d.Options.SaidOnly = true
	d.Reader.Data = &Transcript{ID: "second", find: "索引", Transcript: sessions.Transcript{Parts: []sessions.Part{
		{Role: "user", Kind: "text", Text: "更新用量记录时需要重建本地索引吗？"},
		{Role: "assistant", Kind: "text", Text: "我先检查同步记录。"},
		{Role: "assistant", Kind: "tool_use", Text: "检查本地数据库"},
		{Role: "assistant", Kind: "text", Text: "一般只需要增量更新。可以在「运行诊断」查看最近一次同步时间。"},
	}}}
	d.BookHits.Data = &SessionHits{Phrase: d.Phrase, Matches: map[string]sessions.Hit{"second": {Before: "重建本地", Match: "索引"}}, pending: &olderMatches{source: book}}
	h := d.BookHits.Data
	book.more = true
	for i, title := range []string{"定位旧会话", "核对目录更新"} {
		s := sessions.Session{Agent: "claude", ID: fmt.Sprint("earlier-", i), Title: title, Last: time.Now().AddDate(0, -2, -i), Cwd: "C:/work/Relayouter"}
		h.Matches[stats.SessionID(s.Agent, s.ID)] = sessions.Hit{Before: "检查", Match: "索引", After: "状态"}
		h.pending.rows = append(h.pending.rows, s)
	}
	book.aliases = map[string]string{}
	d.Options.GroupByFolder = false
	d.SessionMenu = core.Collection{Selected: "second"}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Padding(16).Children(func() { d.SessionView(c, book) })
	}, 920, 560)
	tt.Frame()
	if !tt.HasText("匹配 3（含较早 2）") || !tt.HasText("加载更早会话") || book.olderHits != 2 {
		t.Fatal(tt.Texts())
	}
	historyPreview(t, tt, "older-search")
	if err := tt.Click("下个匹配会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !book.older[d.SessionMenu.Selected] {
		t.Fatal("could not navigate to older match")
	}
	d.sessionFolder = "C:/work/Relayouter"
	tt.Frame()
	if !tt.HasText("匹配 2（含较早 2）") {
		t.Fatal("folder count incorrect", tt.Texts())
	}
	d.sessionFolder = "C:/code"
	tt.Frame()
	if !tt.HasText("正文匹配 1 个会话") || tt.HasText("下个匹配会话") {
		t.Fatal("outside matches still counted", tt.Texts())
	}
}
