package stats

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Account identifiers are opaque in both the snapshot and the request
// index. Resolve display names against the current cards only in the UI.
func AccountID(provider, user string) string {
	return SessionID("account:"+provider, strings.ToLower(strings.TrimSpace(user)))
}

func through(source string) bool {
	return source == usage.SourceGateway || source == usage.SourceReported
}

type aggregate struct {
	usage.Totals
	Measured, Estimated rateCounts
	last                time.Time
	own                 *aggregate
	latencies           []int64
	recent              []int
}

func (r *Request) cacheKnown() bool {
	return !r.CacheUnknown && (r.Read+r.Write > 0 || !usage.CountsNoCache(r.Provider))
}

func (a *aggregate) add(r *Request) {
	if a.last.IsZero() {
		a.last = r.At
	}
	if r.Status != "转交" {
		a.Calls++
		switch r.Status {
		case "失败", "限流":
			a.Errors++
			if r.Reason == usage.LoopErrType {
				a.Loops++
			}
		case "取消":
			a.Canceled++
		default:
			if r.Attempt > 1 {
				a.Retried++
			}
		}
	}
	if r.timed() {
		a.Timed++
		a.TTFT += r.TTFT
	}
	a.Measured.add(r.TPS)
	a.Estimated.add(r.FloorTPS)
	a.Input += r.Input
	a.UpBytes += int64(r.UpBytes)
	a.DownBytes += int64(r.DownBytes)
	a.Output += r.Output
	a.CacheRead += r.Read
	a.CacheWrite += r.Write
	a.CacheWrite1h += r.WriteHour
	if !r.cacheKnown() {
		a.CacheUnknown += r.Input + r.Read + r.Write
	}
	a.Reasoning += r.Reasoning
	if r.Priced {
		a.Cost += r.Cost
	} else if r.Input+r.Output > 0 || r.Billable {
		a.Unpriced++
	}
	if r.Credits != nil {
		a.Credited++
		a.Credits += *r.Credits
	}
}

func (a *aggregate) merge(b *aggregate) {
	a.Plus(b.Totals)
	a.Measured.merge(b.Measured)
	a.Estimated.merge(b.Estimated)
}

func (a *aggregate) metrics() Metrics {
	m := metrics(a.Totals)
	m.P95 = p95(a.latencies)
	m.TPS, m.Measured = a.Measured.median(), a.Measured.Count
	m.FloorTPS, m.Estimated = a.Estimated.median(), a.Estimated.Count
	return m
}

func (a *aggregate) point(at time.Time) Point {
	hit, known := a.HitRate()
	return Point{At: at, Calls: a.Calls, Tokens: a.AllTokens(), Cost: a.Cost, Unpriced: a.Unpriced, HitRate: hit, HasCache: known, TTFT: a.MeanTTFT(),
		TPS: a.Measured.median(), Measured: a.Measured.Count, Timed: a.Timed, UpBytes: a.UpBytes, DownBytes: a.DownBytes,
		Input: a.Input, Output: a.Output, Read: a.CacheRead, Write: a.CacheWrite, Reasoning: a.Reasoning}
}

type dimension struct{ id, provider, answer string }
type rollup map[dimension]*aggregate

func (g rollup) get(key dimension) *aggregate {
	a := g[key]
	if a == nil {
		a = &aggregate{}
		g[key] = a
	}
	return a
}

func (g rollup) groups() []Group {
	out := make([]Group, 0, len(g))
	for key, a := range g {
		entry := Group{ID: key.id, Provider: key.provider, Answer: key.answer, Last: a.last, Metrics: a.metrics(), Recent: a.recent}
		if self := a.own; self != nil {
			entry.Own = usage.OwnShare{Calls: self.Calls, Tokens: self.Input + self.Output, Cost: self.Cost}
		}
		out = append(out, entry)
	}
	slices.SortFunc(out, func(a, b Group) int {
		return cmp.Or(cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(b.Calls, a.Calls), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Answer, b.Answer))
	})
	return out
}

type report struct {
	page                                                   *Page
	now, first                                             time.Time
	total                                                  aggregate
	accounts, callers, modelsAt, agents, providers, models rollup
	buckets                                                map[time.Time]*aggregate
	hourly                                                 bool
	purposes                                               map[string]bool
	byMagpie                                               map[string]bool
}

func newReport(page *Page, now time.Time) *report {
	period := page.Query.Period
	hourly := period == usage.Today || period.Last() > 0 && period.Last() <= 48*time.Hour
	if period.IsRange() {
		start, end := period.Since(now), period.Until(now)
		hourly = start.Format(time.DateOnly) == end.Add(-time.Nanosecond).Format(time.DateOnly)
		if strings.Contains(string(period), "T") {
			hourly = end.Sub(wallHour(start)) <= 48*time.Hour
		}
	}
	return &report{page: page, now: now, hourly: hourly, accounts: rollup{}, callers: rollup{}, modelsAt: rollup{}, agents: rollup{}, providers: rollup{}, models: rollup{}, buckets: map[time.Time]*aggregate{}, purposes: map[string]bool{}, byMagpie: map[string]bool{}}
}

func wallHour(t time.Time) time.Time {
	return t.Add(-time.Duration(t.Minute())*time.Minute - time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()))
}

func (b *report) slot(t time.Time) time.Time {
	t = t.In(b.now.Location())
	if b.hourly {
		return wallHour(t)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// Rows arrive newest first, so each group's first row tells its latest use.
func (b *report) add(r *Request, k groupKey) {
	if len(b.page.Rows) < PageSize {
		b.page.Rows = append(b.page.Rows, *r)
	}
	b.accumulate(k, r.At, 1, func(a *aggregate) { a.add(r) })
	if through(k.Source) || k.Source == usage.SourceSession {
		b.performance(r)
	}
}

// Every dimension sees the same operation, whether it is one request or
// an hour of requests with identical dimensions.
func (b *report) accumulate(k groupKey, at time.Time, count int, add func(*aggregate)) {
	b.page.Total += count
	b.purposes[k.Purpose] = true
	if !through(k.Source) && k.Source != usage.SourceSession {
		if k.Source != "rejected" {
			b.page.Diagnostic += count
		}
		return
	}
	b.first = at
	t := b.slot(at)
	if b.buckets[t] == nil {
		b.buckets[t] = &aggregate{}
	}
	add(b.buckets[t])
	// Hourly bins already separate each agent. Keep Magpie's own share
	// inside each total and count a retry handoff only for its tokens/cost.
	self, known := b.byMagpie[k.Agent]
	if !known {
		self = usage.Record{Agent: k.Agent}.ByMagpie()
		b.byMagpie[k.Agent] = self
	}
	share := func(a *aggregate) {
		add(a)
		if self {
			if a.own == nil {
				a.own = &aggregate{}
			}
			add(a.own)
		}
	}
	share(b.modelsAt.get(dimension{id: k.Model, provider: k.Provider, answer: k.Answer}))
	if k.Account != "" {
		share(b.accounts.get(dimension{id: k.Account, provider: k.Provider}))
	}
	if k.Caller != "" {
		share(b.callers.get(dimension{id: k.Caller}))
	}
	add(&b.total)
	add(b.models.get(dimension{id: k.Model}))
	add(b.agents.get(dimension{id: k.Agent}))
	add(b.providers.get(dimension{id: k.Provider}))
}

// Very short requests sent to a decision API are normally uncached.
// Resolve their provider once, on the worker, instead of during painting.
func markLowHit(page *Page) {
	var decisions map[string]provider.Provider
	check := func(list []Group, models bool) {
		for j := range list {
			g := &list[j]
			if !g.HasCache || g.Read == 0 || g.HitRate >= .5 || g.Calls < 5 {
				continue
			}
			if decisions == nil {
				decisions = map[string]provider.Provider{}
				for _, p := range provider.All() {
					if p.Decides() {
						decisions[p.ID] = p
					}
				}
			}
			p := decisions[g.Provider]
			g.LowHit = !p.DecideOnly() && (!models || !p.DecidesModel(g.ID))
		}
	}
	check(page.ModelsAt, true)
	check(page.Accounts, false)
	if page.Through != nil {
		check(page.Through.ModelsAt, true)
		check(page.Through.Accounts, false)
	}
}

func (b *report) finish() {
	p := b.page
	p.Accounts, p.Callers, p.ModelsAt = b.accounts.groups(), b.callers.groups(), b.modelsAt.groups()
	// An unreported routing choice and a known choice can share the same
	// requested name. Both rows must lead to exactly their own requests.
	routed := make(map[dimension]bool)
	for k := range b.modelsAt {
		if k.answer != "" {
			k.answer = ""
			routed[k] = true
		}
	}
	for i, g := range p.ModelsAt {
		if routed[dimension{id: g.ID, provider: g.Provider, answer: g.Answer}] {
			p.ModelsAt[i].Answer = g.ID
		}
	}
	p.Agents, p.Providers, p.Models = b.agents.groups(), b.providers.groups(), b.models.groups()
	p.Sum = b.total.metrics()
	p.Selection = KeyUse{Calls: p.Sum.Calls, Tokens: p.Sum.Tokens, Cost: p.Sum.Cost}
	for key := range b.purposes {
		p.Purposes = append(p.Purposes, key)
	}
	slices.Sort(p.Purposes)
	bucket, start, end := b.calendar()
	p.Bucket, p.Series = bucket, nil
	for at := start; at.Before(end); {
		var x aggregate
		days := 1
		if bucket == "week" {
			days = 7
		}
		for j := 0; j < days; j++ {
			stamp := at
			if j > 0 {
				stamp = at.AddDate(0, 0, j)
			}
			if a := b.buckets[stamp]; a != nil {
				x.merge(a)
			}
		}
		p.Series = append(p.Series, x.point(at))
		if bucket == "hour" {
			at = at.Add(time.Hour)
		} else {
			at = at.AddDate(0, 0, days)
		}
	}
}

// Use a single accounting clock for both the SQL bounds and the chart.
// Magpie's LedgerSeries takes a second clock reading, which can cross
// into the next hour or day while an older ledger is being published.
func (b *report) calendar() (string, time.Time, time.Time) {
	period := b.page.Query.Period
	start, end := period.Since(b.now), period.Until(b.now)
	if b.hourly {
		if period.Last() > 0 {
			end = wallHour(b.now).Add(time.Hour)
		}
		return "hour", wallHour(start), end
	}
	if period == usage.All {
		start = b.first
		if start.IsZero() {
			start = b.now
		}
		end = b.slot(b.now).AddDate(0, 0, 1)
	} else if period.Last() > 0 {
		end = b.slot(b.now).AddDate(0, 0, 1)
	}
	start = b.slot(start)
	if start.AddDate(0, 0, 60).Before(end) {
		return "week", start.AddDate(0, 0, -((int(start.Weekday()) + 6) % 7)), end
	}
	return "day", start, end
}

// Custom calendar spans and rolling windows share the published revision
// with the four presets. Only the selected part of the index is decoded.
func (x *Index) rangeSummary(ctx context.Context, tx *sql.Tx, generation int64, period usage.Period) (*Page, error) {
	base, err := x.summary(ctx, tx, generation, usage.All)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(usage.Zone(""))
	newPage := func() *Page {
		return &Page{Version: projectionVersion, Clears: base.Clears, Revision: generation, Query: Query{Period: period},
			Updated: base.Updated, From: period.Since(now).UnixNano(), Until: period.Until(now).UnixNano()}
	}
	all, gw := newReport(newPage(), now), newReport(newPage(), now)
	p := all.page
	p.SessionAgents = base.SessionAgents
	if err := readHours(ctx, tx, all, gw); err != nil {
		return nil, err
	}
	for _, b := range []*report{all, gw} {
		b.finish()
		where, args := (Query{Through: b == gw}).condition(p)
		b.page.Rows, err = readRows(ctx, tx, where, args, 0, b.page.Total)
		if err != nil {
			return nil, err
		}
	}
	p.Through = gw.page
	markLowHit(p)
	if !p.Current() {
		return nil, sql.ErrNoRows
	}
	x.remember(generation, p.Query, p)
	return p, nil
}

// A one-minute rolling cache lives independently of the immutable ledger.
func (p *Page) rollingExpired() bool {
	// An open period's per-day rate changes even without a new call.
	if !p.toolsAt.IsZero() && time.Since(p.toolsAt) >= time.Minute {
		return true
	}
	d := p.Query.Period.Last()
	if d <= 0 {
		return false
	}
	at := time.Unix(0, p.From).Add(d)
	now := time.Now()
	return at.After(now) || !at.Truncate(time.Minute).Equal(now.Truncate(time.Minute))
}
