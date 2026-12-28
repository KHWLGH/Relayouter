package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) toggleRequestChart(mode string) {
	if d.options.RequestChart == mode {
		mode = ""
	}
	d.options.RequestChart = mode
	d.requestList.ScrollTo(0, ui.Start)
	if mode == "" && d.plot.busy {
		discardData(&d.plot)
	}
	if d.query.Pick.Active() || d.query.Rank.By != "" {
		q := d.query
		q.Pick, q.Rank, q.Offset = stats.Span{}, stats.RankPick{}, 0
		d.filterRequests(q)
	} else {
		d.loadRequestPlot()
	}
	d.savePreferences()
}

func (d *desktop) loadRequestPlot() {
	if d.section != "02-Requests" || d.sub != "" || d.index == nil || d.page == nil || d.page.Query != d.query ||
		d.options.RequestChart == "" || d.page.Revision == 0 {
		return
	}
	spec := d.page.PlotSpec(d.options.RequestChart == "热力图", d.plotYear, time.Now().In(usage.Zone("")))
	if !spec.Calendar {
		spec.Split = d.trendDimension()
	}
	if d.usePlot(spec) {
		return
	}
	idx := d.index
	loadData(d, &d.plot, true, func(ctx context.Context) (*stats.RequestPlot, error) {
		return idx.ReadPlot(ctx, spec)
	})
}

// Keep only one result per view. A filter or a publication change makes
// that view's old result ineligible, while changing the metric is local.
func (d *desktop) usePlot(spec stats.PlotSpec) bool {
	if d.plotSpec == spec && (d.plot.busy || d.plot.data != nil && d.plot.data.Spec == spec && d.plot.issue == "") {
		return true
	}
	cached := d.alternatePlot
	if d.plot.data != nil && d.plot.data.Spec.Calendar != spec.Calendar {
		d.alternatePlot = d.plot.data
	} else if cached != nil && cached.Spec.Calendar == spec.Calendar {
		d.alternatePlot = nil
	}
	discardData(&d.plot)
	d.plotSpec = spec
	d.ranking = plotRanking{}
	if cached != nil && cached.Spec == spec {
		d.plot.data = cached
		return true
	}
	return false
}

func (d *desktop) pickInterval(span stats.Span) {
	q := d.query
	if q.Pick == span {
		span = stats.Span{}
	}
	q.Pick, q.Offset = span, 0
	d.filterRequests(q)
}

func intervalLabel(span stats.Span) string {
	zone := usage.Zone("")
	a, b := time.Unix(0, span.From).In(zone), time.Unix(0, span.Until).In(zone)
	day := a.Format("2006/01/02")
	if a.Equal(time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, zone)) {
		if a.AddDate(0, 0, 1).Equal(b) {
			return day
		}
		if b.Hour() == 0 && b.Minute() == 0 && b.Second() == 0 && b.Nanosecond() == 0 {
			return day + " – " + b.AddDate(0, 0, -1).Format("01/02")
		}
	}
	if a.Format(time.DateOnly) == b.Format(time.DateOnly) {
		return day + "  " + a.Format("15:04") + " – " + b.Format("15:04")
	}
	return a.Format("01/02 15:04") + " – " + b.Format("01/02 15:04")
}

func (d *desktop) chartYears(c *ui.Context, plot *stats.RequestPlot) {
	year := time.Now().In(usage.Zone("")).Year()
	earliest := year
	if plot != nil && plot.FirstYear > 0 {
		earliest = plot.FirstYear
	}
	opts := []namedValue{{"0", "近 53 周"}}
	for y := year; y >= min(earliest, year); y-- {
		opts = append(opts, namedValue{strconv.Itoa(y), strconv.Itoa(y) + " 年"})
	}
	selectValue(c, "热力图年份", strconv.Itoa(d.plotYear), opts, func(id string) {
		d.plotYear, _ = strconv.Atoi(id)
		if d.query.Pick.Active() {
			d.pickInterval(stats.Span{})
		}
		d.loadRequestPlot()
	}).Width(118).Height(31)
}

func (d *desktop) requestChart(c *ui.Context, width float32) {
	heat := d.options.RequestChart == "热力图"
	metric := fallback(d.options.TrendMetric, "Token")
	if heat {
		metric = fallback(d.options.RequestMetric, "Token")
	}
	plot := d.plot.data
	_, height := c.Size()
	// A short viewport scrolls the plot and table together.
	if d.wrapPeriodBar(width) {
		height -= periodRowHeight
	}
	plotH := min(163, max(106, height-460))
	row(c, 44).Gap(6).Children(func() {
		if heat {
			d.chartYears(c, plot)
		} else {
			name := "用量趋势"
			if plot != nil {
				switch plot.Unit {
				case "hour":
					name = "每小时"
				case "day":
					name = "每日"
				case "week":
					name = "每周"
				}
			}
			heading(c, name)
		}
		if plot != nil && len(plot.Bins) > 0 && plot.Spec == d.plotSpec && (heat || width > 630) {
			start, end := plot.Bins[0], plot.Bins[len(plot.Bins)-1]
			label(c, intervalLabel(stats.Span{From: start.From, Until: end.Until}), 13, body).MarginLeft(10)
		}
		ui.Spacer(c)
		if !heat {
			d.trendControls(c, metric)
			return
		}
		for _, id := range []string{"Token", "请求数", "费用"} {
			segment(c, "请求图 "+id, id, metric == id, func() { d.options.RequestMetric = id; d.savePreferences() })
		}
	})
	if d.plot.issue != "" && !d.plot.busy {
		action(c, "重试请求图", d.loadRequestPlot).FillWidth().Height(plotH).Tooltip(d.plot.issue).Children(func() { label(c, "图表读取失败，点击重试", 14, body) })
		return
	}
	if plot == nil || plot.Spec != d.plotSpec || plot.Spec.Calendar != heat || len(plot.Bins) == 0 {
		msg := "正在读取请求统计…"
		if plot != nil && plot.Spec == d.plotSpec && len(plot.Bins) == 0 {
			msg = "该时段没有可统计的请求"
		}
		row(c, plotH).Center().Children(func() { label(c, msg, 14, body) })
		return
	}
	if !heat && len(plot.Series) > 0 {
		d.ranking.prepare(plot, metric)
		var hovered *stats.PlotSeries
		row(c, plotH).Gap(18).Children(func() {
			flex(ui.Column(c)).Height(plotH).Children(func() {
				d.requestCanvas(c, plot, metric, plotH, &hovered)
			})
			d.rankList(c, metric, min(300, width*.36), plotH, &hovered)
		})
		return
	}
	d.requestCanvas(c, plot, metric, plotH, nil)
}

func (d *desktop) requestCanvas(c *ui.Context, plot *stats.RequestPlot, metric string, height float32, hovered **stats.PlotSeries) {
	bins := plot.Bins
	values := make([]float64, len(bins))
	chosen := -1
	for i, b := range bins {
		if b.Span == d.query.Pick {
			chosen = i
		}
		values[i] = binValue(b, metric)
	}
	canvas := ui.Box(c.Key("请求分析图")).Label("请求分析图").FillWidth().Height(height).Shrink(0)
	mx, my, over := canvas.PointerPosition()
	idx := -1
	w := canvas.Bounds().W
	if over && w > 0 {
		if plot.Spec.Calendar {
			idx = newWeekGrid(bins[0].At, len(bins), w, height, false).index(mx, my)
		} else if my < height-20 {
			idx = int(mx * float32(len(bins)) / w)
		}
	}
	if idx >= 0 && idx < len(bins) && !bins[idx].At.After(time.Now()) && d.page.Query == d.query {
		b := bins[idx]
		tip := intervalLabel(b.Span) + "\n" + binTip(b, plot.Spec.Query.Provider)
		if !plot.Spec.Calendar {
			n := 0
			for _, series := range d.ranking.groups {
				if part, ok := series.Points[idx]; ok {
					vendor := rankedVendor(plot.Spec.Query.Provider, series.Key)
					tip += "\n" + d.rankTitle(series.Key) + "  ·  " + binLabel(part, metric, vendor)
					n++
					if n == 5 {
						break
					}
				}
			}
		}
		canvas.Cursor(ui.CursorPointer).Tooltip(tip).OnClick(func() { d.pickInterval(b.Span) })
	}
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		if plot.Spec.Calendar {
			grid := newWeekGrid(bins[0].At, len(bins), r.W, r.H, false)
			grid.draw(p, r, values, idx, chosen)
			return
		}
		var focus *stats.PlotSeries
		if hovered != nil {
			focus = *hovered
			if focus == nil {
				focus = d.ranking.selected(d.query.Rank)
			}
		}
		d.drawRequestTrend(p, r, plot, metric, values, focus, idx, chosen)
	})
}

func binTip(b stats.Bin, vendor string) string {
	tip := fmt.Sprintf("%s Token  ·  %s 次请求  ·  %s", number(b.Tokens), number(b.Calls), estimatedCost(b.Cost, b.Unpriced > 0, vendor))
	if b.Unpriced > 0 {
		tip += fmt.Sprintf("  ·  %d 次未计价", b.Unpriced)
	}
	if b.Timed > 0 {
		tip += fmt.Sprintf("\n平均首字 %s  ·  %d 次", seconds(b.TTFT), b.Timed)
	}
	return tip + performanceTip(stats.Metrics{TPS: b.TPS, Measured: b.Measured, UpBytes: b.UpBytes, DownBytes: b.DownBytes})
}
