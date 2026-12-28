package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) overview(c *ui.Context, width float32) {
	p := d.page
	if d.options.Through && p.Through != nil {
		p = p.Through
	}
	_, h := c.Size()
	visible := h - captionHeight - usageHeaderHeight
	if d.wrapPeriodBar(width) {
		visible -= periodRowHeight
	}
	visible -= d.banner(c, p)
	visible -= d.quotaStrip(c, width)
	if p.Sum.Calls == 0 && p.Sum.Tokens == 0 {
		row(c, 130).Gap(18).Children(func() {
			flex(ui.Column(c)).Gap(8).Children(func() {
				heading(c, "这段时间没有计入用量的请求")
				note := "统计网关、应用上报和已授权的本机会话"
				if d.options.Through {
					note = "当前只统计经 Magpie 和应用上报的请求"
				}
				label(c, note, 14, body)
			})
			if d.options.Through {
				button(c, "显示全部来源", false, func() { d.options.Through = false; d.savePreferences() })
			} else {
				button(c, "会话读取权限", false, func() { d.visit("Advanced", "会话权限") })
			}
			if d.query.Period != usage.All {
				button(c, "查看全部历史", false, func() { d.choosePeriod(usage.All, string(usage.All)) })
			}
		})
		if len(p.Rows) > 0 {
			rule(c)
			d.recentRequests(c, p)
		}
		return
	}
	visible -= d.summary(c, p, width) + 1
	rule(c)
	height := min(235, max(148, h*.30))
	if fit := visible - trendHeaderHeight - 8; fit >= 105 {
		height = min(height, fit)
	}
	if width >= 760 && len(p.Models) > 0 {
		gap := min(26, width*.025)
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(gap).Children(func() {
			flex(ui.Column(c)).Children(func() { d.usageChart(c, p, height) })
			ui.Box(c).Width(1).Height(height + trendHeaderHeight - 14).MarginTop(14).Background(line)
			ui.Column(c).Width(width * .31).Children(func() { d.usageShare(c, p, height) })
		})
	} else {
		d.usageChart(c, p, height)
		if len(p.Models) > 0 {
			rule(c)
			d.usageShare(c, p, 208)
			ui.Box(c).Height(18)
		}
	}
	rule(c)
	d.overviewLinks(c, p)
	d.recentRequests(c, p)
	rule(c)
	d.breakdown(c, p)
	row(c, 62).Gap(18).Children(func() {
		action(c, "直连请求", func() { q := d.base(); q.Source = usage.SourceSession; d.requests(q) }).PaddingY(10).Children(func() {
			label(c, "查看未经过 Magpie 的请求", 14, body)
		})
		ui.Spacer(c)
		button(c, "年度回顾", false, func() {
			now := time.Now()
			year := now.Year()
			if now.Month() == time.January {
				year--
			}
			d.showRecap(year)
		})
		action(c, "清空统计", func() { d.clearUsage("", "") }).Padding(8).Children(func() { label(c, "清空统计", 14, body) })
	})
}

func (d *desktop) recentRequests(c *ui.Context, p *stats.Page) {
	d.overviewHeading(c, "最近请求", 58).Children(func() {
		heading(c, "最近请求")
		ui.Spacer(c)
		action(c, "全部记录", func() {
			q := d.base()
			q.Through = d.options.Through
			d.requests(q)
		}).Height(36).Gap(9).Children(func() {
			label(c, "全部记录", 14, ink)
			icon(c, "next", 17, ink)
		})
	})
	if len(p.Rows) > 0 {
		tableHeader(c, true)
		for i, r := range p.Rows[:min(4, len(p.Rows))] {
			d.requestRow(c, i, r, true)
		}
	}
}

func (d *desktop) countTokens(all, in, out int) int {
	if d.options.WithCache {
		return all
	}
	return in + out
}

func (d *desktop) tokenMenu(m *ui.Menu) {
	for i, name := range []string{"仅输入与输出", "计入缓存读写"} {
		with := i == 1
		if m.Item(name).Radio(d.options.WithCache == with).Chosen() {
			d.options.WithCache = with
			d.savePreferences()
		}
	}
}

func (d *desktop) scopeMenu(m *ui.Menu) {
	for i, name := range []string{"全部来源", "经 Magpie 及应用上报"} {
		through := i == 1
		if m.Item(name).Radio(d.options.Through == through).Chosen() {
			d.options.Through = through
			d.savePreferences()
		}
	}
	m.Separator()
	if m.Item("查看直连请求").Chosen() {
		q := d.base()
		q.Source = usage.SourceSession
		d.requests(q)
	}
	if m.Item("会话读取权限").Chosen() {
		d.visit("Advanced", "会话权限")
	}
}

func echo(c *ui.Context, number, unit string, x, y, size float32) {
	for _, offset := range []float32{tokens.Decoration.EchoOffset[0], 0} {
		color := skyInk
		if offset > 0 {
			color = ui.Hex("#F6F6F6")
		}
		ui.Row(c).Absolute().Left(x + offset).Top(y + offset).Gap(10).AlignItems(ui.End).Children(func() {
			label(c, number, size, color).FontWeight(730).LetterSpacing(-size * .056)
			if unit != "" {
				label(c, unit, size*.43, color).FontWeight(700).LetterSpacing(-2).MarginBottom(size * .113)
			}
		})
	}
}

func crosses(c *ui.Context) {
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Draw(func(p *ui.Painter, r ui.Rect) {
		for _, x := range []float32{r.X + 16, r.X + r.W - 16} {
			for _, y := range []float32{r.Y + 16, r.Y + r.H - 16} {
				p.Line(x-4, y, x+4, y, 1.3, ui.Hex("#FBFBFB"))
				p.Line(x, y-4, x, y+4, 1.3, ui.Hex("#FBFBFB"))
			}
		}
	})
}
func (d *desktop) banner(c *ui.Context, p *stats.Page) float32 {
	w, wh := c.Size()
	h := min(tokens.Sizes.HeroHeight, max(136, min(wh*.25, w*.18)))
	k := h / tokens.Sizes.HeroHeight
	ui.Box(c).FillWidth().Height(h).Shrink(0).Background(sky).Clip().Children(func() {
		ui.Image(c, art).Absolute().Right(0).Top(0).Size(3*h, h).Fit(ui.Cover)
		ui.Box(c).Absolute().Right(3*h-96).Top(0).Size(97, h).Gradient(sky, sky.Alpha(0), 90)
		// Original rain overlay, anchored to the right edge of the artwork.
		ui.Box(c).Absolute().Right(0).Top(0).Size(720, h).Draw(func(p *ui.Painter, r ui.Rect) {
			var rain ui.Path
			for _, v := range [][3]float32{
				{-714, 89, 23}, {-666, 5, 46}, {-673, 87, 13}, {-590, 14, 8}, {-609, 73, 29},
				{-628, 171, 44}, {-529, 110, 21}, {-478, 27, 42}, {-470, 169, 33}, {-432, 115, 12},
				{-375, 152, 33}, {-347, 86, 22}, {-281, 188, 26},
			} {
				x, y := r.X+r.W+v[0]*k, r.Y+v[1]*k
				rain.MoveTo(x, y).LineTo(x-v[2]*k*tokens.Decoration.RainSlope, y+v[2]*k)
			}
			p.StrokePath(&rain, .85, ui.Hex("#FFFFFF").Alpha(.7))
		})
		crosses(c)
		title := periodName(d.query.Period)
		switch d.query.Period {
		case usage.Today:
			title = "今日"
		case usage.All:
			title = "全历史"
		}
		if d.query.Period.IsRange() {
			now := time.Now().In(usage.Zone(""))
			title = periodDisplay(d.query.Period, now)
		}
		cacheLabel := "不含缓存"
		if d.options.WithCache {
			cacheLabel = "含缓存"
		}
		source := "全部来源"
		if d.options.Through {
			source = "经 Magpie"
		}
		ui.Row(c).Absolute().Left(28).Top(h * .085).Height(30).Gap(14).AlignItems(ui.Center).Children(func() {
			label(c, title+" Token 总量", 16, skyInk).FontWeight(680)
			ui.Box(c).Size(1, 14).Background(skyInk.Alpha(.32))
			for _, v := range []struct {
				key, name, tip string
				value          *bool
				menu           func(*ui.Menu)
			}{
				{"Token 口径", cacheLabel, "切换是否计入缓存读写", &d.options.WithCache, d.tokenMenu},
				{"统计来源", source, "切换全部来源与仅经 Magpie 及应用上报", &d.options.Through, d.scopeMenu},
			} {
				b := ui.ButtonBase(c.Key(v.key)).Label(v.key).Height(29).Gap(6).PaddingX(4).Radius(3).Cursor(ui.CursorPointer)
				if b.Hovered() {
					b.Background(skyInk.Alpha(.09))
				}
				b.OnClick(func() {
					*v.value = !*v.value
					d.savePreferences()
				}).PopoverMenu(v.menu).Tooltip(v.tip + "，右键查看更多选项").Children(func() {
					label(c, v.name, 13, skyInk)
					icon(c, "请求路由", 13, skyInk)
				})
			}
		})
		value, unit := "—", ""
		if p != nil {
			value, unit = compactNum(d.countTokens(p.Sum.Tokens, p.Sum.Input, p.Sum.Output))
		}
		echo(c, value, unit, 27, h*.255, tokens.Type.Hero*k*.92)
		if p == nil || p.Sum.Calls == 0 && p.Sum.Tokens == 0 {
			return
		}
		ui.ButtonBase(c.Key("总量查看明细")).Absolute().Left(26).Top(h*.28).Size(h*1.55, h*.43).Cursor(ui.CursorPointer).Tooltip("查看精确 Token 明细").OnClick(func() {
			d.tokenDetailsOpen = !d.tokenDetailsOpen
		})
		ui.Row(c).Absolute().Left(29).Top(h * .73).Height(26).AlignItems(ui.Center).Gap(10).Children(func() {
			previous := p.ComparedIO
			if d.options.WithCache {
				previous = p.Compared
			}
			if previous > 0 {
				rate := float64(d.countTokens(p.Sum.Tokens, p.Sum.Input, p.Sum.Output))/float64(previous) - 1
				name := "较上期"
				if d.query.Period == usage.Today {
					name = "较昨日同期"
				}
				arrow := "up"
				if rate < 0 {
					arrow = "down"
				}
				if rate != 0 {
					icon(c, arrow, 17, skyInk)
				}
				label(c, fmt.Sprintf("%.1f%%", math.Abs(rate)*100), 16, skyInk).FontWeight(690)
				label(c, name, 13, skyInk).MarginRight(12)
			}
			d.tokenDetails(c, p.Sum)
		})
	})
	return h
}

var downIcon = symbol("M5 9L12 16L19 9")

func (d *desktop) tokenDetails(c *ui.Context, m stats.Metrics) {
	note := "输入 " + shortNum(m.Input) + "   ·   输出 " + shortNum(m.Output)
	if d.options.WithCache {
		note += "   ·   缓存 " + shortNum(m.Read+m.Write)
	}
	anchor := action(c, "Token 明细", func() {
		d.tokenDetailsOpen = !d.tokenDetailsOpen
	}).Height(28).PaddingX(3).Gap(5).Tooltip("查看精确用量、缓存写入和推理 Token")
	anchor.Children(func() {
		label(c, note, 13, skyInk)
		ui.Icon(c, downIcon).Size(13, 13).TextColor(skyInk)
	})
	if !d.tokenDetailsOpen {
		return
	}
	ui.PopoverBase(c, anchor, &d.tokenDetailsOpen, func(panel ui.Element) {
		panel.Width(318).Padding(15, 19).MarginTop(6).Border(1, line).Radius(5).Background(paper).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .15))
		row(c, 36).Children(func() {
			heading(c, "Token 明细")
			ui.Spacer(c)
			label(c, number(d.countTokens(m.Tokens, m.Input, m.Output)), 17, ink).FontWeight(660)
		})
		rule(c)
		for _, v := range []struct {
			title  string
			amount int
			metric string
		}{
			{"输入", m.Input, ""}, {"输出", m.Output, ""}, {"其中推理", m.Reasoning, "推理 Token"},
			{"缓存读取", m.Read, "缓存读取"}, {"缓存写入", m.Write, ""}, {"其中 1 小时写入", m.WriteHour, ""},
		} {
			if v.title == "其中 1 小时写入" && v.amount == 0 {
				continue
			}
			line := row(c, 34)
			if v.metric != "" {
				line.Label("查看" + v.metric + "趋势").Cursor(ui.CursorPointer).Tooltip("查看" + v.metric + "趋势").OnClick(func() {
					d.trendMetric = v.metric
					d.tokenDetailsOpen = false
				})
				if line.Hovered() {
					line.Background(shade)
				}
			}
			line.Children(func() {
				if v.title == "其中推理" || v.title == "其中 1 小时写入" {
					ui.Box(c).Width(14)
				}
				label(c, v.title, 14, body)
				if v.metric != "" {
					icon(c, "next", 14, body)
				}
				ui.Spacer(c)
				label(c, number(v.amount), 14, ink).Font(tokens.Font.Mo)
			})
		}
		rule(c)
		ui.Checkbox(c.Key("明细计入缓存"), &d.options.WithCache, "总量计入缓存读写").MarginTop(12).OnChange(d.savePreferences)
	})
}

func performanceTip(m stats.Metrics) string {
	tip := ""
	if m.TPS > 0 {
		tip += fmt.Sprintf("\n输出中位速度 %.1f Token/s  ·  实测 %d 次", m.TPS, m.Measured)
	}
	if m.FloorTPS > 0 {
		tip += fmt.Sprintf("\n速度下限 ≥ %.1f Token/s  ·  估算 %d 次", m.FloorTPS, m.Estimated)
	}
	if m.UpBytes+m.DownBytes > 0 {
		tip += "\n上行 " + byteLabel(m.UpBytes) + "  ·  下行 " + byteLabel(m.DownBytes)
	}
	return tip
}

// A status link uses the same filters as the Requests page, including
// the overview's source selection and custom date range.
func (d *desktop) openMetric(outcome, measure string) {
	q := d.base()
	q.Through, q.Outcome, q.Measure = d.options.Through, outcome, measure
	d.requests(q)
}

func (d *desktop) requestLinks(c *ui.Context, m stats.Metrics, tip string) {
	type link struct {
		id, name, short string
		count           int
	}
	links := []link{
		{"failed", "失败", "失败", m.Errors},
		{"retried", "重试成功", "重试", m.Retried},
		{"canceled", "取消", "取消", m.Canceled},
	}
	row(c, 21).Gap(8).Children(func() {
		n := 0
		for _, l := range links {
			if l.count <= 0 {
				continue
			}
			if n == 2 {
				break
			}
			n++
			title := shortNum(l.count) + " " + l.short
			help := number(l.count) + " 次" + l.name + "，点击查看请求"
			if l.id == "failed" {
				help += "\n失败列表也包含重试后成功的请求"
			}
			flex(action(c, "查看"+l.name+"请求", func() { d.openMetric(l.id, "") })).Height(21).Justify(ui.Start).Tooltip(help + "\n" + tip).Children(func() {
				flex(label(c, title, 13, body))
			})
		}
	})
}

func (d *desktop) metricMenu(m *ui.Menu, ids ...string) {
	for _, id := range ids {
		if m.Item("查看" + nameOf(requestMeasures, id) + "的请求").Chosen() {
			d.openMetric("", id)
		}
	}
}

func byteLabel(n int64) string {
	value := float64(n)
	for _, u := range []string{"B", "KiB", "MiB", "GiB", "TiB"} {
		if value < 1024 || u == "TiB" {
			if u == "B" {
				return fmt.Sprintf("%d B", n)
			}
			return fmt.Sprintf("%.1f %s", value, u)
		}
		value /= 1024
	}
	return ""
}

func (d *desktop) summary(c *ui.Context, p *stats.Page, width float32) float32 {
	m := p.Sum
	costNote := "按有效单价估算"
	if m.Unpriced > 0 {
		costNote = number(m.Unpriced) + " 次未计价"
	}
	cacheNote := "未提供命中率"
	if m.HasCache {
		cacheNote = "命中率 " + usage.HitPct(m.HitRate)
	} else if m.Write > 0 {
		cacheNote = "写入 " + shortNum(m.Write)
	}
	cost := trendLabel("预估费用", m.Cost)
	if m.Calls > 0 && m.Cost == 0 && m.Unpriced == m.Calls {
		cost = "—"
	}
	requestTip := fmt.Sprintf("%d 次失败 · %d 次重试成功 · %d 次取消", m.Errors, m.Retried, m.Canceled)
	if m.Loops > 0 {
		requestTip += fmt.Sprintf("\n其中 %d 次因回复循环而中止", m.Loops)
	}
	if m.Credited > 0 {
		requestTip += fmt.Sprintf("\n%g 积分 · %d 次有读数", m.Credits, m.Credited)
	}
	if m.TTFT > 0 {
		requestTip += "\n平均首字 " + seconds(m.TTFT)
	}
	if m.P95 > 0 {
		requestTip += "  ·  P95 " + seconds(m.P95)
	}
	requestTip += performanceTip(m)
	type metricTile struct{ title, value, note, tip string }
	items := []metricTile{
		{"请求次数", number(m.Calls), "查看请求记录", requestTip + "\n点击查看请求，右键选择状态"},
		{"预估费用", cost, costNote, costDetails(m.Cost, "")},
		{"缓存读取", shortNum(m.Read), cacheNote, "读取 " + number(m.Read) + " · 写入 " + number(m.Write) + " · 1 小时写入 " + number(m.WriteHour)},
		{"推理 Token", shortNum(m.Reasoning), "计入输出", number(m.Reasoning) + " Token，已包含在输出 Token 中"},
	}
	if m.HasCache {
		items[2].title = "缓存命中率"
		items[2].value = usage.HitPct(m.HitRate)
		items[2].note = "读取 " + shortNum(m.Read)
	}
	if m.Timed > 0 && m.TTFT > 0 {
		note := number(m.Timed) + " 次有读数"
		if m.P95 > 0 {
			note = "P95  " + seconds(m.P95)
		}
		items[3] = metricTile{"平均首字耗时", seconds(m.TTFT), note, requestTip}
	}
	_, h := c.Size()
	height := min(124, max(110, h*.185))
	row(c, height).Gap(min(22, max(10, (width-400)/16))).Children(func() {
		for i, v := range items {
			if i > 0 {
				ui.Box(c).Width(1).Height(55).Shrink(0).Background(line)
			}
			item := ui.ButtonBase(c.Key(v.title + "趋势")).Label(v.title + "趋势").Cursor(ui.CursorPointer).Radius(4)
			if item.Hovered() {
				item.Background(shade)
			}
			missing := v.title == "预估费用" && m.Unpriced > 0 && len(p.Models) > 0
			toggle := func() {
				if d.trendMetric == v.title {
					d.trendMetric = ""
				} else {
					d.trendMetric = v.title
				}
			}
			if missing {
				d.pricePicker(c, item, func() map[string]int {
					totals := map[string]int{}
					for _, model := range p.Models {
						if model.Unpriced > 0 {
							totals[model.ID] += d.countTokens(model.Tokens, model.Input, model.Output)
						}
					}
					return totals
				})
				item.PopoverMenu(func(m *ui.Menu) {
					d.metricMenu(m, "unpriced")
					if m.Item("费用趋势").Chosen() {
						toggle()
					}
				})
			} else if v.title == "请求次数" {
				item.OnClick(func() { d.openMetric("", "") }).PopoverMenu(func(m *ui.Menu) {
					if m.Item("请求趋势").Chosen() {
						toggle()
					}
					m.Separator()
					for _, o := range outcomes {
						if m.Item("查看" + o.name + "请求").Chosen() {
							d.openMetric(o.id, "")
						}
					}
				})
			} else {
				item.OnClick(toggle)
				switch v.title {
				case "缓存命中率", "缓存读取":
					item.PopoverMenu(func(m *ui.Menu) {
						d.metricMenu(m, "cache-read", "cache-write", "cache-miss", "cache-unknown")
					})
				case "平均首字耗时":
					item.PopoverMenu(func(m *ui.Menu) { d.metricMenu(m, "timed", "reasoning") })
				case "推理 Token":
					item.PopoverMenu(func(m *ui.Menu) { d.metricMenu(m, "reasoning") })
				}
			}
			flex(item).Height(87).Gap(6).Justify(ui.Start).Tooltip(v.tip).Children(func() {
				flex(ui.Column(c)).Gap(6).Children(func() {
					row(c, 20).Gap(5).Children(func() {
						t := label(c, v.title, 14, body)
						if d.trendMetric == v.title {
							t.TextColor(ink).FontWeight(700)
						}
						if missing {
							ui.Icon(c, downIcon).Size(14, 14).TextColor(body)
						}
					})
					size := float32(25)
					if width < 640 && len(v.value) > 7 {
						size = 21
					}
					label(c, v.value, size, ink).FontWeight(680).LetterSpacing(-.8).Tooltip(v.value)
					switch {
					case v.title == "请求次数" && m.Errors+m.Retried+m.Canceled > 0:
						d.requestLinks(c, m, requestTip)
					case v.title == "缓存命中率" && m.Read > 0:
						action(c, "查看缓存读取请求", func() { d.openMetric("", "cache-read") }).Height(21).Gap(5).Justify(ui.Start).Tooltip("查看读取缓存的请求，右键选择其他缓存条件").Children(func() {
							label(c, v.note, 13, body)
							icon(c, "next", 13, body)
						})
					default:
						label(c, v.note, 13, body).Tooltip(v.tip)
					}
				})
				if width >= 990 && len(p.Series) > 1 {
					d.metricBars(c, p.Series, v.title)
				}
			})
		}
	})
	return height
}

const trendHeaderHeight = 60

func (d *desktop) metricBars(c *ui.Context, series []stats.Point, metric string) {
	ui.Box(c).Size(76, 34).Draw(func(p *ui.Painter, r ui.Rect) {
		// Reduce a long time series to at most one peak per visible bar.
		n := min(20, len(series))
		var bars [20]float64
		high := 0.0
		for i, point := range series {
			at := i * n / len(series)
			bars[at] = max(bars[at], d.trendValue(metric, point))
			high = max(high, bars[at])
		}
		if high == 0 {
			return
		}
		step := r.W / float32(n)
		for i, v := range bars[:n] {
			h := max(1, float32(v/high)*r.H)
			col := dim
			if v >= .58*high {
				col = ink
			}
			p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y + r.H - h, W: min(5, step*.65), H: h}, col, 0)
		}
	})
}

func (d *desktop) usageChart(c *ui.Context, p *stats.Page, height float32) {
	metric := fallback(d.trendMetric, "Token")
	stacked := !d.options.Lines && metric == "Token"
	row(c, trendHeaderHeight).Gap(12).Children(func() {
		ui.ButtonBase(c.Key("趋势指标")).Height(34).Gap(9).Label("趋势指标").Cursor(ui.CursorPointer).PopoverMenuButton(func(m *ui.Menu) {
			for _, name := range []string{"Token", "请求次数", "预估费用", "缓存读取", "推理 Token", "缓存命中率", "平均首字耗时", "输出速度", "上行流量", "下行流量"} {
				if m.Item(name).Radio(metric == name).Chosen() {
					d.trendMetric = name
					if name == "Token" {
						d.trendMetric = ""
					}
				}
			}
		}).Children(func() {
			heading(c, metric+" 趋势")
			ui.Icon(c, downIcon).Size(16, 16).TextColor(body)
		})
		if metric != "Token" {
			button(c, "返回 Token", false, func() { d.trendMetric = "" })
		}
		ui.Spacer(c)
		if stacked {
			for i, name := range []string{"输入", "输出"} {
				col := dim
				if i == 1 {
					col = ink
				} else if d.options.WithCache {
					name = "输入与缓存"
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(9, 9).Background(col)
					label(c, name, 13, body)
				})
			}
		} else if metric == "Token" && len(p.Previous) > 0 {
			legend(c, periodName(p.Query.Period), false)
			prior := "上期"
			if p.Query.Period == usage.Today {
				prior = "昨天"
			}
			legend(c, prior, true)
		}
		if metric == "Token" {
			lineName := "折线"
			if len(p.Previous) > 0 {
				lineName = "对比"
			}
			ui.Row(c).Gap(2).MarginLeft(10).Children(func() {
				for i, name := range []string{"堆叠", lineName} {
					segment(c, name, name, d.options.Lines == (i == 1), func() { d.options.Lines = i == 1; d.savePreferences() })
				}
			})
		}
	})
	if stacked {
		d.stack(c, p, height)
	} else {
		d.trend(c, p, height)
	}
	ui.Box(c).Height(18)
}

func (d *desktop) openBucket(p *stats.Page, at time.Time) {
	at = at.In(usage.Zone(""))
	if at.After(p.Updated) {
		return
	}
	end := at.AddDate(0, 0, 1)
	switch p.Bucket {
	case "hour":
		end = at.Add(time.Hour)
	case "week":
		end = at.AddDate(0, 0, 7)
	case "month":
		end = at.AddDate(0, 1, 0)
	}
	start, until := at.UnixNano(), end.UnixNano()
	if p.Until != 0 {
		start = max(start, p.From)
		until = min(until, p.Until)
	}
	if until <= start {
		return
	}
	d.requests(stats.Query{Period: p.Query.Period, Since: start, Before: until, Through: d.options.Through})
}

func (d *desktop) stack(c *ui.Context, p *stats.Page, height float32) {
	if len(p.Series) == 0 {
		return
	}
	peak := 1
	for _, v := range p.Series {
		peak = max(peak, d.countTokens(v.Tokens, v.Input, v.Output))
	}
	b := ui.Box(c.Key("Token 分布")).Label("Token 分布").FillWidth().Height(height)
	mx, _, hover := b.PointerPosition()
	n := len(p.Series)
	index := max(0, min(n-1, int((mx-56)/max(1, b.Bounds().W-64)*float32(n))))
	v := p.Series[index]
	if !v.At.After(p.Updated) {
		b.Cursor(ui.CursorPointer).OnClick(func() { d.openBucket(p, v.At) })
	}
	layout := "01/02"
	if p.Bucket == "hour" {
		layout = "15:04"
	}
	if hover && !v.At.After(p.Updated) {
		total := d.countTokens(v.Tokens, v.Input, v.Output)
		b.Tooltip(fmt.Sprintf("%s  ·  %s Token  ·  %s 次请求\n输入 %s   输出 %s   缓存 %s   %s", v.At.Format("01/02 15:04"), number(total), number(v.Calls), number(v.Input), number(v.Output), number(v.Read+v.Write), estimatedCost(v.Cost, v.Unpriced > 0, "")))
	}
	b.Draw(func(paint *ui.Painter, r ui.Rect) {
		left, base := r.X+56, r.Y+r.H-28
		step := (r.W - 64) / float32(n)
		bw := max(.7, min(44, step*.71))
		h := r.H - 40
		for k := 0; k <= 2; k++ {
			y := base - h*float32(k)/2
			paint.Text(r.X, y-8, shortNum(peak*k/2), 12, body)
			paint.Line(left, y, r.X+r.W-8, y, 1, line)
		}
		labels := max(2, min(8, int((r.W-64)/58)))
		every := max(1, (n+labels-1)/labels)
		for i, v := range p.Series {
			x := left + step*(float32(i)+.5)
			total := d.countTokens(v.Tokens, v.Input, v.Output)
			bar := float32(total) / float32(peak) * h
			out := float32(v.Output) / float32(peak) * h
			color := dim
			if hover && index == i {
				color = body
			}
			if total > 0 {
				paint.Fill(ui.Rect{X: x - bw/2, Y: base - bar, W: bw, H: max(1, bar)}, color, 1)
			}
			if out > 0 {
				paint.Fill(ui.Rect{X: x - bw/2, Y: base - bar, W: bw, H: max(1, out)}, ink, 1)
			}
			if i%every == 0 {
				paint.Text(min(x-15, r.X+r.W-38), base+10, v.At.Format(layout), 12, body)
			}
		}
	})
}

func legend(c *ui.Context, s string, dash bool) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(19, 2).Draw(func(p *ui.Painter, r ui.Rect) {
			if dash {
				for x := r.X; x < r.X+r.W; x += 8 {
					p.Line(x, r.Y, x+4, r.Y, 2, dim)
				}
			} else {
				p.Fill(r, ink, 0)
			}
		})
		label(c, s, 13, body)
	})
}

func trendAvailable(metric string, v stats.Point) bool {
	switch metric {
	case "平均首字耗时":
		return v.Timed > 0
	case "输出速度":
		return v.Measured > 0
	case "缓存命中率":
		return v.HasCache
	case "预估费用":
		return v.Calls == 0 || v.Unpriced < v.Calls || v.Cost > 0
	}
	return true
}

func (d *desktop) trendValue(metric string, v stats.Point) float64 {
	switch metric {
	case "预估费用":
		return v.Cost
	case "请求次数":
		return float64(v.Calls)
	case "推理 Token":
		return float64(v.Reasoning)
	case "缓存读取":
		return float64(v.Read)
	case "缓存命中率":
		return v.HitRate
	case "平均首字耗时":
		return float64(v.TTFT) / 1000
	case "输出速度":
		return v.TPS
	case "上行流量":
		return float64(v.UpBytes)
	case "下行流量":
		return float64(v.DownBytes)
	default:
		return float64(d.countTokens(v.Tokens, v.Input, v.Output))
	}
}

func trendLabel(metric string, value float64) string {
	switch metric {
	case "预估费用":
		return money(value, "", -1)
	case "缓存命中率":
		return pct(value)
	case "平均首字耗时":
		return fmt.Sprintf("%.2fs", value)
	case "输出速度":
		return fmt.Sprintf("%.1f t/s", value)
	case "上行流量", "下行流量":
		return byteLabel(int64(value))
	default:
		return shortNum(int(math.Round(value)))
	}
}

// Draw only the hatch segments below the curve. Clipping the whole
// chart to a new path allocates a full-resolution mask per shape.
func hatchSegment(path *ui.Path, origin, base, x0, y0, x1, y1 float32) {
	const step = 6
	slope := tokens.Decoration.RainSlope
	if slope <= 0 || x1 <= x0 {
		return
	}
	// u is the x intercept of each diagonal on the baseline.
	u0, u1 := x0-slope*(base-y0), x1-slope*(base-y1)
	first := origin + step*float32(math.Ceil(float64((min(u0, u1)-origin)/step)))
	for u := first; u < x1; u += step {
		left, right := max(x0, u), x1
		if u < max(u0, u1) && u0 != u1 {
			at := x0 + (x1-x0)*(u-u0)/(u1-u0)
			if u0 < u1 {
				right = min(right, at)
			} else {
				left = max(left, at)
			}
		}
		if right > left {
			path.MoveTo(left, base-(left-u)/slope).LineTo(right, base-(right-u)/slope)
		}
	}
}

func (d *desktop) trend(c *ui.Context, page *stats.Page, height float32) {
	n := len(page.Series)
	if n == 0 {
		return
	}
	metric := d.trendMetric
	prior := page.Previous
	if metric != "" {
		prior = nil
	}
	peak := 0.0
	for _, series := range [][]stats.Point{page.Series, prior} {
		for _, v := range series {
			if trendAvailable(metric, v) {
				peak = max(peak, d.trendValue(metric, v))
			}
		}
	}
	if peak == 0 || metric == "缓存命中率" {
		peak = 1
	}
	unit := math.Pow10(int(math.Floor(math.Log10(peak)))) / 2
	peak = math.Ceil(peak/unit) * unit
	if metric == "" || metric == "请求次数" {
		peak = max(peak, 4)
	}
	marks := 4
	if height < 155 {
		marks = 2
	}
	// The labels and hit testing share the same inset. Long unit names
	// and local currencies need more room than a plain token count.
	var ticks [5]string
	var tickWidth [5]float32
	inset := float32(54)
	for i := 0; i <= marks; i++ {
		ticks[i] = trendLabel(metric, float64(i)*peak/float64(marks))
		tickWidth[i], _ = c.MeasureText(0, ui.Span{Text: ticks[i], Size: 12})
		inset = max(inset, tickWidth[i]+12)
	}
	layout := "01/02"
	switch page.Bucket {
	case "hour":
		layout = "15:04"
	case "month":
		layout = "06/01"
	}
	steps := max(1, n-1)
	e := ui.Box(c.Key("trend")).Label("对比趋势").FillWidth().Height(height)
	mx, _, hover := e.PointerPosition()
	width := max(1, e.Bounds().W-inset-20)
	index := min(n-1, max(0, int(math.Round(float64((mx-inset)/width*float32(steps))))))
	point := page.Series[index]
	hover = hover && mx >= inset-6 && !point.At.After(page.Updated)
	if hover {
		e.Cursor(ui.CursorPointer).OnClick(func() { d.openBucket(page, point.At) })
	}
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		left, right, top, bottom := r.X+inset, r.X+r.W-20, r.Y+16, r.Y+r.H-26
		for i := 0; i <= marks; i++ {
			y := bottom - (bottom-top)*float32(i)/float32(marks)
			for x := left; x < right; x += 8 {
				p.Line(x, y, min(x+4, right), y, 1, line)
			}
			p.Text(left-10-tickWidth[i], y-8, ticks[i], 12, body)
		}
		xAt := func(i int) float32 { return left + (right-left)*float32(i)/float32(steps) }
		yAt := func(v stats.Point) float32 { return bottom - (bottom-top)*float32(d.trendValue(metric, v)/peak) }
		intervals := min(6, max(1, int((right-left)/58)), steps)
		for i := 0; i <= min(intervals, n-1); i++ {
			k := int(math.Round(float64(i*steps) / float64(intervals)))
			p.Text(xAt(k)-16, bottom+11, page.Series[k].At.Format(layout), 12, body)
		}
		var previous ui.Path
		for i := 1; i < min(n, len(prior)); i++ {
			x, y := xAt(i-1), yAt(prior[i-1])
			dx, dy := xAt(i)-x, yAt(prior[i])-y
			length := float32(math.Hypot(float64(dx), float64(dy)))
			for t := float32(0); t < length; t += 9 {
				a, b := t/length, min(1, (t+5)/length)
				previous.MoveTo(x+a*dx, y+a*dy).LineTo(x+b*dx, y+b*dy)
			}
		}
		if len(prior) > 1 {
			p.StrokePath(&previous, 1.8, dim)
		}
		// A missing sample breaks the line. Keep isolated measurements
		// visible, including a genuine cache hit rate of zero.
		var path, hatch ui.Path
		last := -1
		for i, v := range page.Series {
			if v.At.After(page.Updated) {
				break
			}
			if !trendAvailable(metric, v) {
				continue
			}
			x, y := xAt(i), yAt(v)
			if last == i-1 && i > 0 {
				hatchSegment(&hatch, left, bottom, xAt(last), yAt(page.Series[last]), x, y)
				path.LineTo(x, y)
			} else {
				path.MoveTo(x, y)
				if i == n-1 || page.Series[i+1].At.After(page.Updated) || !trendAvailable(metric, page.Series[i+1]) {
					p.Fill(ui.Rect{X: x - 2.7, Y: y - 2.7, W: 5.4, H: 5.4}, ink, 2.7)
				}
			}
			last = i
		}
		if last >= 0 {
			p.StrokePath(&hatch, .85, dim.Alpha(.78))
			p.StrokePath(&path, 2.7, ink)
		} else if !hover {
			p.Text(left+8, top+8, "这一时段暂无读数", 13, body)
		}
		if !hover {
			if last >= 0 {
				p.Fill(ui.Rect{X: xAt(last) - 4, Y: yAt(page.Series[last]) - 4, W: 8, H: 8}, ink, 4)
			}
			return
		}
		x, y := xAt(index), top
		label := "无读数"
		if trendAvailable(metric, point) {
			y = yAt(point)
			label = trendLabel(metric, d.trendValue(metric, point))
			p.Fill(ui.Rect{X: x - 4, Y: y - 4, W: 8, H: 8}, ink, 4)
		}
		for yy := y; yy < bottom; yy += 5 {
			p.Line(x, yy, x, yy+2, 1, ink)
		}
		text := point.At.Format(layout) + "   " + label
		if index < len(prior) {
			text += "   上期 " + trendLabel(metric, d.trendValue(metric, prior[index]))
		}
		w, _ := p.MeasureText(0, ui.Span{Text: text, Size: 13})
		w += 24
		bx, by := max(left, min(right-w, x-w/2)), max(r.Y, y-36)
		if by+29 >= y-4 && y+34 <= bottom {
			by = y + 7
		}
		p.Fill(ui.Rect{X: bx, Y: by, W: w, H: 29}, ink, 3)
		p.Text(bx+12, by+6, text, 13, reverse)
	})
}
