package stats

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/usage"
)

func TestRequestSourceAndAliases(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	var rows []usage.Row
	for i, agent := range []string{"claude-desktop", "claude", "another"} {
		rows = append(rows, usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i+1) * time.Second), Agent: agent, Model: "local-test", Provider: "example",
			Session: "gateway-id", NativeSession: "native-only", Archive: "2026-01-01/private-archive",
			Input: 42, CacheRead: 12, Status: 200, Millis: 100,
		}})
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	hashes := SessionID("claude", "native-only") + usage.PickSep + SessionID("claude-desktop", "native-only")
	p := allRows(t, x, Query{Session: hashes})
	if len(p.Rows) != 2 || p.Total != 2 {
		t.Fatalf("multi-key session matched %d rows", p.Total)
	}
	full := allRows(t, x, Query{})
	in, err := x.SessionInputs(t.Context(), full, hashes, 0)
	if err != nil || len(in.Prompts) != 2 {
		t.Fatalf("session inputs: %+v, %v", in, err)
	}
	cache, err := x.SessionCache(t.Context(), full, hashes)
	if err != nil || cache.Known+cache.Unknown != 2 {
		t.Fatalf("session cache: %+v, %v", cache, err)
	}
	selected := p.Rows[0]
	src, err := matchRequest(t.Context(), selected, rows)
	if err != nil || src.Session != "native-only" || src.Archive != rows[0].Archive {
		t.Fatalf("source mismatch: %+v, %v", src, err)
	}
	body, err := json.Marshal(p)
	if err != nil || strings.Contains(string(body), "native-only") || strings.Contains(string(body), "private-archive") {
		t.Fatal("request source leaked into persisted projection")
	}
	duplicate := rows[0]
	duplicate.Archive = "2026-01-01/different"
	if _, err := matchRequest(t.Context(), selected, append(rows, duplicate)); err == nil {
		t.Fatal("ambiguous request must not pick a different archive")
	}
	selected.Remote = true
	if _, err := ResolveRequest(t.Context(), selected); err == nil {
		t.Fatal("remote request should never open a local session")
	}
}

func TestDeviceAndSessionLabelFilters(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	const tag, device, id = "私有测试标签", "private-device-id", "abc7890123456789"
	refs := [][]labels.Ref{{{Agent: "claude", ID: id}}, {{Agent: "claude", ID: "short"}}}
	if _, err := labels.Set(refs, tag, true); err != nil {
		t.Fatal(err)
	}
	var rows []usage.Row
	for i, item := range []struct{ agent, session, device string }{
		{"claude-desktop", id, device}, {"claude", "short", device},
		{"zcode", "sess_" + id, "secondary"}, {"other", "short", device},
		{"codex", "unlabelled", ""},
	} {
		rows = append(rows, usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i+1) * time.Second), Agent: item.agent, Session: item.session, Computer: item.device,
			Provider: "demo", Model: "model", Status: 200, Input: 10,
		}})
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if p := allRows(t, x, Query{Label: tag}); p.Total != 3 {
		t.Fatal("app and native ids did not agree with the session labels", p.Total)
	}
	q := Query{Label: tag, Computer: SessionID("computer", device)}
	p := allRows(t, x, q)
	if p.Total != 2 || p.Selection.Tokens != 20 {
		t.Fatal("device and session label intersection", p.Total, p.Selection)
	}
	b, err := json.Marshal(p)
	if err != nil || strings.Contains(string(b), tag) || strings.Contains(string(b), device) || strings.Contains(string(b), id) {
		t.Fatal("plaintext tag, device or session escaped the projection")
	}
	if _, err := labels.Set(refs, tag, false); err != nil {
		t.Fatal(err)
	}
	if changed := allRows(t, x, p.Query); changed.Total != 0 {
		t.Fatal("tag removal left stale results in the page cache")
	}
	if n, err := x.SaveCSV(t.Context(), p.Query, filepath.Join(t.TempDir(), "scoped.csv")); err != nil || n != 2 {
		t.Fatal("export diverged from the displayed page", n, err)
	}
	plot, err := x.ReadPlot(t.Context(), p.PlotSpec(false, 0, now))
	if err != nil || plot.Total.Tokens != 20 {
		t.Fatal("plot lost the selected device or tag", err)
	}
}
