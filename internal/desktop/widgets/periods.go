package widgets

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
)

const PeriodRowHeight = 44

func PeriodDisplay(p usage.Period, now time.Time) string {
	if !p.IsRange() {
		return PeriodName(p)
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

const LastDay usage.Period = "last:24h"

const UsageHeaderHeight = 64

var UsagePeriods = []usage.Period{usage.Today, LastDay, usage.Week, usage.Month, usage.All}

func Segment(c *ui.Context, key, title string, selected bool, choose func()) ui.Element {
	col := Body
	b := Action(c, key, choose).Height(32).PaddingX(10)
	if selected {
		b.Background(Ink)
		col = Reverse
	}
	return b.Children(func() {
		t := Label(c, title, 14, col)
		if selected {
			t.FontWeight(650)
		}
	})
}

func PeriodName(p usage.Period) string {
	if name := Periods[p]; name != "" {
		return name
	}
	if p.IsRange() {
		return "自定义"
	}
	if p.Last() > 0 {
		return "近 " + strconv.Itoa(int(p.Last().Hours())) + " 小时"
	}
	return "全部"
}
