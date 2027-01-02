//go:build packedassets

package stats

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func appendRecords(t testing.TB, rows ...usage.Record) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(usage.Path()), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(usage.Path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for i := range rows {
		if err := enc.Encode(&rows[i]); err != nil {
			f.Close()
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func checkRefresh(t testing.TB, x *Index, force bool, want int) {
	t.Helper()
	stage := ""
	if err := x.Refresh(t.Context(), force, func(e Update) {
		if strings.HasPrefix(e.Stage, "正在汇总 ") {
			stage = e.Stage
		}
	}); err != nil {
		t.Fatal(err)
	}
	expected := ""
	if want > 0 {
		expected = fmt.Sprintf("正在汇总 %d 条用量记录", want)
	}
	if stage != expected {
		t.Fatalf("observed %q, want %q", stage, expected)
	}
}

func gatewaySample(base time.Time, i int) usage.Record {
	cost := .125
	return usage.Record{Time: base.Add(time.Duration(i) * time.Millisecond), Status: 200, Provider: "demo", Agent: "codex",
		Model: fmt.Sprintf("demo-%d", i%2), Input: 35 + i, Output: 10, CacheRead: 22, Reasoning: 2,
		Session: fmt.Sprintf("raw-session-%d", i%5), ProviderKeyID: "private-provider-key", CallerKeyID: "private-caller",
		TTFT: int64(i%200 + 100), Millis: 500, OwnCost: &cost, RouteID: int64(i + 1)}
}

// Compare the persisted data, including both series, percentiles, active
// sessions and prompts. Skip only the publication clock and revision.
func checkFull(t *testing.T, x *Index, want int) {
	t.Helper()
	get := func(q Query) []byte {
		t.Helper()
		p, err := x.Read(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		v := *p
		v.Updated = time.Time{}
		if p.Through != nil {
			g := *p.Through
			g.Updated = time.Time{}
			v.Through = &g
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var queries []Query
	for _, period := range usage.Periods {
		queries = append(queries, Query{Period: period})
	}
	today := time.Now().In(usage.Zone("")).Format(time.DateOnly)
	day, _ := usage.RangeOf(today, today)
	queries = append(queries, Query{Period: day}, Query{Period: usage.All, Model: "demo-1", Offset: PageSize}, Query{Period: usage.All, Through: true})
	before := map[Query][]byte{}
	for _, q := range queries {
		before[q] = get(q)
	}
	checkRefresh(t, x, true, want)
	for _, q := range queries {
		got, ref := before[q], get(q)
		if !bytes.Equal(got, ref) {
			i := 0
			for i < min(len(got), len(ref)) && got[i] == ref[i] {
				i++
			}
			t.Fatalf("%+v: append %s / full %s", q, got[max(0, i-45):min(len(got), i+105)], ref[max(0, i-45):min(len(ref), i+105)])
		}
	}
}

func TestGatewayAppend(t *testing.T) {
	testenv.IsolateAccounts(t)
	x := testIndex(t)
	base := usage.Today.Since(time.Now().In(usage.Zone(""))).Add(time.Hour)
	var rows []usage.Record
	for i := range 1023 {
		r := gatewaySample(base, i)
		if i < 150 {
			r.Time = r.Time.AddDate(0, 0, -4)
		}
		if i%7 == 0 {
			r.Status = 429
		}
		rows = append(rows, r)
	}
	appendRecords(t, rows...)
	checkRefresh(t, x, false, len(rows))
	checkRefresh(t, x, false, 0)
	// Cross a Magpie block boundary while prohibiting old row rewrites.
	if _, err := x.db.Exec("CREATE TRIGGER retain BEFORE DELETE ON facts BEGIN SELECT RAISE(ABORT,'deleted'); END"); err != nil {
		t.Fatal(err)
	}
	for i := 1023; i < 1032; i += 3 {
		appendRecords(t, gatewaySample(base, i), gatewaySample(base, i+1), gatewaySample(base, i+2))
		checkRefresh(t, x, false, 3)
		if p := allRows(t, x, Query{}); p.Total != i+3 || p.Rows[0].Input != i+2+35 {
			t.Fatal(p.Total)
		}
	}
	checkFull(t, x, 1032)
	if _, err := x.db.Exec("DROP TRIGGER retain"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := x.db.QueryRow("SELECT data FROM append_summary WHERE period=?", usage.All).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("raw-session")) || bytes.Contains(raw, []byte("private-")) {
		t.Fatal("raw identifier retained")
	}

	// New arrivals after reading the log must not be marked up to date.
	appendRecords(t, gatewaySample(base, 1032))
	once := false
	if err := x.Refresh(t.Context(), false, func(e Update) {
		if !once && strings.HasPrefix(e.Stage, "正在汇总 ") {
			once = true
			appendRecords(t, gatewaySample(base, 1033))
		}
	}); err != nil {
		t.Fatal(err)
	}
	checkRefresh(t, x, false, 1)
	// Force independent regeneration of hour sums as well as presets.
	if _, err := x.db.Exec("UPDATE daily SET digest=X''"); err != nil {
		t.Fatal(err)
	}
	checkFull(t, x, 1034)
}

func TestGatewayAppendFallback(t *testing.T) {
	testenv.IsolateAccounts(t)
	x := testIndex(t)
	base := usage.Today.Since(time.Now().In(usage.Zone(""))).Add(time.Hour)
	r := gatewaySample(base, 1)
	r.Status = 503
	appendRecords(t, gatewaySample(base, 0), r)
	checkRefresh(t, x, false, 2)
	retry := gatewaySample(base, 2)
	retry.RouteID = r.RouteID
	appendRecords(t, retry)
	checkRefresh(t, x, false, 3)
	if p := allRows(t, x, Query{}); p.Rows[1].Status != "转交" || p.Sum.Calls != 2 {
		t.Fatal(p.Rows[1].Status, p.Sum.Calls)
	}
	for i, v := range []int{2, 1} {
		appendRecords(t, gatewaySample(base, v))
		checkRefresh(t, x, false, i+4)
	}
	// Detect rewrite plus growth, even if the history's original length
	// and the final timestamp still permit a strictly newer insertion.
	b, err := os.ReadFile(usage.Path())
	if err != nil {
		t.Fatal(err)
	}
	edited := bytes.Replace(b, []byte(`"in":35`), []byte(`"in":95`), 1)
	if bytes.Equal(b, edited) {
		t.Fatal("missing input")
	}
	if err = os.WriteFile(usage.Path(), edited, 0600); err != nil {
		t.Fatal(err)
	}
	appendRecords(t, gatewaySample(base, 3))
	checkRefresh(t, x, false, 6)
	if !slices.ContainsFunc(allRows(t, x, Query{}).Rows, func(r Request) bool { return r.Input == 95 }) {
		t.Fatal("missed correction")
	}
	if _, err = x.db.Exec("UPDATE append_summary SET data=X'00'"); err != nil {
		t.Fatal(err)
	}
	appendRecords(t, gatewaySample(base, 4))
	checkRefresh(t, x, false, 7)
	appendRecords(t, gatewaySample(base, 5))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = x.Refresh(ctx, false, func(e Update) {
		if strings.HasPrefix(e.Stage, "正在汇总 ") {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || allRows(t, x, Query{}).Total != 7 {
		t.Fatal("cancelled append escaped transaction", err)
	}
	checkRefresh(t, x, false, 1)
	checkFull(t, x, 8)
}

func TestGatewayAppendPartialAndRotation(t *testing.T) {
	testenv.IsolateAccounts(t)
	x := testIndex(t)
	base := usage.Today.Since(time.Now().In(usage.Zone(""))).Add(time.Hour)
	appendRecords(t, gatewaySample(base, 0))
	checkRefresh(t, x, false, 1)
	chunk, err := json.Marshal(gatewaySample(base, 1))
	if err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		f, e := os.OpenFile(usage.Path(), os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		_, e = f.Write(b)
		if err := f.Close(); err != nil || e != nil {
			t.Fatal(e, err)
		}
	}
	write(chunk[:10])
	checkRefresh(t, x, false, 1)
	if allRows(t, x, Query{}).Total != 1 {
		t.Fatal("published unfinished line")
	}
	write(append(chunk[10:], '\n'))
	checkRefresh(t, x, false, 1)
	if allRows(t, x, Query{}).Total != 2 {
		t.Fatal("lost completed line")
	}
	archive := filepath.Join(filepath.Dir(usage.Path()), "usage-archive")
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(usage.Path(), filepath.Join(archive, "usage-000001.jsonl")); err != nil {
		t.Fatal(err)
	}
	appendRecords(t, gatewaySample(base, 2))
	checkRefresh(t, x, false, 3)
	appendRecords(t, gatewaySample(base, 3))
	checkRefresh(t, x, false, 1)
	checkFull(t, x, 4)
	if err := os.Truncate(usage.Path(), 0); err != nil {
		t.Fatal(err)
	}
	checkRefresh(t, x, false, 2)
	if allRows(t, x, Query{}).Total != 2 {
		t.Fatal("truncation left stale rows")
	}
}

func TestGatewayAppendScopeAndDiagnostics(t *testing.T) {
	testenv.IsolateAccounts(t)
	x := testIndex(t)
	base := usage.Today.Since(time.Now().In(usage.Zone(""))).Add(time.Hour)
	search := usage.Record{Time: base, Provider: "demo", Model: "demo-0", Kind: "web_search", Source: usage.SourceSearch, Status: 200}
	appendRecords(t, search, gatewaySample(base, 0))
	checkRefresh(t, x, false, 1)
	appendRecords(t, gatewaySample(base, 1))
	checkRefresh(t, x, false, 1)
	if p := allRows(t, x, Query{}); p.Total != 3 || p.Diagnostic != 1 || p.Sum.Calls != 2 {
		t.Fatalf("lost diagnostic %d/%d", p.Total, p.Diagnostic)
	}
	checkFull(t, x, 2)
	search.Time = base.Add(2 * time.Millisecond)
	appendRecords(t, gatewaySample(base, 2), search)
	checkRefresh(t, x, false, 3)
	if p := allRows(t, x, Query{}); p.Rows[0].Source != usage.SourceSearch || p.Diagnostic != 2 {
		t.Fatal("wrong probe order")
	}
	if err := settings.ClearUsage("", "", base.Add(3*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	appendRecords(t, gatewaySample(base, 4))
	checkRefresh(t, x, false, 1)
	if p := allRows(t, x, Query{}); p.Total != 1 || p.Sum.Calls != 1 || p.Rows[0].Input != 39 {
		t.Fatal("restored cleared history", p.Total)
	}
	appendRecords(t, gatewaySample(base, 5))
	checkRefresh(t, x, false, 1)
	checkFull(t, x, 2)
}

// Includes log verification, session inventory and the SQLite commit.
// Use the built application separately to measure process startup.
func BenchmarkGatewayAppend(b *testing.B) {
	testenv.IsolateAccounts(b)
	x := testIndex(b)
	base := usage.Today.Since(time.Now().In(usage.Zone(""))).Add(time.Hour)
	rows := make([]usage.Record, 41000)
	for i := range rows {
		rows[i] = gatewaySample(base, i)
	}
	appendRecords(b, rows...)
	checkRefresh(b, x, false, len(rows))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		j := 41000 + 3*i
		appendRecords(b, gatewaySample(base, j), gatewaySample(base, j+1), gatewaySample(base, j+2))
		checkRefresh(b, x, false, 3)
	}
}
