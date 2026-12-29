package desktop

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestUsageChanges(t *testing.T) {
	testenv.IsolateMagpie(t)
	const client = "relay-usage-tool"
	apply := func(k string, v map[string]string) {
		t.Helper()
		v["client"] = client
		if err := magpieapi.Local.Call(t.Context(), "usage/arrange", nil, map[string]any{k: v}, nil); err != nil {
			t.Fatal(err)
		}
	}
	apply("look", map[string]string{"name": " 工具   A "})
	apply("count", map[string]string{"as": "codex"})
	names := core.ClientNames(settings.Ref())
	if names.Names[client] != "工具 A" || len(names.Counted["codex"]) != 1 || names.Counted["codex"][0] != client {
		t.Fatal("assignment or name missing")
	}
	apply("count", map[string]string{"as": ""})
	apply("look", map[string]string{"name": ""})
	names = core.ClientNames(settings.Ref())
	if names.Names[client] != "" || len(names.Counted["codex"]) != 0 {
		t.Fatal("removed assignment or name still present")
	}

	const model = "relay-test-model"
	for _, price := range []*catalog.Price{{Input: 1.25, Output: 4, CacheRead: .2, CacheWrite: 2}, nil} {
		if err := magpieapi.Local.Call(t.Context(), "model-price", nil, map[string]any{"model": model, "price": price}, nil); err != nil {
			t.Fatal(err)
		}
		var got ledger.ModelPricing
		if err := magpieapi.Local.Call(t.Context(), "model-price", url.Values{"model": {model}}, nil, &got); err != nil {
			t.Fatal(err)
		}
		if (got.Price == nil) != (price == nil) || ledger.RateValues(got.Price) != ledger.RateValues(price) {
			t.Fatalf("saved price %+v, expected %+v", got.Price, price)
		}
	}
}

func TestUsageHandler(t *testing.T) {
	testenv.IsolateMagpie(t)
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("APPDATA", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true}}
	}); err != nil {
		t.Fatal(err)
	}

	// A real file exercises the JSON contracts between the native views,
	// Magpie's incremental list and its separate per-day statistics.
	at := time.Now().Add(-3 * time.Second)
	const id = "00000001-2222-3333-4444-555555555555"
	folder := filepath.Join(root, "projects", "-demo")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	lines := fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"统计测试"},"uuid":"u","timestamp":%q,"cwd":"/demo","sessionId":%q}
{"parentUuid":"u","type":"assistant","message":{"model":"claude-sonnet-4-5","id":"msg_1","role":"assistant","content":[{"type":"text","text":"统计答复"},{"type":"tool_use","id":"test-tool","name":"tool_only_fixture","input":{"sample":"test"}}],"usage":{"input_tokens":27,"output_tokens":4,"cache_read_input_tokens":30}},"requestId":"request-1","uuid":"a","timestamp":%q,"cwd":"/demo","sessionId":%q}
`, at.UTC().Format(time.RFC3339Nano), id, at.Add(time.Second).UTC().Format(time.RFC3339Nano), id)
	if err := os.WriteFile(filepath.Join(folder, id+".jsonl"), []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)

	f := sessionstats.ActivityFilter{Days: 7, Agent: "claude"}
	activity, err := sessionstats.ReadActivity(t.Context(), f, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if activity.Overview.Count != 1 || len(activity.Matching) != 1 || activity.Matching[0].ID != id || activity.Total.Input != 27 || activity.Total.Output != 4 || activity.Total.CacheRead != 30 {
		t.Fatalf("unexpected session response: count %d, rows %d, matched %d, totals %+v", activity.Overview.Count, len(activity.List.Sessions), len(activity.Matching), activity.Total)
	}
	repeat, err := sessionstats.ReadActivity(t.Context(), f, activity, true)
	if err != nil || repeat != activity {
		t.Fatalf("unchanged activity should reuse the tagged response: %v", err)
	}
	var detail sessionstats.LocalConversation
	if err := magpieapi.Local.Call(t.Context(), "sessions/one", url.Values{"key": {"claude:" + id}, "effort": {"0"}}, nil, &detail); err != nil || detail.ID != id {
		t.Fatalf("session detail: %v", err)
	}
	// Only use identifiers as the native reader does. Exercise both exports
	// against Magpie's real controller without starting an external app.
	row := sessions.Session{Agent: "claude", ID: id}
	tr, err := history.ReadSessionTranscript(t.Context(), detail.Hash(), row, 0, "", "")
	if err != nil || len(tr.Parts) != 3 || tr.Parts[0].Text != "统计测试" || tr.Parts[1].Text != "统计答复" || tr.Parts[2].Kind != "tool_use" {
		t.Fatalf("transcript by id: %+v, %v", tr, err)
	}
	for _, tc := range []struct {
		text, role string
		typed      bool
	}{
		{"统计答复", "assistant", false},
		{"统计答复", "", true},
		{"统计测试", "user", true},
	} {
		results, err := history.FindSessions(t.Context(), tc.text, "claude", tc.typed)
		if err != nil {
			t.Fatal(err)
		}
		hit, found := results.Lookup(detail.Hash())
		if (tc.role != "") != found || hit.Role != tc.role {
			t.Fatalf("typed=%t, %s got %+v", tc.typed, tc.text, hit)
		}
	}
	row.App = "claude-desktop"
	other := sessions.Session{Agent: "claude", ID: "a-second-session"}
	d := newDesktop()
	payload := map[string]any{"sessions": history.LabelTargets([]sessions.Session{row, other}), "label": "回归", "on": true}
	if err := magpieapi.Local.Call(t.Context(), "sessions/labels", nil, payload, nil); err != nil {
		t.Fatal(err)
	}
	labeled, err := sessionstats.ReadActivityList(t.Context(), activity.List)
	if err != nil || labeled == activity.List || len(labeled.Sessions) != 1 ||
		!slices.Contains(labeled.Sessions[0].Labels, "回归") || len(activity.List.Sessions[0].Labels) != 0 {
		t.Fatal("new session label did not arrive on a separate snapshot", err)
	}
	book, err := history.ReadSessions(t.Context())
	if err != nil || len(book.Rows(history.ConversationFilter{Label: "回归"})) != 1 || !book.Marked.Has(row.App, row.ID, "回归") || !book.Marked.Has(other.Agent, other.ID, "回归") {
		t.Fatal("batch label or alternate key missing", err)
	}
	d.EditLabels([]sessions.Session{row, other}, "回归")
	if _, err := d.Dialog.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	removed, err := sessionstats.ReadActivityList(t.Context(), labeled)
	if err != nil || len(removed.Sessions) != 1 || len(removed.Sessions[0].Labels) != 0 || len(labeled.Sessions[0].Labels) != 1 {
		t.Fatal("removed label or previous session snapshot changed unexpectedly", err)
	}
	book, err = history.ReadSessions(t.Context())
	if err != nil || len(book.Rows(history.ConversationFilter{Label: "回归"})) != 0 {
		t.Fatal("removed label still shown", err)
	}
	for _, said := range []bool{false, true} {
		path := filepath.Join(root, fmt.Sprintf("export-%t.md", said))
		if err := history.WriteSessionMarkdown(t.Context(), row, said, path); err != nil {
			t.Fatal(err)
		}
		md, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(md), "统计测试") || !strings.Contains(string(md), "统计答复") || strings.Contains(string(md), "tool_only_fixture") == said {
			t.Fatalf("markdown said=%t: %s %v", said, md, err)
		}
	}
	if err := history.LaunchSession(t.Context(), "claude", "absent-relayouter-id", ""); err == nil || !strings.Contains(err.Error(), "no such session") {
		t.Fatalf("unexpected terminal result for a missing session: %v", err)
	}

	var work sessions.Work
	if err := magpieapi.Local.Call(t.Context(), "sessions/work", url.Values{"agent": {"claude"}, "id": {id}, "via": {"1"}}, nil, &work); err != nil || work.Requests != 1 {
		t.Fatalf("session work: %+v, %v", work, err)
	}

	// Keep three different request windows to catch a history click
	// accidentally showing the last request of the session.
	dir := gateway.HistoryDir()
	if filepath.Dir(dir) != settings.Dir() {
		t.Fatal("route history outside test configuration")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		ts := at.Add(time.Duration(i) * time.Second)
		route := gateway.Route{ID: int64(300 + i), Time: ts, Agent: "claude", Session: id, Model: "claude-sonnet-4-5", Done: true, Status: 200,
			Usage:  []gateway.RouteUsage{{Input: 30 + i, CacheRead: 20}},
			Prompt: &gateway.Prompt{Window: 128000, Tokens: 50 + i, Counted: true, Parts: []gateway.PromptPart{{Kind: gateway.PartSystem, Tokens: 30}, {Kind: gateway.PartChat, Tokens: 20 + i}}},
		}
		path := filepath.Join(dir, ts.In(gateway.HistoryZone()).Format(time.DateOnly)+".jsonl")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewEncoder(file).Encode(route)
		if closeErr := file.Close(); closeErr != nil || err != nil {
			t.Fatal(err, closeErr)
		}
	}
	var report inspector.ContextReport
	q := url.Values{"days": {"7"}}
	if err := magpieapi.Local.Call(t.Context(), "context", q, nil, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Sessions) != 1 || len(report.Agents) != 1 || len(report.Sessions[0].Points) != 3 || report.Sessions[0].LatestID != 302 {
		t.Fatalf("context mismatch: agents %d, sessions %+v", len(report.Agents), report.Sessions)
	}
	target := report.Sessions[0].Target()
	w, err := inspector.ReadContextDetail(t.Context(), target, nil, &report)
	if err != nil || w.Prompt == nil || w.Point.ID != 302 || w.Prompt.Tokens != 52 {
		t.Fatalf("session context: %+v, %v", w, err)
	}
	target.Route, target.At = 301, at.Add(time.Second)
	w, err = inspector.ReadContextDetail(t.Context(), target, nil, &report)
	if err != nil || w.Prompt == nil || w.Point.ID != 301 || w.Prompt.Tokens != 51 || w.Point.Cache != 20 || w.Point.CacheTotal != 51 {
		t.Fatalf("selected request: %+v, %v", w, err)
	}
	linked, err := inspector.ContextTrace(t.Context(), 301, target.At, nil)
	if err != nil || linked.Missing || linked.Rows["301"] == nil || linked.Prompt.Point != w.Point || linked.Prompt.Prompt == nil || linked.Prompt.Prompt.Tokens != 51 {
		t.Fatalf("request and route context differ: %+v, %v", linked, err)
	}
	if _, err := inspector.ReadPart(t.Context(), nil, w.Point, gateway.PartChat, 0); err == nil || !strings.Contains(err.Error(), "归档") {
		t.Fatalf("missing body reason: %v", err)
	}
	var tune inspector.TuneState
	if err := magpieapi.Local.Call(t.Context(), "tune", q, nil, &tune); err != nil || tune.Days != 7 {
		t.Fatalf("tune: %+v, %v", tune, err)
	}
}
