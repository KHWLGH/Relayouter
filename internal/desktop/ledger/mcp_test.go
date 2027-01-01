package ledger

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func mcpFixture(t *testing.T) (*Explorer, *requestDrillHost) {
	t.Helper()
	host := &requestDrillHost{}
	now := time.Now().Truncate(time.Minute)
	q := stats.Query{
		Period: usage.All, Purpose: usage.PurposeOf(usage.KindMCP), Offset: stats.PageSize,
		Agent: "demo", Computer: usage.ThisComputer, Search: "read", Caller: "opaque",
		Since: now.Add(-72 * time.Hour).UnixNano(), Before: now.UnixNano(),
		Pick: stats.Span{From: now.Add(-24 * time.Hour).UnixNano(), Until: now.UnixNano()},
		Rank: stats.RankPick{By: "agent", ID: "demo"},
	}
	p := &stats.Page{
		Query: q, Total: 101, ToolFailures: 3,
		Tools: []usage.ToolCalls{
			{Server: "alpha", Tool: "read", Calls: 93, PerDay: 93, Failed: 1, Last: now.Add(-time.Hour)},
			{Server: "beta", Tool: "read", Calls: 8, PerDay: 8, Failed: 2, Last: now.Add(-time.Minute)},
		},
		Rows: []stats.Request{{
			At: now.Add(-2 * time.Hour), MCPServer: "alpha", Requested: "read", Source: usage.SourceMCP, Kind: usage.KindMCP,
			Duration: 350, Agent: "demo", Status: "成功",
		}},
	}
	d := &Explorer{Runtime: &core.Runtime{Ctx: t.Context(), Section: "02-Requests", Page: p, Query: q}, Host: host}
	return d, host
}

func TestMCPRequestsAndSheet(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	for _, width := range []int{492, 592, 970} {
		d, host := mcpFixture(t)
		d.ContentWidth, d.ContentHeight = float32(width), 280
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Background(widgets.Paper).Children(func() { d.Records(c, d.ContentWidth) })
		}, width, 280)
		for _, name := range []string{"工具", "服务器", "alpha", "read", "耗时", "状态", mcpTitle, "取消排行筛选", "取消时段筛选"} {
			if box, ok := tt.Find(name); !ok || box.X < 0 || box.X+box.W > float32(width)+1 || box.W < 12 || box.Y+box.H > 280 {
				t.Fatalf("missing or clipped %q at width %d: %v", name, width, box)
			}
		}
		if err := tt.Click(mcpTitle); err != nil || host.sheet == nil || host.sheet.FullBody == nil {
			t.Fatal("MCP summary did not open the sheet", err)
		}
		sheet := host.sheet
		panel := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Background(widgets.Paper).Children(func() { sheet.FullBody(c) })
		}, 500, 352)
		click := func(name string) {
			t.Helper()
			if err := panel.Click(name); err != nil {
				t.Fatal(name, err)
			}
		}
		if !panel.HasText("101 次调用") || !panel.HasText("3 次失败") || !panel.HasText("导出统计 CSV") {
			t.Fatal("statistics did not include tools from the previous page")
		}
		click("按最近调用排序")
		a, _ := panel.Find("查看调用 read  alpha")
		b, _ := panel.Find("查看调用 read  beta")
		if b.Y >= a.Y || d.Page.Tools[0].Server != "alpha" {
			t.Fatal("sort order incorrect or shared page mutated")
		}
		click("MCP 服务器")
		click("选择MCP 服务器 beta")
		if !panel.HasText("8 次调用") || panel.HasText("查看调用 read  alpha") {
			t.Fatal("server filter did not isolate the correct tool")
		}
		click("查看失败 read  beta")
		want := d.Query
		want.MCPServer, want.MCPTool, want.Outcome, want.Offset = "beta", "read", "failed", 0
		if host.sheet != nil || host.query != want || d.Query != d.Page.Query {
			t.Fatal("drilling into a failure lost the original query or page")
		}
	}
}

func TestMCPServerStats(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d, host := mcpFixture(t)
	before := d.Query
	d.ContentWidth = 300
	d.OpenMCPStats("beta")
	if host.sheet != nil || d.Notice == "" {
		t.Fatal("missing index did not show a notice")
	}
	q := stats.Query{Period: usage.Week, Purpose: usage.PurposeOf(usage.KindMCP), MCPServer: "beta"}
	d.Page.Query = q
	d.OpenMCPStats("beta")
	sheet := host.sheet
	if sheet == nil || !sheet.Back {
		t.Fatal("service sheet cannot return to the selected service")
	}
	panel := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { sheet.FullBody(c) })
	}, 300, 440)
	if !panel.HasText("近 7 天") || !panel.HasText("8 次调用") || panel.HasText("查看调用 read  alpha") {
		t.Fatal("the selected server was not isolated", panel.Texts())
	}
	for _, action := range []string{"查看失败 read  beta", "导出统计 CSV", "查看失败", "查看调用"} {
		if r, ok := panel.Find(action); !ok || r.X < 0 || r.X+r.W > 301 || r.W < 16 {
			t.Fatalf("%s is clipped at 300 dp: %v", action, r)
		}
	}
	if err := panel.Click("查看失败 read  beta"); err != nil {
		t.Fatal(err)
	}
	q.MCPTool, q.Outcome = "read", "failed"
	if d.Query != before || host.query != q || host.sheet != nil {
		t.Fatal("service drill inherited unrelated filters or replaced browser state")
	}
	d.Page.Tools = nil
	d.OpenMCPStats("beta")
	empty := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { host.sheet.FullBody(c) })
	}, 300, 440)
	if !empty.HasText("beta") || !empty.HasText("没有符合条件的 MCP 调用") {
		t.Fatal("empty results lost the server filter", empty.Texts())
	}
}

func TestMCPFilterAndRequestIdentity(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d, host := mcpFixture(t)
	q := d.Query
	q.Offset = 0
	d.Query, d.Page.Query = q, q
	d.ShowFilters = true
	f := RangeForm(q, time.Now().In(usage.Zone("")))
	tt := ui.NewTester(func(c *ui.Context) { d.mcpFilters(c, &f) }, 451, 260)
	if err := tt.Click(mcpTitle); err != nil || host.sheet == nil || d.ShowFilters {
		t.Fatal("filter drawer did not open tool statistics", err)
	}
	r := d.Page.Rows[0]
	other := r
	other.MCPServer = "beta"
	if SameRequest(r, other) {
		t.Fatal("two servers sharing the same tool were treated as one request")
	}
	other = r
	other.Requested = "list"
	if SameRequest(r, other) {
		t.Fatal("two tools on the same server were treated as one request")
	}
	tt = ui.NewTester(func(c *ui.Context) { d.mcpDetail(c, r) }, 470, 250)
	if err := tt.Click("MCP 工具"); err != nil {
		t.Fatal(err)
	}
	q.MCPServer, q.MCPTool = r.MCPServer, r.Requested
	if host.query != q || !strings.Contains(FilterDescription(q), "服务器 alpha") || !strings.Contains(FilterDescription(q), "工具 read") {
		t.Fatal("tool or server missing from drill-down or filter summary")
	}
	d.inspectTiming(r)
	tt = ui.NewTester(host.sheet.Body, 480, 480)
	if tt.HasText("请求模型") || !tt.HasText("alpha") || !tt.HasText("read") {
		t.Fatal("diagnostic labeled an MCP tool as a model")
	}
}

func TestRequestSessionPluginVisibility(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d, _ := mcpFixture(t)
	d.ContentWidth, d.ContentHeight = 536, 420
	row := &d.Page.Rows[0]
	row.Session = "local-session-hash"
	for _, disabled := range []bool{false, true, false} {
		d.SetDisabledPages(core.DisabledPages{Sessions: disabled})
		for _, view := range []string{"详情", "速览", "右键"} {
			d.Inspected = nil
			if view == "详情" {
				d.Inspected = row
			}
			d.RequestPeek = view == "速览"
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().Children(func() { d.Records(c, d.ContentWidth) })
			}, 536, 420)
			if view == "右键" {
				if err := tt.RightClick("请求 1"); err != nil || !tt.HasText("查看上下文") {
					t.Fatal("request menu did not open", err)
				}
			}
			if tt.HasText("阅读会话") == disabled {
				t.Fatalf("%s session action did not follow plugin state", view)
			}
		}
	}
	row.Remote = true
	if d.canReadSession(*row) {
		t.Fatal("remote session offered a local reader")
	}
}
