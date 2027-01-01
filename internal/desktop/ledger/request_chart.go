package ledger

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Explorer) toggleRequestChart(mode string) {
	if d.Options.RequestChart == mode {
		mode = ""
	}
	d.Options.RequestChart = mode
	d.RequestList.ScrollTo(0, ui.Start)
	if mode == "" && d.Plot.Busy {
		core.DiscardData(&d.Plot)
	}
	if d.Query.Pick.Active() || d.Query.Rank.By != "" {
		q := d.Query
		q.Pick, q.Rank, q.Offset = stats.Span{}, stats.RankPick{}, 0
		d.FilterRequests(q)
	} else {
		d.LoadRequestPlot()
	}
	d.Host.SavePreferences()
}

func (d *Explorer) LoadRequestPlot() {
	if d.Section != "02-Requests" || d.Sub != "" || d.Index == nil || d.Page == nil || d.Page.Query != d.Query ||
		d.Options.RequestChart == "" || d.Page.Revision == 0 {
		return
	}
	spec := d.Page.PlotSpec(d.Options.RequestChart == "热力图", d.plotYear, time.Now().In(usage.Zone("")))
	if !spec.Calendar {
		spec.Split = d.TrendDimension()
	}
	if d.UsePlot(spec) {
		return
	}
	idx := d.Index
	core.LoadData(d.Runtime, &d.Plot, true, func(ctx context.Context) (*stats.RequestPlot, error) {
		return idx.ReadPlot(ctx, spec)
	})
}

// Keep only one result per view. A filter or a publication change makes
// that view's old result ineligible, while changing the metric is local.
func (d *Explorer) UsePlot(spec stats.PlotSpec) bool {
	if d.PlotSpec == spec && (d.Plot.Busy || d.Plot.Data != nil && d.Plot.Data.Spec == spec && d.Plot.Issue == "") {
		return true
	}
	cached := d.AlternatePlot
	if d.Plot.Data != nil && d.Plot.Data.Spec.Calendar != spec.Calendar {
		d.AlternatePlot = d.Plot.Data
	} else if cached != nil && cached.Spec.Calendar == spec.Calendar {
		d.AlternatePlot = nil
	}
	core.DiscardData(&d.Plot)
	d.PlotSpec = spec
	d.Ranking = PlotRanking{}
	if cached != nil && cached.Spec == spec {
		d.Plot.Data = cached
		return true
	}
	return false
}

func (d *Explorer) PickInterval(span stats.Span) {
	q := d.Query
	if q.Pick == span {
		span = stats.Span{}
	}
	q.Pick, q.Offset = span, 0
	d.FilterRequests(q)
}

func IntervalLabel(span stats.Span) string {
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

func (d *Explorer) chartYears(c *ui.Context, plot *stats.RequestPlot) {
	year := time.Now().In(usage.Zone("")).Year()
	earliest := year
	if plot != nil && plot.FirstYear > 0 {
		earliest = plot.FirstYear
	}
	opts := []widgets.NamedValue{{Value: "0", Name: "近 53 周"}}
	for y := year; y >= min(earliest, year); y-- {
		opts = append(opts, widgets.NamedValue{Value: strconv.Itoa(y), Name: strconv.Itoa(y) + " 年"})
	}
	widgets.SelectValue(c, "热力图年份", strconv.Itoa(d.plotYear), opts, func(id string) {
		d.plotYear, _ = strconv.Atoi(id)
		if d.Query.Pick.Active() {
			d.PickInterval(stats.Span{})
		}
		d.LoadRequestPlot()
	}).Width(118).Height(31)
}

func (d *Explorer) requestChart(c *ui.Context, width float32) {
	heat := d.Options.RequestChart == "热力图"
	metric := widgets.Fallback(d.Options.TrendMetric, "Token")
	if heat {
		metric = widgets.Fallback(d.Options.RequestMetric, "Token")
	}
	plot := d.Plot.Data
	_, height := c.Size()
	// A short viewport scrolls the plot and table together.
	if d.Host.WrapPeriodBar(width) {
		height -= widgets.PeriodRowHeight
	}
	plotH := min(163, max(106, height-460))
	widgets.Row(c, 44).Gap(6).Children(func() {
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
			widgets.Heading(c, name)
		}
		if plot != nil && len(plot.Bins) > 0 && plot.Spec == d.PlotSpec && (heat || width > 630) {
			start, end := plot.Bins[0], plot.Bins[len(plot.Bins)-1]
			widgets.Label(c, IntervalLabel(stats.Span{From: start.From, Until: end.Until}), 13, widgets.Body).MarginLeft(10)
		}
		ui.Spacer(c)
		if !heat {
			d.trendControls(c, metric)
			return
		}
		for _, id := range []string{"Token", "请求数", "费用"} {
			widgets.Segment(c, "请求图 "+id, id, metric == id, func() { d.Options.RequestMetric = id; d.Host.SavePreferences() })
		}
	})
	if d.Plot.Issue != "" && !d.Plot.Busy {
		widgets.Tip(c, widgets.Action(c, "重试请求图", d.LoadRequestPlot).FillWidth().Height(plotH), d.Plot.Issue).Children(func() { widgets.Label(c, "图表读取失败，点击重试", 14, widgets.Body) })
		return
	}
	if plot == nil || plot.Spec != d.PlotSpec || plot.Spec.Calendar != heat || len(plot.Bins) == 0 {
		msg := "正在读取请求统计…"
		if plot != nil && plot.Spec == d.PlotSpec && len(plot.Bins) == 0 {
			msg = "该时段没有可统计的请求"
		}
		widgets.Row(c, plotH).Center().Children(func() { widgets.Label(c, msg, 14, widgets.Body) })
		return
	}
	if !heat && len(plot.Series) > 0 {
		d.Ranking.prepare(plot, metric)
		var hovered *stats.PlotSeries
		widgets.Row(c, plotH).Gap(18).Children(func() {
			widgets.Flex(ui.Column(c)).Height(plotH).Children(func() {
				d.requestCanvas(c, plot, metric, plotH, &hovered)
			})
			d.rankList(c, metric, min(300, width*.36), plotH, &hovered)
		})
		return
	}
	d.requestCanvas(c, plot, metric, plotH, nil)
}

func (d *Explorer) requestCanvas(c *ui.Context, plot *stats.RequestPlot, metric string, height float32, hovered **stats.PlotSeries) {
	bins := plot.Bins
	values := make([]float64, len(bins))
	chosen := -1
	for i, b := range bins {
		if b.Span == d.Query.Pick {
			chosen = i
		}
		values[i] = binValue(b, metric)
	}
	canvas := ui.Box(c.Key("请求分析图")).Label(i18n.T("请求分析图")).FillWidth().Height(height).Shrink(0)
	mx, my, over := widgets.ChartPointer(c, canvas)
	idx := -1
	w := canvas.Bounds().W
	if over && w > 0 {
		if plot.Spec.Calendar {
			idx = widgets.NewWeekGrid(bins[0].At, len(bins), w, height, false).Index(mx, my)
		} else if my < height-20 {
			idx = int(mx * float32(len(bins)) / w)
		}
	}
	if idx >= 0 && idx < len(bins) && !bins[idx].At.After(time.Now()) && d.Page.Query == d.Query {
		b := bins[idx]
		tip := IntervalLabel(b.Span) + "\n" + BinTip(b, plot.Spec.Query.Provider)
		if !plot.Spec.Calendar {
			n := 0
			for _, series := range d.Ranking.groups {
				if part, ok := series.Points[idx]; ok {
					vendor := widgets.RankedVendor(plot.Spec.Query.Provider, series.Key)
					tip += "\n" + d.rankTitle(series.Key) + "  " + BinLabel(part, metric, vendor)
					n++
					if n == 5 {
						break
					}
				}
			}
		}
		widgets.Tip(c, canvas.Cursor(ui.CursorPointer), tip).OnClick(func() { d.PickInterval(b.Span) })
	}
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		if plot.Spec.Calendar {
			grid := widgets.NewWeekGrid(bins[0].At, len(bins), r.W, r.H, false)
			grid.Draw(p, r, values, idx, chosen)
			return
		}
		var focus *stats.PlotSeries
		if hovered != nil {
			focus = *hovered
			if focus == nil {
				focus = d.Ranking.selected(d.Query.Rank)
			}
		}
		d.drawRequestTrend(p, r, plot, metric, values, focus, idx, chosen)
	})
}

func BinTip(b stats.Bin, vendor string) string {
	tip := i18n.F("%s Token，%s 次请求，%s", widgets.Number(b.Tokens), widgets.Number(b.Calls), widgets.EstimatedCost(b.Cost, b.Unpriced > 0, vendor))
	if b.Unpriced > 0 {
		tip += fmt.Sprintf("，%d 次未计价", b.Unpriced)
	}
	if b.Timed > 0 {
		tip += i18n.F("\n平均首字 %s，%d 次", widgets.Seconds(b.TTFT), b.Timed)
	}
	return tip + performanceTip(stats.Metrics{TPS: b.TPS, Measured: b.Measured, UpBytes: b.UpBytes, DownBytes: b.DownBytes})
}
