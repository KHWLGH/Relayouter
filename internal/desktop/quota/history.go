package quota

import (
	"cmp"
	"context"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type quotaAccount struct{ provider, user string }

type QuotaArchive map[quotaAccount]*quotaReadings

type quotaReadings struct {
	provider.QuotaHistory
	lines map[string]*recordedWindow
}

type recordedWindow struct {
	points   []provider.QuotaPoint
	cycles   []curveRange // oldest first
	duration time.Duration
	pace     quotaPace
}

type curveRange struct {
	From, To time.Time
	points   []provider.QuotaPoint
}

func (r curveRange) id() int64 {
	if len(r.points) == 0 {
		return 0
	}
	return r.points[0].At.UnixNano()
}

// Precompute cycle boundaries once per history read. The vendor may refill
// a window early without changing its deadline. A point belongs to one
// cycle only, with the new start taking precedence over an old deadline.
func recordWindow(points []provider.QuotaPoint) *recordedWindow {
	line := &recordedWindow{points: points}
	var current *curveRange
	first := 0
	for i, p := range points {
		if p.Start != nil && p.ResetsAt != nil {
			line.duration = max(line.duration, p.ResetsAt.Sub(*p.Start))
		}
		if i == 0 || p.StartsCycleAfter(points[i-1]) {
			start := p.At
			if p.Start != nil && p.Start.Before(start) {
				start = *p.Start
			}
			if i > 0 {
				current.points = points[first:i:i]
				first = i
				prev := points[i-1]
				if prev.ResetsAt != nil && !prev.ResetsAt.After(p.At) {
					if start.Before(*prev.ResetsAt) {
						start = *prev.ResetsAt
					}
				} else if !start.After(prev.At) {
					start = p.At
				}
				if current.To.After(start) || !current.To.After(prev.At) {
					current.To = start
				}
			}
			line.cycles = append(line.cycles, curveRange{From: start})
			current = &line.cycles[len(line.cycles)-1]
		}
		current.To = p.At.Add(time.Nanosecond)
		if p.ResetsAt != nil && p.ResetsAt.After(p.At) {
			current.To = *p.ResetsAt
		}
	}
	if current != nil {
		current.points = points[first:]
		line.pace = estimatePace(*current, time.Now())
	}
	return line
}

// Fit only the latest stretch of falling readings. A refill restarts
// the estimate even when the vendor left the reset deadline unchanged.
type quotaPace struct {
	until time.Time
	out   time.Time
}

func estimatePace(span curveRange, now time.Time) quotaPace {
	const day = 24 * time.Hour
	end := sort.Search(len(span.points), func(i int) bool { return span.points[i].At.After(now) })
	if end == 0 {
		return quotaPace{}
	}
	last := span.points[end-1]
	if last.Left <= 0 || last.ResetsAt != nil && !last.ResetsAt.After(now) {
		return quotaPace{}
	}
	first := end - 1
	for first > 0 && span.points[first-1].Left >= span.points[first].Left && now.Sub(span.points[first-1].At) <= 7*day {
		first--
	}
	rows := span.points[first:end]
	need := time.Hour
	if last.ResetsAt != nil && last.ResetsAt.Sub(span.From) > day {
		need = day
	}
	start := rows[0].At
	var slope, intercept float64
	if len(rows) >= 3 && last.At.Sub(start) >= need {
		var sx, sy, sxx, sxy float64
		for _, p := range rows {
			x := p.At.Sub(start).Hours()
			sx += x
			sy += p.Left
			sxx += x * x
			sxy += x * p.Left
		}
		n := float64(len(rows))
		denom := n*sxx - sx*sx
		if denom <= 0 {
			return quotaPace{}
		}
		slope = (n*sxy - sx*sy) / denom
		intercept = (sy - slope*sx) / n
	} else if need == day && first == 0 && last.Start != nil && last.At.Sub(span.From) >= day {
		start, intercept = span.From, 100
		slope = (last.Left - 100) / last.At.Sub(start).Hours()
	} else {
		return quotaPace{}
	}
	var pace quotaPace
	if last.ResetsAt != nil {
		pace.until = *last.ResetsAt
	}
	if slope < 0 {
		hours := -intercept / slope
		if hours > 0 && hours < float64(math.MaxInt64)/float64(time.Hour) {
			pace.out = start.Add(time.Duration(hours * float64(time.Hour)))
			if !pace.out.After(now) {
				return quotaPace{}
			}
		}
	}
	return pace
}

func (p quotaPace) text(now time.Time) string {
	if !p.until.IsZero() {
		if !p.until.After(now) {
			return ""
		}
		if p.out.IsZero() || !p.out.Before(p.until) {
			return "按当前速度可用到重置"
		}
	}
	if !p.out.After(now) {
		return ""
	}
	return i18n.F("预计 %s 耗尽", p.out.Local().Format("01/02 15:04"))
}

func (a QuotaArchive) Add(h provider.QuotaHistory) {
	v := &quotaReadings{QuotaHistory: h, lines: make(map[string]*recordedWindow, len(h.Lines))}
	for _, l := range h.Lines {
		if len(l.Points) > 0 {
			v.lines[l.Name] = recordWindow(l.Points)
		}
	}
	a[quotaAccount{h.Provider, strings.ToLower(h.User)}] = v
}

func (d *Dashboard) loadQuotaHistory(force bool) {
	if d.Options.QuotaRange == "off" || d.Tab != "额度" && !(d.Tab == "概览" && d.Options.ExpandQuota) {
		return
	}
	core.LoadData(d.Runtime, &d.QuotaHistory, force, func(ctx context.Context) (*QuotaArchive, error) {
		since := provider.QuotaHistorySince("45", time.Now())
		history := provider.WithQuotaMisses(provider.QuotaHistories(since, "", ""), since)
		index := make(QuotaArchive, len(history))
		for _, h := range history {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			index.Add(h)
		}
		return &index, nil
	})
}

func (d *Dashboard) cardHistory(q provider.SubscriptionQuota) *quotaReadings {
	if d.QuotaHistory.Data == nil || q.From != "" || d.Options.QuotaRange == "off" {
		return nil
	}
	return (*d.QuotaHistory.Data)[quotaAccount{q.Provider, strings.ToLower(q.User)}]
}

type quotaPlot struct {
	history *quotaReadings
	Span    curveRange
	Lines   []provider.QuotaLine
	past    []curveRange
	Picked  int
}

func (v quotaPlot) Historical() bool { return v.Picked > 0 }

// All the account's meters and lines use one range. A saved selection is
// keyed by its first observation so a later refresh cannot shift its date.
func (d *Dashboard) QuotaPlot(q provider.SubscriptionQuota, now time.Time) quotaPlot {
	h := d.cardHistory(q)
	if h == nil {
		return quotaPlot{}
	}
	v := quotaPlot{history: h}
	var longest *recordedWindow
	var longestSpan time.Duration
	v.Span.From, v.Span.To = now, now
	var selected curveRange
	pick := d.CardLine[allowance.CardID(q)]
	for _, w := range q.Windows {
		name := w.LineName()
		l := h.lines[name]
		if w.ModelsOff || w.Unlimited || w.Text || w.Family != "" || l == nil || slices.ContainsFunc(v.Lines, func(x provider.QuotaLine) bool { return x.Name == name }) {
			continue
		}
		v.Lines = append(v.Lines, provider.QuotaLine{Name: name, Points: l.points})
		length := max(l.duration, w.Length(), time.Duration(w.Period)*time.Second)
		if longest == nil || length > longestSpan {
			longest, longestSpan = l, length
		}
		last := l.cycles[len(l.cycles)-1]
		from, to := last.From, last.To
		if w.ResetsAt != nil && w.ResetsAt.After(now) {
			to = *w.ResetsAt
			if w.StartsAt != nil && !w.StartsAt.After(now) && w.StartsAt.After(from) {
				from = *w.StartsAt
			} else if last.To.Before(now) && l.duration > 0 && !to.Add(-l.duration).After(now) {
				from = to.Add(-l.duration)
			}
		}
		if name == pick {
			selected = curveRange{From: from, To: to}
			if to.Before(now) {
				selected.To = now
			}
		}
		if from.Before(v.Span.From) {
			v.Span.From = from
		}
		if to.After(v.Span.To) {
			v.Span.To = to
		}
	}
	if longest == nil {
		return quotaPlot{}
	}
	if days, err := strconv.Atoi(d.Options.QuotaRange); err == nil && days > 0 {
		v.Span.From, v.Span.To = now.Add(-time.Duration(days)*24*time.Hour), now
	} else {
		if !selected.From.IsZero() {
			v.Span = selected
		}
		if now.Sub(v.Span.From) < time.Minute {
			v.Span.From = now.Add(-time.Hour)
		}
		v.past = longest.cycles
		if v.past[len(v.past)-1].To.After(now) {
			v.past = v.past[:len(v.past)-1]
		}
		if id := d.CardCycle[allowance.CardID(q)]; id != 0 {
			i := sort.Search(len(v.past), func(i int) bool { return v.past[i].id() >= id })
			if i < len(v.past) && v.past[i].id() == id {
				v.Picked = len(v.past) - i
				v.Span = v.past[i]
				d.historicalLines(q, &v)
			}
		}
	}
	if !v.Span.To.After(v.Span.From) {
		v.Span.From = v.Span.To.Add(-time.Hour)
	}
	for i, l := range v.Lines {
		v.Lines[i].Points = v.interval(l.Points)
	}
	return v
}

func (v quotaPlot) interval(points []provider.QuotaPoint) []provider.QuotaPoint {
	start := sort.Search(len(points), func(i int) bool { return !points[i].At.Before(v.Span.From) })
	end := sort.Search(len(points), func(i int) bool { return !points[i].At.Before(v.Span.To) })
	return points[start:end]
}

// A long interval between two readings of the same cycle is drawn as a
// continuous line. Shade only a break at a refill, or a stale live tail.
func (v quotaPlot) gaps(lines []provider.QuotaLine, now time.Time) []curveRange {
	const threshold = 10 * time.Minute
	var gaps []curveRange
	add := func(from, to time.Time) {
		if to.Sub(from) < threshold || !from.Before(v.Span.To) || !to.After(v.Span.From) {
			return
		}
		if from.Before(v.Span.From) {
			from = v.Span.From
		}
		if to.After(v.Span.To) {
			to = v.Span.To
		}
		gaps = append(gaps, curveRange{From: from, To: to})
	}
	for _, l := range lines {
		if len(l.Points) == 0 {
			continue
		}
		last := l.Points[len(l.Points)-1].At
		cycles := v.history.lines[l.Name].cycles
		for i := len(cycles) - 1; i > 0; i-- {
			first := cycles[i].points[0].At
			if !first.After(l.Points[0].At) {
				break
			}
			if first.After(last) {
				continue
			}
			prev := cycles[i-1].points
			add(prev[len(prev)-1].At, first)
		}
		if !v.Historical() {
			add(last, now)
		}
	}
	slices.SortFunc(gaps, func(a, b curveRange) int { return a.From.Compare(b.From) })
	merged := gaps[:0]
	for _, gap := range gaps {
		if len(merged) == 0 || gap.From.After(merged[len(merged)-1].To) {
			merged = append(merged, gap)
		} else if gap.To.After(merged[len(merged)-1].To) {
			merged[len(merged)-1].To = gap.To
		}
	}
	return merged
}

var spanWords = regexp.MustCompile(`(?i)\b(?:\d+[ -]*(?:h|hr|hour|d|day|w|wk|week|month)s?|(?:hour|dai|week|month)ly|hour|day|week|month|limit)\b`)

var nonWords = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func windowFamily(name string) string {
	return strings.TrimSpace(nonWords.ReplaceAllString(strings.ToLower(spanWords.ReplaceAllString(name, "")), " "))
}

// A change of plan may remove a window that existed in a past cycle.
// Explicitly hidden or disabled windows still belong to today's card.
func (d *Dashboard) historicalLines(q provider.SubscriptionQuota, v *quotaPlot) {
	known := map[string]bool{}
	for _, live := range d.Quotas {
		if allowance.CardID(live) == allowance.CardID(q) {
			for _, w := range live.Windows {
				if !w.Unlimited || w.ModelsOff {
					known[w.LineName()] = true
				}
			}
			break
		}
	}
	for _, l := range v.Lines {
		known[l.Name] = true
	}
	for _, old := range v.history.Lines {
		pool, _, _ := strings.Cut(old.Name, " · ")
		hidden := slices.Contains(d.Options.HiddenWindows, q.Provider+"|"+pool) || slices.Contains(d.Options.HiddenWindows, q.Provider+"|"+old.Name)
		if known[old.Name] || hidden && !d.ShowHiddenCards || len(v.interval(old.Points)) == 0 {
			continue
		}
		// A renamed plan window with non-overlapping readings and the
		// same duration represents one allowance under its current name.
		duration := v.history.lines[old.Name].duration
		pos := slices.IndexFunc(v.Lines, func(l provider.QuotaLine) bool {
			if duration == 0 || !old.Points[len(old.Points)-1].At.Before(l.Points[0].At) {
				return false
			}
			return (v.history.lines[l.Name].duration-duration).Abs() < duration/10 && windowFamily(l.Name) == windowFamily(old.Name)
		})
		if pos < 0 {
			v.Lines = append(v.Lines, old)
		} else {
			l := &v.Lines[pos]
			l.Points = slices.Concat(old.Points, l.Points)
		}
	}
	v.Lines = slices.DeleteFunc(v.Lines, func(l provider.QuotaLine) bool {
		return !l.Points[0].At.Before(v.Span.To)
	})
	slices.SortStableFunc(v.Lines, func(a, b provider.QuotaLine) int {
		return cmp.Compare(v.history.lines[a.Name].duration, v.history.lines[b.Name].duration)
	})
}

func (d *Dashboard) PickCycle(key string, v quotaPlot, n int) {
	if n <= 0 {
		delete(d.CardCycle, key)
	} else if n <= len(v.past) {
		if d.CardCycle == nil {
			d.CardCycle = make(map[string]int64)
		}
		d.CardCycle[key] = v.past[len(v.past)-n].id()
	}
}
