package stats

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

func TestRequestPlotSelection(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := today.AddDate(0, 0, -(int(now.Weekday())+6)%7-52*7)
	previous := today.AddDate(0, 0, -1)
	makeRow := func(at time.Time) usage.Row {
		return usage.Row{Record: usage.Record{Time: at, Agent: "a", Provider: "p", Model: "m", Input: 17, Output: 2, CacheRead: 5, CacheWrite: 1, Status: 200}, Priced: true, Cost: .25}
	}
	rows := []usage.Row{
		makeRow(start.Add(-time.Nanosecond)), makeRow(start), makeRow(previous),
		makeRow(previous.Add(time.Hour)), makeRow(previous.Add(time.Hour * 2)), makeRow(previous.Add(time.Hour * 3)),
		makeRow(today.Add(-time.Nanosecond)), makeRow(today), makeRow(now),
	}
	rows[3].HandedOn, rows[3].Status = true, 503
	rows[4].Priced, rows[4].Cost = false, 0
	rows[5].Rejected, rows[5].Status = true, 403
	rows[6].Source = "log"
	rows[7].Tries = 2
	rows[8].Model = "other"
	probes := probes{rows: []Request{{At: previous.Add(4 * time.Hour), Model: "m", Agent: "a", Source: usage.SourceProbe}}}
	publish := func() {
		if err := x.publish(t.Context(), rows, now, clearDigest(), probes, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	publish()
	read := func(q Query) *Page {
		p, err := x.Read(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	plot := func(spec PlotSpec) *RequestPlot {
		p, err := x.ReadPlot(t.Context(), spec)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	q := Query{Period: usage.Today, Model: "M"}
	p := read(q)
	spec := p.PlotSpec(true, 0, now)
	h := plot(spec)
	if h.Unit != "day" || len(h.Bins) < 365 || len(h.Bins) > 371 || !h.Bins[0].At.Equal(start) || h.Bins[0].Calls != 1 {
		t.Fatal("calendar must run from Monday 52 weeks ago through today")
	}
	b := h.Bins[len(h.Bins)-2]
	if !b.At.Equal(previous) || b.KeyUse != (KeyUse{Calls: 3, Tokens: 100, Cost: .75}) || b.Unpriced != 1 || h.Bins[len(h.Bins)-1].Calls != 1 {
		t.Fatalf("bad previous day: %+v, today: %+v", b, h.Bins[len(h.Bins)-1])
	}
	trend := plot(p.PlotSpec(false, 0, now))
	q.Pick = b.Span
	picked := read(q)
	if picked.Total != 6 || picked.Selection != b.KeyUse || picked.PlotSpec(true, 0, now) != spec || picked.PlotSpec(false, 0, now) != trend.Spec {
		t.Fatalf("outside-period selection or plot shifted: %d, %+v", picked.Total, picked.Selection)
	}
	file := filepath.Join(t.TempDir(), "day.csv")
	if count, err := x.SaveCSV(t.Context(), q, file); err != nil || count != 6 {
		t.Fatal(count, err)
	}
	body, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(body), "other") {
		t.Fatal(err, "export outside selected day")
	}
	q.Offset = 100
	q.Since = now.Add(-time.Minute).UnixNano()
	if spec != (&Page{Revision: p.Revision, Query: q}).PlotSpec(true, 0, now) {
		t.Fatal("calendar depends on page or scope")
	}
	q = Query{Period: usage.All, Model: "m", Through: true}
	through := plot(read(q).PlotSpec(true, 0, now))
	if got := through.Bins[len(through.Bins)-2]; got.Calls != 2 || got.Tokens != 75 || got.Cost != .5 {
		t.Fatal(got)
	}
	for _, q := range []Query{{Period: usage.All}, {Period: usage.All, Through: true}, {Period: usage.Week, Model: "m"}, {Period: usage.Today, Outcome: "retried"}, {Period: usage.Today, Agent: "none"}, {Period: usage.All, Since: previous.Add(time.Second).UnixNano(), Before: today.Add(-time.Second).UnixNano()}} {
		p := read(q)
		tr := plot(p.PlotSpec(false, 0, now))
		var sum KeyUse
		for i, b := range tr.Bins {
			sum.Calls += b.Calls
			sum.Tokens += b.Tokens
			sum.Cost += b.Cost
			if i > 0 && b.From != tr.Bins[i-1].Until {
				t.Fatal("non-contiguous range")
			}
		}
		if sum != p.Selection {
			t.Fatal("trend mismatch", q, sum, p.Selection)
		}
	}
	year := now.Year() - 1
	historical := plot(p.PlotSpec(true, year, now))
	if historical.Bins[0].At.Year() != year || historical.Bins[0].At.YearDay() != 1 || historical.Bins[len(historical.Bins)-1].At.Format("01-02") != "12-31" {
		t.Fatal("calendar year lost its first or last days")
	}
	publish()
	if _, err := x.ReadPlot(t.Context(), spec); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("mixed two revisions", err)
	}
}

func TestCalendarDayBoundaries(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2024, time.December, 30, 17, 10, 0, 0, loc)
	p := &Page{Query: Query{Period: usage.All}}
	plot := RequestPlot{Spec: p.PlotSpec(true, 2024, day)}
	plot.prepare(p, loc)
	if len(plot.Bins) != 365 {
		t.Fatal("leap year to December 30", len(plot.Bins))
	}
	for _, tc := range []struct{ index, hours int }{{69, 23}, {307, 25}} {
		b := plot.Bins[tc.index]
		if time.Duration(b.Until-b.From) != time.Duration(tc.hours)*time.Hour {
			t.Fatal("wrong daylight saving boundary", b)
		}
		h := RequestPlot{Spec: PlotSpec{Bounds: b.Span}}
		h.prepare(&Page{Bucket: "hour"}, loc)
		if len(h.Bins) != tc.hours {
			t.Fatal("missing or duplicate hour", b.At, len(h.Bins))
		}
	}
}

func TestMagpieOwnShareAndCache(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	at := now.AddDate(0, 0, -1)
	var rows []usage.Row
	for i := 0; i < 7; i++ {
		r := usage.Row{Record: usage.Record{Time: at, Provider: "plain", Model: "mini", Agent: "codex", ProviderAccount: "sample@test.invalid", CallerKeyID: "device", Status: 200, Input: 17, Output: 3, CacheRead: 7}, Priced: true, Cost: .25}
		if i < 3 {
			r.Agent = "magpie-router/1"
		}
		if i == 0 {
			r.HandedOn = true
			r.Status = 503
		}
		if i == 1 {
			r.Priced = false
			r.Cost = 0
		}
		if i == 6 {
			r.Source = "log"
		}
		rows = append(rows, r)
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	custom, _ := usage.RangeOf(at.Format(time.DateOnly), at.Format(time.DateOnly))
	for _, period := range []usage.Period{usage.All, custom, "last:48h"} {
		p, err := x.Read(t.Context(), Query{Period: period})
		if err != nil {
			t.Fatal(err)
		}
		for _, pg := range []*Page{p, p.Through} {
			for _, groups := range [][]Group{pg.ModelsAt, pg.Accounts, pg.Callers} {
				if len(groups) != 1 || groups[0].Own != (usage.OwnShare{Calls: 2, Tokens: 60, Cost: .5}) {
					t.Fatalf("%v: wrong own share: %+v", period, groups)
				}
			}
			if !pg.ModelsAt[0].LowHit || !pg.Accounts[0].LowHit || pg.Callers[0].LowHit {
				t.Fatalf("%v: wrong cache scope", period)
			}
		}
	}
	decisions := []provider.Provider{
		{ID: "classifier", Name: "classifier", Decide: "https://example.test/v1", Key: "testing"},
		{ID: "router", Name: "OpenRouter", Chat: "https://openrouter.ai/api/v1", Decide: "https://openrouter.ai/api/v1", Key: "testing"},
	}
	for _, v := range decisions {
		if err := provider.Save(v); err != nil {
			t.Fatal(err)
		}
	}
	base := Metrics{Calls: 5, HasCache: true, Read: 1, HitRate: .49}
	models := []Group{
		{ID: "chat", Provider: "plain", Metrics: base},
		{ID: "any", Provider: "classifier", Metrics: base},
		{ID: provider.OpenRouterJev, Provider: "router", Metrics: base},
		{ID: "chat", Provider: "router", Metrics: base},
	}
	for i := range 4 {
		other := models[0]
		switch i {
		case 0:
			other.Calls = 4
		case 1:
			other.HitRate = .5
		case 2:
			other.Read = 0
		case 3:
			other.HasCache = false
		}
		models = append(models, other)
	}
	accounts := slices.Clone(models[:4])
	markLowHit(&Page{ModelsAt: models, Accounts: accounts})
	for i, g := range models {
		if g.LowHit != (i == 0 || i == 3) {
			t.Errorf("model %d: unexpected low hit %v", i, g.LowHit)
		}
	}
	if accounts[1].LowHit || !accounts[2].LowHit {
		t.Fatal("only a dedicated decision API exempts the account")
	}
}
