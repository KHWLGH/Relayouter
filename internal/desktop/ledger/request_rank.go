package ledger

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var trendSplits = []widgets.NamedValue{
	{Value: "total", Name: "总计"}, {Value: "model", Name: "模型"}, {Value: "modelAt", Name: "模型 · 供应商"},
	{Value: "provider", Name: "供应商"}, {Value: "agent", Name: "Agent"}, {Value: "callerKey", Name: "网关密钥"},
}

func (d *Explorer) TrendDimension() string {
	by := d.Options.RequestSplit
	if by == "total" {
		return ""
	}
	if !slices.ContainsFunc(trendSplits, func(v widgets.NamedValue) bool { return v.Value == by }) {
		return "model"
	}
	return by
}

func (d *Explorer) SplitTrend(by string) {
	d.Options.RequestSplit = by
	if d.Query.Rank.By != "" {
		d.PickRank(stats.RankPick{})
	} else {
		d.LoadRequestPlot()
	}
	d.Host.SavePreferences()
}

func (d *Explorer) trendControls(c *ui.Context, metric string) {
	widgets.SelectValue(c, "趋势分组", widgets.Fallback(d.TrendDimension(), "total"), trendSplits, d.SplitTrend).Width(143)
	metrics := []string{"Token", "请求数", "费用", "平均首字", "输出速度", "总流量", "上行流量", "下行流量"}
	shown := metric
	ui.Select(c.Key("请求趋势指标"), &shown, metrics).Label("请求趋势指标").Height(32).Width(119).FontSize(14).Border(1, widgets.Line).Background(widgets.Soft).Radius(4).OnChange(func() {
		d.Options.TrendMetric = shown
		d.Host.SavePreferences()
	})
	for i, title := range []string{"柱状", "折线"} {
		widgets.Segment(c, "请求图 "+title, title, d.Options.TrendLines == (i == 1), func() {
			d.Options.TrendLines = i == 1
			d.Host.SavePreferences()
		})
	}
}

func (d *Explorer) PickRank(key stats.RankPick) {
	q := d.Query
	if q.Rank == key {
		key = stats.RankPick{}
	}
	q.Rank, q.Offset = key, 0
	d.FilterRequests(q)
}

func rankDescription(k stats.RankPick) string {
	switch k.By {
	case "callerKey":
		if k.ID == "" {
			return "无网关密钥"
		}
		return "网关密钥 " + widgets.OpaqueName(k.ID)
	case "modelAt":
		return widgets.Display(k.ID) + " · " + widgets.Display(k.Provider)
	default:
		return widgets.NameOf(trendSplits, k.By) + " " + widgets.Display(k.ID)
	}
}

func (d *Explorer) rankTitle(k stats.RankPick) string {
	if k.ID == "" {
		return rankDescription(k)
	}
	if k.By == "modelAt" {
		return widgets.Display(k.ID) + " · " + d.groupName("供应商", stats.Group{ID: k.Provider})
	}
	return d.groupName(widgets.NameOf(trendSplits, k.By), stats.Group{ID: k.ID})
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

func BinLabel(b stats.Bin, metric, vendor string) string {
	switch metric {
	case "费用":
		return widgets.EstimatedCost(b.Cost, b.Unpriced > 0, vendor)
	case "平均首字":
		return widgets.Seconds(b.TTFT)
	case "输出速度":
		if b.Measured == 0 {
			return "—"
		}
		return fmt.Sprintf("%.1f t/s", b.TPS)
	case "总流量", "上行流量", "下行流量":
		return widgets.ByteLabel(int64(binValue(b, metric)))
	}
	return widgets.ShortNum(int(binValue(b, metric)))
}

type PlotRanking struct {
	plot   *stats.RequestPlot
	metric string
	groups []*stats.PlotSeries
	rows   ui.ListState
}

func (r *PlotRanking) prepare(plot *stats.RequestPlot, metric string) {
	if r.plot == plot && r.metric == metric {
		return
	}
	*r = PlotRanking{plot: plot, metric: metric}
	for i := range plot.Series {
		r.groups = append(r.groups, &plot.Series[i])
	}
	slices.SortFunc(r.groups, func(a, b *stats.PlotSeries) int {
		return cmp.Or(cmp.Compare(binValue(b.Total, metric), binValue(a.Total, metric)), cmp.Compare(a.Key.ID, b.Key.ID), cmp.Compare(a.Key.Provider, b.Key.Provider))
	})
}

func (r *PlotRanking) selected(k stats.RankPick) *stats.PlotSeries {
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
		return widgets.Ink
	case 1:
		return widgets.Body
	case 2:
		return widgets.Dim
	default:
		return widgets.Line
	}
}

func (d *Explorer) rankList(c *ui.Context, metric string, width, height float32, hovered **stats.PlotSeries) {
	r := &d.Ranking
	ui.List(c.Key("趋势排行"), &r.rows, len(r.groups), func(i int) {
		g := r.groups[i]
		title := d.rankTitle(g.Key)
		vendor := widgets.RankedVendor(d.Query.Provider, g.Key)
		b := widgets.Action(c, "趋势排行 "+strconv.Itoa(i+1), func() { d.PickRank(g.Key) }).FillWidth().Height(33).PaddingX(6).Gap(8)
		if b.Hovered() {
			*hovered = g
			b.Tooltip(title + "\n" + BinTip(g.Total, vendor))
		}
		active := d.Query.Rank == g.Key
		if active {
			b.Background(widgets.Shade)
		}
		b.Children(func() {
			col := rankColor(i)
			if active || b.Hovered() {
				col = widgets.Ink
			}
			ui.Box(c).Size(9, 9).Shrink(0).Background(col).Radius(1)
			caption := widgets.Flex(widgets.Label(c, title, 13, widgets.Ink))
			if active {
				caption.FontWeight(700)
			}
			widgets.Label(c, BinLabel(g.Total, metric, vendor), 13, widgets.Body).Shrink(0)
		})
	}).Width(width).Height(height).Shrink(0)
}

// Durations and median rates cannot be stacked. A hovered or selected
// series is drawn against the totals so its scale stays comparable.
func (d *Explorer) drawRequestTrend(p *ui.Painter, r ui.Rect, plot *stats.RequestPlot, metric string, values []float64, focus *stats.PlotSeries, over, chosen int) {
	peak := slices.Max(values)
	if focus != nil {
		for _, b := range focus.Points {
			peak = max(peak, binValue(b, metric))
		}
	}
	lines := d.Options.TrendLines
	stack := !lines && focus == nil && len(plot.Series) > 1 && metric != "平均首字" && metric != "输出速度"
	step := r.W / float32(len(values))
	base := r.Y + r.H - 22
	bar := max(.5, min(36, step*.64))
	p.Line(r.X, base, r.X+r.W, base, 1, widgets.Line)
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
			p.Fill(ui.Rect{X: x - step/2, Y: r.Y + 4, W: step, H: base - r.Y - 4}, widgets.Shade, 1)
		}
		v := values[i]
		color := widgets.Ink
		if chosen >= 0 && i != chosen {
			color = widgets.Dim
		}
		if focus != nil {
			if v > 0 {
				p.Fill(ui.Rect{X: x - bar/2, Y: yAt(v), W: bar, H: base - yAt(v)}, widgets.Line, 1)
			}
			b = focus.Points[i]
			v = binValue(b, metric)
		}
		y := yAt(v)
		switch {
		case lines:
			if (metric == "输出速度" && b.Measured == 0) || (metric == "平均首字" && b.Timed == 0) || plot.Bins[i].At.After(d.Page.Updated) {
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
			for k, g := range d.Ranking.groups[:min(3, len(d.Ranking.groups))] {
				next := min(v, offset+binValue(g.Points[i], metric))
				if next > offset {
					p.Fill(ui.Rect{X: x - bar/2, Y: yAt(next), W: bar, H: yAt(offset) - yAt(next)}, rankColor(k), 0)
				}
				offset = next
			}
			if offset < v {
				p.Fill(ui.Rect{X: x - bar/2, Y: y, W: bar, H: yAt(offset) - y}, widgets.Line, 0)
			}
		case v > 0:
			p.Fill(ui.Rect{X: x - bar/2, Y: y, W: bar, H: base - y}, color, 1)
		}
		if i == chosen {
			p.Line(x-step/2, base, x+step/2, base, 2, widgets.Ink)
		}
		if i%tick == 0 {
			p.Text(max(r.X, min(x-16, r.X+r.W-36)), base+5, plot.Bins[i].At.Format(layout), 12, widgets.Body)
		}
	}
	if lines {
		p.StrokePath(&path, 1.8, widgets.Ink)
	}
}
