package history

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
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Browser) sessionChart(c *ui.Context, x *sessionstats.SessionActivity) {
	metric := widgets.Fallback(d.Options.SessionMetric, "tokens")
	metrics := []widgets.NamedValue{{Value: "tokens", Name: "Token"}, {Value: "output", Name: "输出 Token"}}
	if len(x.Overview.Messages) == len(x.Daily) {
		metrics = append(metrics, widgets.NamedValue{Value: "messages", Name: "消息数"})
	}
	if len(x.Overview.Days) == len(x.Daily) {
		metrics = append(metrics, widgets.NamedValue{Value: "sessions", Name: "会话数"})
	}
	metrics = append(metrics, widgets.NamedValue{Value: "cost", Name: "费用"})
	if x.Filter.Model == "" {
		metrics = append(metrics, widgets.NamedValue{Value: "active", Name: "活跃时间"})
	}
	if !slices.ContainsFunc(metrics, func(m widgets.NamedValue) bool { return m.Value == metric }) {
		metric = "tokens"
	}
	cal := d.Options.SessionChart == "日历" || d.Options.SessionChart == "" && len(x.Daily) > 100 && len(x.Daily) <= 371
	weekly := !cal && len(x.Daily) > 100
	title := "每日活动"
	if weekly {
		title = "每周活动"
	}
	widgets.Row(c, 60).Gap(8).Children(func() {
		span := x.Span.From + " – " + x.Span.To
		if d.ContentWidth < 680 {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Heading(c, title)
				widgets.RawTip(c, widgets.RawLabel(c, span, 13, widgets.Body), span)
			})
		} else {
			widgets.Heading(c, title)
			widgets.RawLabel(c, span, 13, widgets.Body).MarginLeft(8)
			ui.Spacer(c)
		}
		choose := func(id string) { d.Options.SessionMetric = id; d.Host.SavePreferences() }
		if widgets.FitsChoices(c, metrics, d.ContentWidth-430) {
			widgets.ChoiceBar(c, "活动指标", metric, metrics, false, choose)
		} else {
			widgets.SelectValue(c, "活动指标", metric, metrics, choose).Width(125)
		}
		for i, k := range []string{"柱状", "日历"} {
			widgets.Segment(c, k, k, cal == (i == 1), func() { d.Options.SessionChart = k; d.Host.SavePreferences() })
		}
	})
	value := func(day sessionstats.DayTotal) float64 {
		switch metric {
		case "cost":
			return day.Cost
		case "sessions":
			return float64(day.Count)
		case "messages":
			return float64(day.Messages)
		case "active":
			return float64(day.Seconds)
		case "output":
			return float64(day.Output)
		}
		return float64(d.sessionTokens(day.Tokens))
	}
	show := func(v float64) string {
		if metric == "cost" {
			return widgets.TrendLabel("预估费用", v)
		}
		if metric == "active" {
			return widgets.FormatDuration(int64(v))
		}
		return widgets.ShortNum(int(v))
	}
	days := x.Daily
	if weekly {
		days = sessionstats.WeeklyActivity(days)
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
		when := day.At.Format(time.DateOnly)
		unit := "个会话"
		if weekly {
			when += " – " + x.Daily[min(idx*7+6, len(x.Daily)-1)].At.Format(time.DateOnly)
			unit = "个会话日"
		}
		tip := []string{when + "    " + widgets.Number(d.sessionTokens(day.Tokens)) + " Token",
			"输入 " + widgets.Number(day.Input) + "，输出 " + widgets.Number(day.Output),
			"缓存读取 " + widgets.Number(day.CacheRead) + "，写入 " + widgets.Number(day.CacheWrite)}
		if day.Count > 0 || day.Messages > 0 {
			tip = append(tip, widgets.Number(day.Count)+" "+unit+"  "+widgets.Number(day.Messages)+" 条消息")
		}
		last := "费用 " + widgets.SessionCost(day.Cost, day.Unpriced)
		if x.Filter.Model == "" {
			last += "，活跃 " + widgets.FormatDuration(day.Seconds)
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
	b := ui.Box(c.Key("每日活动图")).Label(i18n.T("每日活动图")).FillWidth().Height(height)
	mx, _, hover := widgets.ChartPointer(c, b)
	idx := -1
	if hover && b.Bounds().W > 0 {
		idx = int(float32(n) * mx / b.Bounds().W)
	}
	if idx >= 0 && idx < n {
		widgets.Tip(c, b, tipFor(idx))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		base := r.Y + r.H - 28
		step := r.W / float32(n)
		bw := max(.7, min(40, step*.68))
		p.Line(r.X, base, r.X+r.W, base, 1, widgets.Line)
		for i, day := range days {
			x := r.X + step*(float32(i)+.5)
			h := (r.H - 38) * float32(value(day)/max(.000001, peak))
			if i == idx {
				p.Fill(ui.Rect{X: x - step/2, Y: r.Y, W: step, H: base - r.Y}, widgets.Shade, 2)
			}
			if h > 0 {
				out := h
				if metric == "tokens" {
					out = h * float32(day.Output) / float32(max(1, d.sessionTokens(day.Tokens)))
					p.Fill(ui.Rect{X: x - bw/2, Y: base - h + out, W: bw, H: h - out}, widgets.Dim, 1)
				}
				if out > 0 {
					p.Fill(ui.Rect{X: x - bw/2, Y: base - h, W: bw, H: out}, widgets.Ink, 1)
				}
			}
			if i%max(1, (n+7)/8) == 0 {
				p.Text(min(r.X+r.W-35, max(r.X, x-16)), base+8, day.At.Format("01/02"), 12, widgets.Body)
			}
		}
	})
	widgets.Row(c, 41).Gap(12).PaddingBottom(7).Children(func() {
		if peak > 0 {
			widgets.Label(c, "峰值  "+days[top].At.Format("01/02")+"  "+show(peak), 13, widgets.Body)
		}
		ui.Spacer(c)
		if metric == "tokens" {
			input := "输入"
			if d.Options.WithCache {
				input = "输入及缓存"
			}
			ui.Box(c).Size(10, 10).Background(widgets.Dim)
			widgets.Label(c, input, 13, widgets.Body)
			ui.Box(c).Size(10, 10).Background(widgets.Ink)
			widgets.Label(c, "输出", 13, widgets.Body)
		} else if len(x.Overview.Messages) == len(x.Daily) {
			widgets.Label(c, widgets.Number(x.Total.Messages)+" 条消息", 13, widgets.Body)
		}
	})
}

func (d *Browser) activityCalendar(c *ui.Context, days []sessionstats.DayTotal, values []float64, top int, peak string, tip func(int) string) {
	active, streak := d.ActivityStreak(days)
	n := len(days)
	first := days[0].At
	const height = 155
	widgets.Row(c, height+21).Gap(28).PaddingBottom(12).Children(func() {
		// Keep the newest weeks in sight at first. Long histories scroll
		// sideways, while short ranges use the same scale as a full year.
		if d.calendarStart != first || d.calendarCount != n {
			d.calendarStart, d.calendarCount = first, n
			d.calendarScroll.X = math.MaxFloat32
		}
		cols := ((int(first.Weekday())+6)%7 + n + 6) / 7
		draw := func(b ui.Element) {
			b.Label(i18n.T("每日活动图")).Height(height)
			mx, my, over := widgets.ChartPointer(c, b)
			hot := -1
			if over && b.Bounds().W > 0 {
				hot = widgets.NewWeekGrid(first, n, b.Bounds().W, height, true).Index(mx, my)
				if hot >= 0 {
					widgets.Tip(c, b, tip(hot))
				}
			}
			b.Draw(func(p *ui.Painter, r ui.Rect) {
				grid := widgets.NewWeekGrid(first, n, r.W, r.H, true)
				grid.Draw(p, r, values, hot, -1)
			})
		}
		if cols <= 53 {
			draw(widgets.Flex(ui.Box(c.Key("每日活动图"))))
		} else {
			widgets.Flex(ui.ScrollHorizontal(c.Key("会话日历"))).Height(height + widgets.ScrollGutter).TrackScroll(&d.calendarScroll).Children(func() {
				draw(ui.Box(c.Key("每日活动图")).Width(widgets.WeekdayWidth + float32(cols)*16).Shrink(0))
			})
		}
		ui.Column(c).Width(143).Gap(13).Children(func() {
			for _, item := range []widgets.NamedValue{{Value: fmt.Sprintf("%d / %d 天", active, n), Name: "活跃天数"}, {Value: fmt.Sprintf("%d 天", streak), Name: "最长连续"}, {Value: days[top].At.Format("01/02") + "  " + peak, Name: "峰值"}} {
				if item.Name == "峰值" && values[top] == 0 {
					continue
				}
				ui.Column(c).Gap(3).Children(func() {
					widgets.Label(c, item.Name, 13, widgets.Body)
					widgets.Tip(c, widgets.Label(c, item.Value, 15, widgets.Ink).FontWeight(640), item.Value)
				})
			}
		})
	})
}

func (d *Browser) ActivityStreak(days []sessionstats.DayTotal) (active, longest int) {
	run := 0
	for _, day := range days {
		if day.Count == 0 && day.Seconds == 0 && d.sessionTokens(day.Tokens) == 0 {
			run = 0
			continue
		}
		active++
		run++
		longest = max(longest, run)
	}
	return active, longest
}

func levelColor(v, peak float64) ui.Color {
	if v <= 0 || peak <= 0 {
		return widgets.Shade
	}
	return widgets.Ink.Alpha(.15 + .85*float32(math.Sqrt(v/peak)))
}

// The session list keeps a compact per-agent view of the local activity
// hours. The weekly heatmap in the statistics view uses the same seconds.
func (d *Browser) sessionAgentHours(c *ui.Context, x *sessionstats.SessionActivity) {
	var agents []sessionstats.ActivityGroup
	var peak int64
	for _, agent := range x.Agents {
		hours := x.AgentHours[agent.ID]
		if high := slices.Max(hours[:]); high > 0 {
			peak = max(peak, high)
			agents = append(agents, agent)
		}
	}
	if peak == 0 {
		return
	}
	widgets.Rule(c)
	ui.Row(c).FillWidth().PaddingY(18).Gap(24).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(137).Gap(6).Children(func() {
			widgets.Label(c, "活跃会话", 14, widgets.Body)
			widgets.Label(c, widgets.Number(x.Overview.Count), 36, widgets.Ink).LetterSpacing(-1).FontWeight(720)
			widgets.Label(c, fmt.Sprintf("%d 个 Agent %d 个项目", len(agents), x.Projects), 13, widgets.Body)
		})
		widgets.Flex(ui.Column(c)).Gap(6).Children(func() {
			widgets.Row(c, 25).Children(func() {
				widgets.Heading(c, "活跃时段")
				ui.Spacer(c)
				if len(agents) > 3 {
					widgets.Label(c, "用量前三位", 13, widgets.Body)
				}
			})
			for _, agent := range agents[:min(3, len(agents))] {
				hours := x.AgentHours[agent.ID]
				widgets.Action(c, "按活跃时段筛选 "+agent.Name, func() {
					f := d.ActivityFilter
					if f.Agent == agent.ID {
						f.Agent = ""
					} else {
						f.Agent = agent.ID
					}
					d.UpdateActivity(f)
				}).Height(26).FillWidth().Gap(10).Children(func() {
					widgets.Tip(c, widgets.Label(c, agent.Name, 13, widgets.Ink).Width(94), agent.Name)
					b := widgets.Flex(ui.Box(c)).Height(20)
					if mx, _, hover := widgets.ChartPointer(c, b); hover {
						h := min(23, max(0, int(mx/max(1, b.Bounds().W)*24)))
						widgets.Tip(c, b, fmt.Sprintf("%s   %02d:00   %s", agent.Name, h, widgets.FormatDuration(hours[h])))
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
					p.Text(min(at, r.X+r.W-17), r.Y, fmt.Sprintf("%02d", i), 12, widgets.Body)
				}
			})
		})
	})
}

func (d *Browser) sessionHours(c *ui.Context, x *sessionstats.SessionActivity) {
	var peak int64
	busiest := 0
	for day, hours := range x.Hours {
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
	widgets.Rule(c)
	d.activityAnchor(widgets.Row(c, 59), "活跃时段").Children(func() {
		widgets.Heading(c, "活跃时段")
		ui.Spacer(c)
		widgets.Label(c, i18n.F("最活跃  %s %02d:00，%s", week[busiest/24], busiest%24, widgets.FormatDuration(peak)), 13, widgets.Body)
	})
	b := ui.Box(c.Key("活跃热图")).FillWidth().Height(176).MarginBottom(15)
	mx, my, hover := widgets.ChartPointer(c, b)
	if hover && mx >= 45 && my < 147 {
		h := min(23, int((mx-45)/max(1, b.Bounds().W-45)*24))
		day := min(6, int(my/21))
		widgets.Tip(c, b, fmt.Sprintf("%s %02d:00   %s", week[day], h, widgets.FormatDuration(x.Hours[day][h])))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		w := (r.W - 45) / 24
		for day, hours := range x.Hours {
			y := r.Y + float32(day)*21
			p.Text(r.X, y, week[day], 13, widgets.Body)
			for h, sec := range hours {
				at := r.X + 45 + float32(h)*w
				p.Fill(ui.Rect{X: at, Y: y, W: w - 4, H: 17}, levelColor(float64(sec), float64(peak)), 2)
				if day == 6 && h%3 == 0 {
					p.Text(at, y+24, fmt.Sprintf("%02d", h), 12, widgets.Body)
				}
			}
		}
	})
}

func (d *Browser) sessionSection(c *ui.Context, title string, actions func()) bool {
	widgets.Rule(c)
	closed := d.activitySections[title]
	d.activityAnchor(widgets.Row(c, 58), title).Gap(7).Children(func() {
		widgets.TextAction(c, "折叠 "+title, func() {
			if d.activitySections == nil {
				d.activitySections = map[string]bool{}
			}
			d.activitySections[title] = !closed
		}).Gap(8).Height(38).Children(func() {
			if closed {
				widgets.Icon(c, "next", 15, widgets.Body)
			} else {
				ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
			}
			widgets.Heading(c, title)
		})
		ui.Spacer(c)
		if actions != nil {
			actions()
		}
	})
	return !closed
}

func (d *Browser) RankedActivity(x *sessionstats.SessionActivity, by string) []sessions.Summary {
	list := x.Overview.Top[by]
	if by != "tokens" || !d.Options.WithCache {
		return list
	}
	if withCache, ok := x.Overview.Top["tokens_with_cache"]; ok {
		return withCache
	}
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b sessions.Summary) int {
		return sessionstats.AllSessionTokens(b.Tokens) - sessionstats.AllSessionTokens(a.Tokens)
	})
	return list
}

func (d *Browser) topSessions(c *ui.Context, x *sessionstats.SessionActivity) {
	if len(x.Overview.Top) == 0 {
		return
	}
	if d.ActivityTopKey != "" && d.ActivityTopList != x.List {
		d.readTopSession(x, d.ActivityTopKey)
	}
	by := widgets.Fallback(d.Options.SessionTop, "tokens")
	if !d.sessionSection(c, "用量最高的会话", func() {
		for _, v := range []widgets.NamedValue{{Value: "tokens", Name: "Token"}, {Value: "cost", Name: "费用"}, {Value: "active", Name: "活跃时间"}} {
			widgets.Segment(c, "排行 "+v.Name, v.Name, by == v.Value, func() { d.Options.SessionTop = v.Value; d.Host.SavePreferences() })
		}
	}) {
		return
	}
	list := d.RankedActivity(x, by)
	if len(list) == 0 {
		widgets.Label(c, "所选范围内暂无排行", 14, widgets.Body).MarginBottom(20)
	}
	for _, s := range list {
		id := stats.SessionID(s.Agent, s.ID)
		title := widgets.Fallback(s.Nickname, s.Title)
		if title == "" && s.Gateway {
			title = i18n.T("未记录提示词的网关会话")
		}
		title = widgets.Fallback(title, i18n.T("未命名会话"))
		meta := []string{widgets.Fallback(x.Span.Agents[s.Agent], s.Agent)}
		if s.Cwd != "" {
			meta = append(meta, sessionstats.PlaceName(s.Cwd))
		} else if s.Gateway {
			meta = append(meta, i18n.T("网关会话"))
		}
		if len(s.Models) > 0 {
			meta = append(meta, s.Models[0])
		}
		if !s.Last.IsZero() {
			meta = append(meta, s.Last.Local().Format("01/02 15:04"))
		}
		value := widgets.ShortNum(d.sessionTokens(s.Tokens))
		if by == "cost" {
			value = widgets.SessionCost(s.Cost, !s.Priced)
		}
		if by == "active" {
			value = widgets.FormatDuration(s.Active)
		}
		key := widgets.Fallback(s.Key, s.Agent+":"+s.ID)
		open := d.ActivityTopKey == key
		widgets.TextAction(c, "排行会话 "+id, func() { d.ToggleTopSession(x, key) }).FillWidth().Height(68).Gap(14).Children(func() {
			if open {
				ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 15, widgets.Body)
			}
			widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
				widgets.RawTip(c, widgets.RawLabel(c, title, 15, widgets.Ink).FontWeight(620), title)
				widgets.RawTip(c, widgets.RawLabel(c, strings.Join(meta, i18n.T("，")), 13, widgets.Body), widgets.Fallback(s.Cwd, title))
			})
			widgets.Label(c, value, 15, widgets.Ink).FontWeight(600).Width(135).TextAlign(ui.End)
		})
		if open {
			d.topSessionDetail(c, key, s)
		}
	}
	ui.Box(c).Height(16)
}

func (d *Browser) ToggleTopSession(x *sessionstats.SessionActivity, key string) {
	if d.ActivityTopKey == key {
		d.CloseTopSession()
		return
	}
	d.readTopSession(x, key)
}

func (d *Browser) CloseTopSession() {
	d.ActivityTopKey = ""
	d.ActivityTopList = nil
	core.DiscardData(&d.activityTop)
	core.DiscardData(&d.ActivityWork)
}

func (d *Browser) readTopSession(x *sessionstats.SessionActivity, key string) {
	d.CloseTopSession()
	d.ActivityTopKey = key
	d.ActivityTopList = x.List
	d.loadSessionDetails(&d.activityTop, x, key)
}

func (d *Browser) loadSessionDetails(target *core.Dataset[sessionstats.LocalConversation], x *sessionstats.SessionActivity, key string) {
	if x != nil && x.List != nil {
		for i := range x.List.Sessions {
			s := &x.List.Sessions[i]
			if s.Key() == key {
				current := *s
				target.Data = &current
				return
			}
		}
	}
	core.LoadData(d.Runtime, target, false, func(ctx context.Context) (*sessionstats.LocalConversation, error) {
		var s sessionstats.LocalConversation
		err := magpieapi.Local.Call(ctx, "sessions/one", url.Values{"key": {key}, "effort": {"0"}}, nil, &s)
		return &s, err
	})
}

func (d *Browser) topSessionDetail(c *ui.Context, key string, summary sessions.Summary) {
	ui.Column(c.Key("会话排行详情 "+key)).FillWidth().Padding(14, 20).Background(widgets.Soft).Children(func() {
		core.ShowData(d.Host.Reload, c, &d.activityTop, func(c *ui.Context, s *sessionstats.LocalConversation) {
			widgets.Row(c, 54).Gap(10).Children(func() {
				if !d.DisabledPages.Sessions {
					widgets.Button(c, "阅读会话", true, func() { d.OpenActivityConversation(s) })
				}
				widgets.Button(c, "上下文", false, func() { d.Host.OpenSessionContext(s) })
				widgets.Button(c, "查看请求", false, func() { d.sessionRequests(s) })
				ui.Spacer(c)
				d.resumeButton(c, s.Session, false)
				if !d.DisabledPages.Sessions {
					widgets.MoreMenu(c, "排行会话操作", func(m *ui.Menu) { d.conversationMenu(m, s.Session, s.Labels) })
				}
			})
			d.sessionUsageDetails(c, s, summary.Active, &d.ActivityWork)
		})
	})
}

func (d *Browser) sessionUsageDetails(c *ui.Context, s *sessionstats.LocalConversation, active int64, work *core.Dataset[sessions.Work]) {
	whole := s.Conversation()
	if !s.Start.IsZero() && !s.Last.IsZero() {
		sessionFact(c, "起止时间", s.Start.Local().Format("01/02 15:04")+" – "+s.Last.Local().Format("01/02 15:04"))
	}
	if active > 0 {
		sessionFact(c, "区间内活跃", widgets.FormatDuration(active))
	}
	if s.Cwd != "" {
		sessionFact(c, "目录", s.Cwd)
	}
	if s.WSL != "" {
		sessionFact(c, "WSL", s.WSL)
	}
	sessionFact(c, "整段会话", widgets.Number(d.sessionTokens(whole.Tokens))+" Token，"+widgets.SessionCost(whole.Cost, whole.Unpriced > 0))
	if s.Whole != nil {
		own := d.sessionTokens(s.Tokens)
		sessionFact(c, "当前 Agent", widgets.Number(own)+" Token，"+widgets.SessionCost(s.Cost, s.Unpriced > 0))
		sessionFact(c, widgets.Number(whole.Subagents)+" 个子 Agent", widgets.Number(d.sessionTokens(whole.Tokens)-own)+" Token")
	}
	sessionFact(c, "输入 / 输出", widgets.Number(whole.Input)+" / "+widgets.Number(whole.Output))
	sessionFact(c, "缓存读 / 写", widgets.Number(whole.CacheRead)+" / "+widgets.Number(whole.CacheWrite))
	if len(s.Models) > 0 {
		title := "模型用量"
		if s.Whole != nil {
			title = "当前 Agent 的模型用量"
		}
		widgets.FormSection(c, title, "")
	}
	for _, model := range s.Models {
		parts := []string{i18n.F("输入 %s，输出 %s", widgets.ShortNum(model.Input), widgets.ShortNum(model.Output))}
		if model.CacheRead+model.CacheWrite > 0 {
			parts = append(parts, i18n.T("缓存读写")+" "+widgets.ShortNum(model.CacheRead+model.CacheWrite))
		}
		sessionMetric(c, widgets.Fallback(model.Model, "未命名模型"), strings.Join(append(parts, widgets.SessionCost(model.Cost, !model.Priced)), i18n.T("，")))
	}
	calls := 0
	if len(s.Via) > 0 {
		widgets.FormSection(c, "网关请求", "")
	}
	for _, via := range s.Via {
		calls += via.Calls
		note := i18n.F("%d 次，%s Token", via.Calls, widgets.Number(via.Tokens))
		if via.Effort != "" {
			note += "  " + via.Effort
		}
		if via.Credited > 0 {
			note += i18n.F("，%.2f 积分", via.Credits)
		}
		sessionMetric(c, via.Provider+" / "+via.Model, note)
	}
	if work != nil {
		d.sessionWork(c, s, calls, work)
	}
	if s.Path != "" {
		sessionFact(c, "文件", s.Path)
	}
}

func (d *Browser) sessionWork(c *ui.Context, s *sessionstats.LocalConversation, via int, target *core.Dataset[sessions.Work]) {
	if target.Issue != "" {
		widgets.LinkRow(c, "重新读取工具调用", target.Issue, func() { core.DiscardData(target) })
		return
	}
	if target.Data == nil && !target.Busy {
		core.LoadData(d.Runtime, target, false, func(ctx context.Context) (*sessions.Work, error) {
			var work sessions.Work
			err := magpieapi.Local.Call(ctx, "sessions/work", url.Values{"agent": {s.Agent}, "id": {s.ID}, "via": {strconv.Itoa(via)}}, nil, &work)
			return &work, err
		})
	}
	if w := target.Data; w != nil {
		if w.Requests > 0 {
			sessionFact(c, "模型请求", i18n.T(widgets.Number(w.Requests)+" 次"))
		}
		if w.ToolCalls > 0 {
			parts := []string{i18n.T(widgets.Number(w.ToolCalls) + " 次")}
			for _, tool := range w.Tools {
				parts = append(parts, tool.Name+" "+widgets.Number(tool.Calls))
			}
			sessionFact(c, "工具调用", strings.Join(parts, "，"))
		}
	}
}

func (d *Browser) sessionShape(c *ui.Context, x *sessionstats.SessionActivity) {
	if len(x.Overview.Shape) == 0 {
		return
	}
	by := widgets.Fallback(d.Options.SessionShape, "messages")
	if !d.sessionSection(c, "会话分布", func() {
		for _, v := range []widgets.NamedValue{{Value: "messages", Name: "消息数"}, {Value: "minutes", Name: "活跃分钟"}, {Value: "autonomy", Name: "每次提问的工具调用"}} {
			widgets.Segment(c, "分布 "+v.Name, v.Name, by == v.Value, func() { d.Options.SessionShape = v.Value; d.Host.SavePreferences() })
		}
	}) {
		return
	}
	shape := x.Overview.Shape[by]
	if len(shape.Counts) == 0 {
		return
	}
	peak := max(1, slices.Max(shape.Counts))
	widgets.Row(c, 125).Gap(14).Children(func() {
		for i, n := range shape.Counts {
			if i >= len(shape.Edges) {
				break
			}
			bounds := fmt.Sprintf("%d+", shape.Edges[i])
			if i+1 < len(shape.Edges) {
				bounds = fmt.Sprintf("%d – %d", shape.Edges[i], shape.Edges[i+1]-1)
			}
			widgets.Flex(ui.Column(c)).FillHeight().AlignItems(ui.Center).Gap(7).Children(func() {
				ui.Spacer(c)
				widgets.Label(c, widgets.Number(n), 13, widgets.Ink)
				ui.Box(c).FillWidth().Height(max(1, 65*float32(n)/float32(peak))).Background(widgets.Body)
				widgets.Label(c, bounds, 13, widgets.Body)
			})
		}
	})
	ui.Box(c).Height(19)
}

func (d *Browser) sessionTools(c *ui.Context, x *sessionstats.SessionActivity) {
	t := x.Overview.Tools
	if t.Calls > 0 && d.sessionSection(c, "工具使用", func() {
		widgets.Label(c, i18n.F("%d 次，%d 个会话", t.Calls, t.Sessions), 13, widgets.Body)
		for i, k := range []string{"工具", "类别"} {
			widgets.Segment(c, "按"+k, k, d.toolGroups == (i == 1), func() { d.toolGroups = i == 1 })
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
			kind := widgets.Fallback(v.Category, v.Name)
			if name == "Other" {
				name = "其他"
			}
			widgets.Row(c, 42).Gap(15).Children(func() {
				ui.Box(c).Size(9, 9).Background(toolShade(t.Categories, kind))
				widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Ink)), name+"  "+kind)
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Meter(c, float64(v.Calls)/float64(peak), 6) })
				widgets.Label(c, widgets.Number(v.Calls)+" 次", 14, widgets.Ink).Width(80).TextAlign(ui.End)
				widgets.Label(c, widgets.Number(v.Sessions)+" 个会话", 13, widgets.Body).Width(105).TextAlign(ui.End)
				widgets.Label(c, widgets.Pct(float64(v.Calls)/float64(t.Calls)), 13, widgets.Body).Width(61).TextAlign(ui.End)
			})
		}
		if len(t.Weeks) > 1 {
			toolWeeks(c, t)
		}
		ui.Box(c).Height(15)
	}
	sk := x.Overview.Skills
	if sk.Calls > 0 && d.sessionSection(c, "技能使用", func() {
		widgets.Label(c, fmt.Sprintf("%d 次，%d 个技能", sk.Calls, sk.Count), 13, widgets.Body)
	}) {
		peak := 1
		for _, v := range sk.Top {
			peak = max(peak, v.Calls)
		}
		for _, v := range sk.Top {
			detail, tip := skillSummary(v, x.Span.Agents)
			widgets.Tip(c, ui.Column(c).FillWidth().PaddingY(9).Gap(5), tip).Children(func() {
				widgets.Row(c, 22).Gap(15).Children(func() {
					widgets.Tip(c, widgets.Flex(widgets.Label(c, v.Name, 14, widgets.Ink)).FontWeight(600), v.Name)
					widgets.Flex(ui.Column(c)).Grow(1.8).Children(func() { widgets.Meter(c, float64(v.Calls)/float64(peak), 6) })
					widgets.Label(c, widgets.Number(v.Calls)+" 次", 14, widgets.Ink).Width(80).TextAlign(ui.End)
				})
				widgets.Tip(c, widgets.Label(c, detail, 13, widgets.Body), tip)
			})
		}
		if sk.Count > len(sk.Top) {
			widgets.Label(c, fmt.Sprintf("另有 %d 个技能", sk.Count-len(sk.Top)), 13, widgets.Body).MarginTop(10)
		}
		ui.Box(c).Height(15)
	}
}

func skillSummary(skill sessions.Skill, names map[string]string) (string, string) {
	var detail, agents, places, paths []string
	if skill.Sessions > 0 {
		detail = append(detail, i18n.T(widgets.Number(skill.Sessions)+" 个会话"))
	}
	if skill.Last != "" {
		detail = append(detail, i18n.T("上次使用")+" "+skill.Last)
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
		detail = append(detail, fmt.Sprintf("%s %.0f%%", widgets.Fallback(names[id], id), 100*share))
	}
	for _, p := range skill.Projects {
		places = append(places, sessionstats.PlaceName(p.Name))
		paths = append(paths, p.Name+"  "+i18n.T(widgets.Number(p.Calls)+" 次"))
	}
	if len(places) > 0 {
		detail = append(detail, strings.Join(places, i18n.T("、")))
	}
	note := strings.Join(detail, i18n.T("，"))
	return note, strings.Join(append([]string{note}, paths...), "\n")
}

func toolShade(categories []sessions.ToolStat, kind string) ui.Color {
	for i, v := range categories {
		if v.Name == kind {
			return widgets.Ink.Alpha(1 - .76*float32(i)/float32(max(1, len(categories)-1)))
		}
	}
	return widgets.Body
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
	widgets.Row(c, 38).Gap(15).Children(func() {
		widgets.Label(c, "每周调用", 14, widgets.Ink).FontWeight(600)
		for _, v := range t.Categories[:min(4, len(t.Categories))] {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Box(c).Size(9, 9).Background(toolShade(t.Categories, v.Name))
				widgets.Tip(c, widgets.Label(c, v.Name, 13, widgets.Body), widgets.Number(v.Calls)+" 次")
			})
		}
	})
	b := ui.Box(c.Key("每周工具调用")).FillWidth().Height(105).MarginBottom(10)
	mx, _, over := widgets.ChartPointer(c, b)
	at := -1
	if over {
		at = max(0, min(len(weeks)-1, int(mx/max(1, b.Bounds().W)*float32(len(weeks)))))
		lines := []string{i18n.F("%s 当周，%s 次工具调用", weeks[at].Start, widgets.Number(sum[at]))}
		for _, v := range t.Categories {
			if n := weeks[at].Calls[v.Name]; n > 0 {
				lines = append(lines, v.Name+"   "+widgets.Number(n)+" 次")
			}
		}
		widgets.Tip(c, b, strings.Join(lines, "\n"))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		slot := r.W / float32(len(weeks))
		width := min(66, slot*.72)
		for i, week := range weeks {
			x := r.X + float32(i)*slot
			y := r.Y + r.H - 26
			if at == i {
				p.Fill(ui.Rect{X: x, Y: r.Y, W: slot, H: r.H - 26}, widgets.Shade, 2)
			}
			for _, v := range t.Categories {
				h := float32(week.Calls[v.Name]) / float32(peak) * (r.H - 30)
				if h > 0 {
					y -= h
					p.Fill(ui.Rect{X: x + (slot-width)/2, Y: y, W: width, H: h}, toolShade(t.Categories, v.Name), 0)
				}
			}
		}
		p.Line(r.X, r.Y+r.H-26, r.X+r.W, r.Y+r.H-26, 1, widgets.Line)
		p.Text(r.X, r.Y+r.H-17, weeks[0].Start, 12, widgets.Body)
		p.Text(r.X+r.W-72, r.Y+r.H-17, weeks[len(weeks)-1].Start, 12, widgets.Body)
	})
}
