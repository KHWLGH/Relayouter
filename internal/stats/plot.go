package stats

import (
	"context"
	"database/sql"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// Span is an exact, half-open interval in the ledger. The list and CSV use
// nanoseconds so a request on the next boundary never leaks into a pick.
type Span struct{ From, Until int64 }

func (s Span) Active() bool { return s.Until > s.From }

type PlotSpec struct {
	Query    Query
	Revision int64
	Bounds   Span
	Calendar bool
	Year     int
	Split    string
}

type Bin struct {
	Span
	KeyUse
	Unpriced                 int
	Timed, Measured          int
	TTFT, UpBytes, DownBytes int64
	TPS                      float64
	At                       time.Time
}

type RequestPlot struct {
	Spec      PlotSpec
	Unit      string
	Bins      []Bin
	FirstYear int
	Series    []PlotSeries
	Total     Bin
}

// The calendar follows the filters across periods. Both charts ignore
// pagination and the table's temporary selection.
func (p *Page) PlotSpec(calendar bool, year int, now time.Time) PlotSpec {
	q := p.Query
	q.Pick, q.Offset, q.Rank = Span{}, 0, RankPick{}
	spec := PlotSpec{Revision: p.Revision, Query: q, Bounds: Span{p.From, p.Until}}
	if !calendar {
		return spec
	}
	spec.Calendar = true
	spec.Query.Period = usage.All
	spec.Query.Since, spec.Query.Before = 0, 0
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	from := today.AddDate(0, 0, -(int(today.Weekday())+6)%7-7*(usage.HeatmapWeeks-1))
	until := today.AddDate(0, 0, 1)
	if year >= 1678 && year <= today.Year() {
		spec.Year = year
		from = time.Date(year, 1, 1, 0, 0, 0, 0, now.Location())
		if year < today.Year() {
			until = from.AddDate(1, 0, 0)
		}
	}
	spec.Bounds = Span{from.UnixNano(), until.UnixNano()}
	return spec
}

// Align buckets using civil dates. During a daylight saving change a day
// can have 23 or 25 hours, and the two repeated hours need distinct spans.
func (plot *RequestPlot) prepare(p *Page, loc *time.Location) {
	spec, q := plot.Spec, plot.Spec.Query
	from, until := spec.Bounds.From, spec.Bounds.Until
	if !spec.Bounds.Active() {
		if len(p.Series) == 0 {
			return
		}
		from = p.Series[0].At.UnixNano()
		now := p.Updated.In(loc)
		until = time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc).UnixNano()
	}
	if q.Since != 0 {
		from = max(from, q.Since)
	}
	if q.Before != 0 {
		until = min(until, q.Before)
	}
	start, end := time.Unix(0, from).In(loc), time.Unix(0, until).In(loc)
	at := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	plot.Unit = "day"
	if !spec.Calendar {
		switch {
		case p.Bucket == "hour" || (q.Since != 0 || q.Before != 0) && end.Sub(wallHour(start)) <= 48*time.Hour:
			plot.Unit, at = "hour", wallHour(start)
		case at.AddDate(0, 0, 60).Before(end):
			plot.Unit = "week"
			at = at.AddDate(0, 0, -(int(at.Weekday())+6)%7)
		}
	}
	for at.Before(end) {
		next := at.AddDate(0, 0, 1)
		switch plot.Unit {
		case "hour":
			next = at.Add(time.Hour)
		case "week":
			next = at.AddDate(0, 0, 7)
		}
		span := Span{max(from, at.UnixNano()), min(until, next.UnixNano())}
		if span.Active() {
			plot.Bins = append(plot.Bins, Bin{Span: span, At: at})
		}
		at = next
	}
}

// ReadPlot only runs when a reader opens a chart. Reuse the published
// series for a whole period, and let SQLite group other filters in the
// same read transaction as the summary. As with Read, the result and
// its slices and maps are immutable.
func (x *Index) ReadPlot(ctx context.Context, spec PlotSpec) (*RequestPlot, error) {
	if spec.Query.Label != "" && spec.Query.labelMembers == "" {
		if err := spec.Query.resolveLabel(); err != nil {
			return nil, err
		}
	}
	tx, err := x.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var revision int64
	if err := tx.QueryRowContext(ctx, "SELECT generation FROM revision WHERE id=1").Scan(&revision); err != nil {
		return nil, err
	}
	if revision != spec.Revision {
		return nil, sql.ErrNoRows
	}
	q := spec.Query
	p, err := x.summary(ctx, tx, revision, q.Period)
	if err != nil {
		return nil, err
	}
	// Validate the publication and current clear settings even on a hit.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if hit := x.cachedPlot(spec, p); hit != nil {
		return hit, nil
	}
	zone := usage.Zone("")
	plot := &RequestPlot{Spec: spec}
	plot.prepare(p, zone)
	if len(plot.Bins) == 0 {
		return plot, nil
	}
	if spec.Calendar {
		var first sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT min(day) FROM daily").Scan(&first); err != nil {
			return nil, err
		}
		if at, err := time.Parse(time.DateOnly, first.String); err == nil {
			plot.FirstYear = at.Year()
		}
	} else {
		whole := p
		if q.Through {
			whole = p.Through
		}
		if spec.Split == "" && whole != nil && q == (Query{Period: q.Period, Through: q.Through}) && spec.Bounds == (Span{p.From, p.Until}) && plot.filledFrom(whole.Series) {
			plot.Total = metricsBin(whole.Sum)
			return plot, nil
		}
	}
	if err := plot.collect(ctx, tx, p, zone); err != nil {
		return nil, err
	}
	if !p.Current() {
		return nil, sql.ErrNoRows
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	x.rememberPlot(plot, p)
	return plot, nil
}

func (plot *RequestPlot) filledFrom(points []Point) bool {
	if len(points) != len(plot.Bins) {
		return false
	}
	for i, pt := range points {
		if !pt.At.Equal(plot.Bins[i].At) {
			return false
		}
	}
	for i, pt := range points {
		plot.Bins[i].KeyUse = KeyUse{Calls: pt.Calls, Tokens: pt.Tokens, Cost: pt.Cost}
		plot.Bins[i].Unpriced = pt.Unpriced
		plot.Bins[i].TTFT, plot.Bins[i].Timed = pt.TTFT, pt.Timed
		plot.Bins[i].TPS, plot.Bins[i].Measured = pt.TPS, pt.Measured
		plot.Bins[i].UpBytes, plot.Bins[i].DownBytes = pt.UpBytes, pt.DownBytes
	}
	return true
}
