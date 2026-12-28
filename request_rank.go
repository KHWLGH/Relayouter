package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var trendSplits = []namedValue{
	{"total", "总计"}, {"model", "模型"}, {"modelAt", "模型 · 供应商"},
	{"provider", "供应商"}, {"agent", "Agent"}, {"callerKey", "网关密钥"},
}

func (d *desktop) trendDimension() string {
	by := d.options.RequestSplit
	if by == "total" {
		return ""
	}
	if !slices.ContainsFunc(trendSplits, func(v namedValue) bool { return v.value == by }) {
		return "model"
	}
	return by
}

func (d *desktop) splitTrend(by string) {
	d.options.RequestSplit = by
	if d.query.Rank.By != "" {
		d.pickRank(stats.RankPick{})
	} else {
		d.loadRequestPlot()
	}
	d.savePreferences()
}

func (d *desktop) trendControls(c *ui.Context, metric string) {
	selectValue(c, "趋势分组", fallback(d.trendDimension(), "total"), trendSplits, d.splitTrend).Width(143)
	metrics := []string{"Token", "请求数", "费用", "平均首字", "输出速度", "总流量", "上行流量", "下行流量"}
	shown := metric
	ui.Select(c.Key("请求趋势指标"), &shown, metrics).Label("请求趋势指标").Height(32).Width(119).FontSize(14).Border(1, line).Background(soft).Radius(4).OnChange(func() {
		d.options.TrendMetric = shown
		d.savePreferences()
	})
	for i, title := range []string{"柱状", "折线"} {
		segment(c, "请求图 "+title, title, d.options.TrendLines == (i == 1), func() {
			d.options.TrendLines = i == 1
			d.savePreferences()
		})
	}
}

func (d *desktop) pickRank(key stats.RankPick) {
	q := d.query
	if q.Rank == key {
		key = stats.RankPick{}
	}
	q.Rank, q.Offset = key, 0
	d.filterRequests(q)
}

func rankDescription(k stats.RankPick) string {
	switch k.By {
	case "callerKey":
		if k.ID == "" {
			return "无网关密钥"
		}
		return "网关密钥 " + opaqueName(k.ID)
	case "modelAt":
		return display(k.ID) + " · " + display(k.Provider)
	default:
		return nameOf(trendSplits, k.By) + " " + display(k.ID)
	}
}

func (d *desktop) rankTitle(k stats.RankPick) string {
	if k.ID == "" {
		return rankDescription(k)
	}
	if k.By == "modelAt" {
		return display(k.ID) + " · " + d.groupName("供应商", stats.Group{ID: k.Provider})
	}
	return d.groupName(nameOf(trendSplits, k.By), stats.Group{ID: k.ID})
}

func binValue(b stats.Bin, metric string) float64 {
	switch metric {
	case "请求数":
		return float64(b.Calls)
	case "费用":
		return b.Cost
	case "平均首字":
		return float64(b.TTFT)
	case "输出速度":
		return b.TPS
	case "上行流量":
		return float64(b.UpBytes)
	case "下行流量":
		return float64(b.DownBytes)
	case "总流量":
		return float64(b.UpBytes + b.DownBytes)
	default:
		return float64(b.Tokens)
	}
}

func binLabel(b stats.Bin, metric, vendor string) string {
	switch metric {
	case "费用":
		return estimatedCost(b.Cost, b.Unpriced > 0, vendor)
	case "平均首字":
		return seconds(b.TTFT)
	case "输出速度":
		if b.Measured == 0 {
			return "—"
		}
		return fmt.Sprintf("%.1f t/s", b.TPS)
	case "总流量", "上行流量", "下行流量":
		return byteLabel(int64(binValue(b, metric)))
	}
	return shortNum(int(binValue(b, metric)))
}

type plotRanking struct {
	plot   *stats.RequestPlot
	metric string
	groups []*stats.PlotSeries
	rows   ui.ListState
}

func (r *plotRanking) prepare(plot *stats.RequestPlot, metric string) {
	if r.plot == plot && r.metric == metric {
		return
	}
	*r = plotRanking{plot: plot, metric: metric}
	for i := range plot.Series {
		r.groups = append(r.groups, &plot.Series[i])
	}
	slices.SortFunc(r.groups, func(a, b *stats.PlotSeries) int {
		return cmp.Or(cmp.Compare(binValue(b.Total, metric), binValue(a.Total, metric)), cmp.Compare(a.Key.ID, b.Key.ID), cmp.Compare(a.Key.Provider, b.Key.Provider))
	})
}

func (r *plotRanking) selected(k stats.RankPick) *stats.PlotSeries {
	if k.By != "" {
		for _, group := range r.groups {
			if group.Key == k {
				return group
			}
		}
	}
	return nil
}

func rankColor(i int) ui.Color {
	switch i {
	case 0:
		return ink
	case 1:
		return body
	case 2:
		return dim
	default:
		return line
	}
}

func (d *desktop) rankList(c *ui.Context, metric string, width, height float32, hovered **stats.PlotSeries) {
	r := &d.ranking
	ui.List(c.Key("趋势排行"), &r.rows, len(r.groups), func(i int) {
		g := r.groups[i]
		title := d.rankTitle(g.Key)
		vendor := rankedVendor(d.query.Provider, g.Key)
		b := action(c, "趋势排行 "+strconv.Itoa(i+1), func() { d.pickRank(g.Key) }).FillWidth().Height(33).PaddingX(6).Gap(8)
		if b.Hovered() {
			*hovered = g
			b.Tooltip(title + "\n" + binTip(g.Total, vendor))
		}
		active := d.query.Rank == g.Key
		if active {
			b.Background(shade)
		}
		b.Children(func() {
			col := rankColor(i)
			if active || b.Hovered() {
				col = ink
			}
			ui.Box(c).Size(9, 9).Shrink(0).Background(col).Radius(1)
			caption := flex(label(c, title, 13, ink))
			if active {
				caption.FontWeight(700)
			}
			label(c, binLabel(g.Total, metric, vendor), 13, body).Shrink(0)
		})
	}).Width(width).Height(height).Shrink(0)
}

// Durations and median rates cannot be stacked. A hovered or selected
// series is drawn against the totals so its scale stays comparable.
func (d *desktop) drawRequestTrend(p *ui.Painter, r ui.Rect, plot *stats.RequestPlot, metric string, values []float64, focus *stats.PlotSeries, over, chosen int) {
	peak := slices.Max(values)
	if focus != nil {
		for _, b := range focus.Points {
			peak = max(peak, binValue(b, metric))
		}
	}
	lines := d.options.TrendLines
	stack := !lines && focus == nil && len(plot.Series) > 1 && metric != "平均首字" && metric != "输出速度"
	step := r.W / float32(len(values))
	base := r.Y + r.H - 22
	bar := max(.5, min(36, step*.64))
	p.Line(r.X, base, r.X+r.W, base, 1, line)
	yAt := func(v float64) float32 {
		if peak <= 0 || v <= 0 {
			return base
		}
		return base - max(1, float32(v/peak)*(r.H-34))
	}
	tick := max(1, (len(values)+int(r.W/65)-1)/max(1, int(r.W/65)))
	layout := "01/02"
	if plot.Unit == "hour" {
		layout = "15:04"
	}
	lastPoint := -1
	var path ui.Path
	for i, b := range plot.Bins {
		x := r.X + (float32(i)+.5)*step
		if i == over || i == chosen {
			p.Fill(ui.Rect{X: x - step/2, Y: r.Y + 4, W: step, H: base - r.Y - 4}, shade, 1)
		}
		v := values[i]
		color := ink
		if chosen >= 0 && i != chosen {
			color = dim
		}
		if focus != nil {
			if v > 0 {
				p.Fill(ui.Rect{X: x - bar/2, Y: yAt(v), W: bar, H: base - yAt(v)}, line, 1)
			}
			b = focus.Points[i]
			v = binValue(b, metric)
		}
		y := yAt(v)
		switch {
		case lines:
			if (metric == "输出速度" && b.Measured == 0) || (metric == "平均首字" && b.Timed == 0) || plot.Bins[i].At.After(d.page.Updated) {
				break
			}
			if lastPoint == i-1 && i > 0 {
				path.LineTo(x, y)
			} else {
				path.MoveTo(x, y)
			}
			lastPoint = i
			if step > 8 || i == over || i == chosen {
				p.Fill(ui.Rect{X: x - 2.5, Y: y - 2.5, W: 5, H: 5}, color, 2.5)
			}
		case stack && v > 0:
			offset := 0.0
			for k, g := range d.ranking.groups[:min(3, len(d.ranking.groups))] {
				next := min(v, offset+binValue(g.Points[i], metric))
				if next > offset {
					p.Fill(ui.Rect{X: x - bar/2, Y: yAt(next), W: bar, H: yAt(offset) - yAt(next)}, rankColor(k), 0)
				}
				offset = next
			}
			if offset < v {
				p.Fill(ui.Rect{X: x - bar/2, Y: y, W: bar, H: yAt(offset) - y}, line, 0)
			}
		case v > 0:
			p.Fill(ui.Rect{X: x - bar/2, Y: y, W: bar, H: base - y}, color, 1)
		}
		if i == chosen {
			p.Line(x-step/2, base, x+step/2, base, 2, ink)
		}
		if i%tick == 0 {
			p.Text(max(r.X, min(x-16, r.X+r.W-36)), base+5, plot.Bins[i].At.Format(layout), 12, body)
		}
	}
	if lines {
		p.StrokePath(&path, 1.8, ink)
	}
}
