package main

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
)

func TestWindowAllocation(t *testing.T) {
	p := &gateway.Prompt{Tokens: 8000, Window: 20000, Parts: []gateway.PromptPart{
		{Kind: gateway.PartSystem, Tokens: 1},
		{Kind: gateway.PartTools, Tokens: 2999, Items: []gateway.PromptItem{{Name: "a", Tokens: 2000}, {Name: "b", Tokens: 999}}},
		{Kind: gateway.PartChat, Tokens: 5000},
	}}
	counts := map[string]int{}
	for _, cell := range promptCells(p) {
		counts[cell.kind]++
	}
	if counts[""] != 240 || counts[gateway.PartSystem] != 1 || counts[gateway.PartTools]+counts[gateway.PartChat] != 159 {
		t.Fatalf("400-cell rounding: %v", counts)
	}
	tiles := mapTiles(append(p.Parts, gateway.PromptPart{Tokens: p.Window - p.Tokens}))
	sum := 0.
	for _, tile := range tiles {
		r := tile.rect
		area := float64(r.W * r.H)
		if math.Abs(area-float64(tile.weight)/float64(p.Window)) > 1e-6 || tileAt(tiles, r.X+r.W/2, r.Y+r.H/2) != tile.promptCell {
			t.Fatalf("mis-sized tile or wrong item at centre: %+v", tile)
		}
		sum += area
	}
	if math.Abs(sum-1) > 1e-6 {
		t.Fatalf("tiles cover %.5f of the window", sum)
	}
	p.Window = 0
	for _, cell := range promptCells(p) {
		if cell.kind == "" {
			t.Fatal("unknown window presented as free space")
		}
	}
}

func TestContextHeadroom(t *testing.T) {
	series := &contextSession{Points: []contextPoint{{Tokens: 100}, {Tokens: 110}, {Tokens: 30}, {Tokens: 30}, {Tokens: 60}}}
	p := &gateway.Prompt{Tokens: 100, Window: 200}
	if got := contextHeadroom(p, series); got != "预计可再请求 3 次" {
		t.Fatal(got)
	}
	if got := contextHeadroom(p, nil); got != "剩余 100 Token" {
		t.Fatal(got)
	}
	p.Window = 30100
	if got := contextHeadroom(p, series); got != "可用空间充足" {
		t.Fatal(got)
	}
	p.Window = 0
	if got := contextHeadroom(p, series); got != "窗口大小未知" {
		t.Fatal(got)
	}
}

func TestPromptTextBoundaries(t *testing.T) {
	input := strings.Repeat("中文🙂 一行文本\n", 625) + strings.Repeat("片段🙂", 1234)
	blocks := textBlocks([]gateway.PromptPiece{{Role: "assistant", Text: input}})
	var copied strings.Builder
	for i, b := range blocks {
		if len(b.text) > 4096 || !utf8.ValidString(b.text) || (i == 0) != (b.title != "") {
			t.Fatalf("block %d has a partial rune, a repeated heading or exceeds limit", i)
		}
		copied.WriteString(b.text)
	}
	if copied.String() != input {
		t.Fatal("the text was truncated")
	}
	b := promptBody{blocks: textBlocks([]gateway.PromptPiece{{Role: "user", Text: input}, {Role: "image"}, {Role: "assistant", Text: "下一段"}})}
	if got := b.copyText(); got != input+"\n下一段" {
		t.Fatalf("copying split text returned %d bytes", len(got))
	}
}

func TestPromptSelection(t *testing.T) {
	items := []gateway.PromptEntry{{Name: "12", Tag: "mcp"}, {Name: "3", Tag: "turn"}, {Name: "12", Tag: "turn"}}
	part := gateway.PromptPart{Items: []gateway.PromptItem{
		{Name: "3", Tag: "turns"}, {Name: "12", Tag: "turn"}, {Name: "12", Tag: "mcp"}, {Name: "tools", Tag: "more"}, {Name: "unknown"},
	}}
	for pick, want := range []int{-1, 2, 0, -1, -1} {
		if got := promptSelection(items, part, pick); got != want {
			t.Fatalf("pick %d resolved to %d, want %d", pick, got, want)
		}
	}
	if promptSelection(items[:1], part, -1) != 0 || promptSelection(items, part, -1) != -1 || promptSelection(nil, part, 0) != -1 {
		t.Fatal("invalid implicit prompt selection")
	}
}

func TestPromptReader(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.tab = "上下文"
		reader := previewReader(d)
		d.promptSheet(reader.sheet(d))
		tt := ui.NewTester(d.view, size[0], size[1])
		if _, ok := tt.Find("读取片段 14"); !ok {
			t.Fatal("selected item outside the list")
		}
		tt.Scroll(float32(size[0]-120), float32(size[1]-88), 0, 128)
		saved := reader.readScroll.Y
		if saved <= 0 {
			t.Fatalf("request body did not scroll at %v", size)
		}
		clickOn(t, tt, "切换模型回复")
		if !reader.reply || !tt.HasText("助手") || reader.replyScroll.Y != 0 {
			t.Fatal("reply reused the request scroll offset")
		}
		clickOn(t, tt, "查看提示片段")
		if reader.reply || reader.readScroll.Y != saved || reader.selected != 14 {
			t.Fatal("request selection or scroll offset lost")
		}
		clickOn(t, tt, "查找片段")
		tt.Type("第 3 轮")
		clickOn(t, tt, "读取片段 2")
		if reader.selected != 2 || reader.readScroll.Y != 0 || reader.request.data != nil {
			t.Fatal("filtered item opened the wrong text")
		}
		clickOn(t, tt, "关闭面板")
		if d.dialog != nil || reader.response.data != nil {
			t.Fatal("reader kept reply after dismissal")
		}
	}
}

func TestInspectorKeysAndCache(t *testing.T) {
	loadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "用量 请求")
	clickOn(t, tt, "请求 1")
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyRight)
	if d.inspected == nil || d.inspected.Route != d.page.Rows[1].Route {
		t.Fatal("did not advance to second request")
	}
	tt.Key(0, ui.KeyLeft)
	if d.selected != 0 {
		t.Fatal("did not return to first request")
	}
	tt.Key(0, ui.KeyEscape)
	clickOn(t, tt, "用量 上下文")
	s := &d.contextReport.data.Sessions[0]
	d.showContext(s.target())
	data := &contextDetail{series: s, requestPrompt: s.latest()}
	d.contextDetail.data = data
	data.point.CacheUnknown = true
	tt.Frame()
	if tt.HasText("已读缓存 " + shortNum(data.point.Cache)) {
		t.Fatal("unknown cache state shown as a known amount")
	}
	data.point.CacheUnknown = false
	data.point.Cache = 0
	tt.Frame()
	if !tt.HasText("已读缓存 " + shortNum(0)) {
		t.Fatal("known zero was omitted")
	}
	size := len(d.previous)
	tt.Key(0, ui.KeyLeft)
	if d.focus.route != s.Points[len(s.Points)-2].ID || len(d.previous) != size {
		t.Fatalf("wrong context point: %d", d.focus.route)
	}
	data.point = s.Points[len(s.Points)-2]
	d.contextDetail.data = data
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	if d.focus.route != s.LatestID || len(d.previous) != size {
		t.Fatal("moving within the session added history")
	}
	tt.Key(0, ui.KeyEscape)
	if d.focus.active() || d.tab != "上下文" {
		t.Fatal("Esc failed to return to context overview")
	}
}

func TestContextTimelineRouting(t *testing.T) {
	loadDesign()
	d := fixture()
	d.tab = "上下文"
	s := &d.contextReport.data.Sessions[0]
	d.contextExpanded = s.Agent + "\x00" + s.Key
	d.contextScroll.Y = 500
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	b, ok := tt.Find("请求时间线")
	if !ok || b.W == 0 || b.Y < 90 || b.Y+b.H > defaultHeight {
		t.Fatalf("timeline not on screen: %v", b)
	}
	y := d.contextScroll.Y
	index := 5
	tt.ClickAt(b.X+b.W*(float32(index)+.5)/float32(len(s.Points)), b.Y+b.H/2)
	want := s.Points[index]
	if d.sub != "请求路由" || !d.routeContext || d.routeID != want.ID || !d.traceDate.Equal(want.Time) {
		t.Fatalf("clicked point %d but opened %s, #%d", want.ID, d.sub, d.routeID)
	}
	tt.Key(0, ui.KeyEscape)
	if d.tab != "上下文" || d.routeContext || d.contextScroll.Y != y || d.contextExpanded == "" {
		t.Fatalf("Esc did not restore the expanded session: %q/%q at %.1f, want %.1f", d.tab, d.sub, d.contextScroll.Y, y)
	}
	d.back(true)
	if !d.routeContext || d.routeID != want.ID {
		t.Fatal("forward lost the request's context")
	}
}

func TestContextSparkAndPeak(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.tab, d.contextJump = "上下文", "会话窗口"
		s := &d.contextReport.data.Sessions[0]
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
		top := d.contextScroll.Y
		tt.ClickAt(x, y)
		if !d.routeContext || d.routeID != want.ID || !d.traceDate.Equal(want.Time) || d.contextExpanded != "" {
			t.Fatalf("spark opened #%d, want #%d at %v", d.routeID, want.ID, size)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if d.contextScroll.Y != top || d.tab != "上下文" {
			t.Fatal("return from spark changed scroll")
		}
		tt.RightClickAt(x, y)
		clickOn(t, tt, "查看这一轮的上下文")
		if d.focus.route != want.ID || !d.focus.at.Equal(want.Time) {
			t.Fatalf("context menu followed pointer to %d, want %d", d.focus.route, want.ID)
		}
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "查看峰值 "+id)
		if d.focus.route != s.Points[18].ID {
			t.Fatalf("peak click opened #%d", d.focus.route)
		}
	}
	s := &contextSession{Points: []contextPoint{{ID: 3, Tokens: 2}, {ID: 4, Tokens: 1, Window: 2}, {ID: 5, Tokens: 4, Window: 10}}}
	if pt, label := peakPoint(s); pt.ID != 4 || label != "50.0%" {
		t.Fatal("peak compared token counts across different windows")
	}
	s.Peak, s.Requests = 3000, 900
	s.Points = []contextPoint{{ID: 10, Tokens: 350}, {ID: 11, Tokens: 62}}
	if pt, label := peakPoint(s); pt.ID != 10 || label != shortNum(350) {
		t.Fatal("peak label referred to an earlier request outside the displayed series")
	}
}

func TestContextLocateRequest(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{minWidth, minHeight}, {defaultWidth, defaultHeight}} {
		d := fixture()
		d.tab = "上下文"
		s := &d.contextReport.data.Sessions[0]
		s.Requests = 1223
		d.focus = s.target()
		d.contextDetail.data = &contextDetail{series: s, requestPrompt: s.latest()}
		tt := ui.NewTester(d.view, size[0], size[1])
		if !tt.HasText("1223 / 1223") {
			t.Fatal("truncated timeline hid its current position")
		}
		clickOn(t, tt, "定位上下文请求")
		pt := s.Points[4]
		tt.Type("#" + routeKey(pt.ID))
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if d.focus.route != pt.ID || d.picker.open || len(d.previous) != 0 {
			t.Fatalf("request picker failed at %v: %d, want %d", size, d.focus.route, pt.ID)
		}
	}
}

func TestContextRefreshAndFiltering(t *testing.T) {
	raw := []byte(`{"days":7,"sessions":[{"agent":"a","key":"same","model":"old","peak":100},{"agent":"b","key":"same","model":"new","peak":300}]}`)
	r, err := decodeContextReport(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := desktop{}
	d.contextSort = "peak"
	first := d.filteredContext(r)
	if first.entries[0].Agent != "b" || len(first.models) != 3 {
		t.Fatal("wrong peak order or missing models")
	}
	rows := first.entries
	same, err := decodeContextReport(raw, r)
	if err != nil || same != r || &d.filteredContext(same).entries[0] != &rows[0] {
		t.Fatal("unchanged history discarded its displayed list")
	}
	d.contextAgent, d.contextModel = "a", "new"
	list := d.filteredContext(r)
	if d.contextModel != "" || len(list.entries) != 1 || list.entries[0].Agent != "a" {
		t.Fatal("invalid model or wrong same-key session")
	}
	d.contextQuery = "new"
	if len(d.filteredContext(r).entries) != 0 {
		t.Fatal("query not applied")
	}
	next, err := decodeContextReport([]byte(`{"days":7,"sessions":[{"agent":"b","model":"new"}]}`), r)
	if err != nil || next == r || len(d.filteredContext(next).entries) != 1 || d.contextAgent != "" {
		t.Fatal("changed report retained stale filters")
	}
}

func TestPromptLayoutSwitch(t *testing.T) {
	loadDesign()
	d := fixture()
	d.tab = "上下文"
	s := &d.contextReport.data.Sessions[0]
	d.focus = s.target()
	d.contextDetail.data = &contextDetail{series: s, requestPrompt: s.latest()}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	tt.Frame()
	grid := d.promptLayout.cells
	if grid == nil || len(d.promptLayout.visible) != 11 {
		t.Fatal("missing grid or parts")
	}
	clickOn(t, tt, "上下文矩形图")
	if len(d.promptLayout.tiles) == 0 {
		t.Fatal("map has no tiles")
	}
	clickOn(t, tt, "上下文方格")
	if d.promptLayout.cells != grid {
		t.Fatal("map switch discarded the grid")
	}
	tt.Scroll(360, 380, 0, 480)
	tt.Frame()
	clickOn(t, tt, "筛选内容 工具定义")
	if d.contentsKind != "tools" || len(d.promptLayout.visible) != 2 || d.promptLayout.visible[0].tokens() != 5440 {
		t.Fatal("tool filter did not select its largest item first")
	}
	clickOn(t, tt, "筛选内容 全部")
	if len(d.promptLayout.visible) != 11 || d.promptLayout.visible[0].part.Kind != "results" {
		t.Fatal("all-parts order changed")
	}
	next := &gateway.Prompt{Tokens: 50, Window: 100, Parts: []gateway.PromptPart{{Kind: gateway.PartChat, Tokens: 50}}}
	d.contentsKind = "files"
	d.preparePrompt(requestPrompt{prompt: next})
	if d.contentsKind != "" || d.promptLayout.cells == grid || len(d.promptLayout.visible) != 0 {
		t.Fatal("old prompt reused after navigating to another request")
	}
}
