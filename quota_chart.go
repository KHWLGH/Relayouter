package main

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
)

func (d *desktop) quotaRangeMenu(c *ui.Context) {
	options := []namedValue{{"cycle", "当前周期"}, {"2", "近 2 天"}, {"7", "近 7 天"}, {"30", "近 30 天"}, {"off", "关闭趋势"}}
	current := fallback(d.options.QuotaRange, "cycle")
	if nameOf(options, current) == current {
		options = append(options, namedValue{current, "近 " + current + " 天"})
	}
	options = append(options, namedValue{"custom", "自定义天数…"})
	change := func(v string) {
		d.options.QuotaRange = v
		d.cardCycle = nil
		d.loadQuotaHistory(false)
		d.savePreferences()
	}
	selectValue(c, "额度趋势", current, options, func(v string) {
		if v != "custom" {
			change(v)
			return
		}
		n := "14"
		s := &sheet{title: "额度趋势", submit: "应用", body: func(c *ui.Context) {
			input(c, "最近天数（1 到 45）", "天数", &n)
		}}
		s.submitLocal = func() {
			days, err := strconv.Atoi(strings.TrimSpace(n))
			if err != nil || days < 1 || days > 45 {
				s.issue = "请输入 1 到 45 之间的整数"
				return
			}
			change(strconv.Itoa(days))
			d.promptSheet(nil)
		}
		d.promptSheet(s)
	}).MinWidth(0).Width(120)
}

// Series keep their shade when isolated. The live and past card use
// exactly the same selection as the request jump in the footer.
func curveColor(index int) ui.Color {
	return []ui.Color{ink, dim, body}[index%3]
}

func (d *desktop) selectCurve(key, name string) {
	if name == "" || d.cardLine[key] == name {
		delete(d.cardLine, key)
		return
	}
	if d.cardLine == nil {
		d.cardLine = make(map[string]string)
	}
	d.cardLine[key] = name
}

func (d *desktop) selectQuotaWindow(key, name string, active bool) {
	delete(d.cardCycle, key)
	if active || d.cardLine[key] != name {
		d.selectCurve(key, name)
	}
	if d.options.QuotaRange == "off" {
		d.options.QuotaRange = "cycle"
		d.loadQuotaHistory(false)
		d.savePreferences()
	}
}

func quotaLegend(l provider.QuotaLine, used bool, pace string) string {
	var tip strings.Builder
	tip.WriteString(l.Name)
	if used {
		tip.WriteString("  ·  已用")
	} else {
		tip.WriteString("  ·  剩余")
	}
	if pace != "" {
		tip.WriteString("  ·  " + pace)
	}
	last := len(l.Points) - 1
	for i := last; i >= max(0, last-7); i-- {
		p := l.Points[i]
		value := p.Left
		if used {
			value = 100 - value
		}
		fmt.Fprintf(&tip, "\n%s   %.1f%%", p.At.Local().Format("01/02 15:04"), value)
		if i > 0 && p.StartsCycleAfter(l.Points[i-1]) {
			tip.WriteString("  ↻ 重置")
		}
	}
	if last >= 0 && l.Points[last].ResetsAt != nil {
		tip.WriteString("\n重置时间  " + l.Points[last].ResetsAt.Local().Format("01/02 15:04"))
	}
	return tip.String()
}

func (d *desktop) cardCurve(c *ui.Context, q provider.SubscriptionQuota, v quotaPlot) {
	key := cardID(q)
	chosen := slices.IndexFunc(v.lines, func(l provider.QuotaLine) bool { return l.Name == d.cardLine[key] })
	now := time.Now()
	legend := func(l provider.QuotaLine) string {
		pace := ""
		if !v.historical() {
			pace = v.history.lines[l.Name].pace.text(now)
		}
		return quotaLegend(l, d.options.QuotaUsed, pace)
	}
	row(c, 40).Gap(5).Children(func() {
		if len(v.lines) <= 2 {
			flex(ui.Row(c)).AlignItems(ui.Center).Gap(7).Children(func() {
				for i, l := range v.lines {
					b := flex(action(c, "趋势窗口 "+key+" "+l.Name, func() { d.selectCurve(key, l.Name) })).Height(30).Gap(5).Justify(ui.Start)
					if b.Hovered() {
						b.Tooltip(legend(l))
					}
					b.Children(func() {
						ui.Box(c).Size(12, 3).Background(curveColor(i)).Shrink(0)
						caption := flex(label(c, l.Name, 13, ink))
						if chosen == i {
							caption.FontWeight(700)
						} else if chosen >= 0 {
							caption.TextColor(dim)
						}
					})
				}
			})
		} else {
			names := []string{"全部窗口"}
			for _, l := range v.lines {
				names = append(names, l.Name)
			}
			selected := names[chosen+1]
			b := flex(ui.Select(c.Key("趋势窗口 "+key), &selected, names)).Label("趋势窗口").Height(30).FontSize(13).Background(soft).Border(1, line).OnChange(func() {
				if selected == names[0] {
					selected = ""
				}
				d.selectCurve(key, selected)
			})
			if b.Hovered() && chosen >= 0 {
				b.Tooltip(legend(v.lines[chosen]))
			}
		}
		if len(v.past) == 0 {
			return
		}
		for i, k := range []string{"prev", "next"} {
			if i == 1 {
				caption := "本周期"
				if v.historical() {
					caption = fmt.Sprintf("前 %d 期", v.picked)
				}
				ui.ButtonBase(c.Key("选择额度周期 " + key)).Label("选择额度周期 " + key).Cursor(ui.CursorPointer).Gap(4).Height(30).Tooltip("选择历史周期").PopoverMenuButton(func(m *ui.Menu) {
					if m.Item("本周期").Radio(v.picked == 0).Chosen() {
						d.pickCycle(key, v, 0)
					}
					for i := len(v.past) - 1; i >= 0; i-- {
						r := v.past[i]
						name := r.from.Local().Format("01/02 15:04") + " – " + r.to.Local().Format("01/02 15:04")
						n := len(v.past) - i
						if m.Item(name).ID(strconv.Itoa(n)).Radio(v.picked == n).Chosen() {
							d.pickCycle(key, v, n)
						}
					}
				}).Children(func() {
					label(c, caption, 13, ink)
					ui.Icon(c, downIcon).Size(13, 13).TextColor(body)
				})
			}
			n := v.picked + 1 - 2*i
			b := action(c, k+" 额度周期 "+key, func() { d.pickCycle(key, v, n) }).Disabled(n < 0 || n > len(v.past)).Size(25, 28)
			b.Tooltip([]string{"上一周期", "下一周期"}[i]).Children(func() { icon(c, k, 14, body) })
		}
	})
	lines := slices.Clone(v.lines)
	if chosen >= 0 {
		lines = lines[chosen : chosen+1]
	}
	if !slices.ContainsFunc(lines, func(l provider.QuotaLine) bool { return len(l.Points) > 0 }) {
		row(c, 58).Center().Children(func() { label(c, "这个时段暂无读数", 13, body) })
		return
	}
	span := v.span
	chart := d.curveBox(c, key)
	left := float32(0)
	if d.options.QuotaTable || d.zoomCurve == key {
		left = 44
	}
	mx, _, over := chart.PointerPosition()
	when := span.to
	if over {
		at := max(0, min(1, (mx-left)/max(1, chart.Bounds().W-left)))
		when = span.from.Add(time.Duration(float64(at) * float64(span.to.Sub(span.from))))
	}
	xAt := func(t time.Time) float32 {
		return max(0, min(1, float32(float64(t.Sub(span.from))/float64(span.to.Sub(span.from)))))
	}
	value := func(pt provider.QuotaPoint) float64 {
		if d.options.QuotaUsed {
			return 100 - pt.Left
		}
		return pt.Left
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
			} else if !v.historical() {
				start = h.cycles[len(h.cycles)-1].from
			}
			if last.ResetsAt.Sub(start) >= span.to.Sub(span.from)/12 {
				cycles[i] = curveRange{from: start, to: *last.ResetsAt}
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
			tips = append(tips, fmt.Sprintf("%s   ·   %s    %.2f%%", pt.At.Local().Format("01/02 15:04"), l.Name, value(pt)))
			if !v.historical() {
				if eta := h.pace.text(now); eta != "" {
					tips = append(tips, eta)
				}
			}
		}
	}
	gaps := v.gaps(lines, now)
	if over {
		for _, gap := range gaps {
			if when.Before(gap.from) || when.After(gap.to) {
				continue
			}
			tips = []string{gap.from.Local().Format("01/02 15:04") + " – " + gap.to.Local().Format("01/02 15:04"), "这段时间没有新读数"}
			break
		}
		for _, gap := range v.history.Misses {
			if when.Before(gap.From) || when.After(gap.To) {
				continue
			}
			msg := "暂无新读数"
			if gap.Held != nil {
				msg = "沿用 " + gap.Held.Local().Format("01/02 15:04") + " 的读数"
			} else if d.options.RevealAccounts && gap.Why != "" {
				msg = gap.Why
			}
			tips = []string{gap.From.Local().Format("01/02 15:04") + " – " + gap.To.Local().Format("01/02 15:04"), msg}
			break
		}
		chart.Tooltip(strings.Join(tips, "\n"))
	}
	chart.Draw(func(p *ui.Painter, r ui.Rect) {
		r.X += left
		r.W -= left
		top, bottom := r.Y+9, r.Y+r.H-25
		for _, gap := range gaps {
			x1, x2 := xAt(gap.from), xAt(gap.to)
			if x2 > x1 {
				p.Fill(ui.Rect{X: r.X + x1*r.W, Y: top, W: (x2 - x1) * r.W, H: bottom - top}, shade, 0)
			}
		}
		for i := 0; i < 3; i++ {
			y := top + (bottom-top)*float32(i)/2
			p.Line(r.X, y, r.X+r.W, y, 1, line)
			if left > 0 {
				p.Text(r.X-left, y-7, strconv.Itoa(100-i*50)+"%", 12, body)
			}
		}
		xy := func(v provider.QuotaPoint) (float32, float32) {
			return r.X + xAt(v.At)*r.W, bottom - float32(max(0, min(100, value(v))))/100*(bottom-top)
		}
		if over {
			x := r.X + xAt(when)*r.W
			p.Line(x, top, x, bottom, 1, dim)
		}
		for i, l := range lines {
			if len(l.Points) == 0 {
				continue
			}
			col := curveColor(max(i, chosen))
			cycle := cycles[i]
			if cycle.to.After(cycle.from) {
				start := cycle.from
				end := cycle.to
				if start.Before(span.from) {
					start = span.from
				}
				if end.After(span.to) {
					end = span.to
				}
				// The dotted reference line is the even spend from full
				// allowance to reset, clipped to the visible date range.
				if end.After(start) {
					paceY := func(at time.Time) float32 {
						ratio := float32(float64(at.Sub(cycle.from)) / float64(cycle.to.Sub(cycle.from)))
						if d.options.QuotaUsed {
							ratio = 1 - ratio
						}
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
						hatchSegment(&hatch, r.X, bottom, lastX, lastY, x, y)
					}
					path.LineTo(x, y)
				}
				lastX, lastY = x, y
			}
			if len(l.Points) > 1 {
				if hatching {
					p.StrokePath(&hatch, .8, dim.Alpha(.62))
				}
				p.StrokePath(&path, 1.8, col)
			}
			x, y := xy(points[i])
			p.Fill(ui.Rect{X: x - 3, Y: y - 3, W: 6, H: 6}, col, 3)
		}
		layout := "01/02 15:04"
		p.Text(r.X, bottom+7, span.from.Local().Format(layout), 12, body)
		p.Text(r.X+r.W-76, bottom+7, span.to.Local().Format(layout), 12, body)
	})
	if d.zoomCurve == key {
		for _, l := range lines {
			if !v.historical() {
				if say := v.history.lines[l.Name].pace.text(now); say != "" {
					label(c, l.Name+" · "+say, 13, body).MarginTop(6)
				}
			}
		}
		if slices.ContainsFunc(cycles, func(c curveRange) bool { return c.to.After(c.from) }) {
			label(c, "虚线表示匀速使用至重置", 12, body).MarginY(7)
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

func (d *desktop) curveBox(c *ui.Context, key string) ui.Element {
	_, height := c.Size()
	h := min(120, max(78, height-516))
	if d.options.QuotaTable {
		h = min(174, max(130, height*.25))
	}
	if d.zoomCurve == key {
		h = min(height*.42, 280)
	}
	return action(c, "额度图 "+key, func() {
		if d.zoomCurve == key {
			d.zoomCurve = ""
		} else {
			d.zoomCurve = key
		}
	}).Height(h).FillWidth().Cursor(ui.CursorPointer).Tooltip("点击放大或收起趋势")
}

func (d *desktop) balanceCurve(c *ui.Context, key string, t *provider.BalanceTrend) {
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
	if x, _, over := box.PointerPosition(); over {
		near := points[0].At.Add(time.Duration(float64(span) * float64(x/max(1, box.Bounds().W))))
		i := min(len(points)-1, sort.Search(len(points), func(i int) bool { return !points[i].At.Before(near) }))
		if i > 0 && near.Sub(points[i-1].At) < points[i].At.Sub(near) {
			i--
		}
		box.Tooltip(fmt.Sprintf("%s   %s%.2f", points[i].At.Local().Format("01/02 15:04"), t.Currency, points[i].Amount))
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
		p.StrokePath(&path, 1.8, ink)
	})
	if t.PerDay > 0 {
		label(c, fmt.Sprintf("日均消耗 %s%.2f", t.Currency, t.PerDay), 13, body)
	}
}
