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
)

type requestDrillHost struct {
	Host
	query stats.Query
	sheet *core.Sheet
}

func (h *requestDrillHost) Requests(q stats.Query)    { h.query = q }
func (h *requestDrillHost) PromptSheet(s *core.Sheet) { h.sheet = s }

func TestSpeedFilters(t *testing.T) {
	d := Explorer{Runtime: &core.Runtime{}}
	q := stats.Query{Period: usage.All, MinTTFT: 1200, MaxTPS: 12.5, Provider: "test"}
	f := RangeForm(q, time.Now())
	if got, ok := d.filterQuery(&f); !ok || got != q {
		t.Fatal("reopening filters changed a threshold", got)
	}
	for _, v := range []string{"-1", "NaN", "inf", "0"} {
		f.maxTPS = v
		if _, ok := d.filterQuery(&f); ok || f.issue == "" {
			t.Fatal("accepted invalid speed", v)
		}
	}
	f.minTTFT, f.maxTPS = "1.5", ""
	if _, ok := d.filterQuery(&f); ok || f.issue == "" {
		t.Fatal("accepted a fractional millisecond")
	}
	f.Extra.Source = usage.SourceMCP
	if got, ok := d.filterQuery(&f); !ok || got.MinTTFT != 0 || got.MaxTPS != 0 {
		t.Fatal("hidden thresholds excluded MCP requests")
	}
}

func TestRequestChoicesAndDrillDown(t *testing.T) {
	widgets.LoadDesign()
	host := &requestDrillHost{}
	d := Explorer{Runtime: &core.Runtime{Ctx: t.Context()}, Host: host}
	d.Query = stats.Query{Period: usage.All, Since: 10, Before: 1000, Pick: stats.Span{From: 100, Until: 400}, Search: "旧搜索"}
	current, old := stats.SessionID("caller", "current"), stats.SessionID("caller", "old")
	live := []widgets.NamedValue{{Name: "全部"}, {Value: current, Name: "CI"}}
	d.KeyChoices.Data = &live
	values := d.callerChoices([]stats.Group{{ID: current}, {ID: old}}, old)
	if len(values) != 3 || !strings.Contains(widgets.NameOf(values, old), "历史密钥") || len(live) != 2 {
		t.Fatal("historical key picker duplicated a live key or mutated the source catalog")
	}
	r := stats.Request{Caller: old, Route: 12, Session: "opaque", Remote: true, Computer: "device", UpstreamKey: "provider-key", Provider: "example"}
	d.requestChoices.Data = &requestChoices{
		devices:   []widgets.NamedValue{{Value: "device", Name: "笔记本"}},
		bySession: map[string][]string{"opaque": {"客户支持"}},
	}
	for _, name := range []string{"来源设备", "会话标签", "同一网关密钥", "同一上游密钥", "同一路由的请求"} {
		q := d.Query.TimeRange()
		body := func(c *ui.Context) { d.requestOrigin(c, r) }
		if strings.HasPrefix(name, "同一") {
			d.inspectTiming(r)
			body = host.sheet.Body
		}
		switch name {
		case "来源设备":
			q.Computer = r.Computer
		case "会话标签":
			q.Label = "客户支持"
		case "同一网关密钥":
			q.Caller = old
		case "同一上游密钥":
			q.UpstreamKey, q.Provider = r.UpstreamKey, r.Provider
		case "同一路由的请求":
			q.Route, q.Computer = r.Route, r.Computer
		}
		tt := ui.NewTester(body, 516, 600)
		if err := tt.Click(name); err != nil || host.query != q {
			t.Fatalf("%s lost the selected time range or device: %+v, %v", name, host.query, err)
		}
	}
}
