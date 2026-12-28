package inspector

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
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Inspector) ContextView(c *ui.Context, width float32) {
	widgets.Rule(c)
	if d.Focus.Active() {
		core.ShowData(d.Host.Reload, c, &d.ContextDetail, func(c *ui.Context, v *ContextDetail) {
			f := d.Focus
			title := widgets.Fallback(f.Title, widgets.ContextAgentName(f.Agent))
			if v.Series != nil {
				title = widgets.Fallback(v.Series.Title, title)
			}
			if f.Route > 0 {
				title = widgets.Fallback(v.model, widgets.Fallback(f.Model, "请求")) + "   /   #" + RouteKey(f.Route)
			}
			if v.Series != nil {
				d.lastSeries = v.Series
				if f.Hash == "" {
					f.Hash = stats.SessionID(v.Series.Agent, v.Series.Key)
				}
			}
			widgets.Row(c, 46).Gap(10).Children(func() {
				widgets.Flex(widgets.Heading(c, title)).Tooltip(title)
				if f.Hash != "" {
					widgets.Action(c, "会话记录", func() { d.Host.OpenConversation(f.Hash) }).Height(34).PaddingX(5).Children(func() {
						widgets.Label(c, "阅读会话", 14, widgets.Ink)
					})
					widgets.Action(c, "全部请求", func() { d.Host.Requests(stats.Query{Period: usage.All, Session: f.Hash}) }).Height(34).PaddingX(5).Gap(5).Children(func() {
						widgets.Label(c, "全部请求", 14, widgets.Ink)
						widgets.Icon(c, "next", 15, widgets.Body)
					})
				}
			})
			if v.Prompt != nil {
				d.promptWindow(c, v.RequestPrompt, v.Series)
				return
			}
			if v.Series != nil && len(v.Series.Points) > 0 {
				d.contextTimeline(c, v.Series, v.Point.ID)
			}
			d.loadLedgerInputs(f)
			d.ledgerInputs(c, f)
		})
		return
	}
	if d.ContextReport.Issue != "" {
		widgets.LinkRow(c, "重新读取路由历史", d.ContextReport.Issue, func() { d.LoadContext(true) })
	}
	report := d.ContextReport.Data
	advice := d.hasTuning()
	if advice {
		d.tuneView(c)
		widgets.Rule(c)
	}
	if report == nil && d.ContextReport.Busy {
		widgets.Empty(c, "正在读取路由历史…")
	}
	if report != nil && len(report.Agents) > 0 {
		list := d.filteredContext(report)
		d.contextProfiles(c, report, list.hasSessions, width)
		d.contextSessions(c, list, width)
	} else if report != nil {
		widgets.Row(c, 98).Gap(18).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(6).Children(func() {
				widgets.Heading(c, "这个时段没有可分析的请求")
				widgets.Label(c, "网关记录提示词构成后，这里会显示各 Agent 的窗口占用。", 14, widgets.Body)
			})
			widgets.Button(c, "查看请求路由", false, func() { d.Host.Visit("02-Requests", "请求路由") })
		})
	}
	if !advice {
		d.tuneView(c)
	}
}

func (d *Inspector) contextProfiles(c *ui.Context, r *ContextReport, hasSessions map[string]bool, width float32) {
	d.contextSections(c, "Agent 画像").Children(func() {
		widgets.Heading(c, "Agent 画像")
		widgets.Label(c, "经 Magpie 的请求", 13, widgets.Body)
	})
	for i := range r.Agents {
		a := &r.Agents[i]
		open := d.ExpandedProfile == a.Agent || len(r.Agents) == 1 && d.ExpandedProfile == "" && !d.hasTuning()
		d.contextProfile(c, a, open, hasSessions[a.Agent], width)
	}
}

// Keep search accessible while scrolling through long prompt timelines.
// Only the local report is filtered as the user types.
func (d *Inspector) ContextToolbar(c *ui.Context) {
	r := d.ContextReport.Data
	if d.Focus.Active() || r == nil || len(r.Sessions) == 0 {
		return
	}
	widgets.Rule(c)
	widgets.Row(c, 46).Gap(6).Children(func() {
		field := widgets.Flex(widgets.SearchField(c, "搜索上下文会话", &d.ContextQuery, "搜索会话、模型或 ID")).Label("搜索上下文会话").Tooltip("查找会话窗口   Ctrl + F")
		if d.FocusContextSearch {
			field.Focus()
			d.FocusContextSearch = false
		}
		field.OnChange(d.resetContextResults).OnSubmit(func() {
			list := d.filteredContext(r)
			if len(list.entries) == 1 && strings.TrimSpace(d.ContextQuery) != "" {
				d.ShowContext(list.entries[0].Target())
				return
			}
			d.ContextJump = "会话窗口"
		})
		if d.ContextQuery != "" {
			widgets.Action(c, "清除上下文搜索", func() { d.ContextQuery = ""; d.resetContextResults(); d.FocusContextSearch = true }).Size(23, 26).Tooltip("清除搜索   Esc").Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body)
			})
		}
		if d.hasTuning() {
			widgets.Action(c, "定位调优建议", func() { d.ContextJump = "调优建议" }).Height(29).PaddingX(6).Children(func() { widgets.Label(c, "调优建议", 13, widgets.Ink) })
		}
		widgets.Action(c, "定位 Agent 画像", func() { d.ContextJump = "Agent 画像" }).Height(29).PaddingX(6).Children(func() { widgets.Label(c, "Agent 画像", 13, widgets.Ink) })
		widgets.Action(c, "查找会话窗口", func() { d.ContextJump = "会话窗口"; d.FocusContextSearch = true }).Height(29).PaddingX(6).Children(func() {
			widgets.Label(c, "会话窗口  "+widgets.Number(len(d.filteredContext(r).entries)), 13, widgets.Ink)
		})
	})
}

func (d *Inspector) resetContextResults() {
	d.ContextLimit = 0
	d.ContextExpanded = ""
	d.ContextJump = "会话窗口"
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

func contextTagText(t ContextTag) string {
	name := widgets.Fallback(tagNames[t.Key], t.Key)
	switch t.Key {
	case "lean", "heavy-start", "mcp-heavy", "fills-fast":
		return name + " " + widgets.ShortNum(int(t.Value))
	case "compacts":
		return name + " " + widgets.Number(int(t.Value)) + " 次"
	case "steady":
		return name
	default:
		return name + " " + widgets.Pct(t.Value)
	}
}

func (d *Inspector) contextProfile(c *ui.Context, a *ContextAgent, open, hasSessions bool, width float32) {
	name := widgets.ContextAgentName(a.Agent)
	var tags []string
	for _, t := range a.Tags {
		tags = append(tags, contextTagText(t))
	}
	sub := widgets.Number(a.Requests) + " 次请求"
	if len(a.Clients) > 0 {
		sub += "   ·   " + strings.Join(a.Clients, " / ")
	}
	filterSessions := func() {
		d.contextAgent = a.Agent
		d.contextModel, d.ContextQuery, d.ContextExpanded = "", "", ""
		d.ContextLimit = 0
		d.ContextJump = "会话窗口"
	}
	ui.Column(c).FillWidth().Border(1, widgets.Line).Radius(8).PaddingX(14).MarginBottom(10).Children(func() {
		widgets.Row(c, 62).Gap(10).Children(func() {
			widgets.Flex(widgets.Action(c, "查看评分 "+name, func() {
				if open {
					d.ExpandedProfile = "-"
				} else {
					d.ExpandedProfile = a.Agent
				}
			})).Height(56).PaddingX(3).Gap(9).Tooltip("查看典型提示词、启动基线、增长和缓存").PopoverMenu(func(m *ui.Menu) {
				if hasSessions && m.Item("只看 "+name+" 的会话窗口").Chosen() {
					filterSessions()
				}
				if m.Item("查看请求").Chosen() {
					period := map[int]usage.Period{1: usage.Today, 7: usage.Week, 30: usage.Month}[d.ContextDays()]
					d.Host.Requests(stats.Query{Period: period, Agent: a.Agent, Source: usage.SourceGateway})
				}
			}).Children(func() {
				if open {
					ui.Icon(c, widgets.DownIcon).Size(16, 16).TextColor(widgets.Body)
				} else {
					widgets.Icon(c, "next", 16, widgets.Body)
				}
				widgets.Label(c, strconv.Itoa(a.Score), 26, widgets.Ink).FontWeight(720).LetterSpacing(-1).Tooltip("综合评分，满分 100")
				widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
					widgets.Label(c, name, 17, widgets.Ink).FontWeight(700)
					widgets.Label(c, sub, 13, widgets.Body).Tooltip(sub)
				})
				if len(tags) > 0 && !open && width >= 720 {
					widgets.Label(c, strings.Join(tags[:min(2, len(tags))], "   ·   "), 13, widgets.Body).Tooltip(strings.Join(tags, "\n")).MaxWidth(183)
				}
			})
			if a.Sessions > 0 && hasSessions {
				widgets.Action(c, "定位会话 "+name, filterSessions).Height(34).PaddingX(4).Tooltip("只看 " + name + " 的会话窗口").Children(func() {
					widgets.Label(c, widgets.Number(a.Sessions)+" 个会话", 14, widgets.Ink)
				})
			}
			if a.LatestID > 0 {
				widgets.Action(c, "最近请求 "+name, func() { d.OpenRoute(stats.Request{Route: a.LatestID, At: a.LatestTime}) }).Height(34).Gap(5).PaddingX(4).Tooltip("查看最近一次请求的路由与上下文").Children(func() {
					widgets.Label(c, "最近请求", 14, widgets.Ink)
					widgets.Icon(c, "next", 14, widgets.Body)
				})
			}
		})
		if len(a.Scores) > 0 {
			widgets.Row(c, 51).PaddingBottom(11).Gap(min(28, max(14, (width-460)/8))).Children(func() {
				for _, s := range a.Scores {
					widgets.Flex(ui.Column(c)).Gap(9).Tooltip(scoreNotes[s.Key]).Children(func() {
						widgets.Row(c, 18).Children(func() {
							widgets.Label(c, widgets.Fallback(scoreNames[s.Key], s.Key), 14, widgets.Body)
							ui.Spacer(c)
							widgets.Label(c, fmt.Sprintf("%.0f / %.0f", s.Points, s.Most), 13, widgets.Ink).FontWeight(620)
						})
						widgets.Meter(c, s.Points/max(1, s.Most), 4)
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
					widgets.Label(c, tag, 14, widgets.Ink).Shrink(0)
				}
			})
		}
		widgets.Rule(c)
		cache := "—"
		if slices.ContainsFunc(a.Scores, func(s ContextScore) bool { return s.Key == "cache" }) {
			cache = usage.HitPct(a.Cache)
		}
		value := func(n int) string {
			if n <= 0 {
				return "—"
			}
			return widgets.ShortNum(n)
		}
		widgets.Row(c, 83).Gap(12).Children(func() {
			for _, v := range []widgets.NamedValue{{Value: widgets.ShortNum(a.Median), Name: "典型提示词"}, {Value: widgets.ShortNum(a.P90), Name: "P90"}, {Value: widgets.ShortNum(a.Baseline), Name: "启动基线"}, {Value: value(a.Growth), Name: "中位增长"}, {Value: cache, Name: "缓存命中"}, {Value: value(a.Window), Name: "窗口"}} {
				widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
					widgets.Label(c, v.Name, 13, widgets.Body).Tooltip(contextFactNotes[v.Name])
					widgets.Label(c, v.Value, 18, widgets.Ink).FontWeight(640).Tooltip(contextFactNotes[v.Name])
				})
			}
		})
		promptShares(c, a.Shares)
		widgets.Row(c, 49).Gap(12).Children(func() {
			models := make([]string, len(a.Models))
			for i, m := range a.Models {
				models[i] = m[strings.LastIndex(m, "/")+1:]
			}
			widgets.Flex(widgets.Label(c, strings.Join(models, "   /   "), 14, widgets.Ink)).Tooltip(strings.Join(a.Models, "\n"))
			facts := fmt.Sprintf("MCP %s   ·   压缩 %d 次   ·   失败 %d / %d", widgets.ShortNum(a.MCP), a.Compacts, a.Errors, a.Calls)
			if a.PeakFill > 0 {
				facts = "峰值 " + widgets.Pct(a.PeakFill) + "   ·   " + facts
			}
			widgets.Label(c, facts, 13, widgets.Body).Tooltip(facts)
		})
	})
}

func (d *Inspector) contextSections(c *ui.Context, title string) ui.Element {
	b := widgets.Row(c, 44).Gap(10)
	if d.ContextJump == title {
		b.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.ContextJump = ""
	}
	return b
}

type contextResults struct {
	report                     *ContextReport
	agent, model, query, order string
	entries                    []*ContextSession
	agents, models             []widgets.NamedValue
	hasSessions                map[string]bool
}

func (d *Inspector) filteredContext(r *ContextReport) *contextResults {
	list := &d.contextList
	if list.report != r {
		*list = contextResults{
			report: r, agents: []widgets.NamedValue{{Value: "", Name: "全部 Agent"}},
			hasSessions: make(map[string]bool),
		}
		for i := range r.Sessions {
			id := r.Sessions[i].Agent
			if id != "" && !list.hasSessions[id] {
				list.agents = append(list.agents, widgets.NamedValue{Value: id, Name: widgets.ContextAgentName(id)})
				list.hasSessions[id] = true
			}
		}
	}
	if !list.hasSessions[d.contextAgent] {
		d.contextAgent = ""
	}
	if list.entries != nil && list.agent == d.contextAgent && list.model == d.contextModel &&
		list.query == d.ContextQuery && list.order == d.contextSort {
		return list
	}
	entries := make([]*ContextSession, 0, len(r.Sessions))
	models := []widgets.NamedValue{{Value: "", Name: "全部模型"}}
	seen := make(map[string]bool)
	for i := range r.Sessions {
		s := &r.Sessions[i]
		if d.contextAgent != "" && s.Agent != d.contextAgent {
			continue
		}
		if s.Model != "" && !seen[s.Model] {
			seen[s.Model] = true
			models = append(models, widgets.NamedValue{Value: s.Model, Name: s.Model})
		}
		entries = append(entries, s)
	}
	if !seen[d.contextModel] {
		d.contextModel = ""
	}
	entries = slices.DeleteFunc(entries, func(s *ContextSession) bool {
		return d.contextModel != "" && d.contextModel != s.Model ||
			!widgets.Matches(d.ContextQuery, s.Title, s.Key, s.Model, widgets.ContextAgentName(s.Agent))
	})
	// The source already has the latest sessions first. Keep that order
	// when two sessions have the same peak or request count.
	switch d.contextSort {
	case "peak":
		slices.SortStableFunc(entries, func(a, b *ContextSession) int { return cmp.Compare(b.Peak, a.Peak) })
	case "requests":
		slices.SortStableFunc(entries, func(a, b *ContextSession) int { return cmp.Compare(b.Requests, a.Requests) })
	case "compact":
		slices.SortStableFunc(entries, func(a, b *ContextSession) int { return cmp.Compare(b.Compacts, a.Compacts) })
	}
	list.agent, list.model, list.query, list.order = d.contextAgent, d.contextModel, d.ContextQuery, d.contextSort
	list.entries, list.models = entries, models
	return list
}

func (d *Inspector) contextSessions(c *ui.Context, list *contextResults, width float32) {
	if len(list.report.Sessions) == 0 {
		return
	}
	entries, models, agents := list.entries, list.models, list.agents
	d.contextSections(c, "会话窗口").Height(48).Children(func() {
		widgets.Heading(c, "会话窗口")
		total := 0
		for _, agent := range list.report.Agents {
			total += agent.Sessions
		}
		count := widgets.Number(len(entries))
		if len(list.report.Sessions) >= 80 && total > len(list.report.Sessions) {
			if len(entries) == len(list.report.Sessions) {
				count = "最近 " + count
			}
			widgets.Label(c, count, 14, widgets.Body).Tooltip("时段内共 " + widgets.Number(total) + " 个会话，筛选限于最近 " + widgets.Number(len(list.report.Sessions)) + " 个")
		} else {
			widgets.Label(c, count, 14, widgets.Body)
		}
		ui.Spacer(c)
		selectAgent := func(v string) { d.contextAgent = v; d.contextModel = ""; d.resetContextResults() }
		if width >= 685 && len(agents) == 3 && utf8.RuneCountInString(agents[1].Name+agents[2].Name) <= 17 {
			ui.Row(c).Gap(3).Children(func() {
				for _, agent := range agents {
					if agent.Value == "" {
						agent.Name = "全部"
					}
					widgets.TabControl(c, "筛选上下文 "+agent.Name, agent.Name, d.contextAgent == agent.Value, func() { selectAgent(agent.Value) })
				}
			})
		} else if len(agents) > 2 {
			widgets.SelectValue(c, "筛选上下文", d.contextAgent, agents, selectAgent).MinWidth(0).Width(113)
		}
		if len(models) > 2 {
			widgets.SelectValue(c, "上下文模型", d.contextModel, models, func(v string) { d.contextModel = v; d.resetContextResults() }).MinWidth(0).Width(min(156, width*.23)).Tooltip(d.contextModel)
		}
		orders := []widgets.NamedValue{{Value: "", Name: "最近请求"}, {Value: "peak", Name: "峰值 Token"}, {Value: "requests", Name: "请求次数"}, {Value: "compact", Name: "压缩次数"}}
		widgets.SelectValue(c, "会话窗口排序", d.contextSort, orders, func(v string) { d.contextSort = v; d.resetContextResults() }).MinWidth(0).Width(108)
	})
	if len(entries) == 0 {
		widgets.Row(c, 70).Gap(14).Children(func() {
			widgets.Label(c, "没有匹配的会话窗口", 14, widgets.Body)
			widgets.Button(c, "清除筛选", false, func() {
				d.ContextQuery, d.contextModel, d.contextAgent = "", "", ""
				d.resetContextResults()
			})
		})
		return
	}
	limit := max(12, d.ContextLimit)
	for _, s := range entries[:min(len(entries), limit)] {
		widgets.Rule(c)
		id := s.Agent + "\x00" + s.Key
		open := d.ContextExpanded == id
		title := widgets.Fallback(s.Title, string([]rune(s.Key)[:min(12, len([]rune(s.Key)))]))
		note := widgets.ContextAgentName(s.Agent)
		if s.Model != "" {
			note += "   ·   " + s.Model[strings.LastIndex(s.Model, "/")+1:]
		}
		requests := widgets.Number(s.Requests) + " 次请求"
		compacts := ""
		if s.Compacts > 0 {
			compacts = "压缩 " + widgets.Number(s.Compacts) + " 次"
		}
		openWindow := func() { d.ShowContext(s.Target()) }
		read := func() { d.Host.OpenConversation(stats.SessionID(s.Agent, s.Key)) }
		viewRequests := func() { d.Host.Requests(stats.Query{Period: usage.All, Session: stats.SessionID(s.Agent, s.Key)}) }
		toggle := func() {
			if open {
				d.ContextExpanded = ""
			} else {
				d.ContextExpanded = id
				d.ContextJump = id
			}
		}
		compact := width < 760
		widgets.Row(c, 76).Gap(8).Children(func() {
			b := widgets.Flex(widgets.Action(c, "展开会话 "+id, toggle)).Height(64).Gap(8).PaddingX(4)
			if open && d.ContextJump == id {
				b.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
				d.ContextJump = ""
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
					d.CopyText(s.Key)
				}
			}).Children(func() {
				if open {
					ui.Icon(c, widgets.DownIcon).Size(16, 16).TextColor(widgets.Body)
				} else {
					widgets.Icon(c, "next", 16, widgets.Body)
				}
				widgets.Flex(ui.Column(c)).Gap(8).Children(func() {
					widgets.Label(c, title, 15, widgets.Ink).FontWeight(650).Tooltip(title)
					widgets.Row(c, 20).Gap(12).Children(func() {
						widgets.Flex(widgets.Label(c, note, 13, widgets.Body)).Tooltip(widgets.ContextAgentName(s.Agent) + "   ·   " + s.Model)
						widgets.Label(c, widgets.SessionLast(s.Last), 13, widgets.Body).Shrink(0).Tooltip(s.Last.Local().Format(time.DateTime))
					})
				})
			})
			d.contextSpark(c, s, id, min(154, max(92, width*.16)))
			peak, caption := PeakPoint(s)
			tip := "最高 " + widgets.Number(s.Peak) + " Token"
			if peak.ID > 0 {
				tip = "查看峰值请求 #" + RouteKey(peak.ID) + "   ·   " + widgets.Number(peak.Tokens) + " Token"
				if s.Requests > len(s.Points) {
					tip += "\n仅计算最近 " + widgets.Number(len(s.Points)) + " 次请求，时段内最高 " + widgets.Number(s.Peak) + " Token"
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
				metrics.Column().Gap(0)
			}
			metrics.Children(func() {
				widgets.Action(c, "查看峰值 "+id, inspectPeak).Width(76).Height(26).Tooltip(tip).Children(func() {
					widgets.Label(c, caption, 15, widgets.Ink).FontWeight(620)
				})
				widgets.Action(c, "窗口请求 "+id, viewRequests).Width(96).PaddingY(2).Tooltip("查看这段会话的请求").Children(func() {
					ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(2).Children(func() {
						widgets.Label(c, requests, 13, widgets.Body)
						if compacts != "" {
							widgets.Label(c, compacts, 13, widgets.Body)
						}
					})
				})
			})
			widgets.Action(c, "阅读会话 "+id, read).Size(34, 36).Tooltip("阅读会话").Children(func() {
				widgets.Icon(c, "Sessions", 17, widgets.Body)
			})
			widgets.Action(c, "会话全部窗口 "+id, openWindow).Size(34, 36).Tooltip("打开完整上下文时间线").Children(func() {
				widgets.Icon(c, "up", 17, widgets.Body)
			})
		})
		if open {
			if s.Latest != nil {
				d.promptWindow(c, s.LatestPrompt(), s)
			} else if len(s.Points) > 0 {
				d.contextTimeline(c, s, s.LatestID)
			} else {
				widgets.LinkRow(c, "查看请求", "最近一次请求没有记录提示词构成", viewRequests)
			}
		}
	}
	if len(entries) > limit {
		widgets.Button(c, "显示更多会话", false, func() { d.ContextLimit = limit + 24 }).MarginBottom(15)
	}
}

// The aggregate session window may be Magpie's default. Prefer real
// per-request windows, especially when a conversation changed models.
func PeakPoint(s *ContextSession) (ContextPoint, string) {
	var peak, largest ContextPoint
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
		return peak, widgets.Pct(ratio)
	}
	if largest.ID > 0 {
		return largest, widgets.ShortNum(largest.Tokens)
	}
	return ContextPoint{}, widgets.ShortNum(s.Peak)
}

func (d *Inspector) ledgerInputs(c *ui.Context, f core.ContextTarget) {
	widgets.Rule(c)
	if f.Route > 0 {
		widgets.Row(c, 62).Children(func() {
			widgets.Label(c, "这次请求没有保存提示词构成", 15, widgets.Body)
			ui.Spacer(c)
			widgets.Button(c, "查看路由", false, func() { d.OpenRoute(stats.Request{Route: f.Route, At: f.At}) })
		})
	} else {
		widgets.Row(c, 52).Children(func() { widgets.Label(c, "最近 30 天未找到这段会话的网关窗口", 15, widgets.Body) })
	}
	if f.Input+f.Read+f.Write > 0 {
		widgets.KeyValue(c, "所选请求的输入", widgets.Number(f.Input)+" Token")
		widgets.KeyValue(c, "缓存读取 / 写入", widgets.Number(f.Read)+"   /   "+widgets.Number(f.Write))
	}
	core.ShowData(d.Host.Reload, c, &d.ContextInputs, func(c *ui.Context, rows *stats.InputPage) {
		if len(rows.Prompts) == 0 {
			return
		}
		widgets.SectionLabel(c, "账本输入记录")
		for _, p := range rows.Prompts {
			widgets.Row(c, 46).Gap(14).Children(func() {
				widgets.Label(c, p.At.Local().Format(time.DateTime), 14, widgets.Body)
				widgets.Flex(widgets.Label(c, p.Model, 14, widgets.Ink)).Tooltip(p.Model)
				widgets.Label(c, "输入 "+widgets.ShortNum(p.Input)+"    读取 "+widgets.ShortNum(p.Read)+"    写入 "+widgets.ShortNum(p.Write), 14, widgets.Body)
			})
			widgets.Rule(c)
		}
		if rows.Offset > 0 || rows.More {
			widgets.Row(c, 55).Gap(12).Children(func() {
				for i, name := range []string{"较新记录", "更早记录"} {
					offset := rows.Offset + (i*2-1)*stats.InputPageSize
					widgets.Button(c, name, false, func() {
						d.ContextInputOffset = offset
						core.DiscardData(&d.ContextInputs)
						d.loadLedgerInputs(f)
						d.DetailScroll.Y = 0
					}).Disabled(offset < 0 || i == 1 && !rows.More)
				}
			})
		}
	})
}
