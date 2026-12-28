package stats

import (
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

func TestPublication(t *testing.T) {
	cache := Cache{dir: t.TempDir()}
	t.Setenv("XDG_CONFIG_HOME", cache.dir)
	t.Setenv("XDG_CACHE_HOME", cache.dir)
	index, err := cache.Index()
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	now := time.Now()
	rows := make([]usage.Row, PageSize+2)
	for i := range rows {
		rows[i] = usage.Row{Record: usage.Record{Time: now, Provider: "p", Model: "m", Input: i, Status: 200}}
	}
	query := Query{Period: usage.All}
	for range 2 {
		var lastStage string
		if err := index.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, func(event Update) {
			lastStage = event.Stage
		}); err != nil {
			t.Fatal(err)
		}
		if lastStage != fmt.Sprintf("正在建立请求索引 · %d / %d", len(rows), len(rows)) {
			t.Fatal("index progress missed inserted or unchanged rows")
		}
		q := Query{Period: usage.All, Offset: PageSize, Model: "m", Provider: "p"}
		p, err := index.Read(t.Context(), q)
		if err != nil || len(p.Rows) != 2 || p.Rows[0].Input != PageSize {
			t.Fatalf("equal timestamps: %v, %v", p, err)
		}
	}
	rows = rows[:1]
	rows[0].Time = now.AddDate(0, 0, -2)
	rows[0].Model = "new"
	rows[0].Input = 100
	if err := index.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := index.db.Exec("CREATE TRIGGER fail BEFORE DELETE ON facts BEGIN SELECT RAISE(ABORT, 'test'); END"); err != nil {
		t.Fatal(err)
	}
	if err := index.publish(t.Context(), nil, now, clearDigest(), probes{}, nil, nil); err == nil {
		t.Fatal("expected rollback")
	}
	p, err := index.Read(t.Context(), query)
	if err != nil || p.Total != 1 || p.Sum.Tokens != 100 {
		t.Fatalf("updated page: %v, %v", p, err)
	}
	q := Query{Period: usage.All, Model: "m"}
	if p, err = index.Read(t.Context(), q); err != nil || p.Total != 0 {
		t.Fatal("stale request after move")
	}
}

var tick = func() time.Duration { return time.Duration(time.Now().UnixNano()) }

// The native snapshots and the on-demand date ranges share a streaming
// accumulator. Compare it to Magpie's own independent speed histograms
// and all other counters, including attempts that were billed but handed on.
func checkBreakdowns(t *testing.T, rows []usage.Row, p *Page) {
	t.Helper()
	for _, key := range []struct {
		by     string
		groups []Group
	}{{"agent", p.Agents}, {"provider", p.Providers}, {"model", p.Models}} {
		expected := usage.Breakdown(rows, key.by)
		if len(expected) != len(key.groups) {
			t.Fatalf("%s groups %d, expected %d", key.by, len(key.groups), len(expected))
		}
		for i, g := range expected {
			got := key.groups[i]
			want := metrics(g.Totals)
			if got.ID != g.ID {
				t.Fatalf("%s group order differs at %d", key.by, i)
			}
			got.P95 = 0 // Relayouter also retains the individual latencies.
			if math.Abs(got.Cost-want.Cost) > 1e-7 || math.Abs(got.TPS-want.TPS) > 1e-7 || math.Abs(got.FloorTPS-want.FloorTPS) > 1e-7 {
				t.Fatalf("%s price or speed differs at %d", key.by, i)
			}
			got.Cost, got.TPS, got.FloorTPS = want.Cost, want.TPS, want.FloorTPS
			if got.Metrics != want {
				t.Fatalf("%s totals at %d: %+v vs %+v", key.by, i, got.Metrics, want)
			}
		}
	}
}

func TestSnapshotMatchesMagpie(t *testing.T) {
	index := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	var rows, gateway []usage.Row
	for i := range 256 {
		r := usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Model: "Model-A", Provider: "alpha",
			ProviderKeyID: "test-provider", ProviderAccount: "demo", CallerKeyID: "tester",
			Input: i + 1, Output: 1100 + i, CacheRead: 130, CacheWrite: 37, CacheWrite1h: 12, Reasoning: 5,
			UpBytes: i * 10, DownBytes: i * 100, Status: 200, TTFT: int64(120 + i), Millis: 15400 + int64(i*7),
		}, Priced: true, Cost: .125}
		credits := float64(i) * .5
		r.Credits = &credits
		switch i % 12 {
		case 0:
			r.Tries = 3
		case 1:
			r.HandedOn, r.Status = true, 503
		case 2:
			r.Rejected, r.Status = true, 403
		case 3:
			r.Status, r.ErrType = usage.StatusCanceled, usage.CanceledErrType
		case 4:
			r.Status, r.ErrType = 500, usage.LoopErrType
		case 5:
			r.Provider, r.CacheRead, r.CacheWrite, r.CacheWrite1h = "kiro", 0, 0, 0
		case 6:
			r.Model, r.Source, r.TTFT = "mixed-Case", "log", 0
		case 7:
			r.Agent, r.Source, r.Priced, r.Cost = "claude", usage.SourceReported, false, 0
		case 8:
			r.Provider, r.Status = "beta", 429
		case 9:
			r.Model, r.CacheUnknown = "model-a", true
		case 10:
			r.Operation, r.Priced, r.Input, r.Output, r.Cost = "transcriptions", false, 0, 0, 0
		}
		rows = append(rows, r)
		if through(usage.SourceOf(r)) {
			gateway = append(gateway, r)
		}
	}
	if err := index.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	page, err := index.Read(t.Context(), Query{Period: usage.All})
	if err != nil {
		t.Fatal(err)
	}
	checkBreakdowns(t, rows, page)
	checkBreakdowns(t, gateway, page.Through)
	if page.Through.Sum.P95 == 0 || len(page.Through.Agents[0].Recent) == 0 || page.Through.Keys[SessionID("provider", "test-provider")].Calls != page.Through.Sum.Calls {
		t.Fatal("missing gateway-only performance or key metrics")
	}
}

// Both implementations read the same interval. End it at a completed
// minute, so new calls from a running gateway cannot perturb pagination.
func TestInstalledLedger(t *testing.T) {
	if os.Getenv("RELAYOUTER_CHECK_LOCAL") != "1" {
		t.Skip("local Magpie data required")
	}
	t.Setenv("XDG_CACHE_HOME", os.Getenv("XDG_CACHE_HOME"))
	cache, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	index, err := (Cache{dir: t.TempDir()}).Index()
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	if err := cache.UpdatePrices(); err != nil {
		t.Fatal(err)
	}
	query := Query{Period: usage.All}
	read := func(q Query) *Page {
		t.Helper()
		p, err := index.Read(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	start := time.Now()
	now := time.Now().In(usage.Zone(""))
	state, err := sourceFingerprint(t.Context(), now.Location())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("source inventory %v, files %d", time.Since(start), len(state.listing.Sources))
	start = time.Now()
	ref := readLedger(now)
	if fault := usage.LogUnread(); fault != nil {
		t.Fatal(fault)
	}
	t.Logf("ledger %v, rows %d", time.Since(start), len(ref.Rows))
	start = time.Now()
	extra, err := index.diagnostics(t.Context(), state, now.Location())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("non-billable diagnostics %d, %v", len(extra.rows), time.Since(start))
	for range 2 {
		start = time.Now()
		if err := index.publish(t.Context(), ref.Rows, now, clearDigest(), extra, state.all, nil); err != nil {
			t.Fatal(err)
		}
		t.Logf("publish %v", time.Since(start))
	}
	since := tick()
	p := read(query)
	t.Logf("first all-history overview after publication %v", tick()-since)
	if os.Getenv("RELAYOUTER_CHECK_BREAKDOWNS") == "1" {
		checkBreakdowns(t, ref.Rows, p)
	}
	if p.Total-p.Diagnostic != len(ref.Rows) || p.Sum.Calls != ref.Sum.Calls || p.Sum.Tokens != ref.Sum.AllTokens() || math.Abs(p.Sum.Cost-ref.Sum.Cost) > 0.0001 {
		t.Errorf("page vs ledger: rows %d/%d, calls delta %d, tokens delta %d, cost delta %.6f", p.Total, len(ref.Rows), p.Sum.Calls-ref.Sum.Calls, p.Sum.Tokens-ref.Sum.AllTokens(), p.Sum.Cost-ref.Sum.Cost)
	}
	if len(ref.Rows) == 0 {
		t.Fatal("empty ledger")
	}
	checkPlot := func(label string, q Query, split string, calendar bool) {
		t.Helper()
		page := read(q)
		spec := page.PlotSpec(calendar, 0, now)
		spec.Split = split
		start := tick()
		plot, err := index.ReadPlot(t.Context(), spec)
		if err != nil {
			t.Fatal(err)
		}
		elapsed := tick() - start
		if calendar {
			q.Pick = spec.Bounds
			page = read(q)
		}
		a, b := plot.Total, page.Selection
		if a.Calls != b.Calls || a.Tokens != b.Tokens || math.Abs(a.Cost-b.Cost) > .0001 {
			t.Errorf("%s differs from indexed requests: calls %d, tokens %d, USD %.6f", label, a.Calls-b.Calls, a.Tokens-b.Tokens, a.Cost-b.Cost)
		}
		if !calendar && q.Overview() && (a.Timed != page.Sum.Timed || a.TTFT != page.Sum.TTFT || a.Measured != page.Sum.Measured || math.Abs(a.TPS-page.Sum.TPS) > 1e-6) {
			t.Errorf("%s differs from overview: timed %d, first token %d, measured %d, speed %.6f", label, a.Timed-page.Sum.Timed, a.TTFT-page.Sum.TTFT, a.Measured-page.Sum.Measured, a.TPS-page.Sum.TPS)
		}
		t.Logf("%s %v, groups %d, bins %d", label, elapsed, len(plot.Series), len(plot.Bins))
	}
	checkPlot("usage trend", query, "", false)
	checkPlot("models", query, "model", false)
	checkPlot("models at provider", query, "modelAt", false)
	checkPlot("53 weeks", query, "", true)
	checkPlot("failed by provider", Query{Period: usage.All, Outcome: "failed", Through: true}, "provider", false)
	from := ref.Rows[len(ref.Rows)-1].Time.In(now.Location()).AddDate(0, 0, -1).Format(time.DateOnly)
	cutoff := now.Add(-2 * time.Minute).Format("2006-01-02T15:04")
	interval, ok := usage.RangeOf(from, cutoff)
	if !ok {
		t.Fatal("invalid test interval")
	}
	bounded := Query{Period: usage.All, Since: interval.Since(now).UnixNano(), Before: interval.Until(now).UnixNano()}
	compare := func(name string, q Query, filter usage.Filter) {
		t.Helper()
		// Drop Relayouter's in-process results, including the query used
		// to choose the first model. Both SQLite and OS caches stay warm.
		index.pages = nil
		filter.Zone = now.Location()
		fetch := func() usage.RequestPage {
			v, err := usage.QueryPageContext(t.Context(), interval, filter, q.Offset, PageSize)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		checkMatch := func(a usage.RequestPage, b *Page) bool {
			if a.Total != b.Total || len(a.Rows) != len(b.Rows) || a.Sum.Calls != b.Selection.Calls || a.Sum.AllTokens() != b.Selection.Tokens || math.Abs(a.Sum.Cost-b.Selection.Cost) > 0.0001 {
				t.Logf("selection: calls difference %d, tokens difference %d, USD difference %.6f", a.Sum.Calls-b.Selection.Calls, a.Sum.AllTokens()-b.Selection.Tokens, a.Sum.Cost-b.Selection.Cost)
				return false
			}
			for i, row := range a.Rows {
				v := b.Rows[i]
				if !row.Time.Equal(v.At) || row.Status != v.Code || row.Input != v.Input || row.Output != v.Output || row.CacheRead != v.Read || row.CacheWrite != v.Write {
					found := slices.IndexFunc(b.Rows, func(r Request) bool {
						return row.Time.Equal(r.At) && row.Status == r.Code && row.Input == r.Input && row.Output == r.Output && row.CacheRead == r.Read && row.CacheWrite == r.Write
					})
					t.Logf("row %d matches position %d; time offset %v, same status %t, same input/output/cache %t/%t/%t, source %s/%s, probe %v rejected %v, second is %s", i, found, row.Time.Sub(v.At), row.Status == v.Code, row.Input == v.Input, row.Output == v.Output, row.CacheRead == v.Read && row.CacheWrite == v.Write, usage.SourceOf(row), v.Source, row.IsProbe(), row.IsRejected(), b.Rows[min(i+1, len(b.Rows)-1)].Source)
					return false
				}
			}
			return true
		}
		start := tick()
		a := fetch()
		firstA := tick() - start
		start = tick()
		b := read(q)
		firstB := tick() - start
		if !checkMatch(a, b) {
			t.Errorf("%s has different results: upstream %d, indexed %d, returned %d/%d", name, a.Total, b.Total, len(a.Rows), len(b.Rows))
			return
		}
		t.Logf("%s first read: upstream %v, indexed %v, matched %d", name, firstA, firstB, b.Total)
		var upstream, indexed []time.Duration
		if os.Getenv("RELAYOUTER_COMPARE_ONLY") == "1" {
			return
		}
		for i := range 100 {
			timeA := func() { start := tick(); a = fetch(); upstream = append(upstream, tick()-start) }
			timeB := func() { start := tick(); b = read(q); indexed = append(indexed, tick()-start) }
			if i%2 == 0 {
				timeA()
				timeB()
			} else {
				timeB()
				timeA()
			}
			if !checkMatch(a, b) {
				t.Fatalf("%s benchmark input changed during measurement; retry with a stable ledger", name)
			}
		}
		slices.Sort(upstream)
		slices.Sort(indexed)
		t.Logf("%s N=100 Magpie P50 %v P95 %v max %v; Relayouter P50 %v P95 %v max %v", name,
			upstream[49], upstream[94], upstream[99], indexed[49], indexed[94], indexed[99])
	}
	fixed := read(bounded)
	started := tick()
	dateRange := read(Query{Period: interval})
	elapsed := tick() - started
	if dateRange.Total != fixed.Total || dateRange.Sum.Calls != fixed.Selection.Calls || dateRange.Sum.Tokens != fixed.Selection.Tokens || math.Abs(dateRange.Sum.Cost-fixed.Selection.Cost) > .0001 {
		t.Fatal("custom calendar totals disagree with the indexed interval")
	}
	t.Logf("uncached custom range overview %v, matched %d", elapsed, dateRange.Total)
	if len(fixed.Rows) > 0 {
		compare("history first page", bounded, usage.Filter{})
		row := fixed.Rows[0]
		pair := bounded
		pair.Model, pair.Provider = row.Model, row.Provider
		checkPlot("bounded pair by agent", pair, "agent", false)
		compare("selected model/provider", pair, usage.Filter{Model: row.Model, Provider: row.Provider})
		last := bounded
		last.Offset = (fixed.Total - 1) / PageSize * PageSize
		compare("history last page", last, usage.Filter{})
	}
	check := func(name string, q Query) {
		var times []time.Duration
		for range 100 {
			start := tick()
			result := read(q)
			times = append(times, tick()-start)
			if q.Offset > 0 && len(result.Rows) == 0 {
				t.Fatal("empty last page")
			}
		}
		slices.Sort(times)
		t.Logf("%s median %v P95 %v", name, times[49], times[94])
	}
	for _, period := range usage.Periods {
		preset := Query{Period: period}
		summary := read(preset)
		start, end := period.Since(now), period.Until(now)
		count, tokens := 0, 0
		for _, r := range ref.Rows {
			if !start.IsZero() && (r.Time.Before(start) || !r.Time.Before(end)) {
				continue
			}
			count++
			if !r.IsRejected() {
				tokens += r.Input + r.Output + r.CacheRead + r.CacheWrite
			}
		}
		if count != summary.Total-summary.Diagnostic || tokens != summary.Sum.Tokens {
			t.Fatalf("%s ledger mismatch: %d rows, %d tokens", period, count-(summary.Total-summary.Diagnostic), tokens-summary.Sum.Tokens)
		}
		check(string(period), preset)
	}
	if len(p.Models) > 0 && len(p.Providers) > 0 {
		check("model + provider", Query{Period: usage.All, Model: p.Models[0].ID, Provider: p.Providers[0].ID})
	}
	if p.Total > PageSize {
		check("last page", Query{Period: usage.All, Offset: (p.Total - 1) / PageSize * PageSize})
	}
}
