package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestUninstallReviewWindow(t *testing.T) {
	widgets.LoadDesign()
	d := newDesktop()
	d.Agents.Data = &connections.AgentCatalog{
		Items: []widgets.Item{{ID: "direct"}, {ID: "hidden"}},
		Agents: map[string]connections.AgentInfo{
			"direct": {ID: "direct", Name: "Direct"},
			"hidden": {ID: "hidden", Name: "Hidden", Hidden: true, Connected: true},
		},
	}
	tt := ui.NewTester(func(c *ui.Context) { d.uninstallView(c, "共用 Magpie 目录") }, minWidth, minHeight)
	if !tt.HasText("共用 Magpie 目录") || tt.HasText("Direct") || !tt.HasText("Hidden") || d.Dialog != nil {
		t.Fatal("review should include hidden connections and wait for a selection")
	}
	// With no native window the async reader stops at its loading sheet.
	// No real agent lookup or preview process runs in this test.
	if err := tt.Click("预览恢复 hidden"); err != nil || d.Dialog == nil || d.Dialog.Title != "断开接入（Hidden）" || d.Dialog.Apply != nil {
		t.Fatal("review should only request the selected agent's preview", err)
	}
	tt.Frame()
	if err := tt.Click("关闭面板"); err != nil || d.Dialog != nil || d.Saving {
		t.Fatal("could not cancel preview", err)
	}
	d.Agents.Data = &connections.AgentCatalog{}
	tt.Frame()
	if !tt.HasText("当前未检测到已接入的 Agent。") {
		t.Fatal("missing empty state after refresh")
	}
}
