package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const periodRowHeight = 44

var calendarChoices = []namedValue{
	{"yesterday", "昨天"}, {"week", "本周"}, {"month", "本月"}, {"lastmonth", "上月"}, {"90d", "90 天"},
}

// Calendar presets are evaluated in the same zone and on the same
// accounting day as the ledger. A pinned month follows the date rollover.
func periodAt(id string, now time.Time) usage.Period {
	month := time.Date(now.Year(), now.Month(), 1, 12, 0, 0, 0, now.Location())
	start, end := now, now
	switch id {
	case "yesterday":
		start = now.AddDate(0, 0, -1)
		end = start
	case "week":
		start = now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
	case "month":
		start = month
	case "lastmonth":
		start, end = month.AddDate(0, -1, 0), month.AddDate(0, 0, -1)
	case "90d":
		start = now.AddDate(0, 0, -89)
	default:
		p := usage.Period(id)
		if slices.Contains(usagePeriods, p) || p.Last() >= time.Hour && p.Last() <= 720*time.Hour {
			return p
		}
		return usage.Today
	}
	p, _ := usage.RangeOf(start.Format(time.DateOnly), end.Format(time.DateOnly))
	return p
}

func periodDisplay(p usage.Period, now time.Time) string {
	if !p.IsRange() {
		return periodName(p)
	}
	from, end := p.Since(now), p.Until(now)
	layout := "01/02"
	if from.Year() != now.Year() || end.Add(-time.Nanosecond).Year() != now.Year() {
		layout = "2006/01/02"
	}
	if strings.Contains(string(p), "T") {
		if from.Format(time.DateOnly) == end.Format(time.DateOnly) {
			return from.Format(layout+" 15:04") + " – " + end.Format("15:04")
		}
		return from.Format(layout+" 15:04") + " – " + end.Format(layout+" 15:04")
	}
	last := end.Add(-time.Nanosecond)
	if from.Format(time.DateOnly) == last.Format(time.DateOnly) {
		return from.Format(layout)
	}
	return from.Format(layout) + " – " + last.Format(layout)
}

func (d *desktop) choosePeriod(period usage.Period, id string) {
	q := d.query
	q.Period = period
	q.Since, q.Before, q.Offset = 0, 0, 0
	q.Pick = stats.Span{}
	q.Rank = stats.RankPick{}
	d.overviewScroll.Y = 0
	d.preferredPeriod = period
	d.promptSheet(nil)
	if id != d.options.LastRange {
		d.options.LastRange = id
		d.savePreferences()
	}
	d.filterRequests(q)
}

func (d *desktop) wrapPeriodBar(width float32) bool {
	pins := len(d.options.PinnedRanges)
	if pins == 0 {
		return false
	}
	need := float32(628 + pins*56)
	if width >= 820 {
		need += 30
	}
	if width >= 875 {
		need += 75
	}
	return width < need
}

func (d *desktop) rangePins(m *ui.Menu) {
	for _, item := range calendarChoices {
		pins := d.options.PinnedRanges
		at := slices.Index(pins, item.value)
		if m.Item("固定" + item.name).Checked(at >= 0).Chosen() {
			if at >= 0 {
				pins = slices.Delete(pins, at, at+1)
			} else {
				pins = append(pins, item.value)
			}
			d.options.PinnedRanges = pins
			d.savePreferences()
		}
	}
}

func (d *desktop) ledgerRange(c *ui.Context, width float32) {
	active := d.query.Since == 0 && d.query.Before == 0
	hit := false
	pick := func(id, name, shown string, p usage.Period) {
		chosen := active && d.query.Period == p && !hit
		hit = hit || chosen
		b := segment(c, name, shown, chosen, func() { d.choosePeriod(p, id) }).PopoverMenu(d.rangePins)
		if width < 610 {
			b.PaddingX(8)
		}
	}
	for _, p := range usagePeriods {
		if p == usage.All && len(d.options.PinnedRanges) > 0 {
			now := time.Now().In(usage.Zone(""))
			for _, opt := range calendarChoices {
				if slices.Contains(d.options.PinnedRanges, opt.value) {
					pick(opt.value, opt.name, opt.name, periodAt(opt.value, now))
				}
			}
		}
		shown := periodName(p)
		if width < 820 || len(d.options.PinnedRanges) > 1 {
			shown = strings.TrimPrefix(shown, "近 ")
		}
		pick(string(p), periodName(p), shown, p)
	}
	b := action(c, customPeriod, d.openRange).Size(34, 32).MarginLeft(4).PopoverMenu(d.rangePins)
	color, tip := body, "自定义日期与小时，右键固定常用范围"
	if !hit {
		b.Background(ink)
		color = reverse
		tip = periodDisplay(d.query.Period, time.Now().In(usage.Zone("")))
		if !active {
			tip = filterDescription(d.query)
		}
	}
	b.Tooltip(tip).Children(func() { icon(c, "date", 18, color) })
}

func (d *desktop) openRange() {
	now := time.Now().In(usage.Zone(""))
	f := rangeForm(d.query, now)
	uiState := &sheet{title: "自定义时间范围", submit: "应用日期", width: 500}
	hours := "24"
	if span := d.query.Period.Last(); span > 0 {
		hours = strconv.Itoa(int(span.Hours()))
	}
	applyHours := func() {
		n, err := strconv.Atoi(strings.TrimSpace(hours))
		if err != nil || n < 1 || n > 720 {
			uiState.issue = "请填写 1 到 720 之间的整数小时"
			return
		}
		id := "last:" + strconv.Itoa(n) + "h"
		d.choosePeriod(usage.Period(id), id)
	}
	uiState.body = func(c *ui.Context) {
		row(c, 44).Children(func() {
			heading(c, "常用范围")
			ui.Spacer(c)
			ui.ButtonBase(c.Key("固定到顶部")).Label("固定到顶部").Padding(8).Gap(6).Cursor(ui.CursorPointer).PopoverMenuButton(d.rangePins).Children(func() {
				label(c, "固定到顶部", 14, ink)
				ui.Icon(c, downIcon).Size(14, 14).TextColor(body)
			})
		})
		row(c, 48).Gap(7).Children(func() {
			for _, v := range calendarChoices {
				period := periodAt(v.value, now)
				button(c, v.name, false, func() { d.choosePeriod(period, v.value) }).Tooltip(periodDisplay(period, now))
			}
		})
		row(c, 70).Gap(12).Children(func() {
			label(c, "最近", 14, body)
			flex(searchField(c, "滚动小时数", &hours, "1 – 720")).OnSubmit(applyHours)
			label(c, "小时", 14, body)
			button(c, "按小时查看", false, applyHours)
		})
		rule(c)
		heading(c, "指定日期").MarginTop(18)
		f.dates(c)
	}
	uiState.submitLocal = func() {
		layout := time.DateOnly
		if f.timed {
			layout = "2006-01-02T15:04"
		}
		p, ok := usage.RangeOf(f.from.Format(layout), f.to.Format(layout))
		if !ok || f.from.Year() < 1678 || f.to.Year() > 2261 || f.from.Year() > 2261 || f.to.Year() < 1678 {
			uiState.issue = "请检查日期与截止时间"
			return
		}
		d.choosePeriod(p, "")
	}
	d.promptSheet(uiState)
}
