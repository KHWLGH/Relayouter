package desktop

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestTraceControls(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}} {
		d := fixture()
		d.Section, d.Sub = "02-Requests", "请求路由"
		v := d.Trace.Data
		tm, stop := context.WithCancel(t.Context())
		defer stop()
		d.Trace.Stop = stop
		tt := ui.NewTester(d.view, size[0], size[1])
		if !tt.HasText("改用 group/group-1") || !tt.HasText("原模型不可用，按 Agent 配置选择") {
			t.Fatalf("missing model substitution at %v", size)
		}
		clickOn(t, tt, "暂停更新")
		if !d.TracePaused || tm.Err() == nil || d.Trace.Data != v {
			t.Fatal("pause should cancel only the long poll")
		}
		clickOn(t, tt, "继续更新")
		if d.TracePaused || d.Trace.Data != v {
			t.Fatal("resume lost the snapshot")
		}
		clickOn(t, tt, "筛选路由 失败")
		if d.RouteFilter != "error" || !tt.HasText("请求受限") {
			t.Fatal("failed route lacks diagnosis")
		}
		clickOn(t, tt, "筛选路由 全部")
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Frame()
		id := d.Page.Rows[1].Route
		key := inspector.RouteKey(id)
		tt.Type("#" + key)
		tt.Frame()
		if d.RouteMenu.Search != "#"+key || !tt.HasText("HTTP 429") {
			t.Fatalf("search failed at %v, q=%q", size, d.RouteMenu.Search)
		}
		clickOn(t, tt, "选择 "+key)
		if d.RouteID != id {
			t.Fatal("selected wrong route")
		}
		clickOn(t, tt, "关联请求")
		if d.Sub != "" || d.Query.Route != id {
			t.Fatalf("wrong request filter %+v", d.Query)
		}
		d.Back(false)
		if d.RouteMenu.Search != "#"+key || d.RouteID != id || !d.Live {
			t.Fatal("lost route filters on return")
		}
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if d.RouteID != 0 || d.RouteMenu.Search != "" {
			t.Fatal("Esc did not clear the trace selection")
		}
		clickOn(t, tt, "筛选路由 转交")
		clickOn(t, tt, "选择 "+inspector.RouteKey(d.Page.Rows[0].Route))
		d.Trace.Data = inspector.MergeTrace(nil, gateway.TraceState{Routes: []gateway.Route{{ID: 3}}})
		tt.Frame()
		if tt.HasText("关联请求") || !tt.HasText("已移出实时列表") {
			t.Fatal("an evicted route displayed another route's details")
		}
		clickOn(t, tt, "跟随最新路由")
		if d.RouteID != 0 {
			t.Fatal("failed to unpin route")
		}
	}
}
