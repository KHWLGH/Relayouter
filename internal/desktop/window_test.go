package desktop

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestGatewayStopReview(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := fixture()
	stops := 0
	run := &core.LocalGateway{Server: &gateway.Server{}, Stop: func() { stops++ }}
	d.Running = run
	catalog := &connections.AgentCatalog{
		Items: []widgets.Item{{ID: "codex"}},
		Agents: map[string]connections.AgentInfo{
			"codex": {ID: "codex", Name: "Codex", Connected: true, Hidden: true},
		},
	}
	d.reviewGatewayStop(run, catalog)
	if d.Dialog == nil || stops != 0 {
		t.Fatal("hidden client missed by stop review")
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if _, ok := tt.Find("预览恢复 codex"); !ok {
		t.Fatal("no restore action for hidden client")
	}
	d.Running = &core.LocalGateway{Server: &gateway.Server{}, Stop: func() { stops++ }}
	d.Dialog.SubmitLocal()
	if stops != 0 || d.Dialog == nil || d.Dialog.Issue == "" {
		t.Fatal("stale confirmation could stop a different listener")
	}
	d.PromptSheet(nil)
	d.Running = run
	d.reviewGatewayStop(run, catalog)
	d.Dialog.SubmitLocal()
	if stops != 1 || !d.GatewayBusy || d.Dialog != nil || d.manualGateway {
		t.Fatal("temporary stop changed startup preference or left the listener running")
	}
	d.GatewayBusy = false
	d.reviewGatewayStop(run, &connections.AgentCatalog{})
	if stops != 2 || d.Dialog != nil {
		t.Fatal("idle gateway without clients should stop immediately")
	}
}

func TestBannerMotion(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Foreground = true
	builds := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		d.view(c)
	}, defaultWidth, defaultHeight)
	frame := func() []byte { return bytes.Clone(tt.Image().Pix) }
	moving := func() bool {
		t.Helper()
		before := frame()
		tt.Advance(180 * time.Millisecond)
		return !bytes.Equal(before, tt.Image().Pix)
	}
	initial := builds
	if !moving() || builds != initial {
		t.Fatalf("expected a paint-only rain frame, view builds %d -> %d", initial, builds)
	}
	d.pauseMonitor()
	tt.Frame()
	if moving() {
		t.Fatal("rain kept moving while the window was inactive")
	}
	d.resumeMonitor()
	tt.Frame()
	if !moving() {
		t.Fatal("rain did not resume with the window")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if moving() {
		t.Fatal("ignored Windows reduced motion")
	}
	d.ReduceMotion = true
	tt.SetPreferences(ui.Preferences{})
	if moving() {
		t.Fatal("ignored the saved reduced motion setting")
	}
	d.ReduceMotion = false
	d.OverviewScroll.Y = 380
	tt.Frame()
	if moving() {
		t.Fatal("rain painted outside the visible banner")
	}
}

func TestCanceledPickerKeepsDraft(t *testing.T) {
	d := newDesktop()
	d.Ctx = t.Context()
	parent := &core.Sheet{Title: "管理"}
	d.PromptSheet(parent)
	closed, saved := false, false
	s := &core.Sheet{Title: "导出", Back: true, Working: true,
		Dismiss: func() { closed = true }, Success: func(string) { saved = true }}
	s.Scroll.Y = 132
	d.PromptSheet(s)
	d.Saving = true
	d.finishSheet(s, "", core.ErrPickerCanceled)
	if d.Dialog != s || len(d.parents) != 1 || d.Saving || s.Working || s.Issue != "" || s.Scroll.Y != 132 || closed || saved {
		t.Fatal("canceling file selection changed the sheet, finished the action or dropped its state")
	}
	s.Transient = true
	d.finishSheet(s, "file", nil)
	if !closed || !saved || d.Dialog != nil {
		t.Fatal("could not complete a later submission")
	}
}

func TestNestedSheets(t *testing.T) {
	widgets.LoadDesign()
	d := newDesktop()
	d.Ctx = t.Context()
	body := func(c *ui.Context) { widgets.Paragraph(c, "正文") }
	opened, closed := 0, 0
	parent := &core.Sheet{Title: "管理", Body: body, Opened: func() { opened++ }, Dismiss: func() { closed++ }}
	d.PromptSheet(parent)
	parent.Scroll.Y = 62
	ctx, cancel := context.WithCancel(t.Context())
	d.cancelSheet = cancel
	child := &core.Sheet{Title: "修改", Back: true, Body: body, Issue: "保留草稿"}
	d.PromptSheet(child)
	d.PromptSheet(core.Confirmation("是否保存", "确认操作", "应用", func() error { return nil }))
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		if d.Dialog != nil {
			d.renderDialog(c, 520)
		}
	}, 510, 520)
	if err := tt.Click("取消"); err != nil || d.Dialog != child || child.Issue == "" {
		t.Fatal("cancel lost draft", err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if d.Dialog != parent || opened != 1 || closed != 0 || ctx.Err() != nil {
		t.Fatalf("resume lost owner or repeated open, opened=%d dismissed=%d", opened, closed)
	}
	d.PromptSheet(child)
	d.PromptSheet(nil)
	if closed != 1 || ctx.Err() == nil || len(d.parents) != 0 {
		t.Fatal("parent ownership leaked")
	}
}

func TestUnsavedSheetNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := newDesktop()
	d.Ctx = t.Context()
	dirty, closed := true, 0
	body := func(c *ui.Context) { widgets.Paragraph(c, "正文") }
	form := &core.Sheet{Title: "编辑", Body: body, Dirty: func() bool { return dirty },
		Apply:   func(context.Context) (string, error) { return "", nil },
		Dismiss: func() { closed++ }, Issue: "先前的校验结果"}
	d.PromptSheet(form)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		if d.Dialog != nil {
			d.renderDialog(c, 420)
		}
	}, 560, 420)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
	}
	click("取消")
	if !tt.Focused("继续编辑") {
		t.Fatal("discard must not be the default keyboard action")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("继续编辑") || d.Dialog != form || closed != 0 {
		t.Fatal("Escape discarded the editor")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if d.discard != 0 || !tt.HasText(form.Issue) || d.Dialog != form {
		t.Fatal("Escape did not return from confirmation")
	}
	tt.ClickAt(12, 190)
	tt.Frame()
	click("继续编辑")
	child := &core.Sheet{Title: "子面板", Back: true, Body: body, Apply: form.Apply}
	d.PromptSheet(child)
	tt.Frame()
	click("保存")
	if d.discard != submitChild || closed != 0 {
		t.Fatal("child submission lost pending edits in parent")
	}
	click("继续编辑")
	child.CommitsParent = true
	if d.confirmDiscard(submitChild) {
		t.Fatal("a review step would prompt to discard the draft it is saving")
	}
	child.CommitsParent = false
	click("返回上一级")
	if d.Dialog != form || d.discard != 0 {
		t.Fatal("clean child prompted for parent edits")
	}
	d.PromptSheet(child)
	tt.Frame()
	click("关闭面板")
	if d.discard != leaveAll || closed != 0 {
		t.Fatal("close missed pending parent edits")
	}
	click("继续编辑")
	if !d.confirmDiscard(leaveApp) {
		t.Fatal("quit missed pending parent edits")
	}
	tt.Frame()
	click("继续编辑")
	click("关闭面板")
	click("放弃修改")
	if d.Dialog != nil || len(d.parents) != 0 || closed != 1 {
		t.Fatal("discard did not release the stack exactly once")
	}
	dirty = false
	d.PromptSheet(form)
	tt.Frame()
	click("取消")
	if d.Dialog != nil || closed != 2 {
		t.Fatal("clean form required confirmation")
	}
}

func TestQuitDuringWriteOrFilePicker(t *testing.T) {
	d := newDesktop()
	d.Saving = true
	if !d.deferQuit() || !d.quitAfterSave {
		t.Fatal("quit interrupted an inline change")
	}
	d.finishSave(context.Canceled)
	if d.Saving || d.quitAfterSave || d.deferQuit() {
		t.Fatal("failed write kept a pending quit")
	}

	checked := false
	d.PromptSheet(&core.Sheet{Dirty: func() bool {
		checked = true
		return true
	}})
	d.PromptSheet(&core.Sheet{Back: true, Working: true, Resume: true})
	d.Saving = true
	if !d.deferQuit() || !d.quitAfterSave || checked {
		t.Fatal("quit read the parent draft during a child submission")
	}
	d.finishSave(context.Canceled)
	// A picker can be busy without a write. Its parent still needs protection.
	if !d.deferQuit() || d.quitAfterSave || !checked || d.discard != leaveApp {
		t.Fatal("native picker waiting for a nonexistent save")
	}
}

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
	next := &core.Sheet{Back: true, Title: "另一个面板"}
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

// Hold the check before its first read so both panel exits can be
// exercised with the actual update form and pending sheet.
type slowSkillHost struct {
	settingsSheetHost
	started chan context.Context
}

func (h slowSkillHost) PrepareWithProgress(title string, progress func(*ui.Context), read func(context.Context) (*core.Sheet, error)) {
	h.desktop.PrepareWithProgress(title, progress, func(ctx context.Context) (*core.Sheet, error) {
		h.started <- ctx
		<-ctx.Done()
		return read(ctx)
	})
}

func TestSkillUpdatePanelCancellation(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := newDesktop()
	d.Ctx, d.Win = t.Context(), &mygo.Window{}
	started := make(chan context.Context, 1)
	d.Library.Host = slowSkillHost{settingsSheetHost{d, t}, started}
	for _, button := range []string{"关闭面板", "取消"} {
		d.CheckSkillUpdates()
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			d.overlays(c, 660)
		}, 760, 660)
		tt.Frame()
		if err := tt.Click("开始检查"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if d.Saving || d.Dialog == nil || d.Dialog.Working || !tt.HasText("正在检查技能更新") {
			t.Fatal("manual check used a blocking save", tt.Texts())
		}
		select {
		case ctx := <-started:
			if err := tt.Click(button); err != nil || d.Dialog != nil || ctx.Err() != context.Canceled {
				t.Fatal(button, "failed to dismiss and cancel the check", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("check never started")
		}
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
	for _, size := range [][2]int{
		{defaultWidth, defaultHeight}, {minWidth, minHeight},
		{minWidth + railWidth - 1, minHeight}, {minWidth + railWidth, minHeight},
		{720, 480}, {850, 540}, {880, 520}, {887, 593},
	} {
		d := fixture()
		tester := ui.NewTester(d.view, size[0], size[1])
		for _, title := range []string{"关闭窗口", "切换侧栏", "快速查找", "用量 请求", "供应商", "网关", "插件", "设置", "刷新本机账本", "近 30 天"} {
			rect, ok := tester.Find(title)
			if !ok || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(size[0])+1 || rect.Y+rect.H > float32(size[1])+1 {
				t.Errorf("%v %s outside viewport: %v %v", size, title, rect, ok)
			}
		}
		search, _ := tester.Find("快速查找")
		clickOn(t, tester, "网关")
		if next, ok := tester.Find("快速查找"); !ok || next != search {
			t.Errorf("%v search moved when leaving usage: %v to %v", size, search, next)
		}
		clickOn(t, tester, "网关密钥")
		if d.Sub != "网关密钥" || d.Section != "Gateway" || d.Dialog != nil || !tester.HasText("复制密钥") {
			t.Fatal("gateway controls must open from the gateway tabs")
		}
		clickOn(t, tester, "后退")
		if d.Sub != "" || d.Section != "Gateway" {
			t.Fatal("back did not restore gateway status")
		}
		clickOn(t, tester, "后退")
		if d.Section != "01-Usage" {
			t.Fatal("back did not restore overview")
		}
		clickOn(t, tester, "供应商")
		clickOn(t, tester, "路由组")
		if d.Sub != "路由组" || d.Dialog != nil || !tester.HasText("会话亲和性") {
			t.Fatal("group controls must open from the provider tabs")
		}
		clickOn(t, tester, "资源库")
		clickOn(t, tester, "分配 代码审查")
		if d.Dialog == nil || d.Dialog.Title != "代码审查" || d.Dialog.Submit != "保存分配" {
			t.Fatal("assignment should be one action")
		}
		clickOn(t, tester, "取消")
		clickOn(t, tester, "编辑 代码审查")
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

func TestPrimaryNavigation(t *testing.T) {
	widgets.LoadDesign()
	for _, rail := range []bool{false, true} {
		d := fixture()
		d.preferTopNav = !rail
		tt := ui.NewTester(d.view, 910, 580)
		check := func(want string) {
			t.Helper()
			var active []string
			for _, item := range navigation {
				if d.active(item) {
					active = append(active, item.name)
				}
				if item.id == "02-Requests" {
					t.Fatalf("unexpected standalone navigation item %q", item.name)
				}
			}
			if len(active) != 1 || active[0] != want {
				t.Fatalf("sidebar %v, %s/%s: expected %q, active %v", rail, d.Section, d.Sub, want, active)
			}
		}
		clickOn(t, tt, "用量 请求")
		check("用量概览")
		clickOn(t, tt, "请求 1")
		check("用量概览")
		clickOn(t, tt, "网关")
		for _, sub := range []string{"请求路由", "脱敏记录", "网关密钥"} {
			clickOn(t, tt, sub)
			check("网关")
		}
		clickOn(t, tt, "供应商")
		clickOn(t, tt, "路由组")
		check("供应商")
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Type("请求记录")
		tt.Key(0, ui.KeyEnter)
		check("用量概览")
		if d.usageTab() != "请求" || d.Inspected != nil {
			t.Fatal("quick search must open the usage request list")
		}
	}
}

func TestOptionalPageNavigation(t *testing.T) {
	widgets.LoadDesign()
	for _, rail := range []bool{false, true} {
		d := fixture()
		d.preferTopNav = !rail
		tt := ui.NewTester(d.view, 940, 580)
		clickOn(t, tt, "资源库")
		clickOn(t, tt, "会话")
		clickOn(t, tt, "供应商")
		clickOn(t, tt, "路由组")
		d.Back(false)
		commands := func(title string) bool {
			d.find = "记忆"
			for _, item := range d.matchingCommands() {
				if item.title == title {
					return true
				}
			}
			return false
		}
		if !commands("新建记忆") {
			t.Fatal("missing library command")
		}
		d.SetDisabledPages(core.DisabledPages{Library: true, Sessions: true, Groups: true})
		tt.Frame()
		for _, title := range []string{"资源库", "作品", "会话", "路由组"} {
			if _, ok := tt.Find(title); ok {
				t.Errorf("rail=%v still displays %s", rail, title)
			}
		}
		if commands("新建记忆") || commands("记忆") || commands("在会话标题和正文中搜索") || !commands("在请求记录中搜索") {
			t.Fatal("palette kept a disabled page or lost request search")
		}
		if len(d.Previous) != 1 || len(d.Next) != 0 {
			t.Fatalf("disabled pages retained in history: %d / %d", len(d.Previous), len(d.Next))
		}
		d.OpenAgentResources("codex", "技能")
		if d.Section != "03-Providers" {
			t.Fatal("disabled library entered via agent link")
		}
		d.SetDisabledPages(core.DisabledPages{})
		tt.Frame()
		if !commands("新建记忆") {
			t.Fatal("palette failed to restore library commands")
		}
		clickOn(t, tt, "路由组")
		clickOn(t, tt, "资源库")
	}
}

func TestRequestNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tester := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tester, "用量 请求")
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
		t.Fatal("routing tab did not return to live routing")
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
	model := d.Page.Models[0].ID
	rect, ok := tester.Find("模型 " + model)
	if !ok {
		t.Fatal("missing model ranking")
	}
	d.OverviewScroll.Y = rect.Y - 150
	tester.Frame()
	scroll := d.OverviewScroll.Y
	clickOn(t, tester, "模型 "+model)
	if d.Section != "02-Requests" || d.Query.Model != model || d.Dialog != nil || d.ShowFilters {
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

func TestAgentResourceNavigation(t *testing.T) {
	d := fixture()
	d.Visit("Library", "技能")
	d.SetAgentFilter("codex")
	d.SetResourceFilters("D:/projects/example", "assigned")
	d.ResourceQuery = "代码"
	d.ResourceMenu.Search = "技"
	d.Visit("Agents", "")
	d.OpenAgentResources("claude", "MCP 服务")
	if d.Section != "Library" || d.Sub != "MCP 服务" || d.ResourceMenu.Selected != d.Sub || d.AgentFilter != "claude" || d.ResourceQuery != "" || d.ResourceMenu.Search != "" {
		t.Fatal("agent resource link did not select a clean, scoped view")
	}
	d.Back(false)
	d.Back(false)
	project, state := d.ResourceFilters()
	if d.Section != "Library" || d.Sub != "技能" || d.AgentFilter != "codex" || d.ResourceQuery != "代码" || d.ResourceMenu.Search != "技" || project != "D:/projects/example" || state != "assigned" {
		t.Fatalf("library history lost filters: %+v", d.here())
	}
	d.Back(true)
	d.Back(true)
	if d.Section != "Library" || d.Sub != "MCP 服务" || d.AgentFilter != "claude" {
		t.Fatal("forward navigation lost the selected agent")
	}
}

func TestAgentBundleNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, 560, 420)
	tt.Frame()
	clickOn(t, tt, "插件")
	if tt.HasText("Agent 插件包") || !tt.HasText("插件市场") {
		t.Fatal(tt.Texts())
	}
	clickOn(t, tt, "资源库")
	for _, pair := range []struct{ kind, want, other string }{{"Claude 插件", "团队开发工具", "项目笔记"}, {"Pi 包", "项目笔记", "团队开发工具"}} {
		clickOn(t, tt, "选择 "+pair.kind)
		if !tt.HasText(pair.want) || tt.HasText(pair.other) || tt.HasText("插件市场") {
			t.Fatal(pair.kind, tt.Texts())
		}
		clickOn(t, tt, "安装 "+pair.kind)
		if d.Dialog == nil || d.Dialog.Title != "安装 "+pair.kind {
			t.Fatal("source missing", pair.kind)
		}
		clickOn(t, tt, "关闭面板")
	}
	clickOn(t, tt, "回收站")
	clickOn(t, tt, "返回资源库")
	if d.ResourceMenu.Selected != "Pi 包" || !tt.HasText("项目笔记") {
		t.Fatal("lost selected package category")
	}
}

func TestPluginWindowLayout(t *testing.T) {
	widgets.LoadDesign()
	for _, layout := range []struct {
		width, height, zoom int
		dpi                 float32
		sidebar             bool
	}{
		{560, 420, 100, 1, false},
		{660, 600, 80, 1.5, false},
		{840, 630, 150, 2, false},
		{698, 420, 100, 1, true},
		{1047, 630, 150, 1.5, true},
	} {
		d := fixture()
		d.preferTopNav, d.zoomPercent = !layout.sidebar, layout.zoom
		d.Plugins.Busy = true
		tt := ui.NewTester(d.view, layout.width, layout.height)
		tt.SetScale(layout.dpi)
		tt.Frame()
		clickOn(t, tt, "插件")
		if !tt.HasText("正在读取插件") {
			t.Fatal("missing plugin loading state", layout)
		}
		row := func(labels ...string) ui.Rect {
			t.Helper()
			var prev ui.Rect
			for _, name := range labels {
				r, ok := tt.Find(name)
				if !ok || r.W < 20 || r.H < 16 || r.X < prev.X+prev.W-1 ||
					r.X+r.W > float32(layout.width)+1 || r.Y < 0 || r.Y+r.H > float32(layout.height)+1 ||
					prev.W > 0 && math.Abs(float64(r.Y+r.H/2-prev.Y-prev.H/2)) > 1 {
					t.Fatalf("%+v: misplaced %q %v after %v", layout, name, r, prev)
				}
				prev = r
			}
			return prev
		}
		header := row("筛选插件 应用插件", "筛选插件 已安装", "筛选插件 页面与面板", "筛选插件 内置", "筛选插件 已停用", "刷新当前页面")
		toolbar := row("搜索插件", "安装插件", "插件市场")
		if toolbar.Y < header.Y+header.H {
			t.Fatal("plugin filters overlap actions", layout)
		}
		d.Plugins.Busy = false
		clickOn(t, tt, "筛选插件 页面与面板")
		if !tt.HasText("暂无可打开的插件页面或面板") {
			t.Fatal("wrong scope after loading", layout)
		}
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("notes")
		if !tt.Focused("搜索插件") || !tt.HasText("没有匹配的插件") || toolbar != row("搜索插件", "安装插件", "插件市场") {
			t.Fatal("search changed plugin toolbar", layout)
		}
		tt.Key(0, ui.KeyEscape)
		if !tt.HasText("暂无可打开的插件页面或面板") {
			t.Fatal("plugin filter lost on Escape", layout)
		}
	}
}

func TestPluginPanelNavigation(t *testing.T) {
	widgets.LoadDesign()
	for _, width := range []int{minWidth, defaultWidth, 868, 1160} {
		d := fixture()
		d.PluginPages.Data = &[]magpieapi.PluginPage{
			{Title: "用量扩展", Slot: "usage"},
			{Title: "设置扩展", Slot: "settings"},
			{Title: "Agent 扩展", Slot: "agents"},
			{Title: "资源扩展", Replaces: "library"},
			{Title: "限定供应商面板", Slot: "provider", Providers: []string{"other"}},
		}
		tt := ui.NewTester(d.view, width, minHeight)
		for _, item := range []struct{ page, panel, control string }{
			{"用量概览", "用量扩展", "近 30 天"},
			{"设置", "设置扩展", "刷新当前页面"},
			{"Agents", "Agent 扩展", "排序与显示"},
			{"资源库", "资源扩展", "同步分配"},
		} {
			clickOn(t, tt, item.page)
			for _, name := range []string{item.panel, item.control} {
				r, ok := tt.Find(name)
				if !ok || r.X < 0 || r.W < 20 || r.X+r.W > float32(width)+1 {
					t.Errorf("%d: missing or clipped %s: %v", width, name, r)
				}
			}
		}
		clickOn(t, tt, "供应商")
		if _, ok := tt.Find("限定供应商面板"); ok {
			t.Fatal("panel shown for unrelated provider")
		}
	}
}

func TestUsagePluginControls(t *testing.T) {
	widgets.LoadDesign()
	for _, width := range []int{minWidth, 600, 644, defaultWidth, 840, 918} {
		for _, pinned := range [][]string{nil, {"yesterday", "month", "lastmonth", "week", "90d"}} {
			d := fixture()
			d.Options.PinnedRanges = pinned
			d.PluginPages.Data = &[]magpieapi.PluginPage{
				{Title: "面板一", Slot: "usage"}, {Title: "面板二", Slot: "usage"},
			}
			tt := ui.NewTester(d.view, width, minHeight)
			var right, top float32
			for _, title := range []string{"用量 上下文", "插件操作", "今天", "近 30 天", "全部", ledger.CustomPeriod} {
				r, ok := tt.Find(title)
				if !ok || r.X+r.W > float32(width)+1 || r.W < 20 || r.Y < top+15 && r.X < right-1 {
					t.Errorf("width=%d pins=%d %s bounds %v after (%.1f, %.1f)", width, len(pinned), title, r, right, top)
				}
				right, top = r.X+r.W, r.Y
			}
		}
	}
}

func TestGatewayStartupMigration(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	for _, dir := range []string{"Relayouter", "magpie"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	paused := filepath.Join(root, "magpie", "gateway-paused.json")
	if err := os.WriteFile(paused, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "Relayouter", "window.json")
	if err := os.WriteFile(path, []byte("{\"Zoom\":110,\"QuitOnClose\":true}"), 0600); err != nil {
		t.Fatal(err)
	}
	d := newDesktop()
	d.loadPreferences()
	if !d.manualGateway || d.zoomPercent != 110 || !d.quitOnClose || d.prefError != "" {
		t.Fatal("legacy startup choice or unrelated preferences lost")
	}
	d.manualGateway = false
	d.network.Prices, d.network.Region, d.network.DisableFX = true, true, true
	d.SavePreferences()
	reopened := newDesktop()
	reopened.loadPreferences()
	if reopened.manualGateway || reopened.network != d.network {
		t.Fatal("legacy pause overrode a Relayouter preference")
	}
	if data, err := os.ReadFile(paused); err != nil || string(data) != "{}" {
		t.Fatal("modified upstream gateway state")
	}
}

func TestGatewayStartupImportedPause(t *testing.T) {
	for _, tc := range []struct {
		name, pause, prefs string
		manual             bool
	}{
		{"paused", `{"agents":["codex"]}`, "", true},
		{"unreadable", "{", `{"Zoom":110}`, true},
		{"running", "", "", false},
		{"manual preference", "", `{"ManualGateway":true}`, true},
		{"explicit autostart", "{}", `{"GatewayMigrated":true,"ManualGateway":false}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := testenv.IsolateAccounts(t)
			// The development engine supports isolated copies in portable mode.
			if !datadir.CanUseProfiles() {
				base := t.TempDir()
				if err := os.WriteFile(filepath.Join(base, "portable.txt"), nil, 0600); err != nil {
					t.Fatal(err)
				}
				datadir.UseExecutable(filepath.Join(base, "Relayouter.exe"))
			}
			t.Cleanup(func() { datadir.UseExecutable(filepath.Join(home, "Relayouter.exe")) })
			s, err := datadir.Read()
			if err != nil {
				t.Fatal(err)
			}
			source := s.Dir(datadir.Shared)
			write := func(dir, name, text string) {
				t.Helper()
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(source, "settings.json", "{}")
			if tc.pause != "" {
				write(source, "gateway-paused.json", tc.pause)
			}
			if tc.prefs != "" {
				dir, err := datadir.ConfigDir()
				if err != nil {
					t.Fatal(err)
				}
				write(dir, "window.json", tc.prefs)
			}
			preview, err := datadir.Scan(t.Context(), source)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Import(t.Context(), preview); err != nil {
				t.Fatal(err)
			}
			if _, err := datadir.Start(true); err != nil {
				t.Fatal(err)
			}
			d := newDesktop()
			d.loadPreferences()
			if d.manualGateway != tc.manual || d.prefError != "" {
				t.Fatalf("manual=%v, want %v, %s", d.manualGateway, tc.manual, d.prefError)
			}
			d.manualGateway = !tc.manual
			d.SavePreferences()
			reopened := newDesktop()
			reopened.loadPreferences()
			if reopened.manualGateway != d.manualGateway {
				t.Fatal("imported pause overrode the user's later choice")
			}
		})
	}
}

func TestDamagedWindowPreferences(t *testing.T) {
	for _, raw := range []string{`{"ManualGateway":false,`, "null", `{"Zoom":"wrong"}`} {
		root := t.TempDir()
		t.Setenv("AppData", root)
		t.Setenv("XDG_CONFIG_HOME", root)
		dir := filepath.Join(root, "Relayouter")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "window.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		d := newDesktop()
		d.loadPreferences()
		if !d.manualGateway || !d.PauseResourceSync.Load() || d.recoveredFile == "" || d.prefError != "" {
			t.Fatalf("lost background safeguards or recovery copy: %s", d.prefError)
		}
		d.setZoom(110)
		reopened := newDesktop()
		reopened.loadPreferences()
		if !reopened.manualGateway || !reopened.PauseResourceSync.Load() || reopened.zoomPercent != 110 || reopened.recoveredFile != "" {
			t.Fatal("repaired preferences did not survive restart")
		}
		if data, err := os.ReadFile(filepath.Join(dir, d.recoveredFile)); err != nil || string(data) != raw {
			t.Fatal("lost original preferences", err)
		}
	}
}

func TestUnreadableWindowPreferences(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AppData", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	path := filepath.Join(root, "Relayouter", "window.json")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	d := newDesktop()
	d.loadPreferences()
	d.setZoom(110)
	if d.prefError == "" || d.prefFile != "" || !d.manualGateway || !d.PauseResourceSync.Load() {
		t.Fatal("unreadable preferences should not be overwritten")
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
	if err := os.WriteFile(filepath.Join(cfg, "window.json"), []byte(`{"Width":900,"Height":610,"Zoom":0,"ExpandRail":true,"Compact":true,"Usage":{"LastTab":"会话"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	d := fixture()
	d.loadPreferences()
	work := mygo.Rectangle{Width: 1600, Height: 900}
	opts := d.initialWindow(work)
	if opts.Width != 900 || opts.Height != 610 || d.zoomPercent != 100 || d.Options.LastTab != "会话" || d.sidebarWidth(900) != railWidth {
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
	if d.sidebarWidth(900) != 0 {
		t.Fatal("shortcut did not switch to top navigation")
	}
	again := newDesktop()
	again.loadPreferences()
	if again.zoomPercent != 110 || again.sidebarWidth(900) != 0 || again.Options.LastTab != "会话" {
		t.Fatal("restart lost window or usage preferences")
	}
	tt.Key(ui.Cmd, ui.Key0)
	if d.zoomPercent != 100 {
		t.Fatal("zoom reset failed")
	}
	clickOn(t, tt, "切换侧栏")
	if d.sidebarWidth(defaultWidth) != railWidth || d.sidebarWidth(minWidth+railWidth-1) != 0 || d.sidebarWidth(minWidth+railWidth) != railWidth {
		t.Fatal("the sidebar should move to the top only below the content width limit")
	}
	again.loadPreferences()
	if again.sidebarWidth(900) != railWidth {
		t.Fatal("restart lost the sidebar preference")
	}
	tt.Key(ui.Cmd, ui.KeyB)
	d.resetWindow()
	if opts = d.initialWindow(work); opts.Width != defaultWidth || opts.Height != defaultHeight || d.sidebarWidth(defaultWidth) != railWidth {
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

func TestResourceSyncPreference(t *testing.T) {
	widgets.LoadDesign()
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	d := fixture()
	d.loadPreferences()
	d.FindSetting("通用", "工作树")
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if d.PauseResourceSync.Load() {
		t.Fatal("default background sync paused")
	}
	for _, paused := range []bool{true, false} {
		clickOn(t, tt, "资源库后台同步")
		again := newDesktop()
		again.loadPreferences()
		if d.PauseResourceSync.Load() != paused || again.PauseResourceSync.Load() != paused {
			t.Fatal("resource sync preference lost", paused)
		}
	}
}

func TestCodexRestartPreference(t *testing.T) {
	widgets.LoadDesign()
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("RELAYOUTER_NO_CODEX_RESTART", "")
	d := fixture()
	d.loadPreferences()
	d.OpenSettings("网络与共享")
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	const title = "允许内置网关重启 Codex 后台服务"
	if d.allowCodexRestart {
		t.Fatal("restart enabled by default")
	}
	clickOn(t, tt, title)
	again := newDesktop()
	again.loadPreferences()
	if !again.allowCodexRestart {
		t.Fatal("did not persist restart preference")
	}
	t.Setenv("RELAYOUTER_NO_CODEX_RESTART", "1")
	tt.Frame()
	if !tt.HasText("环境变量 RELAYOUTER_NO_CODEX_RESTART 已关闭自动重启。") {
		t.Fatal("missing environment override")
	}
	t.Setenv("RELAYOUTER_NO_CODEX_RESTART", "")
	tt.Frame()
	clickOn(t, tt, title)
	again.loadPreferences()
	if again.allowCodexRestart {
		t.Fatal("restart still enabled after opting out")
	}
}

func TestTraySettingsAndPaging(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.OpenSettings("托盘")
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "关闭窗口后驻留托盘")
	if !d.quitOnClose {
		t.Fatal("tray settings did not change close behavior")
	}
	clickOn(t, tt, "开关 关闭窗口后驻留托盘")
	if d.quitOnClose {
		t.Fatal("switch did not restore close behavior")
	}
	clickOn(t, tt, "通用")
	clickOn(t, tt, "选择界面字体")
	if !tt.HasText("查找界面字体") {
		t.Fatal("font picker unavailable at minimum size")
	}
	for _, q := range d.Quotas {
		d.TrayPrefs.Picks = append(d.TrayPrefs.Picks, provider.QuotaCardID(q))
	}
	d.trayToday.Data = d.Page
	d.TrayPrefs.HideCost = true
	d.TrayPrefs.Windows = map[string][]string{d.Quotas[0].Provider: {"7d"}}
	tt = ui.NewTester(d.trayView, trayWidth, trayHeight)
	if tt.HasText("预估费用") || !tt.HasText("54.0%") || tt.HasText(d.CardName(d.Quotas[3])) {
		t.Fatal("tray did not respect hidden cost or selected window")
	}
	clickOn(t, tt, "下一页额度")
	if !tt.HasText(d.CardName(d.Quotas[3])) || tt.HasText(d.CardName(d.Quotas[1])) {
		t.Fatal("tray page did not follow pin order")
	}
	d.TrayPrefs.Picks = d.TrayPrefs.Picks[:1]
	tt.Frame()
	if d.trayPage != 0 || !tt.HasText(d.CardName(d.Quotas[0])) || tt.HasText(d.CardName(d.Quotas[1])) {
		t.Fatal("removing pins did not return to the first page")
	}
}

func TestTrayPanelBounds(t *testing.T) {
	// A second display to the left of the primary one, with the icon
	// inside the taskbar overflow instead of on the taskbar itself.
	screen := mygo.Rectangle{X: -1920, Y: -80, Width: 1920, Height: 1080}
	for _, test := range []struct {
		work   mygo.Rectangle
		anchor mygo.Point
		x, y   int
	}{
		{mygo.Rectangle{X: -1920, Y: -80, Width: 1920, Height: 1032}, mygo.Point{X: -277, Y: 976}, -277 - trayWidth/2, 546},
		{mygo.Rectangle{X: -1920, Y: -32, Width: 1920, Height: 1032}, mygo.Point{X: -277, Y: -56}, -277 - trayWidth/2, -26},
		{mygo.Rectangle{X: -1872, Y: -80, Width: 1872, Height: 1080}, mygo.Point{X: -1896, Y: 724}, -1866, 524},
		{mygo.Rectangle{X: -1920, Y: -80, Width: 1872, Height: 1080}, mygo.Point{X: -24, Y: 724}, -48 - trayGap - trayWidth, 524},
	} {
		d := mygo.Display{Bounds: screen, WorkArea: test.work, ScaleFactor: 1.5}
		panel := trayPanelBounds(d, test.anchor, mygo.Rectangle{Width: trayWidth, Height: 400}, trayGap)
		if panel.X != test.x || panel.Y != test.y {
			t.Fatalf("work area %v, panel %v, expected %d,%d", test.work, panel, test.x, test.y)
		}
		panel = trayPanelBounds(d, mygo.Point{X: -277, Y: 724}, panel, trayGap)
		if panel.X != test.work.X+trayGap && panel.X+panel.Width != test.work.X+test.work.Width-trayGap ||
			panel.Y != test.work.Y+trayGap && panel.Y+panel.Height != test.work.Y+test.work.Height-trayGap {
			t.Fatalf("overflow panel %v not anchored at a corner of %v", panel, test.work)
		}
	}
	d := mygo.Display{Bounds: screen, WorkArea: screen}
	for _, height := range []int{488, 367, 465, 238} {
		p := trayPanelBounds(d, mygo.Point{X: -8, Y: 999}, mygo.Rectangle{Width: trayWidth, Height: height}, trayGap)
		if p.X+p.Width != -trayGap || p.Y+p.Height != 1000-trayGap {
			t.Fatalf("panel moved away from auto-hidden taskbar on resize: %v", p)
		}
	}
}

func TestTrayModelColumns(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.trayToday.Data = d.Page
	catalog := d.Agents.Data
	for i, id := range catalog.Quick[:3] {
		a := catalog.Agents[id]
		a.Fields[0].Note = []string{previewProviders[0].models[0].Name, "provider/claude-model-long-name", "Orchestrator (Neon)"}[i]
		if i == 2 {
			a.Name = "Antigravity CLI"
			delete(a.Options, "effort")
		} else {
			a.Fields[1].Note = []string{"xhigh", "max"}[i]
		}
		catalog.Agents[id] = a
	}
	for _, scale := range []float32{1, 1.5, 2} {
		tt := ui.NewTester(d.trayView, trayWidth, trayHeight)
		tt.SetScale(scale)
		tt.Frame()
		first, ok := tt.Find("切换模型 " + catalog.Quick[0])
		if !ok {
			t.Fatal("missing model picker")
		}
		for i, id := range catalog.Quick[:3] {
			picker, ok := tt.Find("切换模型 " + id)
			if !ok || picker.X != first.X || picker.W != first.W {
				t.Fatal("misaligned model controls", scale, id, picker, first)
			}
			effort, ok := tt.Find("推理强度 " + id)
			if i == 2 && ok || i < 2 && (!ok || effort.W < 44 || effort.X <= picker.X+picker.W || effort.X+effort.W != trayWidth-24) {
				t.Fatal("misaligned effort control", scale, id, effort)
			}
		}
		if scale == 2 {
			saveUIPreview(t, tt, "tray-alignment")
		}
	}
}

func TestTrayPanel(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab, d.QuotaQuery, d.ShowHiddenCards = "额度", "not found", true
	d.Options.HiddenCards = []string{allowance.CardID(d.Quotas[0])}
	d.TrayPrefs.Hidden = []string{d.Quotas[2].Provider}
	d.Query = stats.Query{Period: usage.All, Search: "old filter"}
	d.trayToday.Data = &stats.Page{Sum: stats.Metrics{Calls: 15, Input: 100, Output: 23, Tokens: 456}}
	d.trayToday.Data.Through = &stats.Page{Sum: stats.Metrics{Calls: 8, Errors: 3, Input: 45, Output: 15, Tokens: 248}}
	tt := ui.NewTester(d.trayView, trayWidth, trayHeight)
	tt.Press(95, 101)
	tt.Release(95, 101)
	if !d.trayModels.Open() || !tt.HasText("推理强度") {
		t.Fatal("clicking first agent did not open the in-panel model picker")
	}
	tt.Key(0, ui.KeyEscape)
	if d.trayModels.Open() {
		t.Fatal("Escape did not return to tray home")
	}
	if !tt.HasText("123") || tt.HasText("456") || !tt.HasText(d.CardName(d.Quotas[1])) ||
		tt.HasText(d.CardName(d.Quotas[0])) || tt.HasText(d.CardName(d.Quotas[2])) {
		t.Fatal("tray metrics or hidden accounts are inconsistent with the overview")
	}
	key := allowance.CardID(d.Quotas[1])
	if err := tt.Click("托盘额度 " + key); err != nil || d.QuotaJump != key || d.QuotaQuery != "" {
		t.Fatal("tray did not open the chosen account", err)
	}
	d.Options.WithCache, d.Options.Through = true, true
	tt.Frame()
	if !tt.HasText("248") || !tt.HasText("3 次失败") {
		t.Fatal("tray ignored usage source or cache preference")
	}
	if err := tt.Click("今日失败请求"); err != nil || d.Section != "02-Requests" ||
		d.Query != (stats.Query{Period: usage.Today, Through: true, Outcome: "failed"}) {
		t.Fatal("tray failed-request shortcut kept the main window filter", err, d.Query)
	}
	d.externalGateway = true
	tt.Frame()
	if tt.HasText("启动") || tt.HasText("停止") {
		t.Fatal("external listener offered a local control")
	}
}

func TestGroupToolbar(t *testing.T) {
	widgets.LoadDesign()
	for _, width := range []int{minWidth, defaultWidth, 780, 1280} {
		d := fixture()
		d.Section, d.Sub = "03-Providers", "路由组"
		tt := ui.NewTester(d.view, width, minHeight)
		manage, ok := tt.Find("路由组管理")
		create, found := tt.Find("新建路由组")
		if !ok || !found || manage.W < 24 || create.W < 24 || manage.X+manage.W > create.X || create.X+create.W > float32(width)+1 {
			t.Errorf("width %d: unexpected group toolbar %v / %v", width, manage, create)
		}
	}
}

func TestConnectionShortcuts(t *testing.T) {
	widgets.LoadDesign()
	for _, width := range []int{minWidth, defaultWidth, 1280, 1440} {
		d := fixture()
		d.Section, d.Sub = "03-Providers", ""
		tt := ui.NewTester(d.view, width, 680)
		_, showModels := tt.Find("模型查找")
		if showModels != (width >= 1280) || !tt.HasText("添加密钥") {
			t.Fatalf("width %d detail %v models %v credentials %v", width, d.DetailWidth(), showModels, tt.HasText("添加密钥"))
		}
		clickOn(t, tt, "供应商更多操作")
		clickOn(t, tt, "临时停用供应商")
		if !tt.HasText("停用 1 小时") || !tt.HasText("停用 24 小时") {
			t.Fatalf("width %d: provider pause menu missing", width)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Key(0, ui.KeyEscape)
		tt.Key(ui.Cmd, ui.KeyF)
		models := d.Providers.Data.Sources["openai"].Models
		tt.TypeKey(0, ui.KeyS, "sol")
		tt.Frame()
		if !tt.HasText(models[1].ID) || tt.HasText(models[2].ID) {
			t.Fatalf("width %d: model search did not filter", width)
		}
		clickOn(t, tt, "模型操作 "+models[1].ID)
		clickOn(t, tt, "查看模型请求")
		if d.Query.Provider != "openai" || d.Query.Model != models[1].ID || d.Section != "02-Requests" {
			t.Fatalf("wrong model filter: %+v", d.Query)
		}
		clickOn(t, tt, "网关")
		tt.Key(ui.Cmd, ui.KeyN)
		if d.Dialog == nil || d.Dialog.Title != "新建网关密钥" {
			t.Fatal("Ctrl N did not open the gateway key editor")
		}
	}
}

func TestResourceTrashNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Visit("Library", "技能")
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if tt.HasText("选择 回收站") || tt.HasText("选择 插件") {
		t.Fatal("non-resource categories in the list")
	}
	d.SetAgentFilter("Codex")
	d.ResourceQuery = "审查"
	tt.Frame()
	clickOn(t, tt, "回收站")
	if !tt.HasText("回收站为空") || tt.HasText("同步分配") || tt.HasText("选择 技能") || d.ResourceQuery != "" || d.AgentFilter != "" {
		t.Fatal("trash must be independent of the library", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("keyword")
	tt.Key(0, ui.KeyEscape)
	if d.Sub != "回收站" || d.ResourceQuery != "" {
		t.Fatal("first Escape should clear trash search")
	}
	tt.Key(0, ui.KeyEscape)
	if d.Sub != "技能" || d.AgentFilter != "Codex" || d.ResourceQuery != "审查" {
		t.Fatal("lost library selection on return")
	}
	d.Back(true)
	tt.Frame()
	clickOn(t, tt, "返回资源库")
	if !tt.HasText("代码审查") || tt.HasText("测试报告") {
		t.Fatal("failed to restore filtered list")
	}
}

func TestLibraryShortcuts(t *testing.T) {
	widgets.LoadDesign()
	for _, width := range []int{minWidth, defaultWidth, 1440} {
		d := fixture()
		d.Section = "Library"
		tt := ui.NewTester(d.view, width, 600)
		if _, ok := tt.Find("将 工作日志 分配给 Codex"); !ok {
			t.Fatalf("missing inline assignment at width %d", width)
		}
		_, inline := tt.Find("资源分配 未分配")
		if width == minWidth && inline || width == 1440 && !inline {
			t.Fatalf("unexpected assignment filter layout at width %d", width)
		}
		if inline {
			clickOn(t, tt, "资源分配 未分配")
		} else {
			clickOn(t, tt, "资源分配")
			clickOn(t, tt, "选择资源分配 free")
		}
		if !tt.HasText("测试报告") || tt.HasText("代码审查") {
			t.Fatal("unassigned filter returned an assigned item")
		}
		if inline {
			clickOn(t, tt, "资源分配 全部")
		} else {
			clickOn(t, tt, "资源分配")
			tt.Key(0, ui.KeyUp)
			tt.Key(0, ui.KeyUp)
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
		}
		if !tt.HasText("代码审查") || !tt.HasText("测试报告") {
			t.Fatal("clearing the assignment filter left the list scoped", width, d.here().ResourceStatus, tt.Texts())
		}
		tt.Key(ui.Cmd, ui.KeyF)
		tt.TypeKey(0, ui.KeyC, "codex")
		tt.Frame()
		if tt.HasText("工作日志") || !tt.HasText("代码审查") {
			t.Fatal("agent search returned the wrong items")
		}
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "安装技能")
		clickOn(t, tt, "输入资源来源")
		if d.Dialog == nil || d.Dialog.Title != "安装技能" || !tt.Focused("输入资源来源") {
			t.Fatal("install did not open a usable source picker", width)
		}
		clickOn(t, tt, "读取来源")
		if d.Dialog == nil || d.Dialog.Issue == "" || d.Dialog.Title != "安装技能" {
			t.Fatal("empty source should keep the install form open")
		}
	}
}

func TestSearchableChoices(t *testing.T) {
	widgets.LoadDesign()
	var chosen string
	options := widgets.Values([]string{"Alpha", "Beta", "Gamma", "Delta", "Epsilon", "Zeta", "Eta", "Theta", "Iota"})
	options = append(options, widgets.NamedValue{Value: "", Name: "默认"})
	tt := ui.NewTester(func(c *ui.Context) {
		widgets.SelectValue(c, "模型", chosen, options, func(value string) { chosen = value }).Width(180)
	}, 520, 410)
	clickOn(t, tt, "模型")
	tt.TypeKey(0, ui.KeyI, "iot")
	tt.Key(0, ui.KeyEnter)
	if chosen != "Iota" {
		t.Fatalf("did not select filtered model: %q", chosen)
	}
	clickOn(t, tt, "模型")
	tt.TypeKey(0, ui.KeyA, "默认")
	tt.Key(0, ui.KeyEnter)
	if chosen != "" {
		t.Fatal("could not select empty default")
	}
}

func TestRequestPeek(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}, {1080, 720}} {
		d := fixture()
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "用量 请求")
		tt.Key(0, ui.KeySpace)
		if !d.RequestPeek || !tt.HasText("请求详情") {
			t.Fatalf("%v space did not show peek, flag=%v, page matches=%v", size, d.RequestPeek, d.Page.Query == d.Query)
		}
		tt.Key(0, ui.KeyDown)
		if d.Selected != 1 || d.Inspected != nil {
			t.Fatalf("arrow lost preview selection: row %d", d.Selected)
		}
		tt.Key(0, ui.KeyEnter)
		if d.Inspected == nil || d.Inspected.Route != d.Page.Rows[1].Route {
			t.Fatal("Enter inspected the wrong request")
		}
		tt.Key(0, ui.KeyEscape)
		if d.Inspected != nil || !d.RequestPeek {
			t.Fatal("missing preview on return")
		}
		clickOn(t, tt, "请求 1")
		if d.Selected != 0 || d.Inspected != nil {
			t.Fatal("preview did not follow the row")
		}
		clickOn(t, tt, "速览上下文")
		if d.Focus.Route != d.Page.Rows[0].Route {
			t.Fatal("wrong context from preview")
		}
		tt.Key(0, ui.KeyEscape)
		if !d.RequestPeek || d.Section != "02-Requests" {
			t.Fatal("back lost preview mode")
		}
		tt.Key(0, ui.KeyEscape)
		if d.RequestPeek {
			t.Fatal("peek still open")
		}
		if err := tt.RightClick("请求 2"); err != nil {
			t.Fatal(err)
		}
		clickOn(t, tt, "筛选供应商  anthropic")
		if d.Query.Provider != "anthropic" || d.Inspected != nil {
			t.Fatalf("row action used the wrong provider %q", d.Query.Provider)
		}
		d.Page.Query = d.Query
		tt.Frame()
		tt.Key(0, ui.KeyF)
		if !d.ShowFilters {
			t.Fatal("filter shortcut")
		}
		clickOn(t, tt, "取消")
		tt.Key(ui.Cmd, ui.KeyF)
		tt.TypeKey(0, ui.KeyF, "f")
		tt.TypeKey(0, ui.KeySpace, " ")
		if d.RequestPeek || d.ShowFilters || d.Query.Search != "f " {
			t.Fatalf("intercepted search text %q", d.Query.Search)
		}
	}
}

func TestCommandKeyboard(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, minWidth, minHeight)
	tt.Key(ui.Cmd, ui.KeyK)
	for range 12 {
		tt.Key(0, ui.KeyDown)
	}
	if d.cursor != 12 {
		t.Fatalf("cursor %d", d.cursor)
	}
	tt.Type("窗口筛选样本")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if d.commands || d.Section != "Sessions" || d.Phrase != "窗口筛选样本" {
		t.Fatalf("search target %v %s %q", d.commands, d.Section, d.Phrase)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("失败请求")
	tt.Key(0, ui.KeyEnter)
	if d.commands || d.Section != "02-Requests" || d.Query.Outcome != "failed" {
		t.Fatal("failed-request command did not navigate directly")
	}
}

func TestCommandCatalog(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, minWidth, minHeight)
	open := func(text string) {
		t.Helper()
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Type(text)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if d.commands || d.matches != nil {
			t.Fatal("catalog retained after closing", text)
		}
	}
	d.ProviderMenu.Search = "previous"
	models := d.Providers.Data.Sources["anthropic"].Models
	open("ANTHROPIC/" + models[1].ID)
	if d.Section != "03-Providers" || d.ProviderMenu.Selected != "anthropic" || d.ProviderMenu.Search != "" ||
		d.ProviderTab != "可用模型" || !tt.HasText(models[1].ID) || tt.HasText(models[2].ID) {
		t.Fatal("did not isolate the model of the requested provider")
	}
	open("OpenAI")
	if d.ProviderMenu.Selected != "openai" || d.ProviderTab != "" || !tt.HasText("添加密钥") {
		t.Fatal("provider result did not return to its keys")
	}
	open("默认路由")
	if d.Sub != "路由组" || d.GroupMenu.Selected != "group-1" {
		t.Fatal("did not open the matching route group")
	}
	open("Claude Code")
	if d.Section != "Agents" || !tt.HasText("查看会话") {
		t.Fatal("did not open the Agent")
	}
	for _, kind := range []string{"Claude 插件", "Pi 包"} {
		open(kind)
		if d.Section != "Library" || d.Sub != kind || d.ResourceMenu.Selected != kind {
			t.Fatal("wrong package shortcut", kind)
		}
	}
	d.Phrase, d.SessionAgent = "old search", "Other"
	open("首次打开优化")
	if d.Section != "Sessions" || d.SessionMenu.Selected != "0" || d.Phrase != "" || d.SessionAgent != "" {
		t.Fatal("session title kept a previous filter")
	}
	// A slow catalog arrives after the user navigated down to full text
	// search. Inserting newly matching models must not steal that action.
	catalog := d.Providers.Data
	d.Providers.Data = nil
	tt.Key(ui.Cmd, ui.KeyK)
	query := catalog.Sources["openai"].Models[1].ID
	tt.Type(query)
	tt.Key(0, ui.KeyDown)
	d.Providers.Data = catalog
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if d.Section != "Sessions" || d.Phrase != query {
		t.Fatal("the asynchronous catalog changed the selected command")
	}
}

func TestProviderModelQuit(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Section, d.ProviderTab = "03-Providers", "可用模型"
	tt := ui.NewTester(d.view, 840, defaultHeight)
	clickOn(t, tt, "模型 ID")
	tt.Type("not-submitted")
	clickOn(t, tt, "网关")
	if d.deferQuit() || d.discard != 0 {
		t.Fatal("unsubmitted model input created a quit prompt")
	}
	d.Saving = true
	if !d.deferQuit() || !d.quitAfterSave || d.discard != 0 {
		t.Fatal("did not wait for the model write")
	}
}
