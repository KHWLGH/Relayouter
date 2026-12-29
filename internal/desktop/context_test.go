package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestPromptReader(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.Tab = "上下文"
		reader := previewReader(d)
		d.PromptSheet(reader.Sheet(&d.Inspector))
		tt := ui.NewTester(d.view, size[0], size[1])
		if _, ok := tt.Find("读取片段 14"); !ok {
			t.Fatal("selected item outside the list")
		}
		tt.Scroll(float32(size[0]-120), float32(size[1]-88), 0, 128)
		saved := reader.ReadScroll.Y
		if saved <= 0 {
			t.Fatalf("request body did not scroll at %v", size)
		}
		clickOn(t, tt, "切换模型回复")
		if !reader.Reply || !tt.HasText("助手") || reader.ReplyScroll.Y != 0 {
			t.Fatal("reply reused the request scroll offset")
		}
		clickOn(t, tt, "查看提示片段")
		if reader.Reply || reader.ReadScroll.Y != saved || reader.Selected != 14 {
			t.Fatal("request selection or scroll offset lost")
		}
		clickOn(t, tt, "查找片段")
		tt.Type("第 3 轮")
		clickOn(t, tt, "读取片段 2")
		if reader.Selected != 2 || reader.ReadScroll.Y != 0 || reader.Request.Data != nil {
			t.Fatal("filtered item opened the wrong text")
		}
		clickOn(t, tt, "关闭面板")
		if d.Dialog != nil || reader.Response.Data != nil {
			t.Fatal("reader kept reply after dismissal")
		}
	}
}

func TestInspectorKeysAndCache(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "用量 请求")
	clickOn(t, tt, "请求 1")
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyRight)
	if d.Inspected == nil || d.Inspected.Route != d.Page.Rows[1].Route {
		t.Fatal("did not advance to second request")
	}
	tt.Key(0, ui.KeyLeft)
	if d.Selected != 0 {
		t.Fatal("did not return to first request")
	}
	tt.Key(0, ui.KeyEscape)
	clickOn(t, tt, "用量 上下文")
	s := &d.ContextReport.Data.Sessions[0]
	d.ShowContext(s.Target())
	data := &inspector.ContextDetail{Series: s, RequestPrompt: s.LatestPrompt()}
	d.ContextDetail.Data = data
	data.Point.CacheUnknown = true
	tt.Frame()
	if tt.HasText("已读缓存 " + widgets.ShortNum(data.Point.Cache)) {
		t.Fatal("unknown cache state shown as a known amount")
	}
	data.Point.CacheUnknown = false
	data.Point.Cache = 0
	tt.Frame()
	if !tt.HasText("已读缓存 " + widgets.ShortNum(0)) {
		t.Fatal("known zero was omitted")
	}
	size := len(d.Previous)
	tt.Key(0, ui.KeyLeft)
	if d.Focus.Route != s.Points[len(s.Points)-2].ID || len(d.Previous) != size {
		t.Fatalf("wrong context point: %d", d.Focus.Route)
	}
	data.Point = s.Points[len(s.Points)-2]
	d.ContextDetail.Data = data
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	if d.Focus.Route != s.LatestID || len(d.Previous) != size {
		t.Fatal("moving within the session added history")
	}
	tt.Key(0, ui.KeyEscape)
	if d.Focus.Active() || d.Tab != "上下文" {
		t.Fatal("Esc failed to return to context overview")
	}
}

func TestContextTimelineRouting(t *testing.T) {
	widgets.LoadDesign()
	for _, action := range []string{"会话时间线 ", "会话全部窗口 "} {
		d := fixture()
		d.Tab, d.ContextJump = "上下文", "会话窗口"
		s := &d.ContextReport.Data.Sessions[0]
		key := action + s.Agent + "\x00" + s.Key
		tt := ui.NewTester(d.view, minWidth, minHeight)
		tt.Frame()
		top := d.ContextScroll.Y
		clickOn(t, tt, key)
		if d.Focus != s.Target() {
			t.Fatalf("%q did not open the session timeline: %+v", action, d.Focus)
		}
		d.ContextDetail.Data = &inspector.ContextDetail{Series: s, RequestPrompt: s.LatestPrompt()}
		tt.Frame()
		b, ok := tt.Find("请求时间线")
		if !ok || b.W == 0 || b.Y < 90 || b.Y+b.H > minHeight {
			t.Fatalf("timeline not on screen: %v", b)
		}
		want := s.Points[len(s.Points)-1]
		tt.ClickAt(b.X+b.W-b.W/(2*float32(len(s.Points))), b.Y+b.H/2)
		if d.Sub != "请求路由" || !d.RouteContext || d.RouteID != want.ID || !d.TraceDate.Equal(want.Time) {
			t.Fatalf("clicked point %d but opened %s, #%d", want.ID, d.Sub, d.RouteID)
		}
		tt.Key(0, ui.KeyEscape)
		if d.Tab != "上下文" || d.RouteContext || d.Focus != s.Target() {
			t.Fatal("Esc did not restore the session timeline")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if d.Focus.Active() || d.ContextScroll.Y != top || tt.HasText("上下文窗口") {
			t.Fatal("Esc did not restore the compact session list at its original position")
		}
		d.Back(true)
		if d.Focus != s.Target() {
			t.Fatal("forward lost the session timeline")
		}
	}
}

func TestContextSparkAndPeak(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.Tab, d.ContextJump = "上下文", "会话窗口"
		s := &d.ContextReport.Data.Sessions[0]
		id := s.Agent + "\x00" + s.Key
		tt := ui.NewTester(d.view, size[0], size[1])
		tt.Frame()
		b, ok := tt.Find("窗口趋势 " + id)
		if !ok || b.W == 0 || b.Y < 75 || b.Y+b.H > float32(size[1]) {
			t.Fatalf("sparkline not visible: %v", b)
		}
		i := 5
		want := s.Points[i]
		x, y := b.X+3+(b.W-6)*float32(i)/float32(len(s.Points)-1), b.Y+b.H/2
		top := d.ContextScroll.Y
		tt.ClickAt(x, y)
		if !d.RouteContext || d.RouteID != want.ID || !d.TraceDate.Equal(want.Time) {
			t.Fatalf("spark opened #%d, want #%d at %v", d.RouteID, want.ID, size)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if d.ContextScroll.Y != top || d.Tab != "上下文" {
			t.Fatal("return from spark changed scroll")
		}
		tt.RightClickAt(x, y)
		clickOn(t, tt, "查看这一轮的上下文")
		if d.Focus.Route != want.ID || !d.Focus.At.Equal(want.Time) {
			t.Fatalf("context menu followed pointer to %d, want %d", d.Focus.Route, want.ID)
		}
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "查看峰值 "+id)
		if d.Focus.Route != s.Points[18].ID {
			t.Fatalf("peak click opened #%d", d.Focus.Route)
		}
	}
	s := &inspector.ContextSession{Points: []inspector.ContextPoint{{ID: 3, Tokens: 2}, {ID: 4, Tokens: 1, Window: 2}, {ID: 5, Tokens: 4, Window: 10}}}
	if pt, label := inspector.PeakPoint(s); pt.ID != 4 || label != "50.0%" {
		t.Fatal("peak compared token counts across different windows")
	}
	s.Peak, s.Requests = 3000, 900
	s.Points = []inspector.ContextPoint{{ID: 10, Tokens: 350}, {ID: 11, Tokens: 62}}
	if pt, label := inspector.PeakPoint(s); pt.ID != 10 || label != widgets.ShortNum(350) {
		t.Fatal("peak label referred to an earlier request outside the displayed series")
	}
}

func TestContextLocateRequest(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}} {
		d := fixture()
		d.Tab = "上下文"
		s := &d.ContextReport.Data.Sessions[0]
		s.Requests = 1223
		d.Focus = s.Target()
		d.ContextDetail.Data = &inspector.ContextDetail{Series: s, RequestPrompt: s.LatestPrompt()}
		tt := ui.NewTester(d.view, size[0], size[1])
		if !tt.HasText("1223 / 1223") {
			t.Fatal("truncated timeline hid its current position")
		}
		clickOn(t, tt, "定位上下文请求")
		pt := s.Points[4]
		tt.Type("#" + inspector.RouteKey(pt.ID))
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if d.Focus.Route != pt.ID || d.Picker.Open || len(d.Previous) != 0 {
			t.Fatalf("request picker failed at %v: %d, want %d", size, d.Focus.Route, pt.ID)
		}
	}
}

func TestContextCacheNavigation(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}} {
		d := fixture()
		d.Tab = "上下文"
		s := &d.ContextReport.Data.Sessions[0]
		d.Focus = s.Target()
		d.ContextDetail.Data = &inspector.ContextDetail{Series: s, RequestPrompt: s.LatestPrompt()}
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "会话缓存诊断")
		hash := s.Target().Hash
		if !d.Focus.CacheView || d.Focus.Hash != hash || d.ContextDetail.Data != nil {
			t.Fatal("cache target", d.Focus)
		}
		ledger := previewCache(d)
		for _, action := range []struct{ label, measure string }{
			{"查看缓存未命中", "cache-miss"}, {"查看缓存未报告", "cache-unknown"}, {"查看下降后请求", ""},
		} {
			d.ContextInputs.Data = ledger
			tt.Frame()
			clickOn(t, tt, action.label)
			q := d.Query
			if d.Section != "02-Requests" || q.Session != hash || q.Measure != action.measure || q.Period != usage.All {
				t.Fatalf("wrong cache filter for %s at %v: %+v", action.label, size, q)
			}
			if p := ledger.Cache.After; action.measure == "" && (q.Route != p.Route || q.Since != p.At.UnixNano() || q.Before != q.Since+1 || q.Model != p.Model || q.Provider != p.Provider) {
				t.Fatalf("inexact cache point %+v", q)
			}
			d.Back(false)
			if !d.Focus.CacheView || d.Focus.Hash != hash {
				t.Fatal("cache navigation was lost")
			}
		}
		d.Back(false)
		if d.Focus != s.Target() {
			t.Fatal("did not restore prompt")
		}
	}
}

func TestPromptLayoutSwitch(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "上下文"
	s := &d.ContextReport.Data.Sessions[0]
	d.Focus = s.Target()
	d.ContextDetail.Data = &inspector.ContextDetail{Series: s, RequestPrompt: s.LatestPrompt()}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	tt.Frame()
	grid := d.PromptLayout.Cells
	if grid == nil || len(d.PromptLayout.Visible) != 11 {
		t.Fatal("missing grid or parts")
	}
	clickOn(t, tt, "上下文矩形图")
	if len(d.PromptLayout.Tiles) == 0 {
		t.Fatal("map has no tiles")
	}
	clickOn(t, tt, "上下文方格")
	if d.PromptLayout.Cells != grid {
		t.Fatal("map switch discarded the grid")
	}
	tt.Scroll(360, 380, 0, 480)
	tt.Frame()
	clickOn(t, tt, "筛选内容 工具定义")
	if d.ContentsKind != "tools" || len(d.PromptLayout.Visible) != 2 || d.PromptLayout.Visible[0].Tokens() != 5440 {
		t.Fatal("tool filter did not select its largest item first")
	}
	clickOn(t, tt, "筛选内容 全部")
	if len(d.PromptLayout.Visible) != 11 || d.PromptLayout.Visible[0].Part.Kind != "results" {
		t.Fatal("all-parts order changed")
	}
	next := &gateway.Prompt{Tokens: 50, Window: 100, Parts: []gateway.PromptPart{{Kind: gateway.PartChat, Tokens: 50}}}
	d.ContentsKind = "files"
	d.PreparePrompt(inspector.RequestPrompt{Prompt: next})
	if d.ContentsKind != "" || d.PromptLayout.Cells == grid || len(d.PromptLayout.Visible) != 0 {
		t.Fatal("old prompt reused after navigating to another request")
	}
}

func TestQuickSessionLookup(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "用量 上下文")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("修复窗口")
	tt.Frame()
	if d.ContextQuery != "修复窗口" {
		t.Fatalf("context query %q", d.ContextQuery)
	}
	session := d.ContextReport.Data.Sessions[1]
	row, ok := tt.Find("会话时间线 " + session.Agent + "\x00" + session.Key)
	if !ok || row.Y < 150 || row.Y+row.H > minHeight {
		t.Fatalf("result offscreen: %+v", row)
	}
	tt.Key(0, ui.KeyEnter)
	if d.Focus.Key != session.Key {
		t.Fatalf("selected context %q", d.Focus.Key)
	}
	tt.Key(0, ui.KeyEscape)
	if d.Focus.Active() || d.ContextQuery != "修复窗口" {
		t.Fatal("back lost the matched context")
	}
	clickOn(t, tt, "用量 会话")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("修复窗口")
	if len(d.ActivityRows) != 1 {
		t.Fatalf("activity has %d results", len(d.ActivityRows))
	}
	id := d.ActivityRows[0].Hash()
	tt.Key(0, ui.KeyEnter)
	if d.Section != "Sessions" || d.SessionMenu.Selected != id {
		t.Fatalf("wrong conversation %s %q", d.Section, d.SessionMenu.Selected)
	}
}
