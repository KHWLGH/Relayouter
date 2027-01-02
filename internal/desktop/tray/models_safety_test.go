package tray

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestTrayWarnsBeforeDisconnect(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	f := widgets.Item{ID: "model", Name: "主模型", Note: "cloud/one"}
	a := connections.AgentInfo{ID: "example", Name: "Example", Connected: true, Fields: []widgets.Item{f}, Options: map[string][]agent.Option{"model": {{Value: f.Note, Ref: f.Note}, {Value: "own", Direct: "Vendor"}}}}
	cat := &connections.AgentCatalog{Quick: []string{a.ID}, Agents: map[string]connections.AgentInfo{a.ID: a}}
	var s Switcher
	s.Select(a.ID, f.ID)
	writes := 0
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		s.Navigate(c)
		ui.Column(c).Fill().Padding(12).Children(func() {
			s.View(c, cat, "", func(_ connections.AgentInfo, _ widgets.Item, o agent.Option) {
				if o.Value != "own" {
					t.Fatal(o)
				}
				writes++
			}, func() {})
		})
	}, 358, 465)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	click("选择主模型 own")
	if writes != 0 || !tt.HasText("确认切换模型") {
		t.Fatal("did not confirm", writes, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("选择主模型 own")
	clone := *cat
	cat = &clone
	tt.Frame()
	if writes != 0 || !s.Open() || s.warning != nil {
		t.Fatal("stale warning survived refresh")
	}
	click("选择主模型 own")
	click("切换模型")
	if writes != 1 {
		t.Fatal("expected one confirmed write", writes)
	}
}

func TestTrayRejectedEffortResetsEvenWithoutBusyFrame(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	f := widgets.Item{ID: "effort", Name: "推理强度", Note: "medium"}
	a := connections.AgentInfo{ID: "example", Options: map[string][]agent.Option{"effort": {{Value: "low"}, {Value: "medium"}, {Value: "high"}}}}
	writes := 0
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { connections.TrayEffort(c, a, f, false, func(o agent.Option) { writes++ }) })
	}, 358, 465)
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !tt.HasText("中") || writes != 1 {
		t.Fatal("failed effort still displayed", writes, tt.Texts())
	}
}
