package connections

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestAgentEffortStops(t *testing.T) {
	options := []widgets.NamedValue{{Name: "默认"}, {Value: "low", Name: "低"}, {Value: "high", Name: "高"}, {Value: "persistent", Name: "持续"}}
	before := slices.Clone(options)
	for _, tc := range []struct {
		value           string
		at, count, bars int
	}{{"high", 2, 4, 3}, {"medium", 2, 5, 2}, {"max", 3, 5, 3}, {"unknown", 0, 5, 0}, {"", 0, 4, 0}, {"persistent", 3, 4, 4}} {
		stops, at := effortStops(options, tc.value)
		if at != tc.at || len(stops) != tc.count || stops[at].Value != tc.value || !slices.Equal(options, before) {
			t.Errorf("%q: stops=%v current=%d options=%v", tc.value, stops, at, options)
		}
		if n := effortBars(stops, options, at, at); n != tc.bars {
			t.Errorf("%q: lit %d bars, expected %d", tc.value, n, tc.bars)
		}
	}
}

func TestAgentEffortDragAndKeyboard(t *testing.T) {
	widgets.LoadDesign()
	f := widgets.Item{ID: "subagent_effort", Name: "子 Agent 推理强度", Note: "medium"}
	options := []widgets.NamedValue{{Name: "跟随会话"}, {Value: "low", Name: "低"}, {Value: "medium", Name: "中"}, {Value: "high", Name: "高"}, {Value: "xhigh", Name: "极高"}}
	var saves []string
	var blocked bool
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			effortSlider(c, "sample", f, options, blocked, false, func(next string) {
				saves = append(saves, next)
				f.Note = next
			})
		})
	}, 234, 42)
	rail, ok := tt.Find("调整子 Agent 推理强度")
	if !ok || rail.W < 100 {
		t.Fatal("missing slider", rail, tt.Texts())
	}
	left, right, y := rail.X+8, rail.X+rail.W-8, rail.Y+rail.H/2
	tt.Press(left, y)
	tt.Move(right+20, y+19)
	if r, _ := tt.Find("调整子 Agent 推理强度"); !tt.HasText("极高") || r != rail || len(saves) != 0 {
		t.Fatal("drag must preview the destination without moving the rail or writing", rail, r, saves, tt.Texts())
	}
	tt.Release(right+20, y+19)
	if !slices.Equal(saves, []string{"xhigh"}) {
		t.Fatal("settled level must be written once", saves)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnd)
	if !slices.Equal(saves, []string{"xhigh", "high", "", "xhigh"}) {
		t.Fatal("keyboard adjustments", saves)
	}
	tt.Press(left, y)
	tt.CancelPress()
	tt.Frame()
	if !tt.HasText("极高") || len(saves) != 4 {
		t.Fatal("canceled press must restore the saved value", saves, tt.Texts())
	}
	tt.Press(left, y)
	f.Note = "low"
	tt.Frame()
	tt.Release(left, y)
	tt.Frame()
	if !tt.HasText("低") || len(saves) != 4 {
		t.Fatal("an external change during drag should cancel it", saves, tt.Texts())
	}
	blocked = true
	tt.Frame()
	tt.Press(right, y)
	tt.Release(right, y)
	if len(saves) != 4 || !tt.HasText("低") {
		t.Fatal("stale drag or blocked control wrote an override", saves, tt.Texts())
	}
}

func TestAgentTrayEffort(t *testing.T) {
	widgets.LoadDesign()
	options := []agent.Option{{Value: "high", Note: "guide"}, {Value: "low"}}
	a := AgentInfo{ID: "demo", Options: map[string][]agent.Option{"reasoning_effort": options}}
	f := widgets.Item{ID: "reasoning_effort", Name: "推理强度", Note: "medium"}
	var saves []agent.Option
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			if !TrayEffort(c, a, f, false, func(o agent.Option) {
				saves = append(saves, o)
				f.Note = o.Value
			}) {
				t.Fatal("effort picker missing")
			}
		})
	}, 288, 110)
	if !tt.HasText("低") || !tt.HasText("高") || !tt.HasText("中") {
		t.Fatal("unlisted override or endpoints not shown", tt.Texts())
	}
	tt.Key(0, ui.KeyRight)
	if len(saves) != 1 || saves[0].Note != "guide" || saves[0].Value != "high" || options[0].Value != "high" {
		t.Fatal("tray save lost the original option", saves)
	}
}
