package stats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

func TestPrepareDaysAtMidnightTransition(t *testing.T) {
	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	// The clocks jumped from 23:59 to 01:00. Local midnight did not
	// exist, but the previous day's final hour still belongs to that day.
	rows := []Request{
		{At: time.Date(2018, 11, 4, 1, 15, 0, 0, zone)},
		{At: time.Date(2018, 11, 3, 23, 45, 0, 0, zone)},
	}
	for _, cold := range []bool{false, true} {
		next := mergeRequests(len(rows), func(i int) Request { return rows[i] }, nil)
		n := 0
		for block, err := range prepareDays(t.Context(), next, zone, cold) {
			if err != nil {
				t.Fatal(err)
			}
			if n >= len(rows) || len(block.rows) != 1 || block.day != rows[n].At.Format(time.DateOnly) {
				t.Fatalf("cold=%t: %s contains %d requests", cold, block.day, len(block.rows))
			}
			n++
		}
		if n != len(rows) {
			t.Fatalf("cold=%t: missing day", cold)
		}
	}
}

func TestColdDaysCancellationAndRetry(t *testing.T) {
	x := testIndex(t)
	now := time.Date(2026, 6, 1, 13, 0, 0, 0, time.UTC)
	rows := make([]usage.Row, 4213)
	for i := range rows {
		rows[i] = usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i) * 5 * time.Minute), Model: "demo", Status: 200, Input: 7,
		}, Source: usage.SourceGateway}
	}
	publish := func(ctx context.Context, report func(Update)) error {
		return x.publish(ctx, rows, now, clearDigest(), probes{}, nil, report)
	}
	// Stop the writer while the next day can be in flight. Both producer
	// and transaction must finish before the retry starts.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := publish(ctx, func(u Update) {
		if u.Page == nil {
			cancel()
		}
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	var dirty bool
	if err := x.db.QueryRow(`SELECT (SELECT generation FROM revision)!=0 OR EXISTS(SELECT 1 FROM facts)
		OR EXISTS(SELECT 1 FROM daily) OR EXISTS(SELECT 1 FROM publication)`).Scan(&dirty); err != nil || dirty {
		t.Fatal("canceled days became visible", err)
	}
	if err := publish(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if p := allRows(t, x, Query{Model: "demo"}); p.Total != len(rows) || p.Selection.Tokens != len(rows)*7 {
		t.Fatalf("incomplete publication: %d rows, %d tokens", p.Total, p.Selection.Tokens)
	}
	// A sequential refresh must reproduce all digests from the cold path.
	if _, err := x.db.Exec(`CREATE TRIGGER unchanged BEFORE DELETE ON facts
		BEGIN SELECT RAISE(ABORT,'day changed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := publish(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestColdBatchRollbackAndTail(t *testing.T) {
	x := testIndex(t)
	now := time.Date(2026, 6, 1, 13, 0, 0, 0, time.UTC)
	rows := make([]usage.Row, 37)
	for i := range rows {
		// Ties cross both batch boundaries and the last partial batch.
		rows[i] = usage.Row{Record: usage.Record{
			Time: now, Model: "demo", Provider: "test", Input: i + 1, Status: 200, RouteID: int64(i + 1),
		}, Source: usage.SourceGateway}
	}
	publish := func() error {
		return x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, func(Update) {})
	}
	if _, err := x.db.Exec(`CREATE TRIGGER interrupt BEFORE INSERT ON facts
		WHEN NEW.route_id=25 BEGIN SELECT RAISE(ABORT,'middle of batch'); END`); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err == nil || !strings.Contains(err.Error(), "middle of batch") {
		t.Fatalf("expected failed insert, got %v", err)
	}
	var dirty bool
	if err := x.db.QueryRow(`SELECT (SELECT generation FROM revision)!=0 OR EXISTS(SELECT 1 FROM facts)
		OR EXISTS(SELECT 1 FROM daily) OR EXISTS(SELECT 1 FROM publication)`).Scan(&dirty); err != nil || dirty {
		t.Fatal("partial batch persisted", err)
	}
	if _, err := x.db.Exec("DROP TRIGGER interrupt"); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	page := allRows(t, x, Query{Provider: "test"})
	if len(page.Rows) != len(rows) || page.Selection.Tokens != len(rows)*(len(rows)+1)/2 {
		t.Fatalf("lost rows in tail: %d, %d tokens", len(page.Rows), page.Selection.Tokens)
	}
	for i, row := range page.Rows {
		if row.Route != int64(i+1) || row.Input != i+1 {
			t.Fatalf("tied timestamps reordered at %d", i)
		}
	}
}

func TestPreviousIndexPageSize(t *testing.T) {
	c := Cache{dir: t.TempDir()}
	db, err := sql.Open("sqlite", filepath.Join(c.dir, "usage-v3.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA page_size=8192; PRAGMA journal_mode=WAL; CREATE TABLE previous(id INTEGER)`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	x, err := c.Index()
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	var pageSize int
	if err := x.db.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil || pageSize != 8192 {
		t.Fatalf("existing page size changed to %d: %v", pageSize, err)
	}
}

// Measure a fresh database with the same ledger for the UI and background
// paths. Ledger import and fixture setup are outside the timer.
func BenchmarkColdPublication(b *testing.B) {
	now := time.Date(2026, 6, 1, 13, 0, 0, 0, time.UTC)
	rows := make([]usage.Row, 20_000)
	for i := range rows {
		r := usage.Record{
			Time: now.Add(-time.Duration(i) * 30 * time.Second), RouteID: int64(i + 1),
			Agent: fmt.Sprintf("agent-%d", i%3), Provider: fmt.Sprintf("provider-%d", i%4),
			Model: fmt.Sprintf("model-%d", i%5), Session: fmt.Sprintf("session-%d", i%300),
			Status: 200, Tries: 1, Millis: int64(500 + i%2300), TTFT: int64(45 + i%120),
			Input: 128 + i%4096, Output: 32 + i%512, CacheRead: i % 1024, CacheWrite: i % 128,
		}
		if i%19 == 0 {
			r.Status, r.TTFT, r.Output = 502, 0, 0
		}
		rows[i] = usage.Row{Record: r, Source: usage.SourceGateway}
	}
	for _, tc := range []struct {
		name   string
		report func(Update)
	}{{"background", nil}, {"preview", func(Update) {}}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				x := testIndex(b)
				b.StartTimer()
				if err := x.publish(b.Context(), rows, now, clearDigest(), probes{}, nil, tc.report); err != nil {
					b.Fatal(err)
				}
				if err := x.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
