package history

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Browser) UpdateActivity(f sessionstats.ActivityFilter) {
	d.ActivityFilter = f
	d.ActivityJump = ""
	d.CloseTopSession()
	d.CloseRecentDetail()
	d.SessionScroll.Y = 0
	d.SessionRows.ScrollTo(0, ui.Start)
	d.LoadActivity(false)
}

func (d *Browser) sessionTokens(t sessions.Tokens) int {
	return tokenCount(t, d.Options.WithCache)
}

func tokenCount(t sessions.Tokens, withCache bool) int {
	if withCache {
		return sessionstats.AllSessionTokens(t)
	}
	return t.Input + t.Output
}

func IndexProgress(c *ui.Context, fallbackText string) {
	p := sessions.Indexing()
	c.After(300 * time.Millisecond)
	if !p.Indexing || p.Files == 0 {
		widgets.Row(c, 44).Children(func() { widgets.Label(c, fallbackText, 14, widgets.Body) })
		return
	}
	ratio := float32(p.Done) / float32(p.Files)
	if p.Bytes > 0 {
		ratio = float32(p.Read) / float32(p.Bytes)
	}
	widgets.Row(c, 44).Gap(18).Children(func() {
		widgets.Label(c, fmt.Sprintf("正在索引会话  %d / %d 个文件", p.Done, p.Files), 14, widgets.Body)
		widgets.Flex(ui.Box(c)).Height(4).Background(widgets.Line).Draw(func(p *ui.Painter, r ui.Rect) {
			r.W *= max(0, min(1, ratio))
			p.Fill(r, widgets.Ink, 0)
		})
		widgets.Label(c, fmt.Sprintf("%.0f%%", ratio*100), 14, widgets.Ink)
	})
}

func (d *Browser) Sessions(c *ui.Context, width float32) {
	widgets.Rule(c)
	x := d.Activity.Data
	if d.Activity.Issue != "" {
		widgets.LinkRow(c, "重新读取", d.Activity.Issue, func() { d.LoadActivity(true) })
	}
	if x == nil {
		if d.Activity.Busy {
			IndexProgress(c, "正在整理本机会话和项目用量…")
		}
		return
	}
	if !d.Activity.Busy && x.Filter != d.ActivityFilter && d.Activity.Issue == "" {
		d.ActivityFilter = x.Filter
	}
	if d.RecentKey != "" && d.RecentSource != x.List {
		core.DiscardData(&d.RecentWork)
		d.RecentSource = x.List
	}
	d.activityFilters(c, x, width)
	if d.Activity.Busy && x.Filter != d.ActivityFilter {
		IndexProgress(c, "正在更新会话统计…")
	}
	if len(x.Matching) == 0 && x.Overview.Count == 0 && len(x.Models) == 0 {
		widgets.EmptyScene(c, widgets.TrainSeats, "当前范围内没有匹配的会话")
		widgets.Row(c, 46).Center().Gap(12).Children(func() {
			f := d.ActivityFilter
			if f.Agent != "" || f.Model != "" || f.Label != "" || f.Place != "" {
				widgets.Button(c, "清除筛选", false, func() { d.UpdateActivity(sessionstats.ActivityFilter{}) })
			}
			if d.SessionDays() != 0 {
				widgets.Button(c, "查看全部历史", false, func() { d.Options.SessionRange = "0"; d.UpdateActivity(d.ActivityFilter); d.Host.SavePreferences() })
			}
			widgets.Button(c, "会话读取权限", false, func() { d.Host.Visit("Advanced", "会话权限") })
		})
		return
	}
	if d.ActivityListMode {
		d.sessionList(c, x)
		return
	}
	widgets.Scroll(c.Key("会话统计")).TrackScroll(&d.SessionScroll).Children(func() {
		ui.Column(c).FillWidth().Shrink(0).PaddingBottom(28).Children(func() { d.sessionStats(c, x) })
	})
}

func (d *Browser) sessionStats(c *ui.Context, x *sessionstats.SessionActivity) {
	d.sessionTotals(c, x)
	if len(x.Daily) > 1 {
		widgets.Rule(c)
		d.sessionChart(c, x)
	} else {
		d.sessionAgentHours(c, x)
	}
	widgets.Rule(c)
	d.activityLinks(c, x)
	widgets.Rule(c)
	d.activityAnchor(ui.Row(c).FillWidth(), "项目与模型").Gap(30).AlignItems(ui.Start).Children(func() {
		places := x.Places
		if x.AllPlaces != nil {
			places = x.AllPlaces
		}
		d.sessionRanking(c, "项目", places, x.Filter.Place, func(f *sessionstats.ActivityFilter, key string) { f.Place = key })
		d.sessionRanking(c, "模型", x.Models, x.Filter.Model, func(f *sessionstats.ActivityFilter, key string) { f.Model = key })
	})
	if x.Filter.Model == "" && len(x.Daily) > 1 {
		d.sessionHours(c, x)
	}
	d.topSessions(c, x)
	d.sessionShape(c, x)
	d.sessionTools(c, x)
	list := d.filteredSessions(x)
	if len(list) > 0 {
		d.recentHead(c, len(list), x.Filter.Agent)
		for _, s := range list[:min(6, len(list))] {
			widgets.Rule(c)
			d.sessionRow(c, s)
		}
		if len(list) > 6 {
			widgets.Button(c, i18n.F("查看全部 %d 条活动会话", len(list)), false, d.FindActivity).MarginTop(14)
		}
	}
}

func (d *Browser) activityLinks(c *ui.Context, x *sessionstats.SessionActivity) {
	ui.Row(c).Wrap().FillWidth().Shrink(0).PaddingY(10).GapX(12).GapY(3).Children(func() {
		ov := &x.Overview
		for _, link := range []struct {
			title, label string
			visible      bool
		}{
			{"项目与模型", "项目与模型", len(x.Models)+len(x.Places) > 0},
			{"活跃时段", "活跃时段", len(x.Daily) > 1 && x.Filter.Model == "" && x.Hours != [7][24]int64{}},
			{"用量最高的会话", "高用量会话", len(ov.Top) > 0},
			{"会话分布", "分布", len(ov.Shape) > 0},
			{"工具使用", "工具", ov.Tools.Calls > 0},
			{"技能使用", "技能", ov.Skills.Calls > 0},
		} {
			if link.visible {
				widgets.Tip(c, widgets.Action(c, "前往"+link.title, func() {
					delete(d.activitySections, link.title)
					d.ActivityJump = link.title
				}).Height(34).PaddingX(6), link.title).Children(func() { widgets.Label(c, link.label, 14, widgets.Ink) })
			}
		}
	})
}

func (d *Browser) activityAnchor(head ui.Element, title string) ui.Element {
	if d.ActivityJump == title {
		head.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.ActivityJump = ""
	}
	return head
}

func (d *Browser) activityFilters(c *ui.Context, x *sessionstats.SessionActivity, width float32) {
	f := d.ActivityFilter
	filtered := f.Agent != "" || f.Model != "" || f.Place != "" || f.Label != ""
	facets := func() {
		for _, v := range []struct {
			label string
			id    *string
			items []sessionstats.ActivityGroup
		}{
			{"Agent", &f.Agent, x.Agents}, {"模型", &f.Model, x.Models}, {"项目", &f.Place, x.Places},
		} {
			title := widgets.Fallback(*v.id, v.label)
			if *v.id != "" {
				for _, opt := range v.items {
					if opt.ID == title {
						title = opt.Name
						break
					}
				}
			}
			d.Picker.Field(c, v.label, *v.id, title, false, func() []widgets.Item {
				groups := d.activityOrder(v.label, v.items)
				opts := make([]widgets.Item, 0, len(groups))
				for _, g := range groups {
					opts = append(opts, widgets.Item{ID: g.ID, Name: g.Name, Note: widgets.ShortNum(d.sessionTokens(g.Tokens)) + " Token"})
				}
				return opts
			}, func(id string) {
				*v.id = id
				d.UpdateActivity(f)
			})
		}
		if len(x.List.Labels) > 0 || f.Label != "" {
			d.Picker.Field(c, "标签", f.Label, widgets.Fallback(f.Label, "标签"), false, func() []widgets.Item {
				opts := make([]widgets.Item, 0, len(x.List.Labels))
				for _, l := range x.List.Labels {
					opts = append(opts, widgets.Item{ID: l.Name, Name: l.Name, Note: ""})
				}
				return opts
			}, func(id string) {
				f.Label = id
				d.UpdateActivity(f)
			})
		}
		if filtered {
			widgets.Tip(c, widgets.Action(c, "重置会话筛选", func() { d.UpdateActivity(sessionstats.ActivityFilter{}) }).Size(26, 34), "重置筛选").Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(15, 15).TextColor(widgets.Body)
			})
		}
	}
	searchAndView := func() {
		search := widgets.Flex(widgets.SearchField(c, "搜索会话用量", &d.ActivitySearch, "搜索会话")).Grow(1.8).Label(i18n.T("搜索会话用量"))
		tip := i18n.T("搜索标题、目录、标签、模型或 ID   Ctrl + F")
		if !d.DisabledPages.Sessions {
			tip += "\n" + i18n.T("只有一条结果时按 Enter 阅读")
		}
		widgets.Tip(c, search, tip).OnChange(func() {
			d.CloseRecentDetail()
			d.ActivityListMode = true
			d.SessionRows.ScrollTo(0, ui.Start)
		}).OnSubmit(func() {
			if rows := d.filteredSessions(x); !d.DisabledPages.Sessions && len(rows) == 1 && strings.TrimSpace(d.ActivitySearch) != "" && !d.Activity.Busy {
				d.OpenActivityConversation(rows[0])
				return
			}
			d.FindActivity()
		})
		if d.focusActivitySearch {
			search.Focus()
			d.focusActivitySearch = false
		}
		if d.ActivitySearch != "" {
			widgets.Tip(c, widgets.Action(c, "清除会话搜索", d.ClearActivitySearch).Size(26, 34), "清除搜索   Esc").Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(15, 15).TextColor(widgets.Body)
			})
		}
		ui.Row(c).Gap(2).Children(func() {
			widgets.TabControl(c, "返回统计", "统计", !d.ActivityListMode, d.LeaveActivityList)
			widgets.TabControl(c, "会话列表", "最近活动", d.ActivityListMode, func() {
				if d.ActivityListMode {
					d.SessionRows.ScrollTo(0, ui.Start)
					return
				}
				d.ActivityListMode = true
				d.Options.SessionList = true
				d.Host.SavePreferences()
			})
		})
	}
	// On a small display, give selected values a full row. The search
	// and view controls stay together even with long paths and model ids.
	n := 3
	if len(x.List.Labels) > 0 || f.Label != "" {
		n++
	}
	// All facets have the same flex weight, so the longest prompt needs
	// to fit in each cell. The search field takes 1.8 of those cells.
	cell := float32(86)
	for _, key := range []string{"Agent", "模型", "项目", "标签"}[:n] {
		w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(key), Font: c.Theme().Font, Size: 13})
		cell = max(cell, w+35)
	}
	room := width - cell*(float32(n)+1.8) - float32(n+1)*6
	if filtered {
		room -= 32
	}
	if d.ActivitySearch != "" {
		room -= 32
	}
	if filtered && width < 770 || !widgets.FitsChoices(c, widgets.Values([]string{"统计", "最近活动"}), room) {
		widgets.Row(c, 41).PaddingTop(5).Gap(7).Children(facets)
		widgets.Row(c, 44).PaddingBottom(6).Gap(7).Children(searchAndView)
		return
	}
	widgets.Row(c, 48).Gap(6).Children(func() {
		facets()
		searchAndView()
	})
}

func (d *Browser) FindActivity() {
	d.ActivityListMode = true
	d.SessionRows.ScrollTo(0, ui.Start)
	d.focusActivitySearch = true
}

func (d *Browser) ClearActivitySearch() {
	d.CloseRecentDetail()
	d.ActivitySearch = ""
	d.SessionRows.ScrollTo(0, ui.Start)
}

func (d *Browser) LeaveActivityList() {
	if !d.ActivityListMode {
		d.SessionScroll.Y = 0
		return
	}
	d.ActivityListMode = false
	d.focusActivitySearch = false
	if d.Options.SessionList {
		d.Options.SessionList = false
		d.Host.SavePreferences()
	}
}

func (d *Browser) sessionTotals(c *ui.Context, x *sessionstats.SessionActivity) {
	ov, t := x.Overview, x.Total
	cost, costNote := widgets.SessionCost(t.Cost, len(x.Unpriced) > 0), "按有效单价估算"
	if len(x.Unpriced) > 0 {
		costNote = fmt.Sprintf("%d 个模型未计价", len(x.Unpriced))
	}
	prompt := t.Input + t.CacheRead + t.CacheWrite
	hit := "写入 " + widgets.ShortNum(t.CacheWrite)
	if prompt > 0 {
		hit = "命中率 " + usage.HitPct(float64(t.CacheRead)/float64(prompt))
	}
	active, note := widgets.FormatDuration(t.Seconds), fmt.Sprintf("共 %d 个活跃日", x.DaysUsed)
	if x.Filter.Model != "" {
		active, note = "—", "活跃时间未按模型统计"
	}
	tokenNote := i18n.F("输入 %s，输出 %s", widgets.ShortNum(t.Input), widgets.ShortNum(t.Output))
	median := "中位 " + widgets.ShortNum(ov.Median) + "，P90 " + widgets.ShortNum(ov.P90)
	if d.ContentWidth < 645 {
		median = i18n.F("中位 %s / P90 %s", widgets.ShortNum(ov.Median), widgets.ShortNum(ov.P90))
		if x.Filter.Model == "" && t.Seconds >= 3600 {
			active = fmt.Sprintf("%dh %02dm", t.Seconds/3600, t.Seconds%3600/60)
		}
	}
	caption := "Token"
	if d.Options.WithCache {
		caption = "Token（含缓存）"
	}
	projectNote := widgets.Number(t.Messages) + " 条消息"
	if x.Projects > 0 {
		lead := x.Lead
		if d.Options.WithCache {
			lead = x.LeadCached
		}
		projectNote = lead.Name
		if total := d.sessionTokens(x.ProjectTokens); x.Projects > 1 && total > 0 {
			projectNote = fmt.Sprintf("%.0f%%，%s", 100*float64(d.sessionTokens(lead.Tokens))/float64(total), lead.Name)
		}
	}
	items := []struct{ name, value, note, metric string }{
		{"会话", widgets.Number(ov.Count), median, "sessions"},
		{caption, widgets.ShortNum(d.sessionTokens(t.Tokens)), tokenNote, "tokens"},
		{"费用", cost, costNote, "cost"},
		{"缓存读取", widgets.ShortNum(t.CacheRead), hit, ""},
		{"活跃时间", active, note, "active"},
		{"项目", widgets.Number(x.Projects), projectNote, ""},
	}
	gap := min(18, max(9, (d.ContentWidth-480)/9))
	widgets.Row(c, 92).Gap(gap).Children(func() {
		for i, v := range items[:3] {
			if i > 0 {
				ui.Box(c).Size(1, 64).Background(widgets.Line)
			}
			box := widgets.Flex(ui.Column(c.Key(v.name))).Gap(7).PaddingX(3)
			if v.metric == "tokens" {
				box.Cursor(ui.CursorPointer).PopoverMenuButton(d.Host.TokenMenu)
			} else if v.metric == "cost" && len(x.Unpriced) > 0 {
				box.Label(i18n.T("会话未计价模型"))
				d.Host.PricePicker(c, box, func() map[string]int {
					totals := map[string]int{}
					for _, model := range x.Models {
						if !model.Unpriced || x.Filter.Model != "" && model.ID != x.Filter.Model {
							continue
						}
						id := model.ID[strings.LastIndex(model.ID, "/")+1:]
						totals[id] += d.sessionTokens(model.Tokens)
					}
					return totals
				})
			} else if len(x.Daily) > 1 {
				box.Cursor(ui.CursorPointer).OnClick(func() { d.Options.SessionMetric = v.metric; d.Host.SavePreferences() })
			}
			box.Children(func() {
				widgets.Row(c, 21).Gap(6).Children(func() {
					widgets.Label(c, v.name, 14, widgets.Body)
					if v.metric == "tokens" || v.metric == "cost" && len(x.Unpriced) > 0 {
						ui.Icon(c, widgets.DownIcon).Size(13, 13).TextColor(widgets.Body)
					}
				})
				widgets.Tip(c, widgets.Label(c, v.value, 23, widgets.Ink).FontWeight(700).LetterSpacing(-.6), v.value)
				fontSize := float32(13)
				if d.ContentWidth < 645 {
					fontSize = 12
				}
				widgets.Tip(c, widgets.Label(c, v.note, fontSize, widgets.Body), v.note)
			})
		}
	})
	widgets.Row(c, 40).Gap(gap).Children(func() {
		for i, v := range items[3:] {
			if i > 0 {
				ui.Box(c).Size(1, 18).Background(widgets.Line)
			}
			info := widgets.Tip(c, widgets.Flex(ui.Row(c.Key(v.name))).Height(40).Gap(6).PaddingX(3).AlignItems(ui.Center), v.note)
			if v.metric == "active" && x.Filter.Model == "" && len(x.Daily) > 1 {
				info.Cursor(ui.CursorPointer).OnClick(func() { d.Options.SessionMetric = "active"; d.Host.SavePreferences() })
			} else if v.name == "项目" {
				info.Cursor(ui.CursorPointer).OnClick(func() { d.ActivityJump = "项目与模型" })
			}
			info.Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, v.name, 13, widgets.Body)), v.name)
				widgets.Tip(c, widgets.Label(c, v.value, 16, widgets.Ink).FontWeight(620).Shrink(0), v.value+"  "+v.note)
			})
		}
	})
	ui.Box(c).Height(8)
}

func (d *Browser) sessionRanking(c *ui.Context, title string, groups []sessionstats.ActivityGroup, picked string, set func(*sessionstats.ActivityFilter, string)) {
	values := d.activityOrder(title, groups)
	widgets.Flex(ui.Column(c.Key(title))).PaddingBottom(18).Children(func() {
		widgets.Row(c, 54).Children(func() {
			widgets.Heading(c, title)
			if title == "项目" && d.Activity.Data != nil && d.Activity.Data.AllPlaces != nil {
				widgets.Tip(c, widgets.Label(c, "全部设备", 13, widgets.Body).MarginLeft(8), "项目排行包含其他设备的同名仓库，顶部统计只计本机")
			}
			ui.Spacer(c)
			if picked != "" {
				widgets.Action(c, "清除"+title, func() { f := d.ActivityFilter; set(&f, ""); d.UpdateActivity(f) }).Padding(5).Children(func() { widgets.Label(c, "清除 ×", 13, widgets.Body) })
			}
		})
		if len(values) == 0 {
			widgets.Label(c, "暂无"+title+"记录", 14, widgets.Body)
			return
		}
		peak := max(1, d.sessionTokens(values[0].Tokens))
		count := min(6, len(values))
		if d.showMoreRanks[title] {
			count = len(values)
		}
		visible := values[:count]
		if picked != "" {
			if i := slices.IndexFunc(values, func(g sessionstats.ActivityGroup) bool { return g.ID == picked }); i >= count {
				visible = slices.Clone(visible)
				visible[count-1] = values[i]
			}
		}
		for _, g := range visible {
			id := g.ID
			help := id
			if g.PerComputer != nil {
				var where []string
				for computer, spent := range g.PerComputer {
					where = append(where, widgets.Fallback(computer, "本机")+"  "+widgets.Number(d.sessionTokens(spent))+" Token")
				}
				slices.Sort(where)
				help += "\n" + strings.Join(where, "\n")
			}
			label := i18n.F("筛选项目 %s", id)
			if title == "模型" {
				label = i18n.F("筛选模型 %s", id)
			}
			button := widgets.RawTip(c, widgets.Action(c, label, func() {
				if g.Away {
					return
				}
				f := d.ActivityFilter
				value := id
				if picked == id {
					value = ""
				}
				set(&f, value)
				d.UpdateActivity(f)
			}).FillWidth().Height(55), help)
			if g.Away {
				button.Cursor(ui.CursorDefault)
			}
			if picked == id {
				button.Background(widgets.Shade)
			}
			if title == "模型" {
				button.PopoverMenu(func(m *ui.Menu) {
					if m.Item(i18n.T("设置价格…")).Chosen() {
						d.Host.ModelPrice(id[strings.LastIndex(id, "/")+1:])
					}
				})
			}
			button.Children(func() {
				ui.Column(c).FillWidth().Gap(7).Children(func() {
					widgets.Row(c, 21).Gap(8).Children(func() {
						widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, g.Name, 14, widgets.Ink)), help)
						if g.Cost > 0 || g.Unpriced {
							cost := widgets.SessionCost(g.Cost, g.Unpriced)
							widgets.Label(c, cost, 13, widgets.Body)
						}
						widgets.Label(c, widgets.ShortNum(d.sessionTokens(g.Tokens)), 14, widgets.Ink).Width(62).TextAlign(ui.End)
					})
					widgets.Meter(c, float64(d.sessionTokens(g.Tokens))/float64(peak), 5)
				})
			})
		}
		if len(values) > 6 {
			say := fmt.Sprintf("查看全部 %d 项", len(values))
			if d.showMoreRanks[title] {
				say = "收起"
			}
			widgets.Action(c, "展开排行 "+title, func() {
				if d.showMoreRanks == nil {
					d.showMoreRanks = map[string]bool{}
				}
				d.showMoreRanks[title] = !d.showMoreRanks[title]
			}).Height(36).Children(func() { widgets.Label(c, say, 14, widgets.Body) })
		}
	})
}

func (d *Browser) filteredSessions(x *sessionstats.SessionActivity) []*sessionstats.LocalConversation {
	if d.activityShown != x || d.activityNeedle != d.ActivitySearch {
		d.ActivityRows = visibleConversations(x, d.ActivitySearch)
		d.activityNeedle = d.ActivitySearch
		d.activityShown = x
	}
	return d.ActivityRows
}

func (d *Browser) sessionList(c *ui.Context, x *sessionstats.SessionActivity) {
	list := d.filteredSessions(x)
	d.SessionRows.Key = func(i int) any {
		if i == 0 {
			return "recent"
		}
		return list[i-1].Key()
	}
	widgets.List(c.Key("活动会话"), &d.SessionRows, len(list)+1, func(i int) {
		if i > 0 {
			widgets.Rule(c)
			d.sessionRow(c, list[i-1])
			return
		}
		d.recentHead(c, len(list), x.Filter.Agent)
		if d.showActivityHours && d.ActivitySearch == "" {
			d.sessionAgentHours(c, x)
		}
		if len(list) == 0 {
			widgets.EmptyScene(c, widgets.WindblownPages, "没有符合搜索条件的会话")
		}
	})
}

func (d *Browser) recentHead(c *ui.Context, count int, agent string) {
	widgets.Rule(c)
	widgets.Row(c, 42).Gap(9).Children(func() {
		widgets.Heading(c, "最近活动")
		widgets.Label(c, widgets.Number(count), 14, widgets.Body)
		ui.Spacer(c)
		if d.ActivityListMode && d.ActivitySearch == "" && len(d.Activity.Data.AgentHours) > 0 {
			widgets.Segment(c, "切换活跃时段", "活跃时段", d.showActivityHours, func() { d.showActivityHours = !d.showActivityHours })
		}
		if d.DisabledPages.Sessions {
			return
		}
		widgets.Button(c, "全部会话", false, func() {
			d.RequestedSession = ""
			d.ResetBookNavigation()
			d.SessionAgent = agent
			d.Host.Visit("Sessions", "")
		})
	})
}

func (d *Browser) sessionRow(c *ui.Context, s *sessionstats.LocalConversation) {
	whole := s.Conversation()
	model := ""
	if len(whole.Models) > 0 {
		model = whole.Models[0].Model
	}
	sub := []string{widgets.Fallback(s.Name, s.Agent)}
	if s.Cwd != "" {
		sub = append(sub, sessionstats.PlaceName(s.Cwd))
	} else if s.Gateway {
		sub = append(sub, i18n.T("网关会话"))
	}
	if model != "" {
		sub = append(sub, model)
	}
	if whole.Subagents > 0 {
		sub = append(sub, i18n.F("%d 个子 Agent", whole.Subagents))
	}
	sub = append(sub, s.Labels...)
	id := s.Hash()
	key := s.Key()
	expanded := d.RecentKey == key
	open := func() { d.OpenActivityConversation(s) }
	action, hint := "阅读 ", "点击阅读会话"
	if d.DisabledPages.Sessions {
		open = func() { d.Host.OpenSessionContext(s) }
		action, hint = "查看上下文 ", "点击查看上下文"
	}
	menu := func(m *ui.Menu) {
		if !d.DisabledPages.Sessions && m.Item(i18n.T("阅读会话")).Chosen() {
			open()
		}
		if m.Item(i18n.T("查看请求")).Chosen() {
			d.sessionRequests(s)
		}
		if m.Item(i18n.T("上下文")).Chosen() {
			d.Host.OpenSessionContext(s)
		}
		if !d.DisabledPages.Sessions {
			m.Separator()
			d.conversationMenu(m, s.Session, s.Labels)
		}
	}
	widgets.Row(c, 60).Gap(5).Children(func() {
		widgets.Flex(widgets.TextAction(c, action+id, open)).Height(56).Gap(7).PopoverMenu(menu).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(6).Children(func() {
				title := widgets.SessionName(s.Session)
				if s.Gateway && s.Title == "" && s.Nickname == "" {
					title = i18n.T("未记录提示词的网关会话")
				}
				summary := strings.Join(sub, i18n.T("，"))
				widgets.RawTip(c, widgets.RawLabel(c, title, 14, widgets.Ink).FontWeight(640), title+"\n"+i18n.T(hint))
				widgets.RawTip(c, widgets.RawLabel(c, summary, 13, widgets.Body), summary+"\n"+s.Cwd)
			})
		})
		expense := widgets.Tip(c, widgets.Action(c, "展开会话用量 "+id, func() {
			d.CloseRecentDetail()
			if !expanded {
				d.RecentKey = key
				d.RecentSource = d.Activity.Data.List
				if d.ActivityListMode {
					index := slices.Index(d.ActivityRows, s)
					if index >= 0 {
						d.SessionRows.ScrollTo(index+1, ui.Start)
					}
				}
			}
		}).Height(54).Gap(6).PaddingX(3), "整段会话用量，点击查看输入、输出、缓存和工具调用")
		expense.Children(func() {
			ui.Column(c).Width(110).Gap(5).AlignItems(ui.End).Children(func() {
				widgets.Label(c, widgets.ShortNum(d.sessionTokens(whole.Tokens))+" Token", 13, widgets.Ink).FontWeight(570)
				widgets.Tip(c, widgets.Label(c, widgets.SessionLast(s.Last), 13, widgets.Body), s.Last.Local().Format(time.DateTime))
			})
			cost := widgets.SessionCost(whole.Cost, whole.Unpriced > 0)
			widgets.Tip(c, widgets.Label(c, cost, 13, widgets.Ink).Width(60).TextAlign(ui.End), cost)
			if expanded {
				ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 14, widgets.Body)
			}
		})
		if s.Resume != "" && !s.Gateway {
			widgets.Tip(c, widgets.Action(c, "复制续聊命令 "+id, func() { d.CopyText(s.Resume) }).Size(28, 32), "复制续聊命令   "+s.Resume).Children(func() { widgets.Icon(c, "copy", 16, widgets.Body) })
		}
		widgets.Tip(c, widgets.Action(c, "会话请求 "+id, func() { d.sessionRequests(s) }).Height(34).PaddingX(6), "查看整段会话的请求").Children(func() { widgets.Label(c, "请求", 14, widgets.Ink) })
		widgets.Tip(c, widgets.Action(c, "会话上下文 "+id, func() { d.Host.OpenSessionContext(s) }).Height(34).PaddingX(6), "查看该会话的上下文窗口").Children(func() { widgets.Label(c, "上下文", 14, widgets.Ink) })
		widgets.MoreMenu(c, "会话操作 "+id, menu)
	})
	if expanded {
		ui.Column(c.Key("活动用量 "+id)).FillWidth().Background(widgets.Soft).Padding(12, 20).Children(func() {
			widgets.Row(c, 46).Gap(9).Children(func() {
				if !d.DisabledPages.Sessions {
					widgets.Button(c, "阅读会话", true, open)
				}
				widgets.Tip(c, widgets.Button(c, "复制会话 ID", false, func() { d.CopyText(s.ID) }), s.ID)
				ui.Spacer(c)
				d.resumeButton(c, s.Session, false)
			})
			d.sessionUsageDetails(c, s, 0, &d.RecentWork)
		})
	}
}

func (d *Browser) CloseRecentDetail() {
	d.RecentKey = ""
	d.RecentSource = nil
	core.DiscardData(&d.RecentWork)
}

func (d *Browser) sessionRequests(s *sessionstats.LocalConversation) {
	d.Host.Requests(stats.Query{Period: usage.All, Session: d.SessionHashes(sessionstats.SessionHashes(&s.Session))})
}
