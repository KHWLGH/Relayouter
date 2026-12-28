package desktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestReplaceLoadingSheet(t *testing.T) {
	d := newDesktop()
	d.Ctx, d.Win = t.Context(), &mygo.Window{}
	started := make(chan context.Context, 1)
	released := make(chan struct{})
	d.Prepare("读取详情", func(ctx context.Context) (*core.Sheet, error) {
		started <- ctx
		<-ctx.Done()
		return &core.Sheet{Dismiss: func() { close(released) }}, nil
	})
	ctx := <-started
	next := &core.Sheet{Title: "另一个面板"}
	d.PromptSheet(next)
	if ctx.Err() == nil {
		t.Fatal("replacing a sheet left its read running")
	}
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("late preparation result leaked its resources")
	}
	if !d.Showing(next) {
		t.Fatal("late result replaced the new sheet")
	}
}

// A row opened from the overview must select that request in the inspector.
// Dismissing the filter drawer must preserve both the selection and period.
func TestInspectRequest(t *testing.T) {
	widgets.LoadDesign()
	q := stats.Query{Period: usage.All}
	p := &stats.Page{
		Query: q, Updated: time.Now(), Total: 2,
		Rows: []stats.Request{{Model: "first", Code: 200}, {Model: "second", Code: 429}},
	}
	d := newDesktop()
	d.Ctx, d.Section, d.Tab, d.Query, d.Page = t.Context(), "01-Usage", "概览", q, p
	tester := ui.NewTester(d.view, 1440, 960)
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	click("second")
	if d.Section != "02-Requests" || d.Selected != 1 || d.Inspected == nil || d.Inspected.Model != "second" {
		t.Fatal("inspector opened on the wrong request")
	}
	tester.Key(0, ui.KeyEscape)
	if d.Inspected != nil || d.Selected != 1 {
		t.Fatal("Esc lost the inspected request")
	}
	click("筛选")
	if !d.ShowFilters {
		t.Fatal("drawer did not open")
	}
	click("取消")
	if d.ShowFilters || d.Selected != 1 || d.Query != q {
		t.Fatal("cancel changed the current request")
	}
	click("失败")
	if d.Query.Outcome != "failed" || d.Query.Period != usage.All {
		t.Fatal("outcome filter lost period")
	}
}

func TestSmallWindow(t *testing.T) {
	opts := newDesktop().initialWindow(mygo.Rectangle{Width: 1920, Height: 1040})
	if opts.Width != 660 || opts.Height != 600 || opts.MinWidth != 560 || opts.MinHeight != 420 || opts.TitleBarStyle != mygo.TitleBarHidden || !opts.HideWindowButtons {
		t.Fatalf("initial window %dx%d, custom caption missing or wrong size", opts.Width, opts.Height)
	}
	for _, screen := range []mygo.Rectangle{{Width: 1024, Height: 550}, {Width: 680, Height: 455}} {
		small := newDesktop().initialWindow(screen)
		if small.Width > screen.Width || small.Height > screen.Height || small.MinWidth > small.Width || small.MinHeight > small.Height {
			t.Fatal("window outside available space")
		}
	}
	widgets.LoadDesign()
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
		if d.Sub != "网关密钥" || d.Section != "Gateway" || d.Dialog != nil || !tester.HasText("复制密钥") {
			t.Fatal("gateway controls must open from the rail")
		}
		clickOn(t, tester, "后退")
		if d.Section != "01-Usage" {
			t.Fatal("back did not restore overview")
		}
		clickOn(t, tester, "路由组")
		if d.Sub != "路由组" || d.Dialog != nil || !tester.HasText("会话亲和性") {
			t.Fatal("group controls must open from the rail")
		}
		clickOn(t, tester, "资源库")
		clickOn(t, tester, "分配")
		if d.Dialog == nil || d.Dialog.Submit != "保存分配" {
			t.Fatal("assignment should be one action")
		}
		clickOn(t, tester, "取消")
		clickOn(t, tester, "编辑")
		if d.Dialog == nil || d.Dialog.Title != "技能文件" {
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
	widgets.LoadDesign()
	d := fixture()
	tester := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tester, "请求记录")
	if len(d.Previous) != 1 || d.Sub != "" {
		t.Fatal("request list should take a single click")
	}
	clickOn(t, tester, "失败")
	clickOn(t, tester, "近 7 天")
	clickOn(t, tester, "近 30 天")
	if len(d.Previous) != 1 || d.Query.Outcome != "failed" || d.Query.Period != usage.Month {
		t.Fatal("period or filters added history")
	}
	// A native render without a database can install the matching page directly.
	d.Page.Query = d.Query
	tester.Frame()
	clickOn(t, tester, "筛选")
	clickOn(t, tester, "查看请求")
	if len(d.Previous) != 1 || d.ShowFilters {
		t.Fatal("applying advanced filters added history")
	}
	d.RequestList.ScrollTo(42, ui.Start)
	tester.Frame()
	first, last := d.RequestList.Visible()
	if first < 40 || last >= stats.PageSize-1 || last-first > 17 {
		t.Fatalf("not virtualized: %d..%d", first, last)
	}
	clickOn(t, tester, "请求 45")
	if d.Selected != 44 {
		t.Fatalf("selected %d", d.Selected)
	}
	clickOn(t, tester, "打开请求路由")
	if d.Live || d.RouteID != d.Page.Rows[44].Route || d.RouteMenu.Selected != inspector.RouteKey(d.RouteID) {
		t.Fatal("did not open exact history")
	}
	route := d.RouteID
	clickOn(t, tester, "请求路由")
	if !d.Live || d.RouteID != 0 {
		t.Fatal("rail did not return to live routing")
	}
	clickOn(t, tester, "后退")
	if d.Live || d.RouteID != route {
		t.Fatal("back did not restore exact history")
	}
	clickOn(t, tester, "后退")
	if d.Inspected == nil || d.Inspected.Route != route {
		t.Fatal("history must restore the exact request detail")
	}
	tester.Key(0, ui.KeyEscape)
	again, _ := d.RequestList.Visible()
	if d.Sub != "" || d.Selected != 44 || d.Query.Outcome != "failed" || d.Query.Period != usage.Month || again != first {
		t.Fatalf("wrong request after return: %d, list %d vs %d", d.Selected, again, first)
	}
	clickOn(t, tester, "后退")
	if d.Section != "01-Usage" || len(d.Previous) != 0 {
		t.Fatal("filter changes polluted the back stack")
	}
}

func TestUnavailableRoute(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Section, d.Sub = "02-Requests", "请求路由"
	d.Live = false
	d.RouteID = 602
	d.Trace.Data.Missing = true
	tester := ui.NewTester(d.view, defaultWidth, defaultHeight)
	if !tester.HasText("#602") || tester.HasText("关联请求") {
		t.Fatal("a missing route must not fall back to the latest route")
	}
}

func TestChartNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Page.Updated = d.Page.Series[23].At
	tester := ui.NewTester(d.view, defaultWidth, defaultHeight)
	rect, ok := tester.Find("模型 GPT-5.4")
	if !ok {
		t.Fatal("missing model ranking")
	}
	d.OverviewScroll.Y = rect.Y - 150
	tester.Frame()
	scroll := d.OverviewScroll.Y
	clickOn(t, tester, "模型 GPT-5.4")
	if d.Section != "02-Requests" || d.Query.Model != "GPT-5.4" || d.Dialog != nil || d.ShowFilters {
		t.Fatal("model should lead directly to requests")
	}
	clickOn(t, tester, "后退")
	if d.OverviewScroll.Y != scroll {
		t.Fatal("overview lost the ranking location")
	}
	d.OverviewScroll.Y = 0
	tester.Frame()
	chart, ok := tester.Find("Token 分布")
	if !ok {
		t.Fatal("missing Token chart")
	}
	tester.ClickAt(chart.X+chart.W*.35, chart.Y+chart.H*.5)
	if d.Section != "02-Requests" || d.Query.Before-d.Query.Since != int64(time.Hour) {
		t.Fatalf("wrong trend range: %v", d.Query)
	}
}

func TestWindowZoomAndNavigation(t *testing.T) {
	widgets.LoadDesign()
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	cfg := filepath.Join(dir, "Relayouter")
	if err := os.MkdirAll(cfg, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "window.json"), []byte(`{"Width":900,"Height":610,"Zoom":0,"Usage":{"LastTab":"会话"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	d := fixture()
	d.loadPreferences()
	work := mygo.Rectangle{Width: 1600, Height: 900}
	opts := d.initialWindow(work)
	if opts.Width != 900 || opts.Height != 610 || d.zoomPercent != 100 || d.Options.LastTab != "会话" {
		t.Fatalf("older window preferences lost: %d × %d, %d%%", opts.Width, opts.Height, d.zoomPercent)
	}
	tt := ui.NewTester(d.view, 900, 610)
	width := d.ContentWidth
	tt.Key(ui.Cmd, ui.KeyMinus)
	if d.zoomPercent != 90 || d.ContentWidth <= width {
		t.Fatal("zoom out did not reflow the view")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEqual)
	tt.Key(ui.Cmd, ui.KeyEqual)
	if d.zoomPercent != 110 || d.ContentWidth >= width {
		t.Fatal("zoom in did not reflow the view")
	}
	tt.Key(ui.Cmd, ui.KeyB)
	if !d.expandRail {
		t.Fatal("sidebar did not expand")
	}
	again := newDesktop()
	again.loadPreferences()
	if again.zoomPercent != 110 || !again.expandRail || again.Options.LastTab != "会话" {
		t.Fatal("restart lost window or usage preferences")
	}
	tt.Key(ui.Cmd, ui.Key0)
	if d.zoomPercent != 100 {
		t.Fatal("zoom reset failed")
	}
	d.resetWindow()
	if opts = d.initialWindow(work); opts.Width != defaultWidth || opts.Height != defaultHeight || !d.railCollapsed(defaultWidth) {
		t.Fatal("reset lost the default navigation or size")
	}
	for _, zoom := range zoomSteps {
		d.setZoom(zoom)
		opts = d.initialWindow(work)
		tt = ui.NewTester(d.view, opts.MinWidth, opts.MinHeight)
		clickOn(t, tt, "用量 额度")
		if d.Tab != "额度" {
			t.Fatalf("wrong pointer target at %d%%", zoom)
		}
		clickOn(t, tt, "用量 概览")
	}
}
