package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// A row opened from the overview must select that request in the inspector.
// Dismissing the filter drawer must preserve both the selection and period.
func TestInspectRequest(t *testing.T) {
	loadDesign()
	q := stats.Query{Period: usage.All}
	p := &stats.Page{
		Query: q, Updated: time.Now(), Total: 2,
		Rows: []stats.Request{{Model: "first", Code: 200}, {Model: "second", Code: 429}},
	}
	d := &desktop{ctx: t.Context(), section: "01-Usage", tab: "概览", query: q, page: p}
	tester := ui.NewTester(d.view, 1440, 960)
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	click("second")
	if d.section != "02-Requests" || d.selected != 1 || d.inspected == nil || d.inspected.Model != "second" {
		t.Fatal("inspector opened on the wrong request")
	}
	tester.Key(0, ui.KeyEscape)
	if d.inspected != nil || d.selected != 1 {
		t.Fatal("Esc lost the inspected request")
	}
	click("筛选")
	if !d.showFilters {
		t.Fatal("drawer did not open")
	}
	click("取消")
	if d.showFilters || d.selected != 1 || d.query != q {
		t.Fatal("cancel changed the current request")
	}
	click("失败")
	if d.query.Outcome != "failed" || d.query.Period != usage.All {
		t.Fatal("outcome filter lost period")
	}
}

func TestSmallWindow(t *testing.T) {
	opts := initialWindow(mygo.Rectangle{Width: 1920, Height: 1040})
	if opts.Width != 900 || opts.Height != 600 || opts.TitleBarStyle != mygo.TitleBarHidden || !opts.HideWindowButtons {
		t.Fatalf("initial window %dx%d, custom caption missing or wrong size", opts.Width, opts.Height)
	}
	for _, screen := range []mygo.Rectangle{{Width: 1024, Height: 550}, {Width: 680, Height: 455}} {
		small := initialWindow(screen)
		if small.Width > screen.Width || small.Height > screen.Height || small.MinWidth > small.Width || small.MinHeight > small.Height {
			t.Fatal("window outside available space")
		}
	}
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}, {720, 480}, {850, 540}, {880, 520}, {887, 593}} {
		d := fixture()
		tester := ui.NewTester(d.view, size[0], size[1])
		for _, title := range []string{"关闭窗口", "切换侧栏", "网关密钥", "路由组", "请求路由", "插件", "设置", "刷新本机账本", "近 30 天"} {
			rect, ok := tester.Find(title)
			if !ok || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(size[0])+1 || rect.Y+rect.H > float32(size[1])+1 {
				t.Errorf("%v %s outside viewport: %v %v", size, title, rect, ok)
			}
		}
		clickOn(t, tester, "网关密钥")
		if d.sub != "网关密钥" || d.section != "Gateway" || d.dialog != nil || !tester.HasText("复制密钥") {
			t.Fatal("gateway controls must open from the rail")
		}
		clickOn(t, tester, "后退")
		if d.section != "01-Usage" {
			t.Fatal("back did not restore overview")
		}
		clickOn(t, tester, "路由组")
		if d.sub != "路由组" || d.dialog != nil || !tester.HasText("会话亲和性") {
			t.Fatal("group controls must open from the rail")
		}
		clickOn(t, tester, "资源库")
		clickOn(t, tester, "分配")
		if d.dialog == nil || d.dialog.submit != "保存分配" {
			t.Fatal("assignment should be one action")
		}
		clickOn(t, tester, "取消")
		clickOn(t, tester, "编辑")
		if d.dialog == nil || d.dialog.title != "技能文件" {
			t.Fatal("editor should open directly")
		}
	}
}

func clickOn(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	if err := tester.Click(name); err != nil {
		t.Fatal(err)
	}
}

func TestRequestNavigation(t *testing.T) {
	loadDesign()
	d := fixture()
	tester := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tester, "请求记录")
	if len(d.previous) != 1 || d.sub != "" {
		t.Fatal("request list should take a single click")
	}
	clickOn(t, tester, "失败")
	clickOn(t, tester, "近 7 天")
	clickOn(t, tester, "近 30 天")
	if len(d.previous) != 1 || d.query.Outcome != "failed" || d.query.Period != usage.Month {
		t.Fatal("period or filters added history")
	}
	// A native render without a database can install the matching page directly.
	d.page.Query = d.query
	tester.Frame()
	clickOn(t, tester, "筛选")
	clickOn(t, tester, "查看请求")
	if len(d.previous) != 1 || d.showFilters {
		t.Fatal("applying advanced filters added history")
	}
	d.requestList.ScrollTo(42, ui.Start)
	tester.Frame()
	first, last := d.requestList.Visible()
	if first < 40 || last >= stats.PageSize-1 || last-first > 17 {
		t.Fatalf("not virtualized: %d..%d", first, last)
	}
	clickOn(t, tester, "请求 45")
	if d.selected != 44 {
		t.Fatalf("selected %d", d.selected)
	}
	clickOn(t, tester, "打开请求路由")
	if d.live || d.routeID != d.page.Rows[44].Route || d.routeMenu.selected != routeKey(d.routeID) {
		t.Fatal("did not open exact history")
	}
	route := d.routeID
	clickOn(t, tester, "请求路由")
	if !d.live || d.routeID != 0 {
		t.Fatal("rail did not return to live routing")
	}
	clickOn(t, tester, "后退")
	if d.live || d.routeID != route {
		t.Fatal("back did not restore exact history")
	}
	clickOn(t, tester, "后退")
	if d.inspected == nil || d.inspected.Route != route {
		t.Fatal("history must restore the exact request detail")
	}
	tester.Key(0, ui.KeyEscape)
	again, _ := d.requestList.Visible()
	if d.sub != "" || d.selected != 44 || d.query.Outcome != "failed" || d.query.Period != usage.Month || again != first {
		t.Fatalf("wrong request after return: %d, list %d vs %d", d.selected, again, first)
	}
	clickOn(t, tester, "后退")
	if d.section != "01-Usage" || len(d.previous) != 0 {
		t.Fatal("filter changes polluted the back stack")
	}
}

func TestUnavailableRoute(t *testing.T) {
	loadDesign()
	d := fixture()
	d.section, d.sub = "02-Requests", "请求路由"
	d.live = false
	d.routeID = 602
	d.trace.data.missing = true
	tester := ui.NewTester(d.view, defaultWidth, defaultHeight)
	if !tester.HasText("#602") || tester.HasText("关联请求") {
		t.Fatal("a missing route must not fall back to the latest route")
	}
}

func TestChartNavigation(t *testing.T) {
	loadDesign()
	d := fixture()
	d.page.Updated = d.page.Series[23].At
	tester := ui.NewTester(d.view, defaultWidth, defaultHeight)
	rect, ok := tester.Find("模型 GPT-5.4")
	if !ok {
		t.Fatal("missing model ranking")
	}
	d.overviewScroll.Y = rect.Y - 150
	tester.Frame()
	scroll := d.overviewScroll.Y
	clickOn(t, tester, "模型 GPT-5.4")
	if d.section != "02-Requests" || d.query.Model != "GPT-5.4" || d.dialog != nil || d.showFilters {
		t.Fatal("model should lead directly to requests")
	}
	clickOn(t, tester, "后退")
	if d.overviewScroll.Y != scroll {
		t.Fatal("overview lost the ranking location")
	}
	d.overviewScroll.Y = 0
	tester.Frame()
	chart, ok := tester.Find("Token 分布")
	if !ok {
		t.Fatal("missing Token chart")
	}
	tester.ClickAt(chart.X+chart.W*.35, chart.Y+chart.H*.5)
	if d.section != "02-Requests" || d.query.Before-d.query.Since != int64(time.Hour) {
		t.Fatalf("wrong trend range: %v", d.query)
	}
}
