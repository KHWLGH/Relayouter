package inspector

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestTraceMaskFilter(t *testing.T) {
	v := MergeTrace(nil, gateway.TraceState{Routes: []gateway.Route{
		{ID: 1},
		{ID: 2, Masked: &gateway.Masked{}},
		{ID: 3, Masked: &gateway.Masked{N: 2}},
		{ID: 4, Masked: &gateway.Masked{Warned: 3}, Done: true, Status: 200},
		{ID: 5, Masked: &gateway.Masked{Unread: 1}, Done: true, Status: 429},
		{ID: 6, Masked: &gateway.Masked{N: 1, Warned: 2, Unread: 3}},
		{ID: 7, Masked: &gateway.Masked{Key: 123, Kinds: map[string]int{"private": 1}}},
	}})
	if v.maskRoutes != 5 || v.maskTotals != (traceMaskCounts{replaced: 3, warned: 5, unread: 4}) {
		t.Fatalf("%d mask records, counts %+v", v.maskRoutes, v.maskTotals)
	}
	for query, want := range map[string]string{
		"": "7,6,5,4,3", "仅提醒": "6,4", "图片未识别": "6,5", "替换": "6,3", "#4": "4",
		"脱敏记录": "7,6,5,4,3", "HTTP 429": "5", "private": "",
	} {
		var ids []string
		for _, item := range v.filtered("masked", query) {
			ids = append(ids, item.ID)
		}
		if got := strings.Join(ids, ","); got != want {
			t.Errorf("masked query %q returned %s, want %s", query, got, want)
		}
	}
	if !v.Rows["4"].matches("success") || !v.Rows["5"].matches("error") {
		t.Fatal("masking changed the request outcome")
	}
	for id, tag := range map[string]string{"3": "已替换", "4": "仅提醒", "5": "图片未识别", "7": "脱敏记录"} {
		row := v.filtered("", "#"+id)
		if len(row) != 1 || !strings.Contains(row[0].Note, tag) {
			t.Errorf("route %s missing list tag %s", id, tag)
		}
	}
	next := MergeTrace(v, gateway.TraceState{IDs: []int64{3, 4, 6}, Routes: []gateway.Route{
		{ID: 6, Done: true, Status: 200, Masked: &gateway.Masked{Unread: 2}},
	}})
	if next.maskRoutes != 3 || next.maskTotals != (traceMaskCounts{replaced: 2, warned: 3, unread: 2}) {
		t.Fatalf("delta returned %d mask records, counts %+v", next.maskRoutes, next.maskTotals)
	}
	if len(next.filtered("masked", "仅提醒")) != 1 || len(v.filtered("masked", "仅提醒")) != 2 {
		t.Fatal("trace update lost retained rows or kept dropped mask events")
	}
}

type traceMaskHost struct {
	Host
	to core.Location
}

func (h *traceMaskHost) Navigate(to core.Location) { h.to = to }

func narrowTraceTester(d *Inspector, v *TraceView) *ui.Tester {
	// Reserve the desktop caption, top navigation, page header and divider.
	top := float32(widgets.CaptionHeight + 36 + 46 + 1)
	if !d.Live && !d.RouteContext {
		top += 38 // wrapped date picker
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).PaddingTop(top).Children(func() { d.TracePage(c, v) })
	}, 560, 420)
	tt.SetScale(1.5)
	tt.Frame()
	return tt
}

func TestTraceMaskMixedNarrow(t *testing.T) {
	widgets.LoadDesign()
	widgets.Theme(true)
	defer widgets.Theme(false)
	host := &traceMaskHost{}
	d := &Inspector{Runtime: &core.Runtime{ContentWidth: 536}, Host: host}
	d.Live, d.RouteID = true, 2
	const key = 1798531226301000001
	v := MergeTrace(nil, gateway.TraceState{Totals: gateway.Totals{Requests: 500}, Routes: []gateway.Route{
		{ID: 1, Done: true, Status: 200},
		{ID: 2, Done: true, Status: 429, Provider: "test", Group: &gateway.GroupRef{ID: "pool"},
			Masked: &gateway.Masked{N: 34567, Warned: 1293, Unread: 23, Key: key}},
	}})
	tt := narrowTraceTester(d, v)
	link, ok := tt.Find("脱敏记录")
	if !ok || link.X+link.W > 548 || link.Y+link.H > 420 {
		t.Fatalf("mask link outside the visible pane: %+v", link)
	}
	for _, label := range []string{"替换 34,567 处", "仅提醒 1,293 处", "图片未识别 23 张"} {
		r, ok := tt.Find(label)
		if !ok || r.X < link.X || r.X+r.W > link.X+link.W+1 || r.Y+r.H > link.Y+link.H+1 {
			t.Fatalf("%s at %+v outside link %+v", label, r, link)
		}
	}
	tab, ok := tt.Find("筛选路由 脱敏记录")
	if !ok || !tt.HasText("脱敏记录 1") {
		t.Fatal("mixed record must count as one route")
	}
	tt.Move(tab.X+tab.W/2, tab.Y+tab.H/2)
	tt.Advance(widgets.TipDelay + time.Millisecond)
	if !tt.HasText("已载入 2 条路由，其中 1 条有脱敏记录") {
		t.Fatal("mask summary mixed the resident set with gateway totals")
	}
	if err := tt.Click("脱敏记录"); err != nil || host.to.MaskTarget.Key != key {
		t.Fatal("mixed record did not retain its precise key", err)
	}
}

func TestTraceMaskNavigation(t *testing.T) {
	testenv.IsolateMagpie(t)
	t.Setenv("MAGPIE_TEST_SANDBOX", "1")
	widgets.LoadDesign()
	defer widgets.Theme(false)

	const id = 70101
	warn, finish := maskrec.Hold(maskrec.Record{Route: id, Values: []maskrec.Value{{Kind: "EMAIL", Action: "warn", N: 2}}})
	defer finish("", "")
	// A later record with the same route makes key precedence observable.
	image := maskrec.Add(maskrec.Record{Route: id, Values: []maskrec.Value{{Kind: "IMAGE", Action: maskrec.Unread, N: 3}}})
	for _, tc := range []struct {
		name    string
		mask    gateway.Masked
		want    int64
		context bool
		label   string
	}{
		{"live", gateway.Masked{Key: warn.Key, Warned: 2}, warn.Key, false, "仅提醒 2 处"},
		{"history", gateway.Masked{Unread: 3}, image.Key, false, "图片未识别 3 张"},
		{"context", gateway.Masked{Key: image.Key, Unread: 3}, image.Key, true, "图片未识别 3 张"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			widgets.Theme(tc.context)
			host := &traceMaskHost{}
			d := &Inspector{Runtime: &core.Runtime{ContentWidth: 536}, Host: host}
			d.RouteContext, d.RouteID, d.Live = tc.context, id, tc.name == "live"
			v := MergeTrace(nil, gateway.TraceState{Routes: []gateway.Route{{
				ID: id, Time: time.Now(), Model: "test", Done: !d.Live, Status: 429, Provider: "test",
				Group: &gateway.GroupRef{ID: "pool"}, Masked: &tc.mask,
			}}})
			tt := narrowTraceTester(d, v)
			if !d.RouteContext {
				if err := tt.Click("筛选路由 脱敏记录"); err != nil || d.RouteFilter != "masked" || d.RouteID != 0 {
					t.Fatal("mask filter did not reset the pinned route", err)
				}
				if err := tt.Click("选择 " + RouteKey(id)); err != nil || d.RouteID != id {
					t.Fatal("filtered route is not selectable", err)
				}
			}
			if !tt.HasText(tc.label) || tt.HasText("替换 0") {
				t.Fatalf("missing mask result: %v", tt.Texts())
			}
			if err := tt.Click("脱敏记录"); err != nil {
				t.Fatal(err)
			}
			target := host.to.MaskTarget
			if host.to.Sub != "脱敏记录" || target.Route != id || target.Key != tc.mask.Key {
				t.Fatalf("wrong target: %+v", target)
			}
			rows, _ := maskRecords(t.Context(), target, 0, maskrec.Filter{}, "")
			if len(rows) != 1 || rows[0].Key != tc.want {
				t.Fatalf("did not resolve record %d", tc.want)
			}
		})
	}
}
