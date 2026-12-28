package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) updateActivity(f activityFilter) {
	d.activityFilter = f
	d.activityJump = ""
	d.closeTopSession()
	d.closeRecentDetail()
	d.sessionScroll.Y = 0
	d.sessionRows.ScrollTo(0, ui.Start)
	d.loadActivity(false)
}

func (d *desktop) sessionTokens(t sessions.Tokens) int {
	if d.options.WithCache {
		return allSessionTokens(t)
	}
	return t.Input + t.Output
}

func sessionCost(cost float64, unpriced bool) string {
	return estimatedCost(cost, unpriced, "")
}

func formatDuration(sec int64) string {
	h, m := sec/3600, sec%3600/60
	switch {
	case h > 0:
		return fmt.Sprintf("%d 小时 %d 分", h, m)
	case m > 0:
		return fmt.Sprintf("%d 分钟", m)
	default:
		return fmt.Sprintf("%d 秒", sec)
	}
}

func indexProgress(c *ui.Context, fallbackText string) {
	p := sessions.Indexing()
	c.After(300 * time.Millisecond)
	if !p.Indexing || p.Files == 0 {
		row(c, 44).Children(func() { label(c, fallbackText, 14, body) })
		return
	}
	ratio := float32(p.Done) / float32(p.Files)
	if p.Bytes > 0 {
		ratio = float32(p.Read) / float32(p.Bytes)
	}
	row(c, 44).Gap(18).Children(func() {
		label(c, fmt.Sprintf("正在索引会话  %d / %d 个文件", p.Done, p.Files), 14, body)
		flex(ui.Box(c)).Height(4).Background(line).Draw(func(p *ui.Painter, r ui.Rect) {
			r.W *= max(0, min(1, ratio))
			p.Fill(r, ink, 0)
		})
		label(c, fmt.Sprintf("%.0f%%", ratio*100), 14, ink)
	})
}

func (d *desktop) sessions(c *ui.Context, width float32) {
	rule(c)
	x := d.activity.data
	if d.activity.issue != "" {
		linkRow(c, "重新读取", d.activity.issue, func() { d.loadActivity(true) })
	}
	if x == nil {
		if d.activity.busy {
			indexProgress(c, "正在整理本机会话和项目用量…")
		}
		return
	}
	if !d.activity.busy && x.filter != d.activityFilter && d.activity.issue == "" {
		d.activityFilter = x.filter
	}
	if d.recentKey != "" && d.recentSource != x.list {
		discardData(&d.recentWork)
		d.recentSource = x.list
	}
	d.activityFilters(c, x, width)
	if d.activity.busy && x.filter != d.activityFilter {
		indexProgress(c, "正在更新会话统计…")
	}
	if len(x.matching) == 0 && x.overview.Count == 0 && len(x.models) == 0 {
		empty(c, "当前范围内没有匹配的会话")
		row(c, 46).Center().Gap(12).Children(func() {
			f := d.activityFilter
			if f.agent != "" || f.model != "" || f.label != "" || f.place != "" {
				button(c, "清除筛选", false, func() { d.updateActivity(activityFilter{}) })
			}
			if d.sessionDays() != 0 {
				button(c, "查看全部历史", false, func() { d.options.SessionRange = "0"; d.updateActivity(d.activityFilter); d.savePreferences() })
			}
			button(c, "会话读取权限", false, func() { d.visit("Advanced", "会话权限") })
		})
		return
	}
	if d.activityListMode {
		d.sessionList(c, x)
		return
	}
	ui.Scroll(c.Key("会话统计")).FillWidth().MinHeight(0).Grow(1).Basis(0).TrackScroll(&d.sessionScroll).Children(func() {
		ui.Column(c).FillWidth().Shrink(0).PaddingBottom(28).Children(func() { d.sessionStats(c, x) })
	})
}

func (d *desktop) sessionStats(c *ui.Context, x *sessionActivity) {
	d.sessionTotals(c, x)
	if len(x.daily) > 1 {
		rule(c)
		d.sessionChart(c, x)
	} else {
		d.sessionAgentHours(c, x)
	}
	rule(c)
	d.activityLinks(c, x)
	rule(c)
	d.activityAnchor(ui.Row(c).FillWidth(), "项目与模型").Gap(30).AlignItems(ui.Start).Children(func() {
		places := x.places
		if x.allPlaces != nil {
			places = x.allPlaces
		}
		d.sessionRanking(c, "项目", places, x.filter.place, func(f *activityFilter, key string) { f.place = key })
		d.sessionRanking(c, "模型", x.models, x.filter.model, func(f *activityFilter, key string) { f.model = key })
	})
	if x.filter.model == "" && len(x.daily) > 1 {
		d.sessionHours(c, x)
	}
	d.topSessions(c, x)
	d.sessionShape(c, x)
	d.sessionTools(c, x)
	list := d.filteredSessions(x)
	if len(list) > 0 {
		d.recentHead(c, len(list), x.filter.agent)
		for _, s := range list[:min(6, len(list))] {
			rule(c)
			d.sessionRow(c, s)
		}
		if len(list) > 6 {
			button(c, fmt.Sprintf("查看全部 %d 条活动会话", len(list)), false, d.findActivity).MarginTop(14)
		}
	}
}

func (d *desktop) activityLinks(c *ui.Context, x *sessionActivity) {
	row(c, 54).Gap(12).Children(func() {
		ov := &x.overview
		for _, link := range []struct {
			title, label string
			visible      bool
		}{
			{"项目与模型", "项目与模型", len(x.models)+len(x.places) > 0},
			{"活跃时段", "活跃时段", len(x.daily) > 1 && x.filter.model == "" && x.hours != [7][24]int64{}},
			{"用量最高的会话", "高用量会话", len(ov.Top) > 0},
			{"会话分布", "分布", len(ov.Shape) > 0},
			{"工具使用", "工具", ov.Tools.Calls > 0},
			{"技能使用", "技能", ov.Skills.Calls > 0},
		} {
			if link.visible {
				action(c, "前往"+link.title, func() {
					delete(d.activitySections, link.title)
					d.activityJump = link.title
				}).Height(34).PaddingX(6).Tooltip(link.title).Children(func() { label(c, link.label, 14, ink) })
			}
		}
	})
}

func (d *desktop) activityAnchor(head ui.Element, title string) ui.Element {
	if d.activityJump == title {
		head.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.activityJump = ""
	}
	return head
}

func (d *desktop) activityFilters(c *ui.Context, x *sessionActivity, width float32) {
	f := d.activityFilter
	filtered := f.agent != "" || f.model != "" || f.place != "" || f.label != ""
	facets := func() {
		for _, v := range []struct {
			label string
			id    *string
			items []activityGroup
		}{
			{"Agent", &f.agent, x.agents}, {"模型", &f.model, x.models}, {"项目", &f.place, x.places},
		} {
			title := fallback(*v.id, v.label)
			if *v.id != "" {
				for _, opt := range v.items {
					if opt.id == title {
						title = opt.name
						break
					}
				}
			}
			d.picker.field(c, v.label, *v.id, title, false, func() []item {
				groups := d.activityOrder(v.label, v.items)
				opts := make([]item, 0, len(groups))
				for _, g := range groups {
					opts = append(opts, item{g.id, g.name, shortNum(d.sessionTokens(g.Tokens)) + " Token"})
				}
				return opts
			}, func(id string) {
				*v.id = id
				d.updateActivity(f)
			})
		}
		if len(x.list.Labels) > 0 || f.label != "" {
			d.picker.field(c, "标签", f.label, fallback(f.label, "标签"), false, func() []item {
				opts := make([]item, 0, len(x.list.Labels))
				for _, l := range x.list.Labels {
					opts = append(opts, item{l.Name, l.Name, ""})
				}
				return opts
			}, func(id string) {
				f.label = id
				d.updateActivity(f)
			})
		}
		if filtered {
			action(c, "重置会话筛选", func() { d.updateActivity(activityFilter{}) }).Size(26, 34).Tooltip("重置筛选").Children(func() {
				ui.Icon(c, closeIcon).Size(15, 15).TextColor(body)
			})
		}
	}
	searchAndView := func() {
		search := flex(searchField(c, "搜索会话用量", &d.activitySearch, "搜索会话")).Grow(1.8).Label("搜索会话用量")
		search.Tooltip("搜索标题、目录、标签、模型或 ID   Ctrl + F").OnChange(func() {
			d.closeRecentDetail()
			d.activityListMode = true
			d.sessionRows.ScrollTo(0, ui.Start)
		}).OnSubmit(d.findActivity)
		if d.focusActivitySearch {
			search.Focus()
			d.focusActivitySearch = false
		}
		if d.activitySearch != "" {
			action(c, "清除会话搜索", d.clearActivitySearch).Size(26, 34).Tooltip("清除搜索   Esc").Children(func() {
				ui.Icon(c, closeIcon).Size(15, 15).TextColor(body)
			})
		}
		ui.Row(c).Gap(2).Children(func() {
			tabControl(c, "返回统计", "统计", !d.activityListMode, d.leaveActivityList)
			tabControl(c, "会话列表", "最近活动", d.activityListMode, func() {
				if d.activityListMode {
					d.sessionRows.ScrollTo(0, ui.Start)
					return
				}
				d.activityListMode = true
				d.options.SessionList = true
				d.savePreferences()
			})
		})
	}
	// On a small display, give selected values a full row. The search
	// and view controls stay together even with long paths and model ids.
	if width < 635 || filtered && width < 940 {
		row(c, 58).PaddingTop(6).Gap(14).Children(facets)
		row(c, 56).PaddingBottom(10).Gap(14).Children(searchAndView)
		return
	}
	row(c, 74).Gap(12).Children(func() {
		facets()
		searchAndView()
	})
}

func (d *desktop) findActivity() {
	d.activityListMode = true
	d.sessionRows.ScrollTo(0, ui.Start)
	d.focusActivitySearch = true
}

func (d *desktop) clearActivitySearch() {
	d.closeRecentDetail()
	d.activitySearch = ""
	d.sessionRows.ScrollTo(0, ui.Start)
}

func (d *desktop) leaveActivityList() {
	if !d.activityListMode {
		d.sessionScroll.Y = 0
		return
	}
	d.activityListMode = false
	d.focusActivitySearch = false
	if d.options.SessionList {
		d.options.SessionList = false
		d.savePreferences()
	}
}

func (d *desktop) sessionTotals(c *ui.Context, x *sessionActivity) {
	ov, t := x.overview, x.total
	cost, costNote := sessionCost(t.cost, len(x.unpriced) > 0), "按有效单价估算"
	if len(x.unpriced) > 0 {
		costNote = fmt.Sprintf("%d 个模型未计价", len(x.unpriced))
	}
	prompt := t.Input + t.CacheRead + t.CacheWrite
	hit := "写入 " + shortNum(t.CacheWrite)
	if prompt > 0 {
		hit = "命中率 " + usage.HitPct(float64(t.CacheRead)/float64(prompt))
	}
	active, note := formatDuration(t.seconds), fmt.Sprintf("共 %d 个活跃日", x.daysUsed)
	if x.filter.model != "" {
		active, note = "—", "活跃时间未按模型统计"
	}
	tokenNote := "输入 " + shortNum(t.Input) + " · 输出 " + shortNum(t.Output)
	median := "中位 " + shortNum(ov.Median) + " · P90 " + shortNum(ov.P90)
	if d.contentWidth < 645 {
		median = "中位 " + shortNum(ov.Median) + " / P90 " + shortNum(ov.P90)
		if x.filter.model == "" && t.seconds >= 3600 {
			active = fmt.Sprintf("%dh %02dm", t.seconds/3600, t.seconds%3600/60)
		}
	}
	caption := "Token"
	if d.options.WithCache {
		caption = "Token（含缓存）"
	}
	projectNote := number(t.messages) + " 条消息"
	if x.projects > 0 {
		lead := x.lead
		if d.options.WithCache {
			lead = x.leadCached
		}
		projectNote = lead.name
		if total := d.sessionTokens(x.projectTokens); x.projects > 1 && total > 0 {
			projectNote = fmt.Sprintf("%.0f%% · %s", 100*float64(d.sessionTokens(lead.Tokens))/float64(total), lead.name)
		}
	}
	items := []struct{ name, value, note, metric string }{
		{"会话", number(ov.Count), median, "sessions"},
		{caption, shortNum(d.sessionTokens(t.Tokens)), tokenNote, "tokens"},
		{"费用", cost, costNote, "cost"},
		{"缓存读取", shortNum(t.CacheRead), hit, ""},
		{"活跃时间", active, note, "active"},
		{"项目", number(x.projects), projectNote, ""},
	}
	gap := min(18, max(9, (d.contentWidth-480)/9))
	row(c, 108).Gap(gap).Children(func() {
		for i, v := range items[:3] {
			if i > 0 {
				ui.Box(c).Size(1, 64).Background(line)
			}
			box := flex(ui.Column(c.Key(v.name))).Gap(7).PaddingX(3)
			if v.metric == "tokens" {
				box.Cursor(ui.CursorPointer).PopoverMenuButton(d.tokenMenu)
			} else if v.metric == "cost" && len(x.unpriced) > 0 {
				box.Label("会话未计价模型")
				d.pricePicker(c, box, func() map[string]int {
					totals := map[string]int{}
					for _, model := range x.models {
						if !model.unpriced || x.filter.model != "" && model.id != x.filter.model {
							continue
						}
						id := model.id[strings.LastIndex(model.id, "/")+1:]
						totals[id] += d.sessionTokens(model.Tokens)
					}
					return totals
				})
			} else if len(x.daily) > 1 {
				box.Cursor(ui.CursorPointer).OnClick(func() { d.options.SessionMetric = v.metric; d.savePreferences() })
			}
			box.Children(func() {
				row(c, 21).Gap(6).Children(func() {
					label(c, v.name, 14, body)
					if v.metric == "tokens" || v.metric == "cost" && len(x.unpriced) > 0 {
						ui.Icon(c, downIcon).Size(13, 13).TextColor(body)
					}
				})
				label(c, v.value, 27, ink).FontWeight(700).LetterSpacing(-.6).Tooltip(v.value)
				label(c, v.note, 13, body).Tooltip(v.note)
			})
		}
	})
	row(c, 51).Gap(gap).Children(func() {
		for i, v := range items[3:] {
			if i > 0 {
				ui.Box(c).Size(1, 18).Background(line)
			}
			info := flex(ui.Row(c.Key(v.name))).Height(40).Gap(10).PaddingX(3).AlignItems(ui.Center).Tooltip(v.note)
			if v.metric == "active" && x.filter.model == "" && len(x.daily) > 1 {
				info.Cursor(ui.CursorPointer).OnClick(func() { d.options.SessionMetric = "active"; d.savePreferences() })
			} else if v.name == "项目" {
				info.Cursor(ui.CursorPointer).OnClick(func() { d.activityJump = "项目与模型" })
			}
			info.Children(func() {
				label(c, v.name, 14, body).Shrink(0)
				flex(label(c, v.value, 16, ink)).FontWeight(620).Tooltip(v.value + "   ·   " + v.note)
			})
		}
	})
	ui.Box(c).Height(8)
}

func (d *desktop) sessionRanking(c *ui.Context, title string, groups []activityGroup, picked string, set func(*activityFilter, string)) {
	values := d.activityOrder(title, groups)
	flex(ui.Column(c.Key(title))).PaddingBottom(18).Children(func() {
		row(c, 54).Children(func() {
			heading(c, title)
			if title == "项目" && d.activity.data != nil && d.activity.data.allPlaces != nil {
				label(c, "全部设备", 13, body).MarginLeft(8).Tooltip("项目排行包含其他设备的同名仓库，顶部统计只计本机")
			}
			ui.Spacer(c)
			if picked != "" {
				action(c, "清除"+title, func() { f := d.activityFilter; set(&f, ""); d.updateActivity(f) }).Padding(5).Children(func() { label(c, "清除 ×", 13, body) })
			}
		})
		if len(values) == 0 {
			label(c, "暂无"+title+"记录", 14, body)
			return
		}
		peak := max(1, d.sessionTokens(values[0].Tokens))
		count := min(6, len(values))
		if d.showMoreRanks[title] {
			count = len(values)
		}
		visible := values[:count]
		if picked != "" {
			if i := slices.IndexFunc(values, func(g activityGroup) bool { return g.id == picked }); i >= count {
				visible = slices.Clone(visible)
				visible[count-1] = values[i]
			}
		}
		for _, g := range visible {
			id := g.id
			help := id
			if g.perComputer != nil {
				var where []string
				for computer, spent := range g.perComputer {
					where = append(where, fallback(computer, "本机")+"  "+number(d.sessionTokens(spent))+" Token")
				}
				slices.Sort(where)
				help += "\n" + strings.Join(where, "\n")
			}
			button := action(c, "筛选"+title+" "+id, func() {
				if g.away {
					return
				}
				f := d.activityFilter
				value := id
				if picked == id {
					value = ""
				}
				set(&f, value)
				d.updateActivity(f)
			}).FillWidth().Height(55).Tooltip(help)
			if g.away {
				button.Cursor(ui.CursorDefault)
			}
			if picked == id {
				button.Background(shade)
			}
			if title == "模型" {
				button.PopoverMenu(func(m *ui.Menu) {
					if m.Item("设置价格…").Chosen() {
						d.modelPrice(id[strings.LastIndex(id, "/")+1:])
					}
				})
			}
			button.Children(func() {
				ui.Column(c).FillWidth().Gap(7).Children(func() {
					row(c, 21).Gap(8).Children(func() {
						flex(label(c, g.name, 14, ink)).Tooltip(help)
						if g.cost > 0 || g.unpriced {
							cost := sessionCost(g.cost, g.unpriced)
							label(c, cost, 13, body)
						}
						label(c, shortNum(d.sessionTokens(g.Tokens)), 14, ink).Width(62).TextAlign(ui.End)
					})
					meter(c, float64(d.sessionTokens(g.Tokens))/float64(peak), 5)
				})
			})
		}
		if len(values) > 6 {
			say := fmt.Sprintf("查看全部 %d 项", len(values))
			if d.showMoreRanks[title] {
				say = "收起"
			}
			action(c, "展开排行 "+title, func() {
				if d.showMoreRanks == nil {
					d.showMoreRanks = map[string]bool{}
				}
				d.showMoreRanks[title] = !d.showMoreRanks[title]
			}).Height(36).Children(func() { label(c, say, 14, body) })
		}
	})
}

func (d *desktop) filteredSessions(x *sessionActivity) []*localConversation {
	if d.activityShown != x || d.activityNeedle != d.activitySearch {
		d.activityRows = x.conversations(d.activitySearch)
		d.activityNeedle = d.activitySearch
		d.activityShown = x
	}
	return d.activityRows
}

func (d *desktop) sessionList(c *ui.Context, x *sessionActivity) {
	list := d.filteredSessions(x)
	_, height := c.Size()
	d.sessionRows.Key = func(i int) any {
		if i == 0 {
			return "recent"
		}
		return list[i-1].key()
	}
	ui.List(c.Key("活动会话"), &d.sessionRows, len(list)+1, func(i int) {
		if i > 0 {
			rule(c)
			d.sessionRow(c, list[i-1])
			return
		}
		if d.activitySearch == "" && height >= 540 {
			d.sessionAgentHours(c, x)
		}
		d.recentHead(c, len(list), x.filter.agent)
		if len(list) == 0 {
			empty(c, "没有符合搜索条件的会话")
		}
	}).FillWidth().MinHeight(0).Grow(1).Basis(0)
}

func (d *desktop) recentHead(c *ui.Context, count int, agent string) {
	rule(c)
	row(c, 59).Gap(12).Children(func() {
		heading(c, "最近活动")
		label(c, number(count), 14, body)
		ui.Spacer(c)
		button(c, "全部会话", false, func() {
			d.requestedSession = ""
			d.resetBookNavigation()
			d.sessionAgent = agent
			d.visit("Sessions", "")
		})
	})
}

func (d *desktop) sessionRow(c *ui.Context, s *localConversation) {
	whole := s.Conversation()
	model := ""
	if len(whole.Models) > 0 {
		model = whole.Models[0].Model
	}
	sub := []string{fallback(s.Name, s.Agent)}
	if s.Cwd != "" {
		sub = append(sub, placeName(s.Cwd))
	} else if s.Gateway {
		sub = append(sub, "网关会话")
	}
	if model != "" {
		sub = append(sub, model)
	}
	if whole.Subagents > 0 {
		sub = append(sub, fmt.Sprintf("%d 个子 Agent", whole.Subagents))
	}
	sub = append(sub, s.Labels...)
	id := s.hash()
	key := s.key()
	expanded := d.recentKey == key
	open := func() { d.openActivityConversation(s) }
	menu := func(m *ui.Menu) {
		if m.Item("阅读会话").Chosen() {
			open()
		}
		if m.Item("查看请求").Chosen() {
			d.sessionRequests(s)
		}
		if m.Item("上下文").Chosen() {
			d.openSessionContext(s)
		}
		m.Separator()
		d.conversationMenu(m, s.Session, s.Labels)
	}
	row(c, 82).Gap(9).Children(func() {
		flex(action(c, "阅读 "+id, open)).Height(66).Gap(10).PopoverMenu(menu).Children(func() {
			flex(ui.Column(c)).Gap(6).Children(func() {
				title := sessionName(s.Session)
				if s.Gateway && s.Title == "" && s.Nickname == "" {
					title = "未记录提示词的网关会话"
				}
				label(c, title, 15, ink).FontWeight(640).Tooltip(title + "\n点击阅读会话")
				label(c, strings.Join(sub, " · "), 13, body).Tooltip(strings.Join(sub, " · ") + "\n" + s.Cwd)
			})
		})
		expense := action(c, "展开会话用量 "+id, func() {
			d.closeRecentDetail()
			if !expanded {
				d.recentKey = key
				d.recentSource = d.activity.data.list
				if d.activityListMode {
					index := slices.Index(d.activityRows, s)
					if index >= 0 {
						d.sessionRows.ScrollTo(index+1, ui.Start)
					}
				}
			}
		}).Height(62).Gap(10).PaddingX(4).Tooltip("整段会话用量，点击查看输入、输出、缓存和工具调用")
		expense.Children(func() {
			ui.Column(c).Width(114).Gap(5).AlignItems(ui.End).Children(func() {
				label(c, shortNum(d.sessionTokens(whole.Tokens))+" Token", 14, ink).FontWeight(570)
				label(c, sessionLast(s.Last), 13, body).Tooltip(s.Last.Local().Format(time.DateTime))
			})
			cost := sessionCost(whole.Cost, whole.Unpriced > 0)
			label(c, cost, 14, ink).Width(68).TextAlign(ui.End).Tooltip(cost)
			if expanded {
				ui.Icon(c, downIcon).Size(14, 14).TextColor(body)
			} else {
				icon(c, "next", 14, body)
			}
		})
		if s.Resume != "" && !s.Gateway {
			action(c, "复制续聊命令 "+id, func() { d.copyText(s.Resume) }).Size(28, 32).Tooltip("复制续聊命令   " + s.Resume).Children(func() { icon(c, "copy", 16, body) })
		}
		action(c, "会话请求 "+id, func() { d.sessionRequests(s) }).Height(34).PaddingX(6).Tooltip("查看整段会话的请求").Children(func() { label(c, "请求", 14, ink) })
		action(c, "会话上下文 "+id, func() { d.openSessionContext(s) }).Height(34).PaddingX(6).Tooltip("查看该会话的上下文窗口").Children(func() { label(c, "上下文", 14, ink) })
		moreMenu(c, "会话操作 "+id, menu)
	})
	if expanded {
		ui.Column(c.Key("活动用量 "+id)).FillWidth().Background(soft).Padding(12, 20).Children(func() {
			row(c, 46).Gap(9).Children(func() {
				button(c, "阅读会话", true, open)
				button(c, "复制会话 ID", false, func() { d.copyText(s.ID) }).Tooltip(s.ID)
				ui.Spacer(c)
				d.resumeButton(c, s.Session, false)
			})
			d.sessionUsageDetails(c, s, 0, &d.recentWork)
		})
	}
}

func (d *desktop) closeRecentDetail() {
	d.recentKey = ""
	d.recentSource = nil
	discardData(&d.recentWork)
}

func (d *desktop) sessionRequests(s *localConversation) {
	d.requests(stats.Query{Period: usage.All, Session: s.hash()})
}
