package history

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type sessionTestHost struct {
	Host
	t       *testing.T
	sheet   *core.Sheet
	query   stats.Query
	section string
}

func (h *sessionTestHost) PromptSheet(s *core.Sheet) { h.sheet = s }
func (h *sessionTestHost) Requests(q stats.Query)    { h.query = q }
func (h *sessionTestHost) Visit(section, sub string) { h.section = section }
func (h *sessionTestHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	h.t.Helper()
	form, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.sheet = form
}

func TestGatewayRetention(t *testing.T) {
	isolatedHistory(t)
	widgets.LoadDesign()
	if err := settings.SetGatewayConversations(true); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.GatewayKeepDays, s.GatewayKeepMB = 14, 256
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	host := &sessionTestHost{t: t}
	d := Browser{Host: host, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.GatewayRecording()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { host.sheet.Body(c) })
	}, 465, 500)
	if err := tt.Click("保留策略"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if host.sheet.Title != "网关会话保留策略" {
		t.Fatal("failed to reach the policy editor from the recording settings")
	}
	enter := func(name, value string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.Focused(name) {
			t.Fatal("could not focus", name)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		tt.Frame()
	}
	for _, v := range []string{"-2", "1.5", fmt.Sprint(settings.GatewayKeepDaysMost + 1)} {
		enter("网关会话保留天数", v)
		if _, err := host.sheet.Apply(t.Context()); err == nil {
			t.Fatal("invalid retention duration accepted", v)
		}
	}
	enter("网关会话保留天数", "-1")
	enter("网关会话空间上限", fmt.Sprint(settings.GatewayKeepMBMost+1))
	if _, err := host.sheet.Apply(t.Context()); err == nil || settings.Load().GatewayKeepDays != 14 {
		t.Fatal("invalid size partially changed the policy")
	}
	enter("网关会话空间上限", "0")
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	if !s.GatewayConversations || s.GatewayKeepDays != -1 || s.GatewayKeepMB != 0 {
		t.Fatal("saving a policy changed recording or lost the unlimited/default choices")
	}
	if _, err := host.sheet.Apply(t.Context()); err != core.ErrChanged {
		t.Fatal("stale recording policy accepted", err)
	}
	host.sheet.Success("")
	if host.sheet.Title != "网关会话记录" {
		t.Fatal("saving did not return to the recording settings")
	}
}

func isolatedHistory(t *testing.T) string {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	claude := filepath.Join(root, ".claude")
	codex := filepath.Join(root, ".codex")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	t.Setenv("CODEX_SQLITE_HOME", codex)
	if sessions.ClaudeDir() != claude || sessions.CodexDir() != codex ||
		sessions.TrashDir() != filepath.Join(settings.Dir(), "trash", "sessions") {
		t.Fatal("session fixture escaped its temporary profile")
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true, "codex": true}}
	}); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	t.Cleanup(sessions.ForgetSaid)
	return root
}

func historyFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func claudeHistory(t *testing.T, root, id, entry string) {
	t.Helper()
	line, err := json.Marshal(map[string]any{
		"type": "user", "sessionId": id, "uuid": id, "cwd": root, "entrypoint": entry,
		"timestamp": time.Now().Add(-time.Hour).UTC(),
		"message":   map[string]string{"role": "user", "content": "共享正文 " + id},
	})
	if err != nil {
		t.Fatal(err)
	}
	historyFile(t, filepath.Join(sessions.ClaudeDir(), "projects", "-fixture", id+".jsonl"), string(line)+"\n")
}

func TestSessionAliasNavigation(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	host := &sessionTestHost{t: t}
	d := Browser{Host: host, Runtime: &core.Runtime{ContentWidth: 560}}
	s := sessions.Session{Agent: "claude", App: "claude-desktop", ID: "main", Copies: []string{"copy"}, Subs: []string{"child"}}
	primary := stats.SessionID(s.Agent, s.ID)
	app := stats.SessionID(s.App, s.ID)
	child := stats.SessionID(s.Agent, "child")
	full := sessionstats.SessionHashes(&s)
	summary := sessionstats.LocalConversation{Session: sessions.Session{Agent: s.Agent, ID: s.ID, App: s.App}}
	d.Activity.Data = &sessionstats.SessionActivity{List: &sessionstats.ActivityList{Sessions: []sessionstats.LocalConversation{summary}}}
	if d.SessionHashesFor(s.App, s.ID) != primary+usage.PickSep+app {
		t.Fatal("activity-only resolution failed")
	}
	d.OpenConversation(app)
	if d.LinkedSession == nil || d.LinkedSession.Agent != s.Agent || d.RequestedSession != primary {
		t.Fatal("a request opened before the catalog loaded lost its file identity")
	}
	book := &Conversations{}
	d.Books.Data = book
	book.IncludeLinked(&s, primary)
	for _, key := range []string{primary, app, child, full, stats.SessionID(s.Agent, "copy")} {
		row, ok := d.SessionByHash(key)
		if !ok || row.ID != s.ID || book.ResolveID(key) != primary || d.SessionHashes(key) != full {
			t.Fatalf("failed round trip for %q", key)
		}
	}
	if d.SessionHashesFor("claude", "child") != full || d.SessionHashes(full+"\nunknown\nunknown") != full+"\nunknown" ||
		book.ResolveID("unknown") != "" || d.SessionHashesFor("codex", "other") != stats.SessionID("codex", "other") {
		t.Fatal("lost an unrelated filter or expanded an alias twice")
	}
	d.sessionRequests(&summary)
	if host.query.Session != full || host.query.Period != usage.All {
		t.Fatal("activity request omitted file aliases")
	}
	d.OpenConversation(child)
	ui.NewTester(func(c *ui.Context) { d.SessionView(c, book) }, 560, 420)
	if host.section != "Sessions" || d.RequestedSession != "" || d.SessionMenu.Selected != primary {
		t.Fatal("request did not open representative conversation")
	}
	gateway := stats.SessionID("codex", "gateway")
	book.ByID["gateway-"+gateway] = sessions.Session{Agent: "codex", ID: "gateway", Gateway: true}
	if book.ResolveID(gateway) != "gateway-"+gateway || d.SessionHashes("gateway-"+gateway) != gateway {
		t.Fatal("gateway-only lookup failed")
	}
	book.ByID[child] = sessions.Session{Agent: "claude", ID: "child"}
	if book.ResolveID(child) != child {
		t.Fatal("an alias hid a native primary ID")
	}
}

func TestSharedClaudeFilesSearchByApp(t *testing.T) {
	root := isolatedHistory(t)
	const desktop = "01111111-2222-3333-4444-555555555551"
	const cli = "01111111-2222-3333-4444-555555555552"
	claudeHistory(t, root, desktop, "claude-desktop-3p")
	claudeHistory(t, root, cli, "cli")
	book, err := ReadSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.SaidReady(t.Context(), 8*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ app, want, other string }{
		{"claude-desktop", desktop, cli}, {"claude", cli, desktop},
	} {
		scope := book.searchScope(tc.app)
		if !slices.Equal(scope.agents, []string{"claude"}) || !scope.shared() {
			t.Fatalf("wrong source for %s: %+v", tc.app, scope)
		}
		const phrase = "共享正文"
		for _, typed := range []bool{false, true} {
			hits, err := scope.find(t.Context(), phrase, typed, false)
			key := stats.SessionID("claude", tc.want)
			if err != nil || len(hits.Matches) != 1 || hits.Matches[key].Match == "" {
				t.Fatalf("wrong %s body hits (typed=%v): %+v %v", tc.app, typed, hits, err)
			}
			other, err := scope.find(t.Context(), phrase, typed, true)
			if err != nil || !slices.Equal(other.Ordered, []string{stats.SessionID("claude", tc.other)}) {
				t.Fatalf("lost same-agent other app: %+v %v", other, err)
			}
		}
	}
	before := magpieapi.Local
	t.Cleanup(func() { magpieapi.Local = before })
	magpieapi.Local.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"cut":true,"hits":[{"agent":"claude","id":"%s","match":"共享正文"}]}`, cli)
	})
	hits, err := book.searchScope("claude-desktop").find(t.Context(), "共享正文", true, false)
	if err != nil || len(hits.Matches) != 1 || hits.Matches[stats.SessionID("claude", desktop)].Match == "" {
		t.Fatal("a truncated CLI scan hid the Desktop match", hits, err)
	}
}

func TestAppWithMultipleFileAgents(t *testing.T) {
	testenv.IsolateAccounts(t)
	before := magpieapi.Local
	t.Cleanup(func() { magpieapi.Local = before })
	var called []string
	magpieapi.Local.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/sessions/search" || q.Get("only") != "typed" || q.Get("q") != "needle" {
			t.Fatal("wrong search", r.URL)
		}
		called = append(called, q.Get("agent"))
		fmt.Fprint(w, `{"hits":[{"id":"shared","match":"needle"},{"id":"outside","match":"needle"}]}`)
	})
	book := &Conversations{}
	for _, agent := range []string{"codex", "agy"} {
		s := sessions.Session{Agent: agent, App: "cindy", ID: "shared"}
		book.IncludeLinked(&s, stats.SessionID(agent, s.ID))
	}
	scope := book.searchScope("cindy")
	hits, err := scope.find(t.Context(), "needle", true, false)
	if err != nil || !slices.Equal(called, []string{"agy", "codex"}) || len(hits.Matches) != 2 {
		t.Fatal("file identities were merged or leaked across apps", called, hits, err)
	}
	rows := book.Rows(ConversationFilter{Agent: "cindy", Search: "needle", Hits: hits})
	if len(rows) != 2 || rows[0].Note != "needle" || rows[1].Note != "needle" {
		t.Fatal("missing app search results")
	}
}
