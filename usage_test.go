package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestUsageDisplayAndActions(t *testing.T) {
	loadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "查看失败请求")
	if d.section != "02-Requests" || d.query.Outcome != "failed" {
		t.Fatal("failed counter did not go directly to the failure list")
	}
	d.back(false)
	prev := usageUnits.Swap(&displayUnits{chinese: true, byProvider: true, yuan: map[string]bool{"local": true}, rate: fx.Rate{CNYPerUSD: 7.5}})
	defer usageUnits.Store(prev)
	if shortNum(123400) != "12.3万" || shortNum(123000000) != "1.23亿" || money(1.25, "local", 2) != "¥9.38" || money(1.25, "foreign", 2) != "$1.25" || money(1.25, "", 2) != "$1.25" {
		t.Fatal("formatting didn't respect provider, total and Chinese unit preferences")
	}
	bin := stats.Bin{KeyUse: stats.KeyUse{Cost: 168.62}}
	local := rankedVendor("", stats.RankPick{By: "modelAt", Provider: "local"})
	foreign := rankedVendor("local", stats.RankPick{By: "provider", ID: "foreign"})
	if binLabel(bin, "费用", local) != "¥1264.65" || !strings.Contains(binTip(bin, foreign), "$168.62") {
		t.Fatal("trend currency does not reflect the selected provider")
	}
	d.page = &stats.Page{Query: d.query, Updated: time.Now()}
	tt.Frame()
	if tt.HasText("清空统计") || tt.HasText("预估费用") || tt.HasText("最近请求") || !tt.HasText("查看全部历史") {
		t.Fatal("empty overview has actions intended for a populated ledger")
	}
}

func TestOverviewMissingReadings(t *testing.T) {
	point := stats.Point{Calls: 1, Unpriced: 1}
	for _, metric := range []string{"缓存命中率", "平均首字耗时", "输出速度", "预估费用"} {
		if trendAvailable(metric, point) {
			t.Fatalf("missing %s was displayed as a zero", metric)
		}
	}
	point.HasCache, point.Timed, point.Measured, point.Unpriced = true, 1, 1, 0
	for _, metric := range []string{"缓存命中率", "平均首字耗时", "输出速度", "预估费用", "请求次数"} {
		if !trendAvailable(metric, point) {
			t.Fatalf("known %s was hidden", metric)
		}
	}
}

func TestOverviewMetricLinks(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.page.Sum.Retried, d.page.Sum.Canceled = 14, 5
		d.options.Through = true
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "查看重试成功请求")
		if d.query.Outcome != "retried" || !d.query.Through || d.query.Period != usage.Today {
			t.Fatalf("lost scope on retry link: %+v", d.query)
		}
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "查看缓存读取请求")
		if d.query.Outcome != "" || d.query.Measure != "cache-read" || !d.query.Through || filterDescription(d.query) != "读取缓存" {
			t.Fatalf("wrong cache link: %+v", d.query)
		}
		tt.Key(0, ui.KeyEscape)
		if d.tab != "概览" || d.query.Measure != "" {
			t.Fatal("cache selection stayed on overview")
		}
	}
}

func TestActivityBucketsAndCacheRank(t *testing.T) {
	start := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	days := make([]dayTotal, 16)
	for i := range days {
		days[i] = dayTotal{at: start.AddDate(0, 0, i), Tokens: sessions.Tokens{Input: 10, Output: 5, CacheRead: 7}, cost: 1.5, count: 2, messages: 4, seconds: 120}
	}
	days[4].unpriced = true
	weeks := weeklyActivity(days)
	if len(weeks) != 3 || weeks[0].Input != 70 || !weeks[0].unpriced || weeks[1].unpriced || weeks[1].at != days[7].at || weeks[2].CacheRead != 14 || weeks[2].seconds != 240 {
		t.Fatalf("weekly sum from a Thursday is wrong: %+v", weeks)
	}
	d := fixture()
	days[3] = dayTotal{}
	days[12] = dayTotal{Tokens: sessions.Tokens{CacheRead: 5}}
	if n, streak := d.activityStreak(days); n != 14 || streak != 8 {
		t.Fatalf("busy %d, streak %d", n, streak)
	}
	d.options.WithCache = true
	if n, streak := d.activityStreak(days); n != 15 || streak != 12 {
		t.Fatalf("with cache: busy %d, streak %d", n, streak)
	}
	x := d.activity.data
	rows := x.overview.Top["tokens"]
	rows[1].Tokens.CacheRead = 200000
	if d.rankedActivity(x, "tokens")[0].ID != rows[1].ID || x.overview.Top["tokens"][0].ID != "session-0" {
		t.Fatal("ranking fallback changed the default order")
	}
	x.overview.Top["tokens_with_cache"] = []sessions.Summary{rows[3]}
	if d.rankedActivity(x, "tokens")[0].ID != rows[3].ID || sessionCost(0, true) != "—" {
		t.Fatal("authoritative ranking or unknown price missing")
	}
}

func TestUsagePicks(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {887, 593}, {defaultWidth, defaultHeight}} {
		d := fixture()
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "用量 请求")
		clickOn(t, tt, "全部模型")
		clickOn(t, tt, "选择模型 GPT-5.4")
		if !d.picker.open || d.query.Model != "GPT-5.4" {
			t.Fatalf("first pick %q open=%v", d.query.Model, d.picker.open)
		}
		clickOn(t, tt, "选择模型 Gemini 3.1 Pro")
		if d.query.Model != "GPT-5.4"+usage.PickSep+"Gemini 3.1 Pro" || !tt.HasText("模型 · 2") {
			t.Fatalf("second pick %q", d.query.Model)
		}
		clickOn(t, tt, "选择模型 GPT-5.4")
		tt.Key(0, ui.KeyEscape)
		if d.picker.open || d.query.Model != "Gemini 3.1 Pro" {
			t.Fatal("Escape must close the menu and keep the checked choices")
		}
		clickOn(t, tt, "全部供应商")
		tt.Type("anthro")
		tt.Key(0, ui.KeyEnter)
		if d.query.Provider != "anthropic" {
			t.Fatalf("provider search %q -> %q", d.picker.search, d.query.Provider)
		}
		clickOn(t, tt, "全部 Agent")
		clickOn(t, tt, "选择Agent Codex")
		clickOn(t, tt, "选择Agent Claude Code")
		clickOn(t, tt, "清除Agent")
		tt.Key(0, ui.KeyEscape)
		if d.query.Agent != "" || d.query.Provider != "anthropic" || len(d.previous) != 1 {
			t.Fatal("clearing one dimension changed another filter or the navigation history")
		}
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("gpt")
		if d.query.Search != "gpt" {
			t.Fatal("Ctrl+F didn't focus the request search")
		}
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "重试成功")
		if d.query.Search != "" || d.query.Outcome != "retried" {
			t.Fatal("retry filter")
		}
		for _, label := range []string{"重置", "筛选", "导出 CSV"} {
			r, ok := tt.Find(label)
			if !ok || r.X+r.W > float32(size[0]) || r.W == 0 {
				t.Fatalf("%v cannot reach %s @ %v", size, label, r)
			}
		}
		clickOn(t, tt, "清空筛选")
		if !d.query.Overview() {
			t.Fatal("reset must clear every dimension")
		}
	}
}

func TestUnpricedPicker(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}} {
		d := fixture()
		d.page.Sum.Unpriced = 1
		d.page.Models[0].Unpriced = 1
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "预估费用趋势")
		if d.dialog == nil || d.dialog.title != "设置价格" || d.picker.open {
			t.Fatal("one missing price must open the price editor directly")
		}
		d.promptSheet(nil)
		for i := range 15 {
			d.page.Models = append(d.page.Models, stats.Group{ID: fmt.Sprintf("missing-%02d", i), Metrics: stats.Metrics{Input: i + 1, Tokens: i + 1, Unpriced: 1}})
		}
		d.page.Sum.Unpriced = 16
		tt.Frame()
		clickOn(t, tt, "预估费用趋势")
		if !d.picker.open || len(d.picker.visible) != 16 || d.picker.visible[1].id != "missing-14" {
			t.Fatal("price usage order", d.picker.visible)
		}
		tt.Type("missing-12")
		if len(d.picker.visible) != 1 || d.picker.visible[0].id != "missing-12" {
			t.Fatal("price search", d.picker.visible)
		}
		tt.Key(0, ui.KeyEscape)
		if d.picker.open || d.dialog != nil {
			t.Fatal("escape edited a price")
		}
		clickOn(t, tt, "预估费用趋势")
		tt.Type("missing-06")
		tt.Key(0, ui.KeyEnter)
		if d.dialog == nil || d.dialog.title != "设置价格" || d.picker.open {
			t.Fatal("search selection did not enter the price editor")
		}
	}
}

func TestRequestSeriesControls(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}, {1310, 810}} {
		d := fixture()
		d.selectTab("请求")
		d.query.Provider = "openai"
		d.page.Query = d.query
		fixtureRequestChart(d, false)
		p := d.plot.data
		tt := ui.NewTester(d.view, size[0], size[1])
		for _, name := range []string{"趋势分组", "请求趋势指标", "请求图 折线", "趋势排行 1"} {
			r, ok := tt.Find(name)
			if !ok || r.W < 5 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
				t.Errorf("%s outside %v: %+v", name, size, r)
			}
		}
		clickOn(t, tt, "请求图 折线")
		if !d.options.TrendLines || d.plot.data != p {
			t.Fatal("style triggered a reload")
		}
		clickOn(t, tt, "趋势排行 1")
		if d.query.Rank.By != "model" || d.query.Provider != "openai" || d.query.Offset != 0 {
			t.Fatal("bad drill down", d.query)
		}
		key := d.query.Rank
		d.page.Query = d.query
		d.selectTab("概览")
		if d.lastRequests.query.Rank.By != "" {
			t.Fatal("selection leaked into next visit")
		}
		d.back(false)
		tt.Frame()
		if d.query.Rank != key {
			t.Fatal("back lost the selected series")
		}
		clickOn(t, tt, "取消排行筛选")
		if d.query.Rank.By != "" || d.query.Provider != "openai" {
			t.Fatal("reset lost manual filters")
		}
		d.page.Query = d.query
		tt.Frame()
		clickOn(t, tt, "趋势排行 1")
		d.page.Query = d.query
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		if d.query.Rank.By != "" {
			t.Fatal("escape left a hidden selection")
		}
		d.pickRank(key)
		d.splitTrend("provider")
		if d.query.Rank.By != "" || d.trendDimension() != "provider" {
			t.Fatal("previous dimension persisted")
		}
		calendar := d.page.PlotSpec(true, 0, d.page.Updated)
		if d.usePlot(calendar) {
			t.Fatal("confused trend and calendar")
		}
		h := &stats.RequestPlot{Spec: calendar}
		d.plot.data = h
		if !d.usePlot(p.Spec) || d.plot.data != p || !d.usePlot(calendar) || d.plot.data != h {
			t.Fatal("did not restore alternate view")
		}
		calendar.Revision++
		if d.usePlot(calendar) {
			t.Fatal("stale plot on new publication")
		}
	}
}

func TestChartDrillDown(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {887, 466}, {defaultWidth, defaultHeight}, {1440, 960}} {
		d := fixture()
		d.selectTab("请求")
		d.query.Model = "GPT-5.4"
		d.page.Query = d.query
		if size[0] == 887 {
			d.options.PinnedRanges = []string{"yesterday", "week", "month", "lastmonth", "90d"}
		}
		fixtureRequestChart(d, true)
		tt := ui.NewTester(d.view, size[0], size[1])
		for _, name := range []string{"请求趋势", "请求热力图", "筛选", "导出 CSV", "热力图年份", "请求图 费用", "末页"} {
			rect, ok := tt.Find(name)
			if !ok || rect.W < 2 || rect.H < 2 || rect.X+rect.W > float32(size[0])+1 || rect.Y+rect.H > float32(size[1])+1 {
				t.Errorf("control %s at %v outside %v", name, rect, size)
			}
		}
		clickOn(t, tt, "请求图 费用")
		plot := d.plot.data
		if d.options.RequestMetric != "费用" || plot == nil {
			t.Fatal("metric missing")
		}
		canvas, ok := tt.Find("请求分析图")
		if !ok {
			t.Fatal("calendar missing")
		}
		tt.ClickAt(canvas.X+canvas.W*.5, canvas.Y+canvas.H*.5)
		pick := d.query.Pick
		if !pick.Active() || d.query.Period != usage.Today || d.query.Model != "GPT-5.4" {
			t.Fatalf("pick failed %v %v", size, d.query)
		}
		d.page.Query = d.query
		tt.Frame()
		if !tt.HasText(intervalLabel(pick)+"  ×") || d.plot.data != plot {
			t.Fatal("lost selection or chart")
		}
		if !slices.ContainsFunc(plot.Bins, func(b stats.Bin) bool { return b.Span == pick }) {
			t.Fatal("day is not in calendar")
		}
		d.selectTab("额度")
		d.back(false)
		if d.query.Pick != pick {
			t.Fatal("history lost picked date")
		}
		tt.Frame()
		clickOn(t, tt, "取消时段筛选")
		if d.query.Pick.Active() || d.query.Model != "GPT-5.4" {
			t.Fatal("day removal lost filter")
		}
		d.page.Query = d.query
		tt.Frame()
		canvas, _ = tt.Find("请求分析图")
		tt.ClickAt(canvas.X+canvas.W*.5, canvas.Y+canvas.H*.5)
		d.page.Query = d.query
		tt.Frame()
		if !d.query.Pick.Active() {
			t.Fatal("second day click ignored")
		}
		canvas, _ = tt.Find("请求分析图")
		tt.ClickAt(canvas.X+canvas.W*.5, canvas.Y+canvas.H*.5)
		if d.query.Pick.Active() {
			t.Fatal("clicking the same day twice must unpick it")
		}
		d.page.Query = d.query
		tt.Frame()
		clickOn(t, tt, "请求热力图")
		if d.options.RequestChart != "" {
			t.Fatal("cannot close plot")
		}
		fixtureRequestChart(d, false)
		tt.Frame()
		canvas, _ = tt.Find("请求分析图")
		tt.ClickAt(canvas.X+canvas.W*.01, canvas.Y+canvas.H*.5)
		if d.query.Pick != d.plot.data.Bins[0].Span {
			t.Fatalf("trend did not pick one hour: %v", d.query)
		}
		tt.Key(0, ui.KeyEscape)
		if d.query.Pick.Active() {
			t.Fatal("Escape must unpick time before leaving")
		}
		d.page.Query = d.query
		d.requestList.ScrollTo(45, ui.Start)
		tt.Frame()
		tt.Frame()
		clickOn(t, tt, "请求 44")
		if d.inspected == nil || d.selected != 43 {
			t.Fatalf("chart header shifted selection to %d", d.selected)
		}
		tt.Key(0, ui.KeyEscape)
		if r, ok := tt.Find("请求 44"); !ok || r.H < 10 {
			t.Fatal("lost list scroll with chart header")
		}
	}
}

func TestNarrowedRange(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 53, 0, 0, usage.Zone(""))
	period, _ := usage.RangeOf("2026-12-10", "2026-12-28")
	start := now.Add(-4 * time.Hour).Truncate(time.Hour)
	end := start.Add(time.Hour)
	q := stats.Query{Period: period, Since: start.UnixNano(), Before: end.UnixNano(), Provider: "a", Agent: "one" + usage.PickSep + "two"}
	f := rangeForm(q, now)
	if !f.timed || !f.from.Equal(start) || !f.to.Equal(end) {
		t.Fatalf("wrong bucket %+v", f)
	}
	for _, q := range []stats.Query{q, {Period: usage.All, Since: now.UnixNano()}, {Period: usage.All, Before: now.UnixNano()}, {Period: period}} {
		d := fixture()
		d.query = q
		d.openFilters()
		d.filters.extra.Computer = usage.ThisComputer
		d.applyFilters()
		q.Computer = usage.ThisComputer
		if d.query != q {
			t.Fatalf("lost active window %v -> %v", q, d.query)
		}
	}
}

func TestActivityNavigation(t *testing.T) {
	loadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, 887, 593)
	clickOn(t, tt, "用量 会话")
	d.sessionScroll.Y = 185
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("窗口")
	if d.activitySearch != "窗口" || !d.activityListMode || len(d.activityRows) != 1 {
		t.Fatalf("search=%q list=%v matches=%d", d.activitySearch, d.activityListMode, len(d.activityRows))
	}
	clickOn(t, tt, "返回统计")
	if d.activityListMode || d.activitySearch != "窗口" || d.sessionScroll.Y != 185 {
		t.Fatal("switching to stats lost the recent search or the prior scroll position")
	}
	clickOn(t, tt, "会话列表")
	if d.activitySearch != "窗口" || !d.activityListMode || len(d.activityRows) != 1 {
		t.Fatal("the recent list did not restore its search")
	}
	tt.Key(0, ui.KeyEscape)
	if d.activitySearch != "" || !d.activityListMode {
		t.Fatal("Escape should clear the search first")
	}
	tt.Key(0, ui.KeyEscape)
	if d.activityListMode || d.sessionScroll.Y != 185 {
		t.Fatalf("lost stats position: %v", d.sessionScroll.Y)
	}
	d.sessionScroll.Y = 0
	tt.Frame()
	clickOn(t, tt, "会话列表")
	clickOn(t, tt, "展开会话用量 "+d.activityRows[0].hash())
	if d.recentKey != d.activityRows[0].key() || !tt.HasText("整段会话") || d.dialog != nil {
		t.Fatal("session cost did not expand a breakdown in place")
	}
	tt.Key(0, ui.KeyEscape)
	if d.recentKey != "" || !d.activityListMode {
		t.Fatal("escape should collapse the breakdown first")
	}
	clickOn(t, tt, "会话上下文 "+d.activityRows[0].hash())
	if d.tab != "上下文" || d.focus.hash != d.activityRows[0].hash() {
		t.Fatal("context did not target the selected session")
	}
	tt.Key(0, ui.KeyEscape)
	if d.tab != "会话" || !d.activityListMode {
		t.Fatal("context did not return to recent activity")
	}
}

func TestRequestFilterHistory(t *testing.T) {
	d := fixture()
	d.preferredPeriod = usage.Today
	d.selectTab("请求")
	manual := stats.Query{Period: usage.Today, Provider: "alpha", Model: "manual", Offset: 100}
	d.filterRequests(manual)
	d.selectTab("概览")
	d.groupRequests("模型", stats.Group{ID: "jump", Provider: "beta"})
	temporary := stats.Query{Period: usage.Today, Model: "jump", Provider: "beta"}
	if d.query != temporary || !d.requestJump {
		t.Fatal("ranking did not isolate its filter", d.query)
	}
	d.searchRequests("one")
	temporary.Search, manual.Search = "one", "one"
	manual.Offset = 0
	temporary.Outcome, manual.Outcome = "retried", "retried"
	d.filterRequests(temporary)
	d.selectTab("额度")
	d.back(false)
	if d.query != temporary || !d.requestJump {
		t.Fatal("back lost the temporary list", d.query)
	}
	d.back(true)
	d.selectTab("请求")
	if d.query != manual || d.requestJump {
		t.Fatal("the ranking replaced a manual filter", d.query)
	}
	d.selectTab("会话")
	d.requests(stats.Query{Period: usage.All, Session: "s", Since: 111, Before: 222})
	d.selectTab("概览")
	if d.query.Period != usage.Today {
		t.Fatal("the session changed the overview period")
	}
	d.choosePeriod(usage.Week, "")
	d.selectTab("请求")
	manual.Period = usage.Week
	if d.query != manual {
		t.Fatal("period change lost the manually picked dimensions", d.query)
	}
	d.requests(stats.Query{Period: usage.Week, Route: 33, Caller: "caller"})
	d.resetRequestFilters()
	d.selectTab("概览")
	d.selectTab("请求")
	if !d.query.Overview() || d.requestJump {
		t.Fatal("reset restored an old filter", d.query)
	}
}

func TestFoldIdleClients(t *testing.T) {
	d := fixture()
	now := time.Now()
	var clients []stats.Group
	for i := 0; i < 22; i++ {
		clients = append(clients, stats.Group{ID: fmt.Sprint(i), Last: now, Metrics: stats.Metrics{Input: 80 - i}})
	}
	for _, i := range []int{0, 4, 5, 9} {
		clients[i].Last = now.Add(-72 * time.Hour)
	}
	clients[0].Input, clients[5].Input = 9790, 100
	clients[4].Last = now
	clients[6].Last = now.Add(-72*time.Hour + time.Second)
	if _, folded := d.splitClients(clients[:20], 10000, now); len(folded) != 0 {
		t.Fatalf("one client was placed in Other: %v", folded)
	}
	clients[5].Input, clients[4].Last = 75, now.Add(-72*time.Hour)
	keep, folded := d.splitClients(clients, 10000, now)
	if len(keep) != 18 || len(folded) != 4 {
		t.Fatalf("folded %v", folded)
	}
	for i, id := range []string{"5", "9", "20", "21"} {
		if folded[i].ID != id {
			t.Fatalf("folded %v", folded)
		}
	}
}

func TestOverviewControls(t *testing.T) {
	loadDesign()
	d := fixture()
	d.options.Lines = true
	tt := ui.NewTester(d.view, 887, 593)
	clickOn(t, tt, "用量刷新间隔")
	clickOn(t, tt, "30 秒")
	if d.refreshInterval() != 30*time.Second {
		t.Fatal("refresh interval not applied")
	}
	clickOn(t, tt, "Token 明细")
	if !tt.HasText(number(d.page.Sum.Reasoning)) || !tt.HasText(number(d.page.Sum.Write)) {
		t.Fatal("exact token amounts are missing")
	}
	clickOn(t, tt, "查看推理 Token趋势")
	if d.tokenDetailsOpen || d.trendMetric != "推理 Token" {
		t.Fatal("reasoning trend did not open")
	}
	// The share panel follows the trend vertically in narrow layouts.
	share, ok := tt.Find("占比维度")
	if !ok {
		t.Fatal("share controls missing")
	}
	d.overviewScroll.Y = max(0, share.Y-160)
	tt.Frame()
	clickOn(t, tt, "占比维度")
	clickOn(t, tt, "Agent占比")
	clickOn(t, tt, "占比指标")
	clickOn(t, tt, "按 请求")
	clickOn(t, tt, "Agent占比 Codex")
	if d.query.Agent != "Codex" || !d.requestJump {
		t.Fatal("share did not open a scoped request list")
	}
	tt.Key(0, ui.KeyEscape)
	if d.tab != "概览" || d.options.ShareMetric != "请求" || d.options.ShareKind != "Agent" {
		t.Fatal("return did not preserve the share selection")
	}
	clickOn(t, tt, "用量 额度")
	d.options.QuotaTable = true
	tt.Frame()
	clickOn(t, tt, "全部展开")
	if !d.tableAll {
		t.Fatal("quota rows did not expand")
	}
	clickOn(t, tt, "全部折叠")
	if d.tableAll {
		t.Fatal("quota rows stayed open")
	}
}

func TestOverviewQuotaAccess(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		p := d.page
		d.page = nil
		q := d.quotas[0]
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "概览账号额度")
		if !d.options.ExpandQuota || !tt.HasText("69.0%") {
			t.Fatal("cached allowances should be usable before the ledger is ready")
		}
		clickOn(t, tt, "已用")
		if !tt.HasText("31.0%") {
			t.Fatal("inline allowance basis did not change")
		}
		clickOn(t, tt, "表格")
		clickOn(t, tt, "全部展开")
		if !d.tableAll || !d.options.QuotaTable {
			t.Fatal("could not control quota rows without leaving the overview")
		}
		d.page = p
		tt.Frame()
		clickOn(t, tt, "概览账号额度")
		d.quotaQuery = "unrelated"
		clickOn(t, tt, "额度 "+cardID(q))
		if d.tab != "额度" || d.quotaJump != "" || d.quotaQuery != "" || d.tableExpanded[cardID(q)] == d.tableAll {
			t.Fatal("direct account jump failed")
		}
	}
}

func TestOverviewHiddenClients(t *testing.T) {
	loadDesign()
	d := fixture()
	d.options.HiddenAgents = []string{"Codex"}
	d.options.Sorts = map[string]string{"Agent": "费用"}
	d.page.Agents[1].Cost, d.page.Agents[1].Unpriced = 0, 1
	d.overviewScroll.Y = 440
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "前往Agent")
	tt.Frame()
	a, ok := tt.Find("Agent Claude Code")
	b, ok2 := tt.Find("Agent OpenCode")
	if !ok || !ok2 || a.Y <= b.Y {
		t.Fatalf("unpriced row sorted ahead of priced client: %v, %v", a, b)
	}
	clickOn(t, tt, "显示已隐藏的 1 项")
	clickOn(t, tt, "取消隐藏 Codex")
	if slices.Contains(d.options.HiddenAgents, "Codex") {
		t.Fatal("client still hidden")
	}
	clickOn(t, tt, "Agent Codex")
	if d.query.Agent != "Codex" || !d.requestJump {
		t.Fatal("the restored row did not open its requests")
	}
}

func TestPickerKeyboardScroll(t *testing.T) {
	loadDesign()
	d := fixture()
	for i := range 40 {
		d.page.Models = append(d.page.Models, stats.Group{ID: fmt.Sprintf("model%03d", i)})
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "用量 请求")
	clickOn(t, tt, "全部模型")
	for range 22 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	first, last := d.picker.list.Visible()
	if first == 0 || first > 22 || last < 22 {
		t.Fatalf("keyboard cursor scrolled out of view: %d..%d, %d", first, last, d.picker.cursor)
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	if d.query.Model != "model017" {
		t.Fatal("wrong keyboard choice", d.query.Model)
	}
	tt.Type("model03")
	tt.Key(0, ui.KeyEnter)
	if d.query.Model != "model017"+usage.PickSep+"model030" {
		t.Fatal("search did not reset the keyboard cursor", d.query.Model)
	}
	tt.Key(0, ui.KeyEscape)
	clickOn(t, tt, "用量 会话")
	if d.picker.open || len(d.picker.options) != 0 {
		t.Fatal("a stale picker followed the page")
	}
}

func TestActivityLongList(t *testing.T) {
	loadDesign()
	d := fixture()
	x := d.activity.data
	for i := range 2100 {
		s := x.list.Sessions[0]
		s.ID = fmt.Sprintf("long-%04d", i)
		s.Title = "会话 " + s.ID
		x.matching = append(x.matching, &s)
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "用量 会话")
	clickOn(t, tt, "会话列表")
	d.sessionRows.ScrollTo(2000, ui.Start)
	tt.Frame()
	tt.Frame()
	if first, _ := d.sessionRows.Visible(); first < 1990 {
		t.Fatalf("list did not scroll deeply: %d", first)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("nothingmatches")
	if len(d.activityRows) != 0 || !tt.HasText("没有符合搜索条件的会话") {
		t.Fatal("zero matches did not display the empty list")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("long-2001")
	if len(d.activityRows) != 1 || d.activityRows[0].ID != "long-2001" {
		t.Fatalf("failed to restore search focus, %q %d results", d.activitySearch, len(d.activityRows))
	}
	clickOn(t, tt, "会话上下文 "+d.activityRows[0].hash())
	tt.Key(0, ui.KeyEscape)
	if d.activitySearch != "long-2001" || !d.activityListMode || len(d.activityRows) != 1 {
		t.Fatal("lost the selected conversation on back")
	}
}
