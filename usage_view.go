package main

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// These are presentation choices. Session names, paths, filters and
// request content stay in memory and are never part of window.json.
type usagePreferences struct {
	LastTab, RefreshEvery, SessionChart     string
	RequestChart, RequestMetric             string
	RequestSplit, TrendMetric               string
	ShareKind, ShareMetric                  string
	TrendLines                              bool
	QuotaModeChosen, QuotaBasisChosen       bool
	WithCache, Through, Lines               bool
	SaidOnly, TypedOnly, GroupByFolder      bool
	PinnedRanges                            []string
	LastRange                               string
	Sorts                                   map[string]string
	Folded                                  map[string]bool
	QuotaRange                              string
	QuotaTable, QuotaUsed, RevealAccounts   bool
	HiddenCards, HiddenAgents, CardOrder    []string
	LayoutChosen                            bool
	HiddenWindows                           []string
	Bound                                   map[string]string
	TableOpen                               map[string]bool
	FoldCards                               bool
	CardFolds                               map[string]bool
	FoldProviders                           map[string]bool
	ExpandQuota                             bool
	ContextMap                              bool
	SessionRange, ContextRange              string
	SessionList                             bool
	SessionMetric, SessionTop, SessionShape string
}

type usageUI struct {
	clients                                                   usageClients
	otherOpen                                                 bool
	otherLimit                                                int
	picker                                                    usagePicker
	focusLedgerSearch                                         bool
	options                                                   usagePreferences
	preferredPeriod                                           usage.Period
	analysisRevision                                          int64
	lastRequests                                              location
	requestJump                                               bool
	plot                                                      dataset[stats.RequestPlot]
	alternatePlot                                             *stats.RequestPlot
	ranking                                                   plotRanking
	plotSpec                                                  stats.PlotSpec
	plotYear                                                  int
	inspected                                                 *stats.Request
	inspectFirst, inspectLast                                 int
	overviewScroll, quotaScroll, sessionScroll, contextScroll ui.ScrollState
	sessionRows                                               ui.ListState
	overviewLimit                                             map[string]int
	rankings                                                  map[string]overviewOrder
	overviewJump                                              string
	tokenDetailsOpen                                          bool
	showHiddenAgents                                          bool
	activityView
	contextAnalysis
	quotaView
}

const lastDay usage.Period = "last:24h"
const usageHeaderHeight = 64

var usagePeriods = []usage.Period{usage.Today, lastDay, usage.Week, usage.Month, usage.All}

func (d *desktop) usageTab() string {
	if d.section == "02-Requests" && d.sub == "" {
		return "请求"
	}
	return d.tab
}

func (d *desktop) usageHeader(c *ui.Context, width float32) {
	current := d.usageTab()
	secondRow := (current == "概览" || current == "请求") && d.inspected == nil && d.wrapPeriodBar(width)
	tabGap := min(21, max(5, (width-530)/9))
	row(c, usageHeaderHeight).PaddingBottom(6).Children(func() {
		if width >= 875 {
			label(c, "用量", tokens.Type.Title, ink).FontWeight(720).MarginRight(26)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(tabGap).Children(func() {
			for _, tab := range []string{"概览", "额度", "请求", "会话", "上下文"} {
				usageTabButton(c, tab, current == tab, func() { d.selectTab(tab) })
			}
		})
		ui.Spacer(c)
		switch current {
		case "额度":
			d.quotaActions(c)
		case "会话":
			d.analysisRange(c, true)
		case "上下文":
			if d.focus.active() {
				if v := d.contextDetail.data; v != nil && v.prompt != nil {
					d.promptActions(c, v.point)
				}
				button(c, "返回", false, d.closeContextDetail).Tooltip("返回上一页   Esc")
			} else {
				d.analysisRange(c, false)
			}
		default:
			if d.inspected != nil {
				button(c, "返回请求列表", false, d.leaveRequest)
				return
			}
			if !secondRow {
				d.ledgerRange(c, width)
			}
		}
	})
	if secondRow {
		row(c, periodRowHeight).PaddingBottom(6).Children(func() {
			ui.Spacer(c)
			d.ledgerRange(c, width)
		})
	}
}

func (d *desktop) analysisRange(c *ui.Context, sessions bool) {
	days := []int{1, 7, 30}
	selected := d.contextDays()
	if sessions {
		days = []int{1, 7, 30, 90, 0}
		selected = d.sessionDays()
	}
	ui.Row(c).Gap(2).Children(func() {
		for _, n := range days {
			name := strconv.Itoa(n) + " 天"
			switch n {
			case 1:
				name = "今天"
			case 0:
				name = "全部"
			}
			segment(c, "统计 "+name, name, n == selected, func() {
				if sessions {
					d.options.SessionRange = strconv.Itoa(n)
					d.updateActivity(d.activityFilter)
				} else {
					d.options.ContextRange = strconv.Itoa(n)
					d.contextScroll.Y = 0
					d.loadContext(false)
				}
				d.savePreferences()
			})
		}
	})
}

func segment(c *ui.Context, key, title string, selected bool, choose func()) ui.Element {
	col := body
	b := action(c, key, choose).Height(32).PaddingX(10)
	if selected {
		b.Background(ink)
		col = reverse
	}
	return b.Children(func() {
		t := label(c, title, 14, col)
		if selected {
			t.FontWeight(650)
		}
	})
}

func periodName(p usage.Period) string {
	if name := periods[p]; name != "" {
		return name
	}
	if p.IsRange() {
		return "自定义"
	}
	if p.Last() > 0 {
		return "近 " + strconv.Itoa(int(p.Last().Hours())) + " 小时"
	}
	return "全部"
}

func (d *desktop) refreshAnalysis(revision int64) {
	if revision == 0 || d.analysisRevision == revision {
		return
	}
	first := d.analysisRevision == 0
	d.analysisRevision = revision
	if first {
		return
	}
	d.activity.stale = true
	d.budgets.stale = true
	d.contextReport.stale = true
	d.tuning.stale = true
	if d.section == "01-Usage" {
		d.loadAnalysis(false)
	}
}

func (d *desktop) loadAnalysis(force bool) {
	switch d.tab {
	case "概览", "额度":
		d.readQuota(force)
	case "会话":
		d.loadActivity(force)
	case "上下文":
		d.loadContext(force)
	}
}

func (d *desktop) clearAnalysis() {
	d.rankings = nil
	discardData(&d.plot)
	d.alternatePlot = nil
	d.ranking = plotRanking{}
	d.clearActivity()
	d.clearContext()
	d.analysisRevision = 0
}

func (d *desktop) usagePage(c *ui.Context, width float32) {
	tab := d.usageTab()
	ledger := tab == "请求" || tab == "概览"
	if ledger {
		msg := fallback(d.readError, d.refreshError)
		if msg != "" {
			action(c, "重试读取账本", d.refresh).Height(38).PaddingX(12).Gap(12).FillWidth().Background(shade).Children(func() {
				flex(label(c, msg, 14, ink)).Tooltip(msg)
				if d.page != nil && d.page.Query == d.query {
					label(c, "显示上次成功读取的数据 · "+d.page.Updated.Local().Format("01/02 15:04"), 13, body)
				}
				icon(c, "refresh", 16, body)
			})
		}
		if d.refreshing && (d.page == nil || d.preview != nil) {
			row(c, 42).Gap(12).Children(func() {
				flex(label(c, d.refreshStage, 14, body))
				button(c, "取消更新", false, d.cancelIndex).Disabled(d.cancelRefresh == nil)
			})
		}
		if tab == "请求" && d.page != nil && d.page.Query.Period == d.query.Period {
			d.records(c, width)
			return
		}
		if tab == "请求" && (d.page == nil || d.page.Query != d.query) {
			if msg == "" && !d.refreshing {
				empty(c, "正在读取本机账本…")
			}
			return
		}
	}
	if tab == "会话" {
		d.sessions(c, width)
		return
	}
	state := &d.overviewScroll
	switch tab {
	case "额度":
		d.quotaToolbar(c)
		state = &d.quotaScroll
	case "上下文":
		state = &d.contextScroll
	}
	key := "用量 " + tab
	if tab == "上下文" && d.focus.active() {
		state = &d.detailScroll
		key = "窗口详情"
		if v := d.contextDetail.data; d.detailRestoreY > 0 && v != nil && (v.prompt != nil || d.contextInputs.data != nil || d.contextInputs.issue != "") {
			state.Y = d.detailRestoreY
			d.detailRestoreY = 0
		}
	}
	scroll := ui.Scroll(c.Key(key)).FillWidth().Grow(1).Basis(0).MinHeight(0).TrackScroll(state)
	scroll.Children(func() {
		ui.Column(c).FillWidth().Shrink(0).PaddingBottom(28).Children(func() {
			switch tab {
			case "额度":
				d.quota(c, width)
			case "上下文":
				d.contextView(c, width)
			default:
				if d.page == nil || d.page.Query != d.query {
					d.banner(c, nil)
					d.quotaStrip(c, width)
					if d.readError == "" && d.refreshError == "" && !d.refreshing {
						empty(c, "正在读取本机账本…")
					}
					return
				}
				d.overview(c, width)
			}
		})
	})
}
