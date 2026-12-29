package stats

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

func TestCustomReportMatchesFacts(t *testing.T) {
	x := testIndex(t)
	now := time.Now().In(usage.Zone(""))
	start := time.Date(now.Year(), now.Month(), now.Day()-71, 8, 13, 0, 0, now.Location())
	var rows []usage.Row
	for i := 0; i < 420; i++ {
		record := usage.Record{
			Time:     start.Add(time.Duration(i*7-1) * time.Minute),
			Provider: "foo", Model: "Model-A", Agent: "codex", Status: 200, Input: 20, Output: 7, CacheRead: 12, CacheWrite: 4, CacheWrite1h: 3,
			ProviderAccount: "Test@Example.com", ProviderKeyID: "secret-upstream", CallerKeyID: "secret-caller", TTFT: 32, Reasoning: 3,
		}
		r := usage.Row{Record: record, Cost: .125, Priced: true}
		switch i % 11 {
		case 0:
			r.Tries = 2
		case 1:
			r.Source = "log"
			r.Agent = "claude"
		case 2:
			r.Record.Source = usage.SourceReported
			r.Source = usage.SourceReported
		case 3:
			r.Status = 503
			r.HandedOn = true
		case 4:
			r.Status = 429
		case 5:
			r.Status = usage.StatusCanceled
			r.ErrType = usage.CanceledErrType
		case 6:
			r.Computer = "other"
		case 7:
			r.Priced = false
			r.Cost = 0
			r.Model = "Model-B"
		case 8:
			r.Provider = "bar"
			r.CacheUnknown = true
			r.CacheRead = 0
			r.CacheWrite = 0
			r.CacheWrite1h = 0
		case 9:
			r.Rejected = true
			r.Status = 403
		}
		rows = append(rows, r)
	}
	extra := probes{rows: []Request{{At: start.Add(8 * time.Hour), Source: usage.SourceProbe, Kind: "provider_test"}}}
	publish := func() {
		t.Helper()
		if err := x.publish(t.Context(), rows, now, clearDigest(), extra, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	publish()
	read := func(q Query) *Page {
		t.Helper()
		p, err := x.Read(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	span := func(from, to time.Time) usage.Period {
		t.Helper()
		const layout = "2006-01-02T15:04"
		p, ok := usage.RangeOf(from.Format(layout), to.Format(layout))
		if !ok {
			t.Fatal("invalid test interval")
		}
		return p
	}
	check := func(period usage.Period) {
		t.Helper()
		p := read(Query{Period: period})
		if p.Through == nil {
			t.Fatal("missing gateway report")
		}
		for _, b := range []*Page{p, p.Through} {
			q := Query{Period: usage.All, Since: p.From, Before: p.Until, Through: b == p.Through}
			want := read(q)
			if b.Total != want.Total || b.Selection != want.Selection || len(b.Rows) != len(want.Rows) {
				t.Fatalf("%s through=%t: totals %v/%v, entries %d/%d", period, q.Through, b.Selection, want.Selection, b.Total, want.Total)
			}
			for i, r := range b.Rows {
				other := want.Rows[i]
				if !r.At.Equal(other.At) || r.Agent != other.Agent || r.Status != other.Status {
					t.Fatalf("%s through=%t different order at %d", period, q.Through, i)
				}
			}
			var sum, calls int
			for _, pt := range b.Series {
				sum += pt.Tokens
				calls += pt.Calls
			}
			if sum != b.Sum.Tokens || calls != b.Sum.Calls {
				t.Fatalf("%s: chart has %d/%d tokens, %d/%d requests", period, sum, b.Sum.Tokens, calls, b.Sum.Calls)
			}
			if b.Total > 0 && len(b.Accounts) == 0 {
				t.Fatal("lost account breakdown")
			}
			if q.Through {
				scoped := read(Query{Period: period, Through: true})
				if scoped.Total != b.Total || scoped.Selection != b.Selection || !slices.Equal(scoped.Rows, b.Rows) {
					t.Fatal("source switch used the wrong first page")
				}
			}
		}
	}
	for _, d := range []time.Duration{9 * time.Minute, 62 * time.Minute, 14 * time.Hour, 48 * time.Hour, 49 * time.Hour, 71 * 24 * time.Hour} {
		check(span(start, start.Add(d)))
	}
	all := allRows(t, x, Query{})
	for _, tc := range []struct {
		q    Query
		keep func(usage.Row) bool
	}{
		{Query{Outcome: "failed"}, func(r usage.Row) bool { return r.FailedTry() }},
		{Query{Outcome: "retried"}, func(r usage.Row) bool { return r.RetriedRequest() }},
		{Query{Computer: usage.OtherComputers}, func(r usage.Row) bool { return r.Computer != "" }},
		{Query{Computer: SessionID("computer", "other")}, func(r usage.Row) bool { return r.Computer == "other" }},
		{Query{Computer: SessionID("computer", "absent")}, func(r usage.Row) bool { return false }},
		{Query{Source: usage.SourceGateway, Computer: usage.ThisComputer}, func(r usage.Row) bool { return usage.SourceOf(r) == usage.SourceGateway && r.Computer == "" }},
		{Query{Through: true}, func(r usage.Row) bool { return through(usage.SourceOf(r)) }},
		{Query{Account: AccountID("foo", "test@example.com"), Provider: "foo", Caller: SessionID("caller", "secret-caller"), UpstreamKey: SessionID("provider", "secret-upstream")}, func(r usage.Row) bool { return r.Provider == "foo" }},
		{Query{Model: "MODEL-A\nmodel-b", Agent: "claude\ncodex", Provider: "foo\nbar"}, func(r usage.Row) bool { return true }},
	} {
		count := 0
		for _, r := range rows {
			if tc.keep(r) {
				count++
			}
		}
		got := allRows(t, x, tc.q)
		if got.Total != count {
			t.Errorf("query %+v returned %d of %d", tc.q, got.Total, count)
		}
	}
	if all.Diagnostic != 1 || len(all.Callers) != 1 || len(all.ModelsAt) != 3 || all.Through.Sum.Retried == 0 {
		t.Fatal("incomplete breakdown")
	}
	period := span(start, start.Add(71*24*time.Hour))
	before := read(Query{Period: period})
	rows[17].Input += 300
	publish()
	after := read(Query{Period: period})
	if after.Revision == before.Revision || after.Sum.Input-before.Sum.Input != 300 {
		t.Fatal("a corrected old request was not reaggregated")
	}
}

func TestReportClockAndDaylightSaving(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		day   time.Time
		hours int
	}{
		{time.Date(2026, 3, 8, 0, 0, 0, 0, loc), 23},
		{time.Date(2026, 11, 1, 0, 0, 0, 0, loc), 25},
	} {
		p := &Page{Query: Query{Period: usage.Today}}
		r := newReport(p, tc.day.Add(4*time.Hour))
		for i := tc.hours - 1; i >= 0; i-- {
			entry := Request{At: tc.day.Add(time.Duration(i)*time.Hour + 32*time.Minute), Source: usage.SourceGateway, Input: i + 1}
			r.add(&entry, groupOf(&entry))
		}
		r.finish()
		if len(p.Series) != tc.hours || p.Bucket != "hour" {
			t.Fatalf("%v: got %d hours", tc.day, len(p.Series))
		}
		for i, pt := range p.Series {
			if pt.Input != i+1 {
				t.Fatalf("%v at hour %d: %d", tc.day, i, pt.Input)
			}
		}
	}
	now := time.Date(2026, 12, 28, 17, 15, 0, 0, loc)
	for _, tc := range []struct {
		period usage.Period
		bucket string
		n      int
	}{
		{"last:24h", "hour", 25}, {"last:48h", "hour", 49}, {"last:49h", "day", 3},
		{"2026-12-27T09:30..2026-12-28T15:00", "hour", 30}, {"2026-12-27..2026-12-28", "day", 2},
		{"2026-10-01..2026-12-28", "week", 14},
	} {
		page := &Page{Query: Query{Period: tc.period}}
		newReport(page, now).finish()
		if len(page.Series) != tc.n || page.Bucket != tc.bucket {
			t.Fatalf("%s %s/%d", tc.period, page.Bucket, len(page.Series))
		}
	}
	at := time.Now().Truncate(time.Minute)
	p := &Page{Query: Query{Period: "last:24h"}, From: at.Add(-24*time.Hour - time.Nanosecond).UnixNano()}
	if !p.rollingExpired() {
		t.Fatal("window from the previous minute is still cached")
	}
}

func TestReportAccounting(t *testing.T) {
	p := &Page{Query: Query{Period: usage.All}}
	now := time.Now()
	r := newReport(p, now)
	for _, entry := range []Request{
		{Source: usage.SourceGateway, Input: 20, Read: 80, Write: 20, Output: 15, Attempt: 2, TTFT: 350, Priced: true, Cost: 1.25},
		{Source: usage.SourceReported, Provider: "kiro", Input: 100, Output: 7, TTFT: 150},
		{Source: usage.SourceGateway, Status: "转交", Output: 5, Priced: true, Cost: .05},
		{Source: usage.SourceGateway, Status: "限流"},
		{Source: "rejected", Input: 500},
		{Source: usage.SourceGateway, Status: "取消"},
	} {
		entry.At = now
		r.add(&entry, groupOf(&entry))
	}
	r.finish()
	m := p.Sum
	if p.Total != 6 || m.Calls != 4 || m.Errors != 1 || m.Canceled != 1 || m.Retried != 1 || m.Unpriced != 1 || m.Tokens != 247 || m.TTFT != 250 || !m.HasCache || math.Abs(m.HitRate-2./3) > .00001 || math.Abs(m.Cost-1.3) > .00001 {
		t.Fatalf("inconsistent gateway totals %+v", m)
	}
}
