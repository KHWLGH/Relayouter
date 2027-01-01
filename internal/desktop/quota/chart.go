package quota

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Dashboard) quotaRangeMenu(c *ui.Context) {
	options := []widgets.NamedValue{{Value: "cycle", Name: "当前周期"}, {Value: "2", Name: "近 2 天"}, {Value: "7", Name: "近 7 天"}, {Value: "30", Name: "近 30 天"}, {Value: "off", Name: "关闭趋势"}}
	current := widgets.Fallback(d.Options.QuotaRange, "cycle")
	if widgets.NameOf(options, current) == current {
		options = append(options, widgets.NamedValue{Value: current, Name: "近 " + current + " 天"})
	}
	options = append(options, widgets.NamedValue{Value: "custom", Name: "自定义天数…"})
	change := func(v string) {
		d.Options.QuotaRange = v
		d.CardCycle = nil
		d.loadQuotaHistory(false)
		d.Host.SavePreferences()
	}
	widgets.SelectValue(c, "额度趋势", current, options, func(v string) {
		if v != "custom" {
			change(v)
			return
		}
		n := "14"
		s := &core.Sheet{Title: "额度趋势", Submit: "应用", Body: func(c *ui.Context) {
			widgets.Input(c, "最近天数（1 到 45）", "天数", &n)
		}}
		s.SubmitLocal = func() {
			days, err := strconv.Atoi(strings.TrimSpace(n))
			if err != nil || days < 1 || days > 45 {
				s.Issue = "请输入 1 到 45 之间的整数"
				return
			}
			change(strconv.Itoa(days))
			d.Host.PromptSheet(nil)
		}
		d.Host.PromptSheet(s)
	}).MinWidth(0).Width(120)
}

// Series keep their shade when isolated. The live and past card use
// exactly the same selection as the request jump in the footer.
func curveColor(index int) ui.Color {
	return []ui.Color{widgets.Ink, widgets.Dim, widgets.Body}[index%3]
}

func (d *Dashboard) SelectCurve(key, name string) {
	if name == "" || d.CardLine[key] == name {
		delete(d.CardLine, key)
		return
	}
	if d.CardLine == nil {
		d.CardLine = make(map[string]string)
	}
	d.CardLine[key] = name
}

func (d *Dashboard) selectQuotaWindow(key, name string, active bool) {
	delete(d.CardCycle, key)
	if active || d.CardLine[key] != name {
		d.SelectCurve(key, name)
	}
	if d.Options.QuotaRange == "off" {
		d.Options.QuotaRange = "cycle"
		d.loadQuotaHistory(false)
		d.Host.SavePreferences()
	}
}

// The meter can show spending, but the history and its even-pace guide
// always show how much allowance remains until reset.
func quotaLegend(l provider.QuotaLine, pace string) string {
	var tip strings.Builder
	tip.WriteString(i18n.F("%s剩余额度", i18n.T(windowCaption(l.Name))))
	if pace != "" {
		tip.WriteString("  " + i18n.T(pace))
	}
	last := len(l.Points) - 1
	for i := last; i >= max(0, last-7); i-- {
		p := l.Points[i]
		fmt.Fprintf(&tip, "\n%s   %.1f%%", p.At.Local().Format("01/02 15:04"), p.Left)
		if i > 0 && p.StartsCycleAfter(l.Points[i-1]) {
			tip.WriteString("  ↻ " + i18n.T("重置"))
		}
	}
	if last >= 0 && l.Points[last].ResetsAt != nil {
		tip.WriteString("\n" + i18n.T("重置时间") + "  " + l.Points[last].ResetsAt.Local().Format("01/02 15:04"))
	}
	return tip.String()
}

const curveLegendHeight = 40

func (d *Dashboard) cardCurve(c *ui.Context, q provider.SubscriptionQuota, v quotaPlot) {
	key := allowance.CardID(q)
	chosen := slices.IndexFunc(v.Lines, func(l provider.QuotaLine) bool { return l.Name == d.CardLine[key] })
	now := time.Now()
	legend := func(l provider.QuotaLine) string {
		pace := ""
		if !v.Historical() {
			pace = v.history.lines[l.Name].pace.text(now)
		}
		return quotaLegend(l, pace)
	}
	widgets.Row(c, curveLegendHeight).Gap(5).Children(func() {
		if len(v.Lines) <= 2 {
			widgets.Flex(ui.Row(c)).AlignItems(ui.Center).Gap(7).Children(func() {
				for i, l := range v.Lines {
					b := widgets.Flex(widgets.TextAction(c, "趋势窗口 "+key+" "+l.Name, func() { d.SelectCurve(key, l.Name) })).Height(30).Gap(5).Justify(ui.Start)
					widgets.Tip(c, b, legend(l))
					b.Children(func() {
						ui.Box(c).Size(12, 3).Background(curveColor(i)).Shrink(0)
						label := windowCaption(l.Name)
						if len(v.Lines) == 1 && len(l.Points) > 0 {
							label = i18n.F("剩余 %.1f%%", l.Points[len(l.Points)-1].Left)
						}
						caption := widgets.Flex(widgets.Label(c, label, 13, widgets.Ink))
						if chosen == i {
							caption.FontWeight(700)
						} else if chosen >= 0 {
							caption.TextColor(widgets.Dim)
						}
					})
				}
			})
		} else {
			options := []widgets.NamedValue{{Name: "全部窗口"}}
			for _, l := range v.Lines {
				options = append(options, widgets.NamedValue{Value: l.Name, Name: windowCaption(l.Name)})
			}
			selected := options[chosen+1].Value
			b := widgets.Flex(widgets.SelectValue(c, "趋势窗口 "+key, selected, options, func(selected string) {
				d.SelectCurve(key, selected)
			}))
			b.Description("选择趋势窗口")
		}
		if len(v.past) == 0 {
			return
		}
		for i, k := range []string{"prev", "next"} {
			if i == 1 {
				caption := "本周期"
				if v.Historical() {
					caption = fmt.Sprintf("前 %d 期", v.Picked)
				}
				widgets.Tip(c, ui.ButtonBase(c.Key("选择额度周期 "+key)).Label(i18n.T("选择额度周期")+" "+key).Cursor(ui.CursorPointer).Gap(4).Height(30), "选择历史周期").PopoverMenuButton(func(m *ui.Menu) {
					if m.Item(i18n.T("本周期")).Radio(v.Picked == 0).Chosen() {
						d.PickCycle(key, v, 0)
					}
					for i := len(v.past) - 1; i >= 0; i-- {
						r := v.past[i]
						name := r.From.Local().Format("01/02 15:04") + " – " + r.To.Local().Format("01/02 15:04")
						n := len(v.past) - i
						if m.Item(i18n.T(name)).ID(strconv.Itoa(n)).Radio(v.Picked == n).Chosen() {
							d.PickCycle(key, v, n)
						}
					}
				}).Children(func() {
					widgets.Label(c, caption, 13, widgets.Ink)
					ui.Icon(c, widgets.DownIcon).Size(13, 13).TextColor(widgets.Body)
				})
			}
			n := v.Picked + 1 - 2*i
			b := widgets.Action(c, k+" 额度周期 "+key, func() { d.PickCycle(key, v, n) }).Disabled(n < 0 || n > len(v.past)).Size(25, 28)
			widgets.Tip(c, b, []string{"上一周期", "下一周期"}[i]).Children(func() { widgets.Icon(c, k, 14, widgets.Body) })
		}
	})
	lines := slices.Clone(v.Lines)
	if chosen >= 0 {
		lines = lines[chosen : chosen+1]
	}
	if !slices.ContainsFunc(lines, func(l provider.QuotaLine) bool { return len(l.Points) > 0 }) {
		widgets.Row(c, 58).Center().Children(func() { widgets.Label(c, "这个时段暂无读数", 13, widgets.Body) })
		return
	}
	span := v.Span
	chart := d.curveBox(c, key)
	left := float32(0)
	if d.Options.QuotaTable || d.ZoomCurve == key {
		left = 44
	}
	mx, _, over := widgets.ChartPointer(c, chart)
	when := span.To
	if over {
		at := max(0, min(1, (mx-left)/max(1, chart.Bounds().W-left)))
		when = span.From.Add(time.Duration(float64(at) * float64(span.To.Sub(span.From))))
	}
	xAt := func(t time.Time) float32 {
		return max(0, min(1, float32(float64(t.Sub(span.From))/float64(span.To.Sub(span.From)))))
	}
	points := make([]provider.QuotaPoint, len(lines))
	cycles := make([]curveRange, len(lines))
	var tips []string
	for i, l := range lines {
		if len(l.Points) == 0 {
			continue
		}
		pts := l.Points
		last := pts[len(pts)-1]
		h := v.history.lines[l.Name]
		if last.ResetsAt != nil {
			start := last.At
			if last.Start != nil {
				start = *last.Start
			} else if !v.Historical() {
				start = h.cycles[len(h.cycles)-1].From
			}
			if last.ResetsAt.Sub(start) >= span.To.Sub(span.From)/12 {
				cycles[i] = curveRange{From: start, To: *last.ResetsAt}
			} else if len(lines) > 1 {
				// Keep a five-hour allowance legible over a whole week.
				begin := sort.Search(len(pts), func(j int) bool { return !pts[j].At.Before(start) })
				pts = pts[min(begin, len(pts)-1):]
				lines[i].Points = pts
			}
		}
		points[i] = nearestReading(pts, when)
		if over {
			pt := points[i]
			tips = append(tips, i18n.F("%s，%s    剩余 %.2f%%", pt.At.Local().Format("01/02 15:04"), windowCaption(l.Name), pt.Left))
			if !v.Historical() {
				if eta := h.pace.text(now); eta != "" {
					tips = append(tips, eta)
				}
			}
		}
	}
	gaps := v.gaps(lines, now)
	if over {
		for _, gap := range gaps {
			if when.Before(gap.From) || when.After(gap.To) {
				continue
			}
			tips = []string{gap.From.Local().Format("01/02 15:04") + " – " + gap.To.Local().Format("01/02 15:04"), "这段时间没有新读数"}
			break
		}
		for _, gap := range v.history.Misses {
			if when.Before(gap.From) || when.After(gap.To) {
				continue
			}
			msg := "暂无新读数"
			if gap.Held != nil {
				msg = "沿用 " + gap.Held.Local().Format("01/02 15:04") + " 的读数"
			} else if d.Options.RevealAccounts && gap.Why != "" {
				msg = gap.Why
			}
			tips = []string{gap.From.Local().Format("01/02 15:04") + " – " + gap.To.Local().Format("01/02 15:04"), msg}
			break
		}
		widgets.Tip(c, chart, strings.Join(tips, "\n"))
	}
	chart.Draw(func(p *ui.Painter, r ui.Rect) {
		r.X += left
		r.W -= left
		top, bottom := r.Y+9, r.Y+r.H-25
		for _, gap := range gaps {
			x1, x2 := xAt(gap.From), xAt(gap.To)
			if x2 > x1 {
				p.Fill(ui.Rect{X: r.X + x1*r.W, Y: top, W: (x2 - x1) * r.W, H: bottom - top}, widgets.Shade, 0)
			}
		}
		for i := 0; i < 3; i++ {
			y := top + (bottom-top)*float32(i)/2
			p.Line(r.X, y, r.X+r.W, y, 1, widgets.Line)
			if left > 0 {
				p.Text(r.X-left, y-7, strconv.Itoa(100-i*50)+"%", 12, widgets.Body)
			}
		}
		xy := func(v provider.QuotaPoint) (float32, float32) {
			return r.X + xAt(v.At)*r.W, bottom - float32(max(0, min(100, v.Left)))/100*(bottom-top)
		}
		if over {
			x := r.X + xAt(when)*r.W
			p.Line(x, top, x, bottom, 1, widgets.Dim)
		}
		for i, l := range lines {
			if len(l.Points) == 0 {
				continue
			}
			col := curveColor(max(i, chosen))
			cycle := cycles[i]
			if cycle.To.After(cycle.From) {
				start := cycle.From
				end := cycle.To
				if start.Before(span.From) {
					start = span.From
				}
				if end.After(span.To) {
					end = span.To
				}
				// The dotted reference line is the even spend from full
				// allowance to reset, clipped to the visible date range.
				if end.After(start) {
					paceY := func(at time.Time) float32 {
						ratio := float32(float64(at.Sub(cycle.From)) / float64(cycle.To.Sub(cycle.From)))
						return top + ratio*(bottom-top)
					}
					var guide ui.Path
					guide.MoveTo(r.X+xAt(start)*r.W, paceY(start)).LineTo(r.X+xAt(end)*r.W, paceY(end)).Dash(0, 2, 4)
					p.StrokePath(&guide, 1.15, col.Alpha(.56))
				}
			}
			var path, hatch ui.Path
			lastX, lastY := float32(-1), float32(0)
			hatching := len(lines) == 1 && left > 0
			for j, pt := range l.Points {
				x, y := xy(pt)
				if j == 0 || pt.StartsCycleAfter(l.Points[j-1]) {
					path.MoveTo(x, y)
				} else if x-lastX < .7 && j+1 < len(l.Points) && !l.Points[j+1].StartsCycleAfter(pt) {
					continue
				} else {
					if hatching {
						widgets.HatchSegment(&hatch, r.X, bottom, lastX, lastY, x, y)
					}
					path.LineTo(x, y)
				}
				lastX, lastY = x, y
			}
			if len(l.Points) > 1 {
				if hatching {
					p.StrokePath(&hatch, .8, widgets.Dim.Alpha(.62))
				}
				p.StrokePath(&path, 1.8, col)
			}
			x, y := xy(points[i])
			p.Fill(ui.Rect{X: x - 3, Y: y - 3, W: 6, H: 6}, col, 3)
		}
		layout := "01/02 15:04"
		p.Text(r.X, bottom+7, span.From.Local().Format(layout), 12, widgets.Body)
		if len(v.Lines) > 1 && r.W >= 220 {
			p.Text(r.X+r.W/2-24, bottom+7, i18n.T("剩余趋势"), 12, widgets.Body)
		}
		p.Text(r.X+r.W-76, bottom+7, span.To.Local().Format(layout), 12, widgets.Body)
	})
	if d.ZoomCurve == key {
		for _, l := range lines {
			if !v.Historical() {
				if say := v.history.lines[l.Name].pace.text(now); say != "" {
					widgets.Label(c, windowCaption(l.Name)+"  "+say, 13, widgets.Body).MarginTop(6)
				}
			}
		}
		if slices.ContainsFunc(cycles, func(c curveRange) bool { return c.To.After(c.From) }) {
			widgets.Label(c, "虚线表示匀速使用至重置", 12, widgets.Body).MarginY(7)
		}
	}
}

func nearestReading(points []provider.QuotaPoint, t time.Time) provider.QuotaPoint {
	i := min(len(points)-1, sort.Search(len(points), func(i int) bool { return !points[i].At.Before(t) }))
	if i > 0 && t.Sub(points[i-1].At) < points[i].At.Sub(t) {
		i--
	}
	return points[i]
}

func cardCurveHeight(height float32) float32 {
	return min(120, max(78, height-516))
}

func (d *Dashboard) curveBox(c *ui.Context, key string) ui.Element {
	_, height := c.Size()
	h := cardCurveHeight(height)
	if d.Options.QuotaTable {
		h = min(174, max(130, height*.25))
	}
	if d.ZoomCurve == key {
		h = min(height*.42, 280)
	}
	return widgets.Action(c, "额度图 "+key, func() {
		if d.ZoomCurve == key {
			d.ZoomCurve = ""
		} else {
			d.ZoomCurve = key
		}
	}).Height(h).FillWidth().Cursor(ui.CursorPointer).Description(i18n.T("点击放大或收起趋势"))
}

func (d *Dashboard) balanceCurve(c *ui.Context, key string, t *provider.BalanceTrend) {
	points := t.Points
	if len(points) < 2 {
		return
	}
	low, high := math.Inf(1), math.Inf(-1)
	for _, v := range points {
		low = min(low, v.Amount)
		high = max(high, v.Amount)
	}
	span := points[len(points)-1].At.Sub(points[0].At)
	if span <= 0 {
		return
	}
	box := d.curveBox(c, key).MarginY(10)
	if x, _, over := widgets.ChartPointer(c, box); over {
		near := points[0].At.Add(time.Duration(float64(span) * float64(x/max(1, box.Bounds().W))))
		i := min(len(points)-1, sort.Search(len(points), func(i int) bool { return !points[i].At.Before(near) }))
		if i > 0 && near.Sub(points[i-1].At) < points[i].At.Sub(near) {
			i--
		}
		widgets.Tip(c, box, fmt.Sprintf("%s   %s%.2f", points[i].At.Local().Format("01/02 15:04"), t.Currency, points[i].Amount))
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		var path ui.Path
		for i, v := range points {
			x := r.X + r.W*float32(v.At.Sub(points[0].At))/float32(span)
			y := r.Y + r.H*(1-float32((v.Amount-low)/max(1e-6, high-low)))
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		p.StrokePath(&path, 1.8, widgets.Ink)
	})
	if t.PerDay > 0 {
		widgets.Label(c, i18n.F("日均消耗 %s%.2f", t.Currency, t.PerDay), 13, widgets.Body)
	}
}
