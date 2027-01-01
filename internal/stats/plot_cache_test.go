package stats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

func TestPlotCacheRead(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	rows := []usage.Row{{Record: usage.Record{Time: now, Agent: "a", Provider: "p", Model: "m", Status: 200, Input: 17}}}
	publish := func() {
		t.Helper()
		if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	publish()
	page, err := x.Read(t.Context(), Query{Period: usage.All})
	if err != nil {
		t.Fatal(err)
	}
	read := func(spec PlotSpec) *RequestPlot {
		t.Helper()
		v, err := x.ReadPlot(t.Context(), spec)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	spec := page.PlotSpec(false, 0, now)
	spec.Split = "model"
	initial := read(spec)
	other := spec
	other.Split = "provider"
	if v := read(other); len(v.Series) != 1 || v.Series[0].Key.ID != "p" {
		t.Fatal("wrong dimension")
	}
	other = spec
	other.Query.Provider = "different"
	if read(other).Total.Calls != 0 || read(spec) != initial || initial.Total.Calls != 1 {
		t.Fatal("filter switch lost the cached selection")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := x.ReadPlot(ctx, spec); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled request returned a cached result", err)
	}
	// Simulate a stale publication in the page cache.
	page.Clears[0] ^= 1
	if _, err := x.ReadPlot(t.Context(), spec); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("bypassed settings check", err)
	}
	page.Clears[0] ^= 1
	publish()
	if _, err := x.ReadPlot(t.Context(), spec); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("bypassed revision check", err)
	}
	if _, err := x.Read(t.Context(), page.Query); err != nil {
		t.Fatal(err)
	}
	x.rememberPlot(initial, page)
	if x.plots.bytes != 0 {
		t.Fatal("late reader repopulated an old generation")
	}
}

func TestPlotCacheLimits(t *testing.T) {
	x, p := new(Index), new(Page)
	makePlot := func(id int) *RequestPlot {
		return &RequestPlot{Spec: PlotSpec{Query: Query{Route: int64(id)}}}
	}
	for i := range maxPlots {
		x.rememberPlot(makePlot(i), p)
	}
	if x.cachedPlot(makePlot(0).Spec, p) == nil {
		t.Fatal("missing entry")
	}
	x.rememberPlot(makePlot(maxPlots), p)
	if x.cachedPlot(makePlot(0).Spec, p) == nil || x.cachedPlot(makePlot(1).Spec, p) != nil {
		t.Fatal("wrong entry evicted")
	}
	big := makePlot(-1)
	big.Spec.Query.labelMembers = strings.Repeat("a", maxPlotBytes)
	x.rememberPlot(big, p)
	if x.cachedPlot(big.Spec, p) != nil || len(x.plots.entries) != maxPlots {
		t.Fatal("oversized query evicted useful entries")
	}
	for i := range 3 {
		v := makePlot(i)
		v.Bins = make([]Bin, maxPlotBytes/300)
		x.rememberPlot(v, p)
	}
	if x.plots.bytes > maxPlotBytes || len(x.plots.entries) != 1 {
		t.Fatal("time axes exceeded budget")
	}
	rolling := makePlot(-2)
	rolling.Spec.Query.Period = "last:48h"
	x.rememberPlot(rolling, p)
	p.From++
	if x.cachedPlot(rolling.Spec, p) != nil {
		t.Fatal("rolling window reused an expired summary")
	}
}

func TestSparsePlotCacheLimit(t *testing.T) {
	// A split by model can have thousands of distinct models, each
	// active in one bucket. Each points map still owns a group of slots.
	x, p := new(Index), new(Page)
	plot := &RequestPlot{Series: make([]PlotSeries, 2048)}
	for i := range plot.Series {
		plot.Series[i].Points = map[int]Bin{i: {}}
	}
	x.rememberPlot(plot, p)
	if x.cachedPlot(plot.Spec, p) != nil {
		t.Fatal("single-point series exceeded the plot cache budget")
	}
}

func TestReleaseHistoryCacheKeepsViewAndTray(t *testing.T) {
	x := new(Index)
	overview := Query{Period: usage.Today}
	filter := Query{Period: usage.Today, Model: "demo"}
	p := &Page{Revision: 2, Query: filter, Total: 31}
	x.remember(2, overview, &Page{Revision: 2, Query: overview})
	x.remember(2, filter, p)
	plot := &RequestPlot{Spec: PlotSpec{Revision: 2, Query: filter}, Bins: make([]Bin, 3)}
	x.rememberPlot(plot, p)
	x.ReleaseHistoryCache()
	if x.cached(2, overview) == nil || x.cached(2, filter) != nil || x.plots.bytes != 0 {
		t.Fatal("unexpected retention after hide")
	}
	if p.Total != 31 || len(plot.Bins) != 3 {
		t.Fatal("current view invalidated by cache release")
	}
}

func TestPlotCacheConcurrentPublication(t *testing.T) {
	reader := testIndex(t)
	writer, err := reader.cache.Index()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	now := time.Now().In(usage.Zone(""))
	publish := func(value int) {
		t.Helper()
		rows := []usage.Row{{Record: usage.Record{Time: now, Agent: "a", Model: "m", Status: 200, Input: value}}}
		if err := writer.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	publish(1)
	first := allRows(t, reader, Query{})
	start := make(chan struct{})
	var workers sync.WaitGroup
	for i := range 8 {
		workers.Go(func() {
			<-start
			for j := range 16 {
				q := Query{Period: usage.All}
				p, err := reader.Read(t.Context(), q)
				if err != nil {
					t.Error(err)
					return
				}
				spec := p.PlotSpec(false, 0, now)
				spec.Split = "model"
				want := int(p.Revision-first.Revision) + 1
				if (i+j)%2 != 0 {
					spec.Query.Model = fmt.Sprint("missing-", j)
					want = 0
				}
				plot, err := reader.ReadPlot(t.Context(), spec)
				if errors.Is(err, sql.ErrNoRows) {
					continue // the other connection advanced between reads
				}
				if err != nil || plot.Spec != spec || plot.Total.Tokens != want {
					t.Errorf("mixed model or generation for revision %d, want %d tokens, err %v", p.Revision, want, err)
					return
				}
			}
		})
	}
	close(start)
	defer workers.Wait()
	for value := 2; value <= 5; value++ {
		publish(value)
	}
}

// Keep the data and the number of matches per provider fixed while the
// working set grows beyond the recent-plot cache. This includes misses.
func BenchmarkPlotFilterRotation(b *testing.B) {
	x := testIndex(b)
	now := time.Now().In(usage.Zone(""))
	rows := make([]usage.Row, 100_000)
	for i := range rows {
		rows[i] = usage.Row{Record: usage.Record{
			Time: now.Add(-time.Duration(i) * 30 * time.Second), Agent: "a", Status: 200,
			Provider: fmt.Sprintf("provider-%d", i%64), Model: "demo", Input: 100, Output: 17,
		}}
	}
	if err := x.publish(b.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		b.Fatal(err)
	}
	page, err := x.Read(b.Context(), Query{Period: usage.All})
	if err != nil {
		b.Fatal(err)
	}
	spec := page.PlotSpec(false, 0, now)
	spec.Split = "model"
	for _, n := range []int{4, 8, 16, 64} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			read := func(i int) {
				spec.Query.Provider = fmt.Sprintf("provider-%d", i)
				plot, err := x.ReadPlot(b.Context(), spec)
				if err != nil || plot.Total.Calls != (len(rows)-1-i)/64+1 {
					b.Fatalf("incorrect provider %d or failed plot: %v", i, err)
				}
			}
			for i := range n {
				read(i)
			}
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				read(i)
				i = (i + 1) % n
			}
		})
	}
}
