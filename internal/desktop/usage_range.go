package desktop

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var calendarChoices = []widgets.NamedValue{
	{Value: "yesterday", Name: "昨天"}, {Value: "week", Name: "本周"}, {Value: "month", Name: "本月"}, {Value: "lastmonth", Name: "上月"}, {Value: "90d", Name: "90 天"},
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
		if slices.Contains(widgets.UsagePeriods, p) || p.Last() >= time.Hour && p.Last() <= 720*time.Hour {
			return p
		}
		return usage.Today
	}
	p, _ := usage.RangeOf(start.Format(time.DateOnly), end.Format(time.DateOnly))
	return p
}

func (d *desktop) ChoosePeriod(period usage.Period, id string) {
	q := d.Query
	q.Period = period
	q.Since, q.Before, q.Offset = 0, 0, 0
	q.Pick = stats.Span{}
	q.Rank = stats.RankPick{}
	d.OverviewScroll.Y = 0
	d.preferredPeriod = period
	d.PromptSheet(nil)
	if id != d.Options.LastRange {
		d.Options.LastRange = id
		d.SavePreferences()
	}
	d.FilterRequests(q)
}

func (d *desktop) WrapPeriodBar(width float32) bool {
	pins := len(d.Options.PinnedRanges)
	if wideLabels() {
		// Allow for the full date labels and the optional section heading.
		// Resizing through their breakpoints should not toggle the row twice.
		return width < float32(975+pins*105)
	}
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
		pins := d.Options.PinnedRanges
		at := slices.Index(pins, item.Value)
		if m.Item(i18n.F("固定%s", i18n.T(item.Name))).Checked(at >= 0).Chosen() {
			if at >= 0 {
				pins = slices.Delete(pins, at, at+1)
			} else {
				pins = append(pins, item.Value)
			}
			d.Options.PinnedRanges = pins
			d.SavePreferences()
		}
	}
}

func (d *desktop) ledgerRange(c *ui.Context, width float32) {
	active := d.Query.Since == 0 && d.Query.Before == 0
	hit := false
	pick := func(id, name, shown string, p usage.Period) {
		chosen := active && d.Query.Period == p && !hit
		hit = hit || chosen
		b := widgets.Segment(c, name, shown, chosen, func() { d.ChoosePeriod(p, id) }).PopoverMenu(d.rangePins)
		if width < 610 {
			b.PaddingX(6)
		}
	}
	for _, p := range widgets.UsagePeriods {
		if p == usage.All && len(d.Options.PinnedRanges) > 0 {
			now := time.Now().In(usage.Zone(""))
			var pins []widgets.NamedValue
			for _, opt := range calendarChoices {
				if slices.Contains(d.Options.PinnedRanges, opt.Value) {
					pins = append(pins, opt)
				}
			}
			if wideLabels() && width < 305+105*float32(len(pins)) {
				// Avoid clipping the last presets or the custom date picker.
				title, current := "常用范围", ""
				for _, opt := range pins {
					if active && !hit && d.Query.Period == periodAt(opt.Value, now) {
						current, title, hit = opt.Value, opt.Name, true
					}
				}
				widgets.PickValue(c, "常用范围", "pin", title, current, pins, func(id string) {
					d.ChoosePeriod(periodAt(id, now), id)
				}).Width(150).PopoverMenu(d.rangePins)
			} else {
				for _, opt := range pins {
					pick(opt.Value, opt.Name, opt.Name, periodAt(opt.Value, now))
				}
			}
		}
		shown := widgets.PeriodName(p)
		if width < 820 || len(d.Options.PinnedRanges) > 1 {
			shown = strings.TrimPrefix(shown, "近 ")
		}
		pick(string(p), widgets.PeriodName(p), shown, p)
	}
	b := widgets.Action(c, ledger.CustomPeriod, d.openRange).Size(29, 28).MarginLeft(3).PopoverMenu(d.rangePins)
	color, tip := widgets.Body, "自定义日期与小时，右键固定常用范围"
	if !hit {
		b.Background(widgets.SelectedFill)
		color = widgets.SelectedInk
		tip = widgets.PeriodDisplay(d.Query.Period, time.Now().In(usage.Zone("")))
		if !active {
			tip = ledger.FilterDescription(d.Query)
		}
	}
	widgets.Tip(c, b, tip).Children(func() { widgets.Icon(c, "date", 18, color) })
}

func (d *desktop) openRange() {
	now := time.Now().In(usage.Zone(""))
	f := ledger.RangeForm(d.Query, now)
	uiState := &core.Sheet{Title: "自定义时间范围", Submit: "应用日期", Width: 500}
	hours := "24"
	if span := d.Query.Period.Last(); span > 0 {
		hours = strconv.Itoa(int(span.Hours()))
	}
	applyHours := func() {
		n, err := strconv.Atoi(strings.TrimSpace(hours))
		if err != nil || n < 1 || n > 720 {
			uiState.Issue = "请填写 1 到 720 之间的整数小时"
			return
		}
		id := "last:" + strconv.Itoa(n) + "h"
		d.ChoosePeriod(usage.Period(id), id)
	}
	uiState.Body = func(c *ui.Context) {
		widgets.Row(c, 44).Children(func() {
			widgets.Heading(c, "常用范围")
			ui.Spacer(c)
			ui.ButtonBase(c.Key("固定到顶部")).Label(i18n.T("固定到顶部")).Padding(8).Gap(6).Cursor(ui.CursorPointer).PopoverMenuButton(d.rangePins).Children(func() {
				widgets.Label(c, "固定到顶部", 14, widgets.Ink)
				ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
			})
		})
		ui.Row(c).FillWidth().Wrap().Gap(7).PaddingY(8).Children(func() {
			for _, v := range calendarChoices {
				period := periodAt(v.Value, now)
				widgets.Tip(c, widgets.Button(c, v.Name, false, func() { d.ChoosePeriod(period, v.Value) }), widgets.PeriodDisplay(period, now))
			}
		})
		widgets.Row(c, 70).Gap(12).Children(func() {
			widgets.Label(c, "最近", 14, widgets.Body)
			widgets.Flex(widgets.SearchField(c, "滚动小时数", &hours, "1 – 720")).OnSubmit(applyHours)
			widgets.Label(c, "小时", 14, widgets.Body)
			widgets.Button(c, "按小时查看", false, applyHours)
		})
		widgets.Rule(c)
		widgets.Heading(c, "指定日期").MarginTop(18)
		f.Dates(c)
	}
	uiState.SubmitLocal = func() {
		layout := time.DateOnly
		if f.Timed {
			layout = "2006-01-02T15:04"
		}
		p, ok := usage.RangeOf(f.From.Format(layout), f.To.Format(layout))
		if !ok || f.From.Year() < 1678 || f.To.Year() > 2261 || f.From.Year() > 2261 || f.To.Year() < 1678 {
			uiState.Issue = "请检查日期与截止时间"
			return
		}
		d.ChoosePeriod(p, "")
	}
	d.PromptSheet(uiState)
}
