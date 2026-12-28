package main

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) sessionChart(c *ui.Context, x *sessionActivity) {
	metric := fallback(d.options.SessionMetric, "tokens")
	metrics := []namedValue{{"tokens", "Token"}, {"output", "输出 Token"}}
	if len(x.overview.Messages) == len(x.daily) {
		metrics = append(metrics, namedValue{"messages", "消息数"})
	}
	if len(x.overview.Days) == len(x.daily) {
		metrics = append(metrics, namedValue{"sessions", "会话数"})
	}
	metrics = append(metrics, namedValue{"cost", "费用"})
	if x.filter.model == "" {
		metrics = append(metrics, namedValue{"active", "活跃时间"})
	}
	if !slices.ContainsFunc(metrics, func(m namedValue) bool { return m.value == metric }) {
		metric = "tokens"
	}
	cal := d.options.SessionChart == "日历" || d.options.SessionChart == "" && len(x.daily) > 100 && len(x.daily) <= 371
	weekly := !cal && len(x.daily) > 100
	title := "每日活动"
	if weekly {
		title = "每周活动"
	}
	row(c, 60).Gap(8).Children(func() {
		heading(c, title)
		label(c, x.span.From+" – "+x.span.To, 13, body).MarginLeft(8)
		ui.Spacer(c)
		selectValue(c, "活动指标", metric, metrics, func(id string) { d.options.SessionMetric = id; d.savePreferences() }).Width(125)
		for i, k := range []string{"柱状", "日历"} {
			segment(c, k, k, cal == (i == 1), func() { d.options.SessionChart = k; d.savePreferences() })
		}
	})
	value := func(day dayTotal) float64 {
		switch metric {
		case "cost":
			return day.cost
		case "sessions":
			return float64(day.count)
		case "messages":
			return float64(day.messages)
		case "active":
			return float64(day.seconds)
		case "output":
			return float64(day.Output)
		}
		return float64(d.sessionTokens(day.Tokens))
	}
	show := func(v float64) string {
		if metric == "cost" {
			return trendLabel("预估费用", v)
		}
		if metric == "active" {
			return formatDuration(int64(v))
		}
		return shortNum(int(v))
	}
	days := x.daily
	if weekly {
		days = weeklyActivity(days)
	}
	peak, top := 0., 0
	for i, day := range days {
		if v := value(day); v > peak {
			peak = v
			top = i
		}
	}
	n := len(days)
	tipFor := func(idx int) string {
		day := days[idx]
		when := day.at.Format(time.DateOnly)
		unit := "个会话"
		if weekly {
			when += " – " + x.daily[min(idx*7+6, len(x.daily)-1)].at.Format(time.DateOnly)
			unit = "个会话日"
		}
		tip := []string{when + "    " + number(d.sessionTokens(day.Tokens)) + " Token",
			"输入 " + number(day.Input) + "  ·  输出 " + number(day.Output),
			"缓存读取 " + number(day.CacheRead) + "  ·  写入 " + number(day.CacheWrite)}
		if day.count > 0 || day.messages > 0 {
			tip = append(tip, number(day.count)+" "+unit+"  ·  "+number(day.messages)+" 条消息")
		}
		last := "费用 " + sessionCost(day.cost, day.unpriced)
		if x.filter.model == "" {
			last += "  ·  活跃 " + formatDuration(day.seconds)
		}
		return strings.Join(append(tip, last), "\n")
	}
	if cal {
		values := make([]float64, n)
		for i, day := range days {
			values[i] = value(day)
		}
		d.activityCalendar(c, days, values, top, show(peak), tipFor)
		return
	}
	_, clientH := c.Size()
	height := max(124, min(190, clientH*.22))
	b := ui.Box(c.Key("每日活动图")).Label("每日活动图").FillWidth().Height(height)
	mx, _, hover := b.PointerPosition()
	idx := -1
	if hover && b.Bounds().W > 0 {
		idx = int(float32(n) * mx / b.Bounds().W)
	}
	if idx >= 0 && idx < n {
		b.Tooltip(tipFor(idx))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		base := r.Y + r.H - 28
		step := r.W / float32(n)
		bw := max(.7, min(40, step*.68))
		p.Line(r.X, base, r.X+r.W, base, 1, line)
		for i, day := range days {
			x := r.X + step*(float32(i)+.5)
			h := (r.H - 38) * float32(value(day)/max(.000001, peak))
			if i == idx {
				p.Fill(ui.Rect{X: x - step/2, Y: r.Y, W: step, H: base - r.Y}, shade, 2)
			}
			if h > 0 {
				out := h
				if metric == "tokens" {
					out = h * float32(day.Output) / float32(max(1, d.sessionTokens(day.Tokens)))
					p.Fill(ui.Rect{X: x - bw/2, Y: base - h + out, W: bw, H: h - out}, dim, 1)
				}
				if out > 0 {
					p.Fill(ui.Rect{X: x - bw/2, Y: base - h, W: bw, H: out}, ink, 1)
				}
			}
			if i%max(1, (n+7)/8) == 0 {
				p.Text(min(r.X+r.W-35, max(r.X, x-16)), base+8, day.at.Format("01/02"), 12, body)
			}
		}
	})
	row(c, 41).Gap(12).PaddingBottom(7).Children(func() {
		if peak > 0 {
			label(c, "峰值  "+days[top].at.Format("01/02")+"   ·   "+show(peak), 13, body)
		}
		ui.Spacer(c)
		if metric == "tokens" {
			input := "输入"
			if d.options.WithCache {
				input = "输入及缓存"
			}
			ui.Box(c).Size(10, 10).Background(dim)
			label(c, input, 13, body)
			ui.Box(c).Size(10, 10).Background(ink)
			label(c, "输出", 13, body)
		} else if len(x.overview.Messages) == len(x.daily) {
			label(c, number(x.total.messages)+" 条消息", 13, body)
		}
	})
}

func (d *desktop) activityCalendar(c *ui.Context, days []dayTotal, values []float64, top int, peak string, tip func(int) string) {
	active, streak := d.activityStreak(days)
	n := len(days)
	first := days[0].at
	const height = 155
	row(c, height+21).Gap(28).PaddingBottom(12).Children(func() {
		// Keep the newest weeks in sight at first. Long histories scroll
		// sideways, while short ranges use the same scale as a full year.
		if d.calendarStart != first || d.calendarCount != n {
			d.calendarStart, d.calendarCount = first, n
			d.calendarScroll.X = math.MaxFloat32
		}
		cols := ((int(first.Weekday())+6)%7 + n + 6) / 7
		draw := func(b ui.Element) {
			b.Label("每日活动图").Height(height)
			mx, my, over := b.PointerPosition()
			hot := -1
			if over && b.Bounds().W > 0 {
				hot = newWeekGrid(first, n, b.Bounds().W, height, true).index(mx, my)
				if hot >= 0 {
					b.Tooltip(tip(hot))
				}
			}
			b.Draw(func(p *ui.Painter, r ui.Rect) {
				grid := newWeekGrid(first, n, r.W, r.H, true)
				grid.draw(p, r, values, hot, -1)
			})
		}
		if cols <= 53 {
			draw(flex(ui.Box(c.Key("每日活动图"))))
		} else {
			flex(ui.ScrollHorizontal(c.Key("会话日历"))).Height(height + 9).TrackScroll(&d.calendarScroll).Children(func() {
				draw(ui.Box(c.Key("每日活动图")).Width(weekdayWidth + float32(cols)*16).Shrink(0))
			})
		}
		ui.Column(c).Width(143).Gap(13).Children(func() {
			for _, item := range []namedValue{{fmt.Sprintf("%d / %d 天", active, n), "活跃天数"}, {fmt.Sprintf("%d 天", streak), "最长连续"}, {days[top].at.Format("01/02") + "  ·  " + peak, "峰值"}} {
				if item.name == "峰值" && values[top] == 0 {
					continue
				}
				ui.Column(c).Gap(3).Children(func() {
					label(c, item.name, 13, body)
					label(c, item.value, 15, ink).FontWeight(640).Tooltip(item.value)
				})
			}
		})
	})
}

func (d *desktop) activityStreak(days []dayTotal) (active, longest int) {
	run := 0
	for _, day := range days {
		if day.count == 0 && day.seconds == 0 && d.sessionTokens(day.Tokens) == 0 {
			run = 0
			continue
		}
		active++
		run++
		longest = max(longest, run)
	}
	return active, longest
}

func weeklyActivity(days []dayTotal) []dayTotal {
	weeks := make([]dayTotal, (len(days)+6)/7)
	for i, d := range days {
		w := &weeks[i/7]
		if i%7 == 0 {
			w.at = d.at
		}
		addTokens(&w.Tokens, d.Tokens)
		w.cost += d.cost
		w.unpriced = w.unpriced || d.unpriced
		w.count += d.count
		w.messages += d.messages
		w.seconds += d.seconds
	}
	return weeks
}

func levelColor(v, peak float64) ui.Color {
	if v <= 0 || peak <= 0 {
		return shade
	}
	return ink.Alpha(.15 + .85*float32(math.Sqrt(v/peak)))
}

// The session list keeps a compact per-agent view of the local activity
// hours. The weekly heatmap in the statistics view uses the same seconds.
func (d *desktop) sessionAgentHours(c *ui.Context, x *sessionActivity) {
	var agents []activityGroup
	var peak int64
	for _, agent := range x.agents {
		hours := x.agentHours[agent.id]
		if high := slices.Max(hours[:]); high > 0 {
			peak = max(peak, high)
			agents = append(agents, agent)
		}
	}
	if peak == 0 {
		return
	}
	rule(c)
	ui.Row(c).FillWidth().PaddingY(18).Gap(24).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(137).Gap(6).Children(func() {
			label(c, "活跃会话", 14, body)
			label(c, number(x.overview.Count), 36, ink).LetterSpacing(-1).FontWeight(720)
			label(c, fmt.Sprintf("%d 个 Agent · %d 个项目", len(agents), x.projects), 13, body)
		})
		flex(ui.Column(c)).Gap(6).Children(func() {
			row(c, 25).Children(func() {
				heading(c, "活跃时段")
				ui.Spacer(c)
				if len(agents) > 3 {
					label(c, "用量前三位", 13, body)
				}
			})
			for _, agent := range agents[:min(3, len(agents))] {
				hours := x.agentHours[agent.id]
				action(c, "按活跃时段筛选 "+agent.name, func() {
					f := d.activityFilter
					if f.agent == agent.id {
						f.agent = ""
					} else {
						f.agent = agent.id
					}
					d.updateActivity(f)
				}).Height(26).FillWidth().Gap(10).Children(func() {
					label(c, agent.name, 13, ink).Width(94).Tooltip(agent.name)
					b := flex(ui.Box(c)).Height(20)
					if mx, _, hover := b.PointerPosition(); hover {
						h := min(23, max(0, int(mx/max(1, b.Bounds().W)*24)))
						b.Tooltip(fmt.Sprintf("%s   %02d:00   %s", agent.name, h, formatDuration(hours[h])))
					}
					b.Draw(func(p *ui.Painter, r ui.Rect) {
						w := r.W / 24
						for i, sec := range hours {
							p.Fill(ui.Rect{X: r.X + float32(i)*w, Y: r.Y, W: max(1, w-3), H: r.H}, levelColor(float64(sec), float64(peak)), 1)
						}
					})
				})
			}
			ui.Box(c).FillWidth().Height(18).Draw(func(p *ui.Painter, r ui.Rect) {
				for i := 0; i <= 24; i += 4 {
					at := r.X + 104 + (r.W-104)*float32(i)/24
					p.Text(min(at, r.X+r.W-17), r.Y, fmt.Sprintf("%02d", i), 12, body)
				}
			})
		})
	})
}

func (d *desktop) sessionHours(c *ui.Context, x *sessionActivity) {
	var peak int64
	busiest := 0
	for day, hours := range x.hours {
		for h, sec := range hours {
			if sec > peak {
				peak = sec
				busiest = day*24 + h
			}
		}
	}
	if peak == 0 {
		return
	}
	week := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
	rule(c)
	d.activityAnchor(row(c, 59), "活跃时段").Children(func() {
		heading(c, "活跃时段")
		ui.Spacer(c)
		label(c, fmt.Sprintf("最活跃  %s %02d:00  ·  %s", week[busiest/24], busiest%24, formatDuration(peak)), 13, body)
	})
	b := ui.Box(c.Key("活跃热图")).FillWidth().Height(176).MarginBottom(15)
	mx, my, hover := b.PointerPosition()
	if hover && mx >= 45 && my < 147 {
		h := min(23, int((mx-45)/max(1, b.Bounds().W-45)*24))
		day := min(6, int(my/21))
		b.Tooltip(fmt.Sprintf("%s %02d:00   %s", week[day], h, formatDuration(x.hours[day][h])))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		w := (r.W - 45) / 24
		for day, hours := range x.hours {
			y := r.Y + float32(day)*21
			p.Text(r.X, y, week[day], 13, body)
			for h, sec := range hours {
				at := r.X + 45 + float32(h)*w
				p.Fill(ui.Rect{X: at, Y: y, W: w - 4, H: 17}, levelColor(float64(sec), float64(peak)), 2)
				if day == 6 && h%3 == 0 {
					p.Text(at, y+24, fmt.Sprintf("%02d", h), 12, body)
				}
			}
		}
	})
}

func (d *desktop) sessionSection(c *ui.Context, title string, actions func()) bool {
	rule(c)
	closed := d.activitySections[title]
	d.activityAnchor(row(c, 58), title).Gap(7).Children(func() {
		action(c, "折叠 "+title, func() {
			if d.activitySections == nil {
				d.activitySections = map[string]bool{}
			}
			d.activitySections[title] = !closed
		}).Gap(8).Height(38).Children(func() {
			if closed {
				icon(c, "next", 15, body)
			} else {
				ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
			}
			heading(c, title)
		})
		ui.Spacer(c)
		if actions != nil {
			actions()
		}
	})
	return !closed
}

func (d *desktop) rankedActivity(x *sessionActivity, by string) []sessions.Summary {
	list := x.overview.Top[by]
	if by != "tokens" || !d.options.WithCache {
		return list
	}
	if withCache, ok := x.overview.Top["tokens_with_cache"]; ok {
		return withCache
	}
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b sessions.Summary) int {
		return allSessionTokens(b.Tokens) - allSessionTokens(a.Tokens)
	})
	return list
}

func (d *desktop) topSessions(c *ui.Context, x *sessionActivity) {
	if len(x.overview.Top) == 0 {
		return
	}
	if d.activityTopKey != "" && d.activityTopList != x.list {
		d.readTopSession(x, d.activityTopKey)
	}
	by := fallback(d.options.SessionTop, "tokens")
	if !d.sessionSection(c, "用量最高的会话", func() {
		for _, v := range []namedValue{{"tokens", "Token"}, {"cost", "费用"}, {"active", "活跃时间"}} {
			segment(c, "排行 "+v.name, v.name, by == v.value, func() { d.options.SessionTop = v.value; d.savePreferences() })
		}
	}) {
		return
	}
	list := d.rankedActivity(x, by)
	if len(list) == 0 {
		label(c, "所选范围内暂无排行", 14, body).MarginBottom(20)
	}
	for _, s := range list {
		id := stats.SessionID(s.Agent, s.ID)
		title := fallback(s.Nickname, s.Title)
		if title == "" && s.Gateway {
			title = "未记录提示词的网关会话"
		}
		title = fallback(title, "未命名会话")
		meta := []string{fallback(x.span.Agents[s.Agent], s.Agent)}
		if s.Cwd != "" {
			meta = append(meta, placeName(s.Cwd))
		} else if s.Gateway {
			meta = append(meta, "网关会话")
		}
		if len(s.Models) > 0 {
			meta = append(meta, s.Models[0])
		}
		if !s.Last.IsZero() {
			meta = append(meta, s.Last.Local().Format("01/02 15:04"))
		}
		value := shortNum(d.sessionTokens(s.Tokens))
		if by == "cost" {
			value = sessionCost(s.Cost, !s.Priced)
		}
		if by == "active" {
			value = formatDuration(s.Active)
		}
		key := fallback(s.Key, s.Agent+":"+s.ID)
		open := d.activityTopKey == key
		action(c, "排行会话 "+id, func() { d.toggleTopSession(x, key) }).FillWidth().Height(68).Gap(14).Children(func() {
			if open {
				ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
			} else {
				icon(c, "next", 15, body)
			}
			flex(ui.Column(c)).Gap(5).Children(func() {
				label(c, title, 15, ink).FontWeight(620).Tooltip(title)
				label(c, strings.Join(meta, "  ·  "), 13, body).Tooltip(fallback(s.Cwd, title))
			})
			label(c, value, 15, ink).FontWeight(600).Width(135).TextAlign(ui.End)
		})
		if open {
			d.topSessionDetail(c, key, s)
		}
	}
	ui.Box(c).Height(16)
}

func (d *desktop) toggleTopSession(x *sessionActivity, key string) {
	if d.activityTopKey == key {
		d.closeTopSession()
		return
	}
	d.readTopSession(x, key)
}

func (d *desktop) closeTopSession() {
	d.activityTopKey = ""
	d.activityTopList = nil
	discardData(&d.activityTop)
	discardData(&d.activityWork)
}

func (d *desktop) readTopSession(x *sessionActivity, key string) {
	d.closeTopSession()
	d.activityTopKey = key
	d.activityTopList = x.list
	d.loadSessionDetails(&d.activityTop, x, key)
}

func (d *desktop) loadSessionDetails(target *dataset[localConversation], x *sessionActivity, key string) {
	if x != nil && x.list != nil {
		for i := range x.list.Sessions {
			s := &x.list.Sessions[i]
			if s.key() == key {
				current := *s
				target.data = &current
				return
			}
		}
	}
	loadData(d, target, false, func(ctx context.Context) (*localConversation, error) {
		var s localConversation
		err := management.Call(ctx, "sessions/one", url.Values{"key": {key}, "effort": {"0"}}, nil, &s)
		return &s, err
	})
}

func (d *desktop) topSessionDetail(c *ui.Context, key string, summary sessions.Summary) {
	ui.Column(c.Key("会话排行详情 "+key)).FillWidth().Padding(14, 20).Background(soft).Children(func() {
		showData(d, c, &d.activityTop, func(c *ui.Context, s *localConversation) {
			row(c, 54).Gap(10).Children(func() {
				button(c, "阅读会话", true, func() { d.openActivityConversation(s) })
				button(c, "上下文", false, func() { d.openSessionContext(s) })
				button(c, "查看请求", false, func() { d.sessionRequests(s) })
				ui.Spacer(c)
				d.resumeButton(c, s.Session, false)
				moreMenu(c, "排行会话操作", func(m *ui.Menu) { d.conversationMenu(m, s.Session, s.Labels) })
			})
			d.sessionUsageDetails(c, s, summary.Active, &d.activityWork)
		})
	})
}

func (d *desktop) sessionUsageDetails(c *ui.Context, s *localConversation, active int64, work *dataset[sessions.Work]) {
	whole := s.Conversation()
	if !s.Start.IsZero() && !s.Last.IsZero() {
		keyValue(c, "起止时间", s.Start.Local().Format("01/02 15:04")+" – "+s.Last.Local().Format("01/02 15:04"))
	}
	if active > 0 {
		keyValue(c, "区间内活跃", formatDuration(active))
	}
	if s.Cwd != "" {
		keyValue(c, "目录", s.Cwd)
	}
	if s.WSL != "" {
		keyValue(c, "WSL", s.WSL)
	}
	keyValue(c, "整段会话", number(d.sessionTokens(whole.Tokens))+" Token   ·   "+sessionCost(whole.Cost, whole.Unpriced > 0))
	if s.Whole != nil {
		own := d.sessionTokens(s.Tokens)
		keyValue(c, "当前 Agent", number(own)+" Token   ·   "+sessionCost(s.Cost, s.Unpriced > 0))
		keyValue(c, number(whole.Subagents)+" 个子 Agent", number(d.sessionTokens(whole.Tokens)-own)+" Token")
	}
	keyValue(c, "输入 / 输出", number(whole.Input)+" / "+number(whole.Output))
	keyValue(c, "缓存读 / 写", number(whole.CacheRead)+" / "+number(whole.CacheWrite))
	for _, model := range s.Models {
		parts := []string{"输入 " + shortNum(model.Input), "输出 " + shortNum(model.Output)}
		if model.CacheRead+model.CacheWrite > 0 {
			parts = append(parts, "缓存读写 "+shortNum(model.CacheRead+model.CacheWrite))
		}
		keyValue(c, fallback(model.Model, "未命名模型"), strings.Join(append(parts, sessionCost(model.Cost, !model.Priced)), "  ·  "))
	}
	calls := 0
	for _, via := range s.Via {
		calls += via.Calls
		note := fmt.Sprintf("%d 次 · %s Token", via.Calls, number(via.Tokens))
		if via.Effort != "" {
			note += " · " + via.Effort
		}
		if via.Credited > 0 {
			note += fmt.Sprintf(" · %.2f 积分", via.Credits)
		}
		keyValue(c, via.Provider+" / "+via.Model, note)
	}
	d.sessionWork(c, s, calls, work)
	if s.Path != "" {
		keyValue(c, "文件", s.Path)
	}
}

func (d *desktop) sessionWork(c *ui.Context, s *localConversation, via int, target *dataset[sessions.Work]) {
	if target.issue != "" {
		linkRow(c, "重新读取工具调用", target.issue, func() { discardData(target) })
		return
	}
	if target.data == nil && !target.busy {
		loadData(d, target, false, func(ctx context.Context) (*sessions.Work, error) {
			var work sessions.Work
			err := management.Call(ctx, "sessions/work", url.Values{"agent": {s.Agent}, "id": {s.ID}, "via": {strconv.Itoa(via)}}, nil, &work)
			return &work, err
		})
	}
	if w := target.data; w != nil {
		if w.Requests > 0 {
			keyValue(c, "模型请求", number(w.Requests)+" 次")
		}
		if w.ToolCalls > 0 {
			parts := []string{number(w.ToolCalls) + " 次"}
			for _, tool := range w.Tools {
				parts = append(parts, tool.Name+" "+number(tool.Calls))
			}
			keyValue(c, "工具调用", strings.Join(parts, "   ·   "))
		}
	}
}

func (d *desktop) sessionShape(c *ui.Context, x *sessionActivity) {
	if len(x.overview.Shape) == 0 {
		return
	}
	by := fallback(d.options.SessionShape, "messages")
	if !d.sessionSection(c, "会话分布", func() {
		for _, v := range []namedValue{{"messages", "消息数"}, {"minutes", "活跃分钟"}, {"autonomy", "每次提问的工具调用"}} {
			segment(c, "分布 "+v.name, v.name, by == v.value, func() { d.options.SessionShape = v.value; d.savePreferences() })
		}
	}) {
		return
	}
	shape := x.overview.Shape[by]
	if len(shape.Counts) == 0 {
		return
	}
	peak := max(1, slices.Max(shape.Counts))
	row(c, 125).Gap(14).Children(func() {
		for i, n := range shape.Counts {
			if i >= len(shape.Edges) {
				break
			}
			bounds := fmt.Sprintf("%d+", shape.Edges[i])
			if i+1 < len(shape.Edges) {
				bounds = fmt.Sprintf("%d – %d", shape.Edges[i], shape.Edges[i+1]-1)
			}
			flex(ui.Column(c)).FillHeight().AlignItems(ui.Center).Gap(7).Children(func() {
				ui.Spacer(c)
				label(c, number(n), 13, ink)
				ui.Box(c).FillWidth().Height(max(1, 65*float32(n)/float32(peak))).Background(body)
				label(c, bounds, 13, body)
			})
		}
	})
	ui.Box(c).Height(19)
}

func (d *desktop) sessionTools(c *ui.Context, x *sessionActivity) {
	t := x.overview.Tools
	if t.Calls > 0 && d.sessionSection(c, "工具使用", func() {
		label(c, fmt.Sprintf("%d 次 · %d 个会话", t.Calls, t.Sessions), 13, body)
		for i, k := range []string{"工具", "类别"} {
			segment(c, "按"+k, k, d.toolGroups == (i == 1), func() { d.toolGroups = i == 1 })
		}
	}) {
		rows := t.Top
		if d.toolGroups {
			rows = t.Categories
		}
		peak := 1
		for _, v := range rows {
			peak = max(peak, v.Calls)
		}
		for _, v := range rows {
			name := v.Name
			kind := fallback(v.Category, v.Name)
			if name == "Other" {
				name = "其他"
			}
			row(c, 42).Gap(15).Children(func() {
				ui.Box(c).Size(9, 9).Background(toolShade(t.Categories, kind))
				flex(label(c, name, 14, ink)).Tooltip(name + "  ·  " + kind)
				flex(ui.Column(c)).Children(func() { meter(c, float64(v.Calls)/float64(peak), 6) })
				label(c, number(v.Calls)+" 次", 14, ink).Width(80).TextAlign(ui.End)
				label(c, number(v.Sessions)+" 个会话", 13, body).Width(105).TextAlign(ui.End)
				label(c, pct(float64(v.Calls)/float64(t.Calls)), 13, body).Width(61).TextAlign(ui.End)
			})
		}
		if len(t.Weeks) > 1 {
			toolWeeks(c, t)
		}
		ui.Box(c).Height(15)
	}
	sk := x.overview.Skills
	if sk.Calls > 0 && d.sessionSection(c, "技能使用", func() {
		label(c, fmt.Sprintf("%d 次 · %d 个技能", sk.Calls, sk.Count), 13, body)
	}) {
		peak := 1
		for _, v := range sk.Top {
			peak = max(peak, v.Calls)
		}
		for _, v := range sk.Top {
			detail, tip := skillSummary(v, x.span.Agents)
			ui.Column(c).FillWidth().PaddingY(9).Gap(5).Tooltip(tip).Children(func() {
				row(c, 22).Gap(15).Children(func() {
					flex(label(c, v.Name, 14, ink)).FontWeight(600).Tooltip(v.Name)
					flex(ui.Column(c)).Grow(1.8).Children(func() { meter(c, float64(v.Calls)/float64(peak), 6) })
					label(c, number(v.Calls)+" 次", 14, ink).Width(80).TextAlign(ui.End)
				})
				label(c, detail, 13, body).Tooltip(tip)
			})
		}
		if sk.Count > len(sk.Top) {
			label(c, fmt.Sprintf("另有 %d 个技能", sk.Count-len(sk.Top)), 13, body).MarginTop(10)
		}
		ui.Box(c).Height(15)
	}
}

func skillSummary(skill sessions.Skill, names map[string]string) (string, string) {
	var detail, agents, places, paths []string
	if skill.Sessions > 0 {
		detail = append(detail, number(skill.Sessions)+" 个会话")
	}
	if skill.Last != "" {
		detail = append(detail, "上次使用 "+skill.Last)
	}
	for id := range skill.Agents {
		agents = append(agents, id)
	}
	slices.SortFunc(agents, func(a, b string) int {
		if skill.Agents[a] == skill.Agents[b] {
			return strings.Compare(a, b)
		}
		return skill.Agents[b] - skill.Agents[a]
	})
	for _, id := range agents {
		share := float64(skill.Agents[id]) / float64(max(1, skill.Calls))
		detail = append(detail, fmt.Sprintf("%s %.0f%%", fallback(names[id], id), 100*share))
	}
	for _, p := range skill.Projects {
		places = append(places, placeName(p.Name))
		paths = append(paths, p.Name+"   ·   "+number(p.Calls)+" 次")
	}
	if len(places) > 0 {
		detail = append(detail, strings.Join(places, "、"))
	}
	note := strings.Join(detail, "  ·  ")
	return note, strings.Join(append([]string{note}, paths...), "\n")
}

func toolShade(categories []sessions.ToolStat, kind string) ui.Color {
	for i, v := range categories {
		if v.Name == kind {
			return ink.Alpha(1 - .76*float32(i)/float32(max(1, len(categories)-1)))
		}
	}
	return body
}

func toolWeeks(c *ui.Context, t sessions.ToolUse) {
	weeks := t.Weeks[max(0, len(t.Weeks)-16):]
	peak := 1
	sum := make([]int, len(weeks))
	for i, w := range weeks {
		for _, calls := range w.Calls {
			sum[i] += calls
		}
		peak = max(peak, sum[i])
	}
	row(c, 38).Gap(15).Children(func() {
		label(c, "每周调用", 14, ink).FontWeight(600)
		for _, v := range t.Categories[:min(4, len(t.Categories))] {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Box(c).Size(9, 9).Background(toolShade(t.Categories, v.Name))
				label(c, v.Name, 13, body).Tooltip(number(v.Calls) + " 次")
			})
		}
	})
	b := ui.Box(c.Key("每周工具调用")).FillWidth().Height(105).MarginBottom(10)
	mx, _, over := b.PointerPosition()
	at := -1
	if over {
		at = max(0, min(len(weeks)-1, int(mx/max(1, b.Bounds().W)*float32(len(weeks)))))
		lines := []string{fmt.Sprintf("%s 当周  ·  %s 次工具调用", weeks[at].Start, number(sum[at]))}
		for _, v := range t.Categories {
			if n := weeks[at].Calls[v.Name]; n > 0 {
				lines = append(lines, v.Name+"   "+number(n)+" 次")
			}
		}
		b.Tooltip(strings.Join(lines, "\n"))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		slot := r.W / float32(len(weeks))
		width := min(66, slot*.72)
		for i, week := range weeks {
			x := r.X + float32(i)*slot
			y := r.Y + r.H - 26
			if at == i {
				p.Fill(ui.Rect{X: x, Y: r.Y, W: slot, H: r.H - 26}, shade, 2)
			}
			for _, v := range t.Categories {
				h := float32(week.Calls[v.Name]) / float32(peak) * (r.H - 30)
				if h > 0 {
					y -= h
					p.Fill(ui.Rect{X: x + (slot-width)/2, Y: y, W: width, H: h}, toolShade(t.Categories, v.Name), 0)
				}
			}
		}
		p.Line(r.X, r.Y+r.H-26, r.X+r.W, r.Y+r.H-26, 1, line)
		p.Text(r.X, r.Y+r.H-17, weeks[0].Start, 12, body)
		p.Text(r.X+r.W-72, r.Y+r.H-17, weeks[len(weeks)-1].Start, 12, body)
	})
}
