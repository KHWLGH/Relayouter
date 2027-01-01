package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

const (
	benchUIRows        = 100_000
	benchUIFailEvery   = 10
	benchUIDeepPage    = benchUIRows*4/5/stats.PageSize + 1
	benchUIIterations  = 10
	benchUIScrollSteps = 20
)

type benchUIClock struct {
	name string
	hz   int64
	tick func() int64
}

func TestRelayouterBenchUI(t *testing.T) {
	path := os.Getenv("RELAYOUTER_BENCH_UI")
	if path == "" {
		t.Skip("set RELAYOUTER_BENCH_UI to the output JSON path")
	}
	root := testenv.IsolateAccounts(t)
	cache := benchUILedger(t)
	widgets.LoadDesign()
	previous := widgets.UsageUnits.Swap(widgets.ReadUnits(settings.Ref()))
	defer widgets.UsageUnits.Store(previous)

	clock := newBenchUIClock(t)
	prefs := filepath.Join(root, "window.json")
	// Validate one warm-up round and discard its samples.
	benchUIRound(t, cache, prefs, clock, make(map[string][]float64))
	samples := make(map[string][]float64)
	for range benchUIIterations {
		benchUIRound(t, cache, prefs, clock, samples)
	}
	writeBenchUIReport(t, path, clock, samples)
}

func writeBenchUIReport(t *testing.T, path string, clock benchUIClock, samples map[string][]float64) {
	t.Helper()
	report := map[string]any{
		"schema":                     1,
		"os":                         runtime.GOOS,
		"arch":                       runtime.GOARCH,
		"go":                         runtime.Version(),
		"clock":                      clock.name,
		"ticks_per_second":           clock.hz,
		"rows":                       benchUIRows,
		"failed_rows":                benchUIRows / benchUIFailEvery,
		"page_size":                  stats.PageSize,
		"deep_page":                  benchUIDeepPage,
		"iterations":                 benchUIIterations,
		"scroll_steps_per_iteration": benchUIScrollSteps,
		"warmup":                     1,
		"width":                      defaultWidth,
		"height":                     defaultHeight,
		"semantics": map[string]string{
			"timing":        "从调用 MyGo Tester.Click（含控件定位、按下和释放）或 Tester.Scroll 到带目标数据的视图完成离屏软件绘制，按轮次记录毫秒耗时。",
			"setup":         "每轮重新打开已建好的索引并渲染全部历史概览。建库、概览准备、结果校验和系统窗口上屏均在计时范围外。",
			"open_requests": "概览点击「请求」，包含写入临时窗口偏好，复用概览已加载的首页数据。",
			"next_page":     "请求首页点击下一页，显示第二页。",
			"jump_deep":     fmt.Sprintf("在第二页打开页码弹窗并输入 %d，计时从点击「跳转」到第 %d 页绘制完成。", benchUIDeepPage, benchUIDeepPage),
			"filter_failed": "在深页点击「失败」，显示失败请求首页。",
			"scroll_step":   fmt.Sprintf("在失败请求首页连续向下滚动 %d 次，每次一行（%g DIP）。单次 Tester.Scroll 含同步重绘，按轮次、步序平铺，逐步校验位移和新首行记录。", benchUIScrollSteps, widgets.Tokens.Sizes.LogRow),
			"read":          "翻页、跳转和筛选包含异步 Index.Read 和 Tester.Frame 重绘，测试通道代替原生窗口消息队列。",
		},
		"samples_ms": samples,
	}
	if v := preferences.ClientVersion(); v != "" && v != "开发版" {
		report["relayouter_version"] = v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Replace != nil || dep.Version == "" {
				continue
			}
			switch dep.Path {
			case "github.com/egoist/mygo":
				report["mygo_version"] = dep.Version
			case "github.com/yetone/magpie":
				report["magpie_version"] = dep.Version
			}
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(dir, ".bench-ui-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(out.Name())
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := errors.Join(enc.Encode(report), out.Close()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(out.Name(), path); err != nil {
		t.Fatal(err)
	}
}

// Position zero is the newest request. Distinct timestamps and route IDs
// let us check the rendered first row and the order of the whole page.
func benchUIRecord(position int) usage.Record {
	r := usage.Record{
		Time:     time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(position) * time.Minute),
		RouteID:  int64(benchUIRows - position),
		Agent:    [...]string{"codex", "claude", "pi"}[position%3],
		Provider: fmt.Sprintf("bench-%d", position%4),
		Model:    fmt.Sprintf("model-%d", position%7),
		Status:   200, Tries: 1, TTFT: 120, Millis: int64(500 + position%2300),
		Input: 1024 + position%8192, Output: 128, CacheRead: position % 1024,
	}
	if (position+1)%benchUIFailEvery == 0 {
		r.Status, r.Output, r.TTFT = 502, 0, 0
	}
	return r
}

func benchUILedger(t *testing.T) stats.Cache {
	t.Helper()
	if filepath.Dir(usage.Path()) != settings.Dir() {
		t.Fatal("usage log outside isolated profile")
	}
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	const config = `{"timeZone":"UTC","sessionReads":{"asked":true,"all":false},"noWSLAgents":true,"noAccountDiscovery":true}`
	if err := os.WriteFile(settings.Path(), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	log, err := os.OpenFile(usage.Path(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	buf := bufio.NewWriterSize(log, 256<<10)
	enc := json.NewEncoder(buf)
	for i := benchUIRows - 1; i >= 0; i-- {
		r := benchUIRecord(i)
		if err := enc.Encode(&r); err != nil {
			log.Close()
			t.Fatal(err)
		}
	}
	if err := errors.Join(buf.Flush(), log.Close()); err != nil {
		t.Fatal(err)
	}
	cache, err := stats.Open()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := cache.Index()
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(idx.Refresh(t.Context(), false, nil), idx.Close()); err != nil {
		t.Fatal(err)
	}
	return cache
}

// ui.Tester has no mygo.Window.Update queue. Start the real index read
// from the control's Read callback and apply it on the tester goroutine.
type benchUIHost struct {
	*desktop
	ready chan benchUIResult
}

type benchUIResult struct {
	page *stats.Page
	err  error
}

func (h *benchUIHost) Read() {
	h.Reading = true
	q := h.Query
	go func() {
		page, err := h.Index.Read(h.Ctx, q)
		h.ready <- benchUIResult{page, err}
	}()
}

func benchUIRound(t *testing.T, cache stats.Cache, prefs string, clock benchUIClock, samples map[string][]float64) {
	t.Helper()
	idx, err := cache.Index()
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	d := newDesktop()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	d.Ctx, d.Index, d.prefFile = ctx, idx, prefs
	d.Section, d.Tab, d.Query = "01-Usage", "概览", stats.Query{Period: usage.All}
	d.Page, err = idx.Read(d.Ctx, d.Query)
	if err != nil {
		t.Fatal(err)
	}
	host := &benchUIHost{desktop: d, ready: make(chan benchUIResult, 1)}
	d.Explorer.Host = host
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	if _, ok := tt.Find(widgets.Number(benchUIRows)); !ok || d.Page.Sum.Calls != benchUIRows {
		t.Fatalf("expected populated overview, got %d calls", d.Page.Sum.Calls)
	}
	record := func(action string, elapsed int64) {
		t.Helper()
		if elapsed <= 0 {
			t.Fatalf("%s: %s measured %d ticks", action, clock.name, elapsed)
		}
		samples[action] = append(samples[action], float64(elapsed)*1000/float64(clock.hz))
	}
	measure := func(action, label string, offset int, outcome string) {
		t.Helper()
		start := clock.tick()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if d.Reading {
			var result benchUIResult
			select {
			case result = <-host.ready:
			case <-ctx.Done():
				t.Fatalf("%s: %v", action, ctx.Err())
			}
			if result.err != nil {
				t.Fatal(result.err)
			}
			d.Page, d.Reading = result.page, false
			tt.Frame()
		}
		record(action, clock.tick()-start)
		want := stats.Query{Period: usage.All, Offset: offset, Outcome: outcome}
		checkBenchUIPage(t, tt, d, want)
	}
	measure("open_requests", "用量 请求", 0, "")
	measure("next_page", "next", stats.PageSize, "")
	clickOn(t, tt, "跳转到指定页")
	tt.Type(strconv.Itoa(benchUIDeepPage))
	measure("jump_deep", "跳转", (benchUIDeepPage-1)*stats.PageSize, "")
	measure("filter_failed", "失败", 0, "failed")

	clickOn(t, tt, "请求 1")
	if d.Inspected == nil || d.Inspected.Route != d.Page.Rows[0].Route || !tt.HasText("请求详情") {
		t.Fatal("filtered first row did not open the expected request")
	}
	tt.Key(0, ui.KeyEscape)

	// Inspect the rendered cells directly. ListState.Visible marks the list
	// as observed and can make the next scroll request an extra frame.
	top := checkBenchUIRow(t, tt, 0, d.Page.Rows[0].At)
	x, y := top.X+top.W/2, top.Y+top.H/2
	dy := widgets.Tokens.Sizes.LogRow
	for step := 1; step <= benchUIScrollSteps; step++ {
		want := benchUIRecord((step+1)*benchUIFailEvery - 1)
		before := checkBenchUIRow(t, tt, step, want.Time)
		start := clock.tick()
		tt.Scroll(x, y, 0, dy)
		record("scroll_step", clock.tick()-start)
		after := checkBenchUIRow(t, tt, step, want.Time)
		if before.Y-after.Y != dy || after.Y != top.Y {
			t.Fatalf("scroll step %d: route %d moved from y=%g to %g, want %g DIP up to %g", step, want.RouteID, before.Y, after.Y, dy, top.Y)
		}
	}
}

func checkBenchUIPage(t *testing.T, tt *ui.Tester, d *desktop, want stats.Query) {
	t.Helper()
	if d.prefError != "" {
		t.Fatal(d.prefError)
	}
	if d.Section != "02-Requests" || d.Sub != "" || d.Dialog != nil || d.Query != want || d.Page.Query != want {
		t.Fatalf("expected request list %+v, got %s/%s %+v, page %+v, dialog open=%t", want, d.Section, d.Sub, d.Query, d.Page.Query, d.Dialog != nil)
	}
	stride := 1
	if want.Outcome == "failed" {
		stride = benchUIFailEvery
	}
	total := benchUIRows / stride
	if d.Page.Total != total || len(d.Page.Rows) != stats.PageSize {
		t.Fatalf("got %d rows of %d, want %d of %d", len(d.Page.Rows), d.Page.Total, stats.PageSize, total)
	}
	for i, row := range d.Page.Rows {
		r := benchUIRecord((want.Offset+i+1)*stride - 1)
		if row.Route != r.RouteID || row.Code != r.Status || !row.At.Equal(r.Time) {
			t.Fatalf("row %d got route %d (%d), want %d (%d)", i, row.Route, row.Code, r.RouteID, r.Status)
		}
	}
	counter := fmt.Sprintf("%s – %s   /   %s", widgets.Number(want.Offset+1), widgets.Number(want.Offset+stats.PageSize), widgets.Number(total))
	if _, ok := tt.Find(counter); !ok {
		t.Fatalf("missing page counter %q", counter)
	}
	checkBenchUIRow(t, tt, 0, d.Page.Rows[0].At)
}

func checkBenchUIRow(t *testing.T, tt *ui.Tester, index int, at time.Time) ui.Rect {
	t.Helper()
	row, ok := tt.Find(fmt.Sprintf("请求 %d", index+1))
	if !ok || row.X < 0 || row.X+row.W > defaultWidth || row.Y < 0 || row.Y+row.H > defaultHeight {
		t.Fatalf("request %d outside viewport: %v", index+1, row)
	}
	stamp := at.In(widgets.DisplayZone()).Format("01/02 15:04")
	cell, found := tt.Find(stamp)
	if !found || cell.W <= 0 || cell.H <= 0 || !row.Contains(cell.X+cell.W/2, cell.Y+cell.H/2) {
		t.Fatalf("expected %s in request %d, got row %v, cell %v", stamp, index+1, row, cell)
	}
	return row
}
