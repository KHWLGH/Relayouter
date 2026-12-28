package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func contextAgentName(id string) string {
	name, wsl, _ := strings.Cut(id, "@wsl:")
	switch name {
	case "scripts":
		name = "脚本"
	case "claude":
		name = "Claude Code"
	case "codex":
		name = "Codex"
	case "claude-desktop":
		name = "Claude Desktop"
	}
	if wsl != "" {
		name += " · " + wsl
	}
	return display(name)
}

func (d *desktop) contextView(c *ui.Context, width float32) {
	rule(c)
	if d.focus.active() {
		showData(d, c, &d.contextDetail, func(c *ui.Context, v *contextDetail) {
			f := d.focus
			title := fallback(f.title, contextAgentName(f.agent))
			if v.series != nil {
				title = fallback(v.series.Title, title)
			}
			if f.route > 0 {
				title = fallback(v.model, fallback(f.model, "请求")) + "   /   #" + routeKey(f.route)
			}
			if v.series != nil {
				d.lastSeries = v.series
				if f.hash == "" {
					f.hash = stats.SessionID(v.series.Agent, v.series.Key)
				}
			}
			row(c, 58).Gap(14).Children(func() {
				flex(heading(c, title)).Tooltip(title)
				if f.hash != "" {
					action(c, "会话记录", func() { d.openConversation(f.hash) }).Height(34).PaddingX(5).Children(func() {
						label(c, "阅读会话", 14, ink)
					})
					action(c, "全部请求", func() { d.requests(stats.Query{Period: usage.All, Session: f.hash}) }).Height(34).PaddingX(5).Gap(5).Children(func() {
						label(c, "全部请求", 14, ink)
						icon(c, "next", 15, body)
					})
				}
			})
			if v.prompt != nil {
				d.promptWindow(c, v.requestPrompt, v.series)
				return
			}
			if v.series != nil && len(v.series.Points) > 0 {
				d.contextTimeline(c, v.series, v.point.ID)
			}
			d.loadLedgerInputs(f)
			d.ledgerInputs(c, f)
		})
		return
	}
	if d.contextReport.issue != "" {
		linkRow(c, "重新读取路由历史", d.contextReport.issue, func() { d.loadContext(true) })
	}
	report := d.contextReport.data
	advice := d.hasTuning()
	if advice {
		d.tuneView(c)
		rule(c)
	}
	if report == nil && d.contextReport.busy {
		empty(c, "正在读取路由历史…")
	}
	if report != nil && len(report.Agents) > 0 {
		list := d.filteredContext(report)
		d.contextProfiles(c, report, list.hasSessions, width)
		d.contextSessions(c, list, width)
	} else if report != nil {
		row(c, 98).Gap(18).Children(func() {
			flex(ui.Column(c)).Gap(6).Children(func() {
				heading(c, "这个时段没有可分析的请求")
				label(c, "网关记录提示词构成后，这里会显示各 Agent 的窗口占用。", 14, body)
			})
			button(c, "查看请求路由", false, func() { d.visit("02-Requests", "请求路由") })
		})
	}
	if !advice {
		d.tuneView(c)
	}
}

func (d *desktop) contextProfiles(c *ui.Context, r *contextReport, hasSessions map[string]bool, width float32) {
	d.contextSections(c, "Agent 画像").Height(68).Children(func() {
		heading(c, "Agent 画像")
		label(c, "经 Magpie 的请求", 13, body)
		ui.Spacer(c)
		if len(r.Sessions) > 0 && !d.hasTuning() {
			d.focusSessionsButton(c)
		}
	})
	for i := range r.Agents {
		a := &r.Agents[i]
		open := d.expandedProfile == a.Agent || len(r.Agents) == 1 && d.expandedProfile == "" && !d.hasTuning()
		d.contextProfile(c, a, open, hasSessions[a.Agent], width)
	}
}

func (d *desktop) focusSessionsButton(c *ui.Context) {
	action(c, "查找会话窗口", func() {
		d.contextJump = "会话窗口"
		d.focusContextSearch = true
	}).Height(34).Gap(6).PaddingX(6).Tooltip("查找会话窗口   Ctrl + F").Children(func() {
		label(c, "会话窗口", 14, ink)
		ui.Icon(c, searchIcon).Size(15, 15).TextColor(body)
	})
}

var scoreNames = map[string]string{"cache": "缓存利用", "lean": "启动负担", "pace": "增长速度", "reliable": "可靠性"}
var scoreNotes = map[string]string{
	"cache":    "供应商从缓存读取的比例达到 90% 时得满分",
	"lean":     "系统提示、工具与记忆合计在窗口 5% 以内时得满分",
	"pace":     "相邻请求的中位增长在窗口 1% 以内时得满分",
	"reliable": "请求失败率达到 20% 时该项为零分",
}
var tagNames = map[string]string{
	"cache-friendly": "缓存友好", "cache-misses": "缓存未命中", "lean": "启动轻量", "heavy-start": "启动负担较重", "mcp-heavy": "MCP 占用高",
	"tool-heavy": "工具结果多", "file-reader": "文件读取多", "memory-heavy": "记忆占用高", "fills-fast": "增长快", "near-full": "接近上限",
	"compacts": "发生压缩", "steady": "稳定", "flaky": "失败偏多",
}

func contextTagText(t contextTag) string {
	name := fallback(tagNames[t.Key], t.Key)
	switch t.Key {
	case "lean", "heavy-start", "mcp-heavy", "fills-fast":
		return name + " " + shortNum(int(t.Value))
	case "compacts":
		return name + " " + number(int(t.Value)) + " 次"
	case "steady":
		return name
	default:
		return name + " " + pct(t.Value)
	}
}

func (d *desktop) contextProfile(c *ui.Context, a *contextAgent, open, hasSessions bool, width float32) {
	name := contextAgentName(a.Agent)
	var tags []string
	for _, t := range a.Tags {
		tags = append(tags, contextTagText(t))
	}
	sub := number(a.Requests) + " 次请求"
	if len(a.Clients) > 0 {
		sub += "   ·   " + strings.Join(a.Clients, " / ")
	}
	filterSessions := func() {
		d.contextAgent = a.Agent
		d.contextModel, d.contextQuery, d.contextExpanded = "", "", ""
		d.contextLimit = 0
		d.contextJump = "会话窗口"
	}
	ui.Column(c).FillWidth().Border(1, line).Radius(5).PaddingX(20).MarginBottom(18).Children(func() {
		row(c, 84).Gap(15).Children(func() {
			flex(action(c, "查看评分 "+name, func() {
				if open {
					d.expandedProfile = "-"
				} else {
					d.expandedProfile = a.Agent
				}
			})).Height(62).PaddingX(3).Gap(13).Tooltip("查看典型提示词、启动基线、增长和缓存").PopoverMenu(func(m *ui.Menu) {
				if hasSessions && m.Item("只看 "+name+" 的会话窗口").Chosen() {
					filterSessions()
				}
				if m.Item("查看请求").Chosen() {
					period := map[int]usage.Period{1: usage.Today, 7: usage.Week, 30: usage.Month}[d.contextDays()]
					d.requests(stats.Query{Period: period, Agent: a.Agent, Source: usage.SourceGateway})
				}
			}).Children(func() {
				if open {
					ui.Icon(c, downIcon).Size(16, 16).TextColor(body)
				} else {
					icon(c, "next", 16, body)
				}
				label(c, strconv.Itoa(a.Score), 32, ink).FontWeight(720).LetterSpacing(-1).Tooltip("综合评分，满分 100")
				flex(ui.Column(c)).Gap(5).Children(func() {
					label(c, name, 17, ink).FontWeight(700)
					label(c, sub, 13, body).Tooltip(sub)
				})
				if len(tags) > 0 && !open && width >= 720 {
					label(c, strings.Join(tags[:min(2, len(tags))], "   ·   "), 13, body).Tooltip(strings.Join(tags, "\n")).MaxWidth(183)
				}
			})
			if a.Sessions > 0 && hasSessions {
				action(c, "定位会话 "+name, filterSessions).Height(34).PaddingX(4).Tooltip("只看 " + name + " 的会话窗口").Children(func() {
					label(c, number(a.Sessions)+" 个会话", 14, ink)
				})
			}
			if a.LatestID > 0 {
				action(c, "最近请求 "+name, func() { d.openRoute(stats.Request{Route: a.LatestID, At: a.LatestTime}) }).Height(34).Gap(5).PaddingX(4).Tooltip("查看最近一次请求的路由与上下文").Children(func() {
					label(c, "最近请求", 14, ink)
					icon(c, "next", 14, body)
				})
			}
		})
		if len(a.Scores) > 0 {
			row(c, 64).PaddingBottom(21).Gap(min(28, max(14, (width-460)/8))).Children(func() {
				for _, s := range a.Scores {
					flex(ui.Column(c)).Gap(9).Tooltip(scoreNotes[s.Key]).Children(func() {
						row(c, 18).Children(func() {
							label(c, fallback(scoreNames[s.Key], s.Key), 14, body)
							ui.Spacer(c)
							label(c, fmt.Sprintf("%.0f / %.0f", s.Points, s.Most), 13, ink).FontWeight(620)
						})
						meter(c, s.Points/max(1, s.Most), 4)
					})
				}
			})
		}
		if !open {
			return
		}
		if len(tags) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(18).PaddingBottom(16).Children(func() {
				for _, tag := range tags {
					label(c, tag, 14, ink).Shrink(0)
				}
			})
		}
		rule(c)
		cache := "—"
		if slices.ContainsFunc(a.Scores, func(s contextScore) bool { return s.Key == "cache" }) {
			cache = usage.HitPct(a.Cache)
		}
		value := func(n int) string {
			if n <= 0 {
				return "—"
			}
			return shortNum(n)
		}
		row(c, 83).Gap(12).Children(func() {
			for _, v := range []namedValue{{shortNum(a.Median), "典型提示词"}, {shortNum(a.P90), "P90"}, {shortNum(a.Baseline), "启动基线"}, {value(a.Growth), "中位增长"}, {cache, "缓存命中"}, {value(a.Window), "窗口"}} {
				flex(ui.Column(c)).Gap(5).Children(func() {
					label(c, v.name, 13, body).Tooltip(contextFactNotes[v.name])
					label(c, v.value, 18, ink).FontWeight(640).Tooltip(contextFactNotes[v.name])
				})
			}
		})
		promptShares(c, a.Shares)
		row(c, 49).Gap(12).Children(func() {
			models := make([]string, len(a.Models))
			for i, m := range a.Models {
				models[i] = m[strings.LastIndex(m, "/")+1:]
			}
			flex(label(c, strings.Join(models, "   /   "), 14, ink)).Tooltip(strings.Join(a.Models, "\n"))
			facts := fmt.Sprintf("MCP %s   ·   压缩 %d 次   ·   失败 %d / %d", shortNum(a.MCP), a.Compacts, a.Errors, a.Calls)
			if a.PeakFill > 0 {
				facts = "峰值 " + pct(a.PeakFill) + "   ·   " + facts
			}
			label(c, facts, 13, body).Tooltip(facts)
		})
	})
}

func (d *desktop) contextSections(c *ui.Context, title string) ui.Element {
	b := row(c, 55).Gap(10)
	if d.contextJump == title {
		b.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.contextJump = ""
	}
	return b
}

type contextResults struct {
	report                     *contextReport
	agent, model, query, order string
	entries                    []*contextSession
	agents, models             []namedValue
	hasSessions                map[string]bool
}

func (d *desktop) filteredContext(r *contextReport) *contextResults {
	list := &d.contextList
	if list.report != r {
		*list = contextResults{
			report: r, agents: []namedValue{{"", "全部 Agent"}},
			hasSessions: make(map[string]bool),
		}
		for i := range r.Sessions {
			id := r.Sessions[i].Agent
			if id != "" && !list.hasSessions[id] {
				list.agents = append(list.agents, namedValue{id, contextAgentName(id)})
				list.hasSessions[id] = true
			}
		}
	}
	if !list.hasSessions[d.contextAgent] {
		d.contextAgent = ""
	}
	if list.entries != nil && list.agent == d.contextAgent && list.model == d.contextModel &&
		list.query == d.contextQuery && list.order == d.contextSort {
		return list
	}
	entries := make([]*contextSession, 0, len(r.Sessions))
	models := []namedValue{{"", "全部模型"}}
	seen := make(map[string]bool)
	for i := range r.Sessions {
		s := &r.Sessions[i]
		if d.contextAgent != "" && s.Agent != d.contextAgent {
			continue
		}
		if s.Model != "" && !seen[s.Model] {
			seen[s.Model] = true
			models = append(models, namedValue{s.Model, s.Model})
		}
		entries = append(entries, s)
	}
	if !seen[d.contextModel] {
		d.contextModel = ""
	}
	entries = slices.DeleteFunc(entries, func(s *contextSession) bool {
		return d.contextModel != "" && d.contextModel != s.Model ||
			!matches(d.contextQuery, s.Title, s.Key, s.Model, contextAgentName(s.Agent))
	})
	// The source already has the latest sessions first. Keep that order
	// when two sessions have the same peak or request count.
	switch d.contextSort {
	case "peak":
		slices.SortStableFunc(entries, func(a, b *contextSession) int { return cmp.Compare(b.Peak, a.Peak) })
	case "requests":
		slices.SortStableFunc(entries, func(a, b *contextSession) int { return cmp.Compare(b.Requests, a.Requests) })
	case "compact":
		slices.SortStableFunc(entries, func(a, b *contextSession) int { return cmp.Compare(b.Compacts, a.Compacts) })
	}
	list.agent, list.model, list.query, list.order = d.contextAgent, d.contextModel, d.contextQuery, d.contextSort
	list.entries, list.models = entries, models
	return list
}

func (d *desktop) contextSessions(c *ui.Context, list *contextResults, width float32) {
	if len(list.report.Sessions) == 0 {
		return
	}
	entries, models, agents := list.entries, list.models, list.agents
	reset := func() {
		d.contextLimit = 0
		d.contextExpanded = ""
	}
	search := func() {
		field := flex(searchField(c, "搜索上下文会话", &d.contextQuery, "搜索会话标题、模型或 ID")).Label("搜索上下文会话").Tooltip("按标题、模型或 ID 查找会话窗口   Ctrl + F").OnChange(reset)
		if d.focusContextSearch {
			field.Focus()
			d.focusContextSearch = false
		}
		if d.contextQuery != "" {
			action(c, "清除上下文搜索", func() { d.contextQuery = ""; reset() }).Size(24, 28).Children(func() {
				ui.Icon(c, closeIcon).Size(15, 15).TextColor(body)
			})
		}
	}
	modelPicker := func() {
		if len(models) > 2 {
			selectValue(c, "上下文模型", d.contextModel, models, func(v string) { d.contextModel = v; reset() }).MinWidth(0).Width(160).Height(35).Tooltip(d.contextModel)
		}
	}
	twoRows := width < 660 || width < 870 && len(agents) > 2
	d.contextSections(c, "会话窗口").Height(66).Children(func() {
		heading(c, "会话窗口")
		total := 0
		for _, agent := range list.report.Agents {
			total += agent.Sessions
		}
		count := number(len(entries))
		if len(list.report.Sessions) >= 80 && total > len(list.report.Sessions) {
			if len(entries) == len(list.report.Sessions) {
				count = "最近 " + count
			}
			label(c, count, 14, body).Tooltip("时段内共 " + number(total) + " 个会话，筛选限于最近 " + number(len(list.report.Sessions)) + " 个")
		} else {
			label(c, count, 14, body)
		}
		if twoRows {
			ui.Spacer(c)
		} else {
			search()
		}
		selectAgent := func(v string) { d.contextAgent = v; d.contextModel = ""; reset() }
		if len(agents) == 3 && utf8.RuneCountInString(agents[1].name+agents[2].name) <= 17 {
			ui.Row(c).Gap(3).Children(func() {
				for _, agent := range agents {
					if agent.value == "" {
						agent.name = "全部"
					}
					tabControl(c, "筛选上下文 "+agent.name, agent.name, d.contextAgent == agent.value, func() { selectAgent(agent.value) })
				}
			})
		} else if len(agents) > 2 {
			selectValue(c, "筛选上下文", d.contextAgent, agents, selectAgent).MinWidth(0).Width(124).Height(35)
		}
		if !twoRows {
			modelPicker()
		}
		orders := []namedValue{{"", "最近请求"}, {"peak", "峰值 Token"}, {"requests", "请求次数"}, {"compact", "压缩次数"}}
		selectValue(c, "会话窗口排序", d.contextSort, orders, func(v string) { d.contextSort = v; reset() }).MinWidth(0).Width(112).Height(35)
	})
	if twoRows {
		row(c, 51).Gap(15).PaddingBottom(16).Children(func() {
			search()
			modelPicker()
		})
	}
	if len(entries) == 0 {
		row(c, 70).Gap(14).Children(func() {
			label(c, "没有匹配的会话窗口", 14, body)
			button(c, "清除筛选", false, func() {
				d.contextQuery, d.contextModel, d.contextAgent = "", "", ""
				reset()
			})
		})
		return
	}
	limit := max(12, d.contextLimit)
	for _, s := range entries[:min(len(entries), limit)] {
		rule(c)
		id := s.Agent + "\x00" + s.Key
		open := d.contextExpanded == id
		title := fallback(s.Title, string([]rune(s.Key)[:min(12, len([]rune(s.Key)))]))
		note := contextAgentName(s.Agent)
		if s.Model != "" {
			note += "   ·   " + s.Model[strings.LastIndex(s.Model, "/")+1:]
		}
		requests := number(s.Requests) + " 次请求"
		compacts := ""
		if s.Compacts > 0 {
			compacts = "压缩 " + number(s.Compacts) + " 次"
		}
		openWindow := func() { d.showContext(s.target()) }
		read := func() { d.openConversation(stats.SessionID(s.Agent, s.Key)) }
		viewRequests := func() { d.requests(stats.Query{Period: usage.All, Session: stats.SessionID(s.Agent, s.Key)}) }
		toggle := func() {
			if open {
				d.contextExpanded = ""
			} else {
				d.contextExpanded = id
				d.contextJump = id
			}
		}
		compact := width < 760
		row(c, 88).Gap(12).Children(func() {
			b := flex(action(c, "展开会话 "+id, toggle)).Height(72).Gap(11).PaddingX(4)
			if open && d.contextJump == id {
				b.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
				d.contextJump = ""
			}
			b.PopoverMenu(func(m *ui.Menu) {
				if m.Item("会话全部窗口").Chosen() {
					openWindow()
				}
				if m.Item("阅读会话").Chosen() {
					read()
				}
				if m.Item("查看请求").Chosen() {
					viewRequests()
				}
				if m.Item("复制会话 ID").Chosen() {
					d.copyText(s.Key)
				}
			}).Children(func() {
				if open {
					ui.Icon(c, downIcon).Size(16, 16).TextColor(body)
				} else {
					icon(c, "next", 16, body)
				}
				flex(ui.Column(c)).Gap(8).Children(func() {
					label(c, title, 15, ink).FontWeight(650).Tooltip(title)
					row(c, 20).Gap(12).Children(func() {
						flex(label(c, note, 13, body)).Tooltip(contextAgentName(s.Agent) + "   ·   " + s.Model)
						label(c, sessionLast(s.Last), 13, body).Shrink(0).Tooltip(s.Last.Local().Format(time.DateTime))
					})
				})
			})
			d.contextSpark(c, s, id, min(154, max(92, width*.16)))
			peak, caption := peakPoint(s)
			tip := "最高 " + number(s.Peak) + " Token"
			if peak.ID > 0 {
				tip = "查看峰值请求 #" + routeKey(peak.ID) + "   ·   " + number(peak.Tokens) + " Token"
				if s.Requests > len(s.Points) {
					tip += "\n仅计算最近 " + number(len(s.Points)) + " 次请求，时段内最高 " + number(s.Peak) + " Token"
				}
			}
			inspectPeak := func() {
				if peak.ID > 0 {
					d.selectContextPoint(s, peak)
				} else {
					toggle()
				}
			}
			metrics := ui.Row(c).AlignItems(ui.Center).Gap(12)
			if compact {
				metrics.Column().Gap(1)
			}
			metrics.Children(func() {
				action(c, "查看峰值 "+id, inspectPeak).Width(76).Height(30).Tooltip(tip).Children(func() {
					label(c, caption, 15, ink).FontWeight(620)
				})
				action(c, "窗口请求 "+id, viewRequests).Width(96).PaddingY(3).Tooltip("查看这段会话的请求").Children(func() {
					ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
						label(c, requests, 13, body)
						if compacts != "" {
							label(c, compacts, 13, body)
						}
					})
				})
			})
			action(c, "阅读会话 "+id, read).Size(34, 36).Tooltip("阅读会话").Children(func() {
				icon(c, "Sessions", 17, body)
			})
			action(c, "会话全部窗口 "+id, openWindow).Size(34, 36).Tooltip("打开完整上下文时间线").Children(func() {
				icon(c, "up", 17, body)
			})
		})
		if open {
			if s.Latest != nil {
				d.promptWindow(c, s.latest(), s)
			} else if len(s.Points) > 0 {
				d.contextTimeline(c, s, s.LatestID)
			} else {
				linkRow(c, "查看请求", "最近一次请求没有记录提示词构成", viewRequests)
			}
		}
	}
	if len(entries) > limit {
		button(c, "显示更多会话", false, func() { d.contextLimit = limit + 24 }).MarginBottom(15)
	}
}

// The aggregate session window may be Magpie's default. Prefer real
// per-request windows, especially when a conversation changed models.
func peakPoint(s *contextSession) (contextPoint, string) {
	var peak, largest contextPoint
	var ratio float64
	for _, p := range s.Points {
		if p.Tokens > largest.Tokens {
			largest = p
		}
		if p.Window > 0 {
			fill := float64(p.Tokens) / float64(p.Window)
			// Magpie ignores ratios above 110%, which usually come
			// from the window of a different model.
			if fill <= 1.1 && fill > ratio {
				peak, ratio = p, min(fill, 1)
			}
		}
	}
	if ratio > 0 {
		return peak, pct(ratio)
	}
	if largest.ID > 0 {
		return largest, shortNum(largest.Tokens)
	}
	return contextPoint{}, shortNum(s.Peak)
}

func (d *desktop) ledgerInputs(c *ui.Context, f contextTarget) {
	rule(c)
	if f.route > 0 {
		row(c, 62).Children(func() {
			label(c, "这次请求没有保存提示词构成", 15, body)
			ui.Spacer(c)
			button(c, "查看路由", false, func() { d.openRoute(stats.Request{Route: f.route, At: f.at}) })
		})
	} else {
		row(c, 52).Children(func() { label(c, "最近 30 天未找到这段会话的网关窗口", 15, body) })
	}
	if f.input+f.read+f.write > 0 {
		keyValue(c, "所选请求的输入", number(f.input)+" Token")
		keyValue(c, "缓存读取 / 写入", number(f.read)+"   /   "+number(f.write))
	}
	showData(d, c, &d.contextInputs, func(c *ui.Context, rows *stats.InputPage) {
		if len(rows.Prompts) == 0 {
			return
		}
		sectionLabel(c, "账本输入记录")
		for _, p := range rows.Prompts {
			row(c, 46).Gap(14).Children(func() {
				label(c, p.At.Local().Format(time.DateTime), 14, body)
				flex(label(c, p.Model, 14, ink)).Tooltip(p.Model)
				label(c, "输入 "+shortNum(p.Input)+"    读取 "+shortNum(p.Read)+"    写入 "+shortNum(p.Write), 14, body)
			})
			rule(c)
		}
		if rows.Offset > 0 || rows.More {
			row(c, 55).Gap(12).Children(func() {
				for i, name := range []string{"较新记录", "更早记录"} {
					offset := rows.Offset + (i*2-1)*stats.InputPageSize
					button(c, name, false, func() {
						d.contextInputOffset = offset
						discardData(&d.contextInputs)
						d.loadLedgerInputs(f)
						d.detailScroll.Y = 0
					}).Disabled(offset < 0 || i == 1 && !rows.More)
				}
			})
		}
	})
}
