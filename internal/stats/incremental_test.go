package stats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestDayAppend(t *testing.T) {
	idx := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	base := usage.Today.Since(now).AddDate(0, 0, -2).Add(10 * time.Hour)
	row := func(minute, input int) usage.Row {
		return usage.Row{Record: usage.Record{Time: base.Add(time.Duration(minute) * time.Minute), Model: "demo", Provider: "test", Status: 200, Input: input}}
	}
	publish := func(rows []usage.Row) error {
		return idx.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil)
	}
	rows := make([]usage.Row, PageSize)
	for i := range rows {
		rows[i] = row(0, i+1)
	}
	if err := publish(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.db.Exec("CREATE TRIGGER old_rows BEFORE DELETE ON facts BEGIN SELECT RAISE(ABORT,'deleted'); END"); err != nil {
		t.Fatal(err)
	}
	rows = append([]usage.Row{row(80, 22), row(5, 11)}, rows...)
	if err := publish(rows); err != nil {
		t.Fatal("an append rewrote existing rows", err)
	}
	first := allRows(t, idx, Query{Provider: "test"})
	page2 := allRows(t, idx, Query{Provider: "test", Offset: PageSize})
	if first.Total != len(rows) || len(page2.Rows) != 2 || first.Rows[0].Input != 22 || first.Rows[1].Input != 11 || page2.Rows[1].Input != PageSize {
		t.Fatal("older page shifted out of order")
	}
	period, ok := usage.RangeOf(base.Format(time.DateOnly), base.Format(time.DateOnly))
	p, err := idx.Read(t.Context(), Query{Period: period})
	if !ok || err != nil || p.Sum.Calls != len(rows) || p.Sum.Tokens != PageSize*(PageSize+1)/2+33 {
		t.Fatal("wrong hourly totals after append", err)
	}
	tied := append([]usage.Row{row(80, 33)}, rows...)
	corrected := append([]usage.Row{row(81, 44)}, rows...)
	corrected[len(corrected)-1].Input = 1000
	for _, replacement := range [][]usage.Row{tied, corrected, rows[1:]} {
		if err := publish(replacement); err == nil || !strings.Contains(err.Error(), "deleted") {
			t.Fatal("changes to the old sequence must rebuild the day", err)
		}
		if after := allRows(t, idx, Query{Provider: "test"}); after.Revision != first.Revision || !slices.Equal(after.Rows, first.Rows) {
			t.Fatal("failed edit partially updated the index")
		}
	}
	if _, err := idx.db.Exec("DROP TRIGGER old_rows"); err != nil {
		t.Fatal(err)
	}
	if err := publish(tied); err != nil {
		t.Fatal(err)
	}
	if p := allRows(t, idx, Query{Model: "demo"}); p.Rows[0].Input != 33 || p.Rows[1].Input != 22 {
		t.Fatal("tie order after rebuild")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = idx.publish(ctx, corrected, now, clearDigest(), probes{}, nil, func(e Update) {
		if e.Page == nil {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || allRows(t, idx, Query{}).Rows[0].Input != 33 {
		t.Fatal("canceled transaction affected stored day", err)
	}
}

func TestBatchedPublication(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	rows := make([]usage.Row, 1287)
	for i := range rows {
		rows[i] = usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i/2) * 2 * time.Hour), Model: "demo", Status: 200,
			Agent: "test", Provider: "provider", Input: i + 1, Output: 15, TTFT: 200, Millis: 1800,
		}, Source: usage.SourceGateway}
	}
	extra := probes{rows: []Request{
		{At: now, Source: usage.SourceProbe, LogAhead: 1},
		{At: rows[512].Time, Source: usage.SourceProbe},
	}}
	publish := func(preview func(Update)) error {
		return x.publish(t.Context(), rows, now, clearDigest(), extra, nil, preview)
	}
	if err := publish(func(Update) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := x.db.Exec(`CREATE TABLE expected AS SELECT * FROM publication;
		CREATE TRIGGER keep_old BEFORE DELETE ON facts BEGIN SELECT RAISE(ABORT,'rewrote old rows'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := publish(nil); err != nil {
		t.Fatal(err)
	}
	var same bool
	if err := x.db.QueryRow(`SELECT NOT EXISTS (SELECT * FROM expected EXCEPT SELECT * FROM publication)`).Scan(&same); err != nil || !same {
		t.Fatal("batching changed the publication", err)
	}
	// A correction in an old batch must still invalidate its day. Abort
	// that write and verify that the previous revision remains readable.
	before := allRows(t, x, Query{})
	rows[1024].Input++
	if err := publish(nil); err == nil || !strings.Contains(err.Error(), "rewrote old rows") {
		t.Fatalf("missed correction in a reused buffer: %v", err)
	}
	if after := allRows(t, x, Query{}); after.Revision != before.Revision || after.Sum != before.Sum {
		t.Fatal("partial batch escaped the failed publication")
	}
}

// Measure publication of one additional request after ledger reconciliation.
// Cold loading the fixture and opening the database are outside the timer.
func BenchmarkAppendPublication(b *testing.B) {
	x := testIndex(b)
	now := time.Now().In(usage.Zone(""))
	rows := make([]usage.Row, 40_000+b.N)
	for i := range rows {
		rows[i] = usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i) * 5 * time.Minute), Status: 200, Provider: "bench", Agent: "test",
			Model: "demo", Session: fmt.Sprintf("opaque-%d", i/25), Input: 3500, Output: 100,
			TTFT: 200, Millis: 1800, Source: usage.SourceGateway,
		}, Cost: .007, Priced: true}
	}
	publish := func(rows []usage.Row) {
		if err := x.publish(b.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
			b.Fatal(err)
		}
	}
	publish(rows[b.N:])
	b.ReportAllocs()
	b.ResetTimer()
	for i := b.N - 1; i >= 0; i-- {
		publish(rows[i:])
	}
}

func TestHistoryTimingIndexUpgrade(t *testing.T) {
	testenv.IsolateAccounts(t)
	x := testIndex(t)
	refresh := func() int64 {
		t.Helper()
		if err := x.Refresh(t.Context(), false, nil); err != nil {
			t.Fatal(err)
		}
		return allRows(t, x, Query{}).Revision
	}
	version := func() int {
		t.Helper()
		var v int
		if err := x.db.QueryRow("PRAGMA schema_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	revision := refresh()
	if _, err := x.db.Exec(`DROP INDEX measure_history;
		CREATE INDEX measure_history ON facts(ts DESC,id,tokens,usd,outcome,source,search_text);
		DROP INDEX measure_pair; CREATE TABLE measure_pair(blocker INTEGER);`); err != nil {
		t.Fatal(err)
	}
	before := version()
	if err := x.Refresh(t.Context(), true, nil); err == nil || !strings.Contains(err.Error(), "measure_pair") {
		t.Fatalf("expected failed publication after index upgrade, got %v", err)
	}
	if version() != before || allRows(t, x, Query{}).Revision != revision {
		t.Fatal("failed upgrade changed the schema or revision")
	}
	if _, err := x.db.Exec(`DROP TABLE measure_pair;
		CREATE INDEX measure_pair ON facts(model,provider,ts DESC,id,tokens,usd,outcome);`); err != nil {
		t.Fatal(err)
	}
	if refresh() != revision {
		t.Fatal("unchanged ledger was republished to upgrade the index")
	}
	var id, parent, unused int
	var plan string
	err := x.db.QueryRow(`EXPLAIN QUERY PLAN SELECT count(*),sum(tokens),sum(usd),count(outcome)
		FROM facts WHERE ttft>=150 AND tps>0 AND tps<=20`).Scan(&id, &parent, &unused, &plan)
	if err != nil || !strings.Contains(plan, "COVERING INDEX measure_history") {
		t.Fatalf("slow-request totals still read details: %s, %v", plan, err)
	}
	upgraded := version()
	if refresh() != revision || version() != upgraded {
		t.Fatal("current index was rebuilt unnecessarily")
	}
}

func TestSessionIncrementalRefresh(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	idx := testIndex(t)
	if sessions.ClaudeDir() != root {
		t.Fatal("nonisolated Claude directory")
	}
	permit := func(allow bool) {
		t.Helper()
		if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
			return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": allow}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	permit(true)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	now := time.Now().In(usage.Zone(""))
	dir := filepath.Join(root, "projects", "-demo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const current = "10000001-2222-3333-4444-555555555555"
	const old = "10000002-2222-3333-4444-555555555555"
	appendLine := func(id, content string) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(dir, id+".jsonl"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fprintln(f, content)
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
	call := func(id string, at time.Time, msg string, in int) {
		t.Helper()
		appendLine(id, fmt.Sprintf(`{"type":"assistant","sessionId":%q,"timestamp":%q,"uuid":%q,"message":{"role":"assistant","id":%q,"model":"demo","usage":{"input_tokens":%d,"output_tokens":2}}}`, id, at.Format(time.RFC3339Nano), msg, msg, in))
	}
	older := now.AddDate(0, 0, -4)
	call(old, older, "old", 20)
	if err := os.Chtimes(filepath.Join(dir, old+".jsonl"), older, older); err != nil {
		t.Fatal(err)
	}
	call(current, now, "first", 10)
	var today *Page
	if err := idx.Refresh(t.Context(), false, func(e Update) {
		if e.Page != nil && e.Page.Query.Period == usage.Today && today == nil {
			today = e.Page
			if _, err := idx.Read(t.Context(), Query{Period: usage.Today}); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("preview persisted before commit", err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	full := allRows(t, idx, Query{})
	if today == nil || today.Total != 1 || today.Sum.Tokens != 12 || full.Total != 2 || full.Sum.Tokens != 34 {
		t.Fatalf("unexpected preview or publication: today=%v all=%d tokens=%d", today != nil, full.Total, full.Sum.Tokens)
	}
	refresh := func(force bool) *Page {
		t.Helper()
		if err := idx.Refresh(t.Context(), force, nil); err != nil {
			t.Fatal(err)
		}
		return allRows(t, idx, Query{})
	}
	appendLine(current, `{"type":"progress","data":{"content":"indexing"}}`)
	if p := refresh(false); p.Revision != full.Revision || p.Sum.Tokens != 34 {
		t.Fatal("non-billed text rebuilt all usage", p.Revision)
	}
	call(current, now.Add(time.Nanosecond), "second", 30)
	updated := refresh(false)
	if updated.Revision != full.Revision+1 || updated.Total != 3 || updated.Sum.Tokens != 66 {
		t.Fatal("new usage missed", updated.Total, updated.Sum.Tokens)
	}
	if forced := refresh(true); forced.Revision != updated.Revision+1 || !slices.Equal(updated.Rows, forced.Rows) {
		t.Fatal("incremental and full refresh disagree")
	}
	permit(false)
	if today.Current() {
		t.Fatal("preview survived permission change")
	}
	if p := refresh(false); p.Total != 0 {
		t.Fatal("disabled sessions still counted", p.Total)
	}
}

func TestPreviewAndWatchSources(t *testing.T) {
	idx := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	yesterday := usage.Today.Since(now).AddDate(0, 0, -1)
	older := yesterday.AddDate(0, 0, -10)
	transcript := filepath.Join(idx.cache.dir, "brain", "example", ".system_generated", "logs", "transcript_full.jsonl")
	db := filepath.Join(idx.cache.dir, "conversations", "example.db")
	if err := os.MkdirAll(filepath.Dir(db), 0700); err != nil {
		t.Fatal(err)
	}
	list := &sessions.CallSourceList{Sources: []*sessions.CallSource{
		{Modified: older}, {Modified: older, Latest: now}, {Modified: older, Changed: yesterday},
		{Modified: yesterday.Add(-time.Second)}, {Agent: "agy", Path: transcript, Modified: now},
	}}
	recent, history := previewSources(list.Sources, now)
	if !slices.Equal(recent, list.Sources[1:]) || !slices.Equal(history, list.Sources[:1]) {
		t.Fatal("missed a recent source with stale file metadata")
	}
	w := watchSources(idx.cache, now, clearDigest(), list)
	if changed, invalid := w.Check(now); changed || invalid {
		t.Fatal("idle poll invalidated a snapshot")
	}
	if err := os.WriteFile(db+"-wal", []byte("new timings"), 0600); err != nil {
		t.Fatal(err)
	}
	if changed, invalid := w.Check(now); !changed || invalid {
		t.Fatal("late model metadata missed")
	}
}
