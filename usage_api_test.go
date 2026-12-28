package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

func TestUsageChanges(t *testing.T) {
	temporaryConfig(t)
	const client = "relay-usage-tool"
	apply := func(k string, v map[string]string) {
		t.Helper()
		v["client"] = client
		if err := management.Call(t.Context(), "usage/arrange", nil, map[string]any{k: v}, nil); err != nil {
			t.Fatal(err)
		}
	}
	apply("look", map[string]string{"name": " 工具   A "})
	apply("count", map[string]string{"as": "codex"})
	names := clientNames(settings.Ref())
	if names.names[client] != "工具 A" || len(names.counted["codex"]) != 1 || names.counted["codex"][0] != client {
		t.Fatal("assignment or name missing")
	}
	apply("count", map[string]string{"as": ""})
	apply("look", map[string]string{"name": ""})
	names = clientNames(settings.Ref())
	if names.names[client] != "" || len(names.counted["codex"]) != 0 {
		t.Fatal("removed assignment or name still present")
	}

	const model = "relay-test-model"
	for _, price := range []*catalog.Price{{Input: 1.25, Output: 4, CacheRead: .2, CacheWrite: 2}, nil} {
		if err := management.Call(t.Context(), "model-price", nil, map[string]any{"model": model, "price": price}, nil); err != nil {
			t.Fatal(err)
		}
		var got modelPricing
		if err := management.Call(t.Context(), "model-price", url.Values{"model": {model}}, nil, &got); err != nil {
			t.Fatal(err)
		}
		if (got.Price == nil) != (price == nil) || rateValues(got.Price) != rateValues(price) {
			t.Fatalf("saved price %+v, expected %+v", got.Price, price)
		}
	}
}

func TestUsageHandler(t *testing.T) {
	temporaryConfig(t)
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

	f := activityFilter{days: 7, agent: "claude"}
	activity, err := readActivity(t.Context(), f, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if activity.overview.Count != 1 || len(activity.matching) != 1 || activity.matching[0].ID != id || activity.total.Input != 27 || activity.total.Output != 4 || activity.total.CacheRead != 30 {
		t.Fatalf("unexpected session response: count %d, rows %d, matched %d, totals %+v", activity.overview.Count, len(activity.list.Sessions), len(activity.matching), activity.total)
	}
	repeat, err := readActivity(t.Context(), f, activity, true)
	if err != nil || repeat != activity {
		t.Fatalf("unchanged activity should reuse the tagged response: %v", err)
	}
	var detail localConversation
	if err := management.Call(t.Context(), "sessions/one", url.Values{"key": {"claude:" + id}, "effort": {"0"}}, nil, &detail); err != nil || detail.ID != id {
		t.Fatalf("session detail: %v", err)
	}
	// Only use identifiers as the native reader does. Exercise both exports
	// against Magpie's real controller without starting an external app.
	row := sessions.Session{Agent: "claude", ID: id}
	tr, err := readSessionTranscript(t.Context(), detail.hash(), row, 0, "", "")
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
		results, err := findSessions(t.Context(), tc.text, "claude", tc.typed)
		if err != nil {
			t.Fatal(err)
		}
		hit, found := results.lookup(detail.hash())
		if (tc.role != "") != found || hit.Role != tc.role {
			t.Fatalf("typed=%t, %s got %+v", tc.typed, tc.text, hit)
		}
	}
	row.App = "claude-desktop"
	other := sessions.Session{Agent: "claude", ID: "a-second-session"}
	d := &desktop{}
	payload := map[string]any{"sessions": labelTargets([]sessions.Session{row, other}), "label": "回归", "on": true}
	if err := management.Call(t.Context(), "sessions/labels", nil, payload, nil); err != nil {
		t.Fatal(err)
	}
	book, err := readSessions(t.Context())
	if err != nil || len(book.rows(conversationFilter{label: "回归"})) != 1 || !book.marked.Has(row.App, row.ID, "回归") || !book.marked.Has(other.Agent, other.ID, "回归") {
		t.Fatal("batch label or alternate key missing", err)
	}
	d.editLabels([]sessions.Session{row, other}, "回归")
	if _, err := d.dialog.apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	book, err = readSessions(t.Context())
	if err != nil || len(book.rows(conversationFilter{label: "回归"})) != 0 {
		t.Fatal("removed label still shown", err)
	}
	for _, said := range []bool{false, true} {
		path := filepath.Join(root, fmt.Sprintf("export-%t.md", said))
		if err := writeSessionMarkdown(t.Context(), row, said, path); err != nil {
			t.Fatal(err)
		}
		md, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(md), "统计测试") || !strings.Contains(string(md), "统计答复") || strings.Contains(string(md), "tool_only_fixture") == said {
			t.Fatalf("markdown said=%t: %s %v", said, md, err)
		}
	}
	if err := launchSession(t.Context(), "claude", "absent-relayouter-id", ""); err == nil || !strings.Contains(err.Error(), "no such session") {
		t.Fatalf("unexpected terminal result for a missing session: %v", err)
	}

	var work sessions.Work
	if err := management.Call(t.Context(), "sessions/work", url.Values{"agent": {"claude"}, "id": {id}, "via": {"1"}}, nil, &work); err != nil || work.Requests != 1 {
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
	var report contextReport
	q := url.Values{"days": {"7"}}
	if err := management.Call(t.Context(), "context", q, nil, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Sessions) != 1 || len(report.Agents) != 1 || len(report.Sessions[0].Points) != 3 || report.Sessions[0].LatestID != 302 {
		t.Fatalf("context mismatch: agents %d, sessions %+v", len(report.Agents), report.Sessions)
	}
	target := report.Sessions[0].target()
	w, err := readContextDetail(t.Context(), target, nil, &report)
	if err != nil || w.prompt == nil || w.point.ID != 302 || w.prompt.Tokens != 52 {
		t.Fatalf("session context: %+v, %v", w, err)
	}
	target.route, target.at = 301, at.Add(time.Second)
	w, err = readContextDetail(t.Context(), target, nil, &report)
	if err != nil || w.prompt == nil || w.point.ID != 301 || w.prompt.Tokens != 51 || w.point.Cache != 20 || w.point.cacheTotal != 51 {
		t.Fatalf("selected request: %+v, %v", w, err)
	}
	linked, err := contextTrace(t.Context(), 301, target.at, nil)
	if err != nil || linked.missing || linked.rows["301"] == nil || linked.prompt.point != w.point || linked.prompt.prompt == nil || linked.prompt.prompt.Tokens != 51 {
		t.Fatalf("request and route context differ: %+v, %v", linked, err)
	}
	if _, err := readPart(t.Context(), nil, w.point, gateway.PartChat, 0); err == nil || !strings.Contains(err.Error(), "归档") {
		t.Fatalf("missing body reason: %v", err)
	}
	var tune tuneState
	if err := management.Call(t.Context(), "tune", q, nil, &tune); err != nil || tune.Days != 7 {
		t.Fatalf("tune: %+v, %v", tune, err)
	}
}
