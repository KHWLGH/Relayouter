package desktop

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestFirstConnection(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	snapshot := allowance.Load(t.Context(), nil, false, nil)
	if !snapshot.NoProviders {
		t.Fatal("fresh profile did not offer initial setup")
	}
	for _, action := range []string{"添加供应商", "登录订阅", "从备份恢复"} {
		d := fixture()
		d.Page = &stats.Page{Query: d.Query}
		d.Quotas, d.Budgets.Data = nil, nil
		d.NoProviders = snapshot.NoProviders
		d.Providers.Data = nil
		tt := ui.NewTester(d.view, minWidth, minHeight)
		clickOn(t, tt, action)
		if action == "从备份恢复" {
			if group, _ := d.SettingsSelection(); d.Section != "Advanced" || group != "备份与恢复" {
				t.Fatal("failed to navigate to backups")
			}
		} else if d.Section != "03-Providers" || d.Dialog == nil || d.Dialog.Title != action {
			t.Fatalf("failed to open %s", action)
		}
	}
}

func TestUsageClockAfterSettings(t *testing.T) {
	testenv.IsolateAccounts(t)
	prev := widgets.UsageUnits.Swap(nil)
	defer widgets.UsageUnits.Store(prev)
	s := settings.Defaults()
	s.TimeZone, s.DayStart = "Asia/Shanghai", 4
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	d := newDesktop()
	d.Options.LastRange = "yesterday"
	d.preferredPeriod, d.Query.Period = usage.Today, usage.Today
	now := time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC)
	d.refreshUsageClock(now)
	want, _ := usage.RangeOf("2026-12-24", "2026-12-24")
	if d.Query.Period != want || now.In(widgets.DisplayZone()).Hour() != 2 {
		t.Fatalf("expected accounting day before the 04:00 boundary and clock time 02:00, got %s and %s", d.Query.Period, now.In(widgets.DisplayZone()))
	}
	d.Query.Period = usage.All
	s.TimeZone = "UTC"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	d.refreshUsageClock(now.Add(24 * time.Hour))
	if d.Query.Period != usage.All || d.preferredPeriod == want || now.In(widgets.DisplayZone()).Hour() != 18 {
		t.Fatal("changing zones lost the drill-down or left a stale calendar preset")
	}
}

func TestUsageDisplayAndActions(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "查看失败请求")
	if d.Section != "02-Requests" || d.Query.Outcome != "failed" {
		t.Fatal("failed counter did not go directly to the failure list")
	}
	d.Back(false)
	prev := widgets.UsageUnits.Swap(&widgets.DisplayUnits{Chinese: true, ByProvider: true, Yuan: map[string]bool{"local": true}, Rate: fx.Rate{CNYPerUSD: 7.5}})
	defer widgets.UsageUnits.Store(prev)
	if widgets.ShortNum(123400) != "12.3万" || widgets.ShortNum(123000000) != "1.23亿" || widgets.Money(1.25, "local", 2) != "¥9.38" || widgets.Money(1.25, "foreign", 2) != "$1.25" || widgets.Money(1.25, "", 2) != "$1.25" {
		t.Fatal("formatting didn't respect provider, total and Chinese unit preferences")
	}
	bin := stats.Bin{KeyUse: stats.KeyUse{Cost: 168.62}}
	local := widgets.RankedVendor("", stats.RankPick{By: "modelAt", Provider: "local"})
	foreign := widgets.RankedVendor("local", stats.RankPick{By: "provider", ID: "foreign"})
	if ledger.BinLabel(bin, "费用", local) != "¥1264.65" || !strings.Contains(ledger.BinTip(bin, foreign), "$168.62") {
		t.Fatal("trend currency does not reflect the selected provider")
	}
	d.Page = &stats.Page{Query: d.Query, Updated: time.Now()}
	tt.Frame()
	if tt.HasText("清空统计") || tt.HasText("预估费用") || tt.HasText("最近请求") || !tt.HasText("查看全部历史") {
		t.Fatal("empty overview has actions intended for a populated ledger")
	}
}

func TestOverviewMissingReadings(t *testing.T) {
	point := stats.Point{Calls: 1, Unpriced: 1}
	for _, metric := range []string{"缓存命中率", "平均首字耗时", "输出速度", "预估费用"} {
		if ledger.TrendAvailable(metric, point) {
			t.Fatalf("missing %s was displayed as a zero", metric)
		}
	}
	point.HasCache, point.Timed, point.Measured, point.Unpriced = true, 1, 1, 0
	for _, metric := range []string{"缓存命中率", "平均首字耗时", "输出速度", "预估费用", "请求次数"} {
		if !ledger.TrendAvailable(metric, point) {
			t.Fatalf("known %s was hidden", metric)
		}
	}
}

func TestOverviewMetricLinks(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.Page.Sum.Retried, d.Page.Sum.Canceled = 14, 5
		d.Options.Through = true
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "查看重试成功请求")
		if d.Query.Outcome != "retried" || !d.Query.Through || d.Query.Period != usage.Today {
			t.Fatalf("lost scope on retry link: %+v", d.Query)
		}
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "查看缓存读取请求")
		if d.Query.Outcome != "" || d.Query.Measure != "cache-read" || !d.Query.Through || ledger.FilterDescription(d.Query) != "读取缓存" {
			t.Fatalf("wrong cache link: %+v", d.Query)
		}
		tt.Key(0, ui.KeyEscape)
		if d.Tab != "概览" || d.Query.Measure != "" {
			t.Fatal("cache selection stayed on overview")
		}
	}
}

func TestActivityBucketsAndCacheRank(t *testing.T) {
	start := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	days := make([]sessionstats.DayTotal, 16)
	for i := range days {
		days[i] = sessionstats.DayTotal{At: start.AddDate(0, 0, i), Tokens: sessions.Tokens{Input: 10, Output: 5, CacheRead: 7}, Cost: 1.5, Count: 2, Messages: 4, Seconds: 120}
	}
	days[4].Unpriced = true
	weeks := sessionstats.WeeklyActivity(days)
	if len(weeks) != 3 || weeks[0].Input != 70 || !weeks[0].Unpriced || weeks[1].Unpriced || weeks[1].At != days[7].At || weeks[2].CacheRead != 14 || weeks[2].Seconds != 240 {
		t.Fatalf("weekly sum from a Thursday is wrong: %+v", weeks)
	}
	d := fixture()
	days[3] = sessionstats.DayTotal{}
	days[12] = sessionstats.DayTotal{Tokens: sessions.Tokens{CacheRead: 5}}
	if n, streak := d.ActivityStreak(days); n != 14 || streak != 8 {
		t.Fatalf("busy %d, streak %d", n, streak)
	}
	d.Options.WithCache = true
	if n, streak := d.ActivityStreak(days); n != 15 || streak != 12 {
		t.Fatalf("with cache: busy %d, streak %d", n, streak)
	}
	x := d.Activity.Data
	rows := x.Overview.Top["tokens"]
	rows[1].Tokens.CacheRead = 200000
	if d.RankedActivity(x, "tokens")[0].ID != rows[1].ID || x.Overview.Top["tokens"][0].ID != "session-0" {
		t.Fatal("ranking fallback changed the default order")
	}
	x.Overview.Top["tokens_with_cache"] = []sessions.Summary{rows[3]}
	if d.RankedActivity(x, "tokens")[0].ID != rows[3].ID || widgets.SessionCost(0, true) != "—" {
		t.Fatal("authoritative ranking or unknown price missing")
	}
}

func TestUsagePicks(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {887, 593}, {defaultWidth, defaultHeight}} {
		d := fixture()
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "用量 请求")
		clickOn(t, tt, "全部模型")
		first, second := d.Page.Models[0].ID, d.Page.Models[2].ID
		clickOn(t, tt, "选择模型 "+first)
		if !d.Picker.Open || d.Query.Model != first {
			t.Fatalf("first pick %q open=%v", d.Query.Model, d.Picker.Open)
		}
		clickOn(t, tt, "选择模型 "+second)
		if d.Query.Model != first+usage.PickSep+second || !tt.HasText("模型（2）") {
			t.Fatalf("second pick %q", d.Query.Model)
		}
		clickOn(t, tt, "选择模型 "+first)
		tt.Key(0, ui.KeyEscape)
		if d.Picker.Open || d.Query.Model != second {
			t.Fatal("Escape must close the menu and keep the checked choices")
		}
		clickOn(t, tt, "全部供应商")
		tt.Type("anthro")
		tt.Key(0, ui.KeyEnter)
		if d.Query.Provider != "anthropic" {
			t.Fatalf("provider search %q -> %q", d.Picker.Search, d.Query.Provider)
		}
		clickOn(t, tt, "全部 Agent")
		clickOn(t, tt, "选择Agent Codex")
		clickOn(t, tt, "选择Agent Claude Code")
		clickOn(t, tt, "清除Agent")
		tt.Key(0, ui.KeyEscape)
		if d.Query.Agent != "" || d.Query.Provider != "anthropic" || len(d.Previous) != 1 {
			t.Fatal("clearing one dimension changed another filter or the navigation history")
		}
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("gpt")
		if d.Query.Search != "gpt" {
			t.Fatal("Ctrl+F didn't focus the request search")
		}
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "重试成功")
		if d.Query.Search != "" || d.Query.Outcome != "retried" {
			t.Fatal("retry filter")
		}
		for _, label := range []string{"重置", "筛选", "导出 CSV"} {
			r, ok := tt.Find(label)
			if !ok || r.X+r.W > float32(size[0]) || r.W == 0 {
				t.Fatalf("%v cannot reach %s @ %v", size, label, r)
			}
		}
		clickOn(t, tt, "清空筛选")
		if !d.Query.Overview() {
			t.Fatal("reset must clear every dimension")
		}
	}
}

func TestUnpricedPicker(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}} {
		d := fixture()
		d.Page.Sum.Unpriced = 1
		d.Page.Models[0].Unpriced = 1
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "预估费用趋势")
		if d.Dialog == nil || d.Dialog.Title != "设置价格" || d.Picker.Open {
			t.Fatal("one missing price must open the price editor directly")
		}
		d.PromptSheet(nil)
		for i := range 15 {
			d.Page.Models = append(d.Page.Models, stats.Group{ID: fmt.Sprintf("missing-%02d", i), Metrics: stats.Metrics{Input: i + 1, Tokens: i + 1, Unpriced: 1}})
		}
		d.Page.Sum.Unpriced = 16
		tt.Frame()
		clickOn(t, tt, "预估费用趋势")
		if !d.Picker.Open || len(d.Picker.Visible) != 16 || d.Picker.Visible[1].ID != "missing-14" {
			t.Fatal("price usage order", d.Picker.Visible)
		}
		tt.Type("missing-12")
		if len(d.Picker.Visible) != 1 || d.Picker.Visible[0].ID != "missing-12" {
			t.Fatal("price search", d.Picker.Visible)
		}
		tt.Key(0, ui.KeyEscape)
		if d.Picker.Open || d.Dialog != nil {
			t.Fatal("escape edited a price")
		}
		clickOn(t, tt, "预估费用趋势")
		tt.Type("missing-06")
		tt.Key(0, ui.KeyEnter)
		if d.Dialog == nil || d.Dialog.Title != "设置价格" || d.Picker.Open {
			t.Fatal("search selection did not enter the price editor")
		}
	}
}

func TestRequestSeriesControls(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}, {1310, 810}} {
		d := fixture()
		d.SelectTab("请求")
		d.Query.Provider = "openai"
		d.Page.Query = d.Query
		fixtureRequestChart(d, false)
		p := d.Plot.Data
		tt := ui.NewTester(d.view, size[0], size[1])
		for _, name := range []string{"趋势分组", "请求趋势指标", "请求图 折线", "趋势排行 1"} {
			r, ok := tt.Find(name)
			if !ok || r.W < 5 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
				t.Errorf("%s outside %v: %+v", name, size, r)
			}
		}
		clickOn(t, tt, "请求图 折线")
		if !d.Options.TrendLines || d.Plot.Data != p {
			t.Fatal("style triggered a reload")
		}
		clickOn(t, tt, "趋势排行 1")
		if d.Query.Rank.By != "model" || d.Query.Provider != "openai" || d.Query.Offset != 0 {
			t.Fatal("bad drill down", d.Query)
		}
		key := d.Query.Rank
		d.Page.Query = d.Query
		d.SelectTab("概览")
		if d.LastRequests.Query.Rank.By != "" {
			t.Fatal("selection leaked into next visit")
		}
		d.Back(false)
		tt.Frame()
		if d.Query.Rank != key {
			t.Fatal("back lost the selected series")
		}
		clickOn(t, tt, "取消排行筛选")
		if d.Query.Rank.By != "" || d.Query.Provider != "openai" {
			t.Fatal("reset lost manual filters")
		}
		d.Page.Query = d.Query
		tt.Frame()
		clickOn(t, tt, "趋势排行 1")
		d.Page.Query = d.Query
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		if d.Query.Rank.By != "" {
			t.Fatal("escape left a hidden selection")
		}
		d.PickRank(key)
		d.SplitTrend("provider")
		if d.Query.Rank.By != "" || d.TrendDimension() != "provider" {
			t.Fatal("previous dimension persisted")
		}
		calendar := d.Page.PlotSpec(true, 0, d.Page.Updated)
		if d.UsePlot(calendar) {
			t.Fatal("confused trend and calendar")
		}
		h := &stats.RequestPlot{Spec: calendar}
		d.Plot.Data = h
		if !d.UsePlot(p.Spec) || d.Plot.Data != p || !d.UsePlot(calendar) || d.Plot.Data != h {
			t.Fatal("did not restore alternate view")
		}
		calendar.Revision++
		if d.UsePlot(calendar) {
			t.Fatal("stale plot on new publication")
		}
	}
}

func TestChartDrillDown(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {887, 466}, {defaultWidth, defaultHeight}, {1440, 960}} {
		d := fixture()
		d.SelectTab("请求")
		model := d.Page.Models[0].ID
		d.Query.Model = model
		d.Page.Query = d.Query
		if size[0] == 887 {
			d.Options.PinnedRanges = []string{"yesterday", "week", "month", "lastmonth", "90d"}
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
		plot := d.Plot.Data
		if d.Options.RequestMetric != "费用" || plot == nil {
			t.Fatal("metric missing")
		}
		canvas, ok := tt.Find("请求分析图")
		if !ok {
			t.Fatal("calendar missing")
		}
		tt.ClickAt(canvas.X+canvas.W*.5, canvas.Y+canvas.H*.5)
		pick := d.Query.Pick
		if !pick.Active() || d.Query.Period != usage.Today || d.Query.Model != model {
			t.Fatalf("pick failed %v %v", size, d.Query)
		}
		d.Page.Query = d.Query
		tt.Frame()
		if !tt.HasText(ledger.IntervalLabel(pick)+"  ×") || d.Plot.Data != plot {
			t.Fatal("lost selection or chart")
		}
		if !slices.ContainsFunc(plot.Bins, func(b stats.Bin) bool { return b.Span == pick }) {
			t.Fatal("day is not in calendar")
		}
		d.SelectTab("额度")
		d.Back(false)
		if d.Query.Pick != pick {
			t.Fatal("history lost picked date")
		}
		tt.Frame()
		clickOn(t, tt, "取消时段筛选")
		if d.Query.Pick.Active() || d.Query.Model != model {
			t.Fatal("day removal lost filter")
		}
		d.Page.Query = d.Query
		tt.Frame()
		canvas, _ = tt.Find("请求分析图")
		tt.ClickAt(canvas.X+canvas.W*.5, canvas.Y+canvas.H*.5)
		d.Page.Query = d.Query
		tt.Frame()
		if !d.Query.Pick.Active() {
			t.Fatal("second day click ignored")
		}
		canvas, _ = tt.Find("请求分析图")
		tt.ClickAt(canvas.X+canvas.W*.5, canvas.Y+canvas.H*.5)
		if d.Query.Pick.Active() {
			t.Fatal("clicking the same day twice must unpick it")
		}
		d.Page.Query = d.Query
		tt.Frame()
		clickOn(t, tt, "请求热力图")
		if d.Options.RequestChart != "" {
			t.Fatal("cannot close plot")
		}
		fixtureRequestChart(d, false)
		tt.Frame()
		canvas, _ = tt.Find("请求分析图")
		tt.ClickAt(canvas.X+canvas.W*.01, canvas.Y+canvas.H*.5)
		if d.Query.Pick != d.Plot.Data.Bins[0].Span {
			t.Fatalf("trend did not pick one hour: %v", d.Query)
		}
		tt.Key(0, ui.KeyEscape)
		if d.Query.Pick.Active() {
			t.Fatal("Escape must unpick time before leaving")
		}
		d.Page.Query = d.Query
		d.RequestList.ScrollTo(45, ui.Start)
		tt.Frame()
		tt.Frame()
		clickOn(t, tt, "请求 44")
		if d.Inspected == nil || d.Selected != 43 {
			t.Fatalf("chart header shifted selection to %d", d.Selected)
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
	f := ledger.RangeForm(q, now)
	if !f.Timed || !f.From.Equal(start) || !f.To.Equal(end) {
		t.Fatalf("wrong bucket %+v", f)
	}
	for _, q := range []stats.Query{q, {Period: usage.All, Since: now.UnixNano()}, {Period: usage.All, Before: now.UnixNano()}, {Period: period}} {
		d := fixture()
		d.Query = q
		d.OpenFilters()
		d.Filters.Extra.Computer = usage.ThisComputer
		d.ApplyFilters()
		q.Computer = usage.ThisComputer
		if d.Query != q {
			t.Fatalf("lost active window %v -> %v", q, d.Query)
		}
	}
}

func TestActivityNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, 887, 593)
	clickOn(t, tt, "用量 会话")
	d.SessionScroll.Y = 185
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("窗口")
	if d.ActivitySearch != "窗口" || !d.ActivityListMode || len(d.ActivityRows) != 1 {
		t.Fatalf("search=%q list=%v matches=%d", d.ActivitySearch, d.ActivityListMode, len(d.ActivityRows))
	}
	clickOn(t, tt, "返回统计")
	if d.ActivityListMode || d.ActivitySearch != "窗口" || d.SessionScroll.Y != 185 {
		t.Fatal("switching to stats lost the recent search or the prior scroll position")
	}
	clickOn(t, tt, "会话列表")
	if d.ActivitySearch != "窗口" || !d.ActivityListMode || len(d.ActivityRows) != 1 {
		t.Fatal("the recent list did not restore its search")
	}
	tt.Key(0, ui.KeyEscape)
	if d.ActivitySearch != "" || !d.ActivityListMode {
		t.Fatal("Escape should clear the search first")
	}
	tt.Key(0, ui.KeyEscape)
	if d.ActivityListMode || d.SessionScroll.Y != 185 {
		t.Fatalf("lost stats position: %v", d.SessionScroll.Y)
	}
	d.SessionScroll.Y = 0
	tt.Frame()
	clickOn(t, tt, "会话列表")
	clickOn(t, tt, "展开会话用量 "+d.ActivityRows[0].Hash())
	if d.RecentKey != d.ActivityRows[0].Key() || !tt.HasText("整段会话") || d.Dialog != nil {
		t.Fatal("session cost did not expand a breakdown in place")
	}
	tt.Key(0, ui.KeyEscape)
	if d.RecentKey != "" || !d.ActivityListMode {
		t.Fatal("escape should collapse the breakdown first")
	}
	clickOn(t, tt, "会话上下文 "+d.ActivityRows[0].Hash())
	if d.Tab != "上下文" || d.Focus.Hash != d.ActivityRows[0].Hash() {
		t.Fatal("context did not target the selected session")
	}
	tt.Key(0, ui.KeyEscape)
	if d.Tab != "会话" || !d.ActivityListMode {
		t.Fatal("context did not return to recent activity")
	}
}

func TestRequestPageJump(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := fixture()
	d.SelectTab("请求")
	q := stats.Query{Period: usage.All, Provider: "alpha", Outcome: "failed", Search: "test"}
	d.Query, d.Page.Query, d.Page.Total = q, q, 80001
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "跳转到指定页")
	tt.Type("802")
	tt.Key(0, ui.KeyEnter)
	if d.Dialog == nil || d.Dialog.Issue == "" || d.Query != q {
		t.Fatal("out-of-range page changed the request list")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyG)
	tt.Type("801")
	tt.Key(0, ui.KeyEnter)
	q.Offset = 80000
	if d.Dialog != nil || d.Query != q {
		t.Fatalf("jump to partial last page lost filters: %+v", d.Query)
	}
}

func TestRequestFilterHistory(t *testing.T) {
	d := fixture()
	d.preferredPeriod = usage.Today
	d.SelectTab("请求")
	manual := stats.Query{Period: usage.Today, Provider: "alpha", Model: "manual", Offset: 100}
	d.FilterRequests(manual)
	d.SelectTab("概览")
	d.GroupRequests("模型", stats.Group{ID: "jump", Provider: "beta"})
	temporary := stats.Query{Period: usage.Today, Model: "jump", Provider: "beta"}
	if d.Query != temporary || !d.RequestJump {
		t.Fatal("ranking did not isolate its filter", d.Query)
	}
	d.SearchRequests("one")
	temporary.Search, manual.Search = "one", "one"
	manual.Offset = 0
	temporary.Outcome, manual.Outcome = "retried", "retried"
	temporary.MinTTFT, manual.MinTTFT = 750, 750
	temporary.MaxTPS, manual.MaxTPS = 24.5, 24.5
	d.FilterRequests(temporary)
	d.SelectTab("额度")
	d.Back(false)
	if d.Query != temporary || !d.RequestJump {
		t.Fatal("back lost the temporary list", d.Query)
	}
	d.Back(true)
	d.SelectTab("请求")
	if d.Query != manual || d.RequestJump {
		t.Fatal("the ranking replaced a manual filter", d.Query)
	}
	d.SelectTab("会话")
	d.Requests(stats.Query{Period: usage.All, Session: "s", Since: 111, Before: 222})
	d.SelectTab("概览")
	if d.Query.Period != usage.Today {
		t.Fatal("the session changed the overview period")
	}
	d.ChoosePeriod(usage.Week, "")
	d.SelectTab("请求")
	manual.Period = usage.Week
	if d.Query != manual {
		t.Fatal("period change lost the manually picked dimensions", d.Query)
	}
	d.Requests(stats.Query{Period: usage.Week, Route: 33, Caller: "caller"})
	d.ResetRequestFilters()
	d.SelectTab("概览")
	d.SelectTab("请求")
	if !d.Query.Overview() || d.RequestJump {
		t.Fatal("reset restored an old filter", d.Query)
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
	if _, folded := d.SplitClients(clients[:20], 10000, now); len(folded) != 0 {
		t.Fatalf("one client was placed in Other: %v", folded)
	}
	clients[5].Input, clients[4].Last = 75, now.Add(-72*time.Hour)
	keep, folded := d.SplitClients(clients, 10000, now)
	if len(keep) != 18 || len(folded) != 4 {
		t.Fatalf("folded %v", folded)
	}
	for i, id := range []string{"5", "9", "20", "21"} {
		if folded[i].ID != id {
			t.Fatalf("folded %v", folded)
		}
	}
}

func TestUsageRefreshHint(t *testing.T) {
	widgets.LoadDesign()
	d := overviewFixture()
	tt := ui.NewTester(d.view, 887, 593)
	const active = "窗口在前台时，按所选间隔检查本机用量。"
	const batched = active + "\n持续有新请求时，约每 30 秒刷新一次。"
	for _, tc := range []struct{ interval, want string }{
		{"", batched}, {"5", batched}, {"10", batched},
		{"30", active}, {"300", active},
		{"0", "自动检查已关闭，仍可手动刷新本机用量。"},
	} {
		d.Options.RefreshEvery = tc.interval
		tt.Frame()
		button, ok := tt.Access("用量刷新间隔")
		if !ok || button.Description != tc.want {
			t.Fatalf("interval %q: %q", tc.interval, button.Description)
		}
		if ledger, ok := tt.Access("刷新本机账本"); !ok || !strings.Contains(ledger.Description, tc.want) {
			t.Fatalf("ledger interval %q: %q", tc.interval, ledger.Description)
		}
		if tc.interval == "" {
			r := button.Bounds
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(widgets.TipDelay + time.Millisecond)
			if !tt.HasText(button.Description) {
				t.Fatal("missing usage check tooltip")
			}
			saveUIPreview(t, tt, "usage-refresh")
			tt.Move(0, 0)
		}
	}
}

func TestOverviewControls(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Options.Lines = true
	tt := ui.NewTester(d.view, 887, 593)
	clickOn(t, tt, "用量刷新间隔")
	clickOn(t, tt, "30 秒")
	if d.RefreshInterval() != 30*time.Second {
		t.Fatal("refresh interval not applied")
	}
	clickOn(t, tt, "Token 明细")
	if !tt.HasText(widgets.Number(d.Page.Sum.Reasoning)) || !tt.HasText(widgets.Number(d.Page.Sum.Write)) {
		t.Fatal("exact token amounts are missing")
	}
	clickOn(t, tt, "查看推理 Token趋势")
	if d.TokenDetailsOpen || d.TrendMetric != "推理 Token" {
		t.Fatal("reasoning trend did not open")
	}
	// The share panel follows the trend vertically in narrow layouts.
	share, ok := tt.Find("占比维度")
	if !ok {
		t.Fatal("share controls missing")
	}
	d.OverviewScroll.Y = max(0, share.Y-160)
	tt.Frame()
	clickOn(t, tt, "占比维度")
	clickOn(t, tt, "Agent占比")
	clickOn(t, tt, "占比指标")
	clickOn(t, tt, "按 请求")
	clickOn(t, tt, "Agent占比 Codex")
	if d.Query.Agent != "Codex" || !d.RequestJump {
		t.Fatal("share did not open a scoped request list")
	}
	tt.Key(0, ui.KeyEscape)
	if d.Tab != "概览" || d.Options.ShareMetric != "请求" || d.Options.ShareKind != "Agent" {
		t.Fatal("return did not preserve the share selection")
	}
	clickOn(t, tt, "用量 额度")
	d.Options.QuotaTable = true
	tt.Frame()
	clickOn(t, tt, "全部展开")
	if !d.TableAll {
		t.Fatal("quota rows did not expand")
	}
	clickOn(t, tt, "全部折叠")
	if d.TableAll {
		t.Fatal("quota rows stayed open")
	}
}

func TestOverviewQuotaLayout(t *testing.T) {
	widgets.LoadDesign()
	for _, top := range []bool{false, true} {
		d := fixture()
		d.preferTopNav = top
		d.Options.Lines = true
		tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
		plot, ok := tt.Find("对比趋势")
		if !ok {
			t.Fatal("missing overview plot")
		}
		heading, ok := tt.Find("概览账号额度")
		if !ok || heading.Y < plot.Y+plot.H {
			t.Fatalf("quota header %v should follow the trend %v", heading, plot)
		}
		metrics := []string{"请求次数趋势", "预估费用趋势", "缓存命中率趋势", "平均首字耗时趋势"}
		for i, q := range d.Quotas {
			cell, found := tt.Find("额度 " + allowance.CardID(q))
			metric, ok := tt.Find(metrics[i])
			if !found || !ok || cell.X != metric.X || cell.Y < heading.Y+heading.H || cell.Y+cell.H > defaultHeight {
				t.Fatalf("top=%v: account %s at %v should fit below the plot and align with %v", top, q.Name, cell, metric)
			}
		}
	}
}

func TestOverviewQuotaHover(t *testing.T) {
	widgets.LoadDesign()
	for _, zoom := range []int{100, 125, 150} {
		d := mixedQuotaFixture()
		d.Tab, d.zoomPercent = "概览", zoom
		d.Options.Lines = true
		tt := ui.NewTester(d.view, 1020*zoom/100, 680*zoom/100)
		q := d.Quotas[0]
		cell, ok := tt.Find("额度 " + allowance.CardID(q))
		value, found := tt.Find("44.0%")
		if !ok || !found || cell.X+cell.W-value.X-value.W < 7 || cell.Y+cell.H-value.Y-value.H < 6 {
			t.Fatalf("zoom %d: reading %v too close to the hover bounds %v", zoom, value, cell)
		}
		_, _, tip := d.QuotaReading(q)
		if !strings.Contains(tip, "\n7 天   已用 44.0%\n") {
			t.Fatalf("reset clock should start on its own line: %s", tip)
		}
		tt.Move(cell.X+cell.W-7, cell.Y+cell.H-7)
		tt.Advance(widgets.TipDelay - time.Millisecond)
		if tt.HasText(tip) {
			t.Fatal("quota details visible before the hover delay")
		}
		tt.Advance(20 * time.Millisecond)
		saveUIPreview(t, tt, fmt.Sprintf("overview-quota-hover-%d", zoom))
		bubble, ok := tt.Find(tip)
		if !ok || bubble.Y+bubble.H > cell.Y-12 {
			t.Fatalf("zoom %d: tip %v overlaps card %v or is missing", zoom, bubble, cell)
		}
	}
}

func TestOverviewQuotaAccess(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		p := d.Page
		d.Page = nil
		q := d.Quotas[0]
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "概览账号额度")
		if !d.Options.ExpandQuota || !tt.HasText("69.0%") {
			t.Fatal("cached allowances should be usable before the ledger is ready")
		}
		clickOn(t, tt, "已用")
		if !tt.HasText("31.0%") {
			t.Fatal("inline allowance basis did not change")
		}
		clickOn(t, tt, "表格")
		clickOn(t, tt, "全部展开")
		if !d.TableAll || !d.Options.QuotaTable {
			t.Fatal("could not control quota rows without leaving the overview")
		}
		d.Page = p
		tt.Frame()
		clickOn(t, tt, "概览账号额度")
		d.QuotaQuery = "unrelated"
		clickOn(t, tt, "额度 "+allowance.CardID(q))
		if d.Tab != "额度" || d.QuotaJump != "" || d.QuotaQuery != "" || d.TableExpanded[allowance.CardID(q)] == d.TableAll {
			t.Fatal("direct account jump failed")
		}
	}
}

func TestOverviewHiddenClients(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Options.HiddenAgents = []string{"Codex"}
	d.Options.Sorts = map[string]string{"Agent": "费用"}
	d.Page.Agents[1].Cost, d.Page.Agents[1].Unpriced = 0, 1
	d.OverviewScroll.Y = 440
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
	if slices.Contains(d.Options.HiddenAgents, "Codex") {
		t.Fatal("client still hidden")
	}
	clickOn(t, tt, "Agent Codex")
	if d.Query.Agent != "Codex" || !d.RequestJump {
		t.Fatal("the restored row did not open its requests")
	}
}

func TestPickerKeyboardScroll(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	for i := range 40 {
		d.Page.Models = append(d.Page.Models, stats.Group{ID: fmt.Sprintf("model%03d", i)})
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "用量 请求")
	clickOn(t, tt, "全部模型")
	for range 22 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	first, last := d.Picker.List.Visible()
	if first == 0 || first > 22 || last < 22 {
		t.Fatalf("keyboard cursor scrolled out of view: %d..%d, %d", first, last, d.Picker.Cursor)
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	if d.Query.Model != "model017" {
		t.Fatal("wrong keyboard choice", d.Query.Model)
	}
	tt.Type("model03")
	tt.Key(0, ui.KeyEnter)
	if d.Query.Model != "model017"+usage.PickSep+"model030" {
		t.Fatal("search did not reset the keyboard cursor", d.Query.Model)
	}
	tt.Key(0, ui.KeyEscape)
	clickOn(t, tt, "用量 会话")
	if d.Picker.Open || len(d.Picker.Options) != 0 {
		t.Fatal("a stale picker followed the page")
	}
}

func TestActivityLongList(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	x := d.Activity.Data
	for i := range 2100 {
		s := x.List.Sessions[0]
		s.ID = fmt.Sprintf("long-%04d", i)
		s.Title = "会话 " + s.ID
		x.Matching = append(x.Matching, &s)
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "用量 会话")
	clickOn(t, tt, "会话列表")
	d.SessionRows.ScrollTo(2000, ui.Start)
	tt.Frame()
	tt.Frame()
	if first, _ := d.SessionRows.Visible(); first < 1990 {
		t.Fatalf("list did not scroll deeply: %d", first)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("nothingmatches")
	if len(d.ActivityRows) != 0 || !tt.HasText("没有符合搜索条件的会话") {
		t.Fatal("zero matches did not display the empty list")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("long-2001")
	if len(d.ActivityRows) != 1 || d.ActivityRows[0].ID != "long-2001" {
		t.Fatalf("failed to restore search focus, %q %d results", d.ActivitySearch, len(d.ActivityRows))
	}
	clickOn(t, tt, "会话上下文 "+d.ActivityRows[0].Hash())
	tt.Key(0, ui.KeyEscape)
	if d.ActivitySearch != "long-2001" || !d.ActivityListMode || len(d.ActivityRows) != 1 {
		t.Fatal("lost the selected conversation on back")
	}
}
