package stats

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// RankPick is a temporary row filter. Empty ID is significant for requests
// without a gateway key, so By determines whether the selection is active.
type RankPick struct {
	By, ID, Provider string
}

type PlotSeries struct {
	Key    RankPick
	Total  Bin
	Points map[int]Bin
}

func rankColumn(by string) string {
	switch by {
	case "model", "modelAt":
		return "model"
	case "provider", "agent":
		return by
	case "callerKey":
		return "caller"
	}
	return ""
}

func (k groupKey) rank(by string) RankPick {
	p := RankPick{By: by}
	switch by {
	case "model", "modelAt":
		p.ID = k.Model
		if by == "modelAt" {
			p.Provider = k.Provider
		}
	case "agent":
		p.ID = k.Agent
	case "provider":
		p.ID = k.Provider
	case "callerKey":
		p.ID = k.Caller
	}
	return p
}

func metricsBin(m Metrics) Bin {
	return Bin{KeyUse: KeyUse{Calls: m.Calls, Tokens: m.Tokens, Cost: m.Cost}, Unpriced: m.Unpriced,
		TTFT: m.TTFT, Timed: m.Timed, TPS: m.TPS, Measured: m.Measured, UpBytes: m.UpBytes, DownBytes: m.DownBytes}
}

// Wait times accumulate as sums until the final division. Speeds accumulate
// as observations. This also keeps a missing sample distinct from a zero.
type plotSum struct {
	Bin
	speeds rateCounts
}

func (s *plotSum) add(v *plotSum) {
	s.Calls += v.Calls
	s.Tokens += v.Tokens
	s.Cost += v.Cost
	s.Unpriced += v.Unpriced
	s.Timed += v.Timed
	s.TTFT += v.TTFT
	s.UpBytes += v.UpBytes
	s.DownBytes += v.DownBytes
	s.speeds.merge(v.speeds)
}

func (s *plotSum) finish() Bin {
	b := s.Bin
	if b.Timed > 0 {
		b.TTFT /= int64(b.Timed)
	}
	b.TPS, b.Measured = s.speeds.median(), s.speeds.Count
	return b
}

type seriesSum struct {
	total  plotSum
	points map[int]*plotSum
}

func (plot *RequestPlot) collect(ctx context.Context, tx *sql.Tx, p *Page, zone *time.Location) error {
	split := plot.Spec.Split
	if split != "" && rankColumn(split) == "" {
		return errors.New("未知的趋势维度")
	}
	groups := map[RankPick]*seriesSum{}
	var total plotSum
	bins := make([]plotSum, len(plot.Bins))
	for i, b := range plot.Bins {
		bins[i].Bin = b
	}
	add := func(at int64, key RankPick, value *plotSum) {
		i := sort.Search(len(bins), func(i int) bool { return bins[i].Until > at })
		if i >= len(bins) || at < bins[i].From {
			return
		}
		total.add(value)
		bins[i].add(value)
		if split == "" {
			return
		}
		g := groups[key]
		if g == nil {
			g = &seriesSum{points: map[int]*plotSum{}}
			groups[key] = g
		}
		g.total.add(value)
		if g.points[i] == nil {
			g.points[i] = &plotSum{Bin: plot.Bins[i]}
		}
		g.points[i].add(value)
	}
	q := plot.Spec.Query
	from := time.Unix(0, bins[0].From).In(zone)
	until := time.Unix(0, bins[len(bins)-1].Until).In(zone)
	// The fast path reads complete hours. More specific filters and cut
	// hours use the same SQL predicates as the request list and export.
	if q.canReadHours() && from.Equal(wallHour(from)) && until.Equal(wallHour(until)) {
		matches := q.hourMatcher()
		err := visitHours(ctx, tx, from, until, func(h *hourSum) {
			if !matches(h.Group) {
				return
			}
			a := &h.Sum
			v := plotSum{Bin: Bin{KeyUse: KeyUse{Calls: a.Calls, Tokens: a.AllTokens(), Cost: a.Cost}, Unpriced: a.Unpriced,
				TTFT: a.TTFT, Timed: a.Timed, UpBytes: a.UpBytes, DownBytes: a.DownBytes}, speeds: a.Measured}
			add(h.Last, h.Group.rank(split), &v)
		})
		if err != nil {
			return err
		}
	} else if err := plot.collectFacts(ctx, tx, p, add); err != nil {
		return err
	}
	plot.Total = total.finish()
	for i := range bins {
		plot.Bins[i] = bins[i].finish()
	}
	for k, g := range groups {
		series := PlotSeries{Key: k, Total: g.total.finish(), Points: make(map[int]Bin, len(g.points))}
		for i, s := range g.points {
			series.Points[i] = s.finish()
		}
		plot.Series = append(plot.Series, series)
	}
	return nil
}

func (q Query) canReadHours() bool {
	q.Model, q.Provider, q.Agent, q.Answer, q.Source, q.Account, q.Caller, q.Purpose = "", "", "", "", "", "", "", ""
	q.Through, q.Since, q.Before = false, 0, 0
	return q.Overview()
}

func (q Query) hourMatcher() func(groupKey) bool {
	picker := func(values string) func(string) bool {
		if values == "" {
			return func(string) bool { return true }
		}
		picks := map[string]bool{}
		for _, v := range strings.Split(values, usage.PickSep) {
			picks[v] = true
		}
		return func(id string) bool { return picks[id] }
	}
	model, agent, provider := picker(strings.ToLower(q.Model)), picker(q.Agent), picker(q.Provider)
	answer := strings.ToLower(q.Answer)
	return func(k groupKey) bool {
		if !through(k.Source) && (q.Through || k.Source != usage.SourceSession) {
			return false
		}
		if q.Caller == usage.NoCallerKey && k.Caller != "" || q.Caller != "" && q.Caller != usage.NoCallerKey && q.Caller != k.Caller {
			return false
		}
		target := k.Answer
		if target == "" {
			target = k.Model
		}
		return model(k.Model) && provider(k.Provider) && agent(k.Agent) &&
			(q.Account == "" || q.Account == k.Account) && (answer == "" || answer == target) &&
			(q.Purpose == "" || q.Purpose == k.Purpose) && (q.Source == "" || q.Source == k.Source)
	}
}

func (plot *RequestPlot) collectFacts(ctx context.Context, tx *sql.Tx, p *Page, add func(int64, RankPick, *plotSum)) error {
	q := plot.Spec.Query
	q.Pick = Span{plot.Bins[0].From, plot.Bins[len(plot.Bins)-1].Until}
	where, args := q.condition(p)
	split := plot.Spec.Split
	column, provider := rankColumn(split), "''"
	if column == "" {
		column = "''"
	}
	if split == "modelAt" {
		provider = "provider"
	}
	rows, err := tx.QueryContext(ctx, `SELECT ts,outcome!='attempt',tokens,coalesce(usd,0),unpriced,ttft,tps,
	up_bytes,down_bytes,`+column+","+provider+" FROM facts"+where+" AND tokens IS NOT NULL", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var at int64
		var speed float64
		var v plotSum
		key := RankPick{By: split}
		if err := rows.Scan(&at, &v.Calls, &v.Tokens, &v.Cost, &v.Unpriced, &v.TTFT, &speed, &v.UpBytes, &v.DownBytes, &key.ID, &key.Provider); err != nil {
			return err
		}
		if v.TTFT > 0 {
			v.Timed = 1
		}
		v.speeds.add(speed)
		add(at, key, &v)
	}
	return rows.Err()
}
