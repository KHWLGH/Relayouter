package desktop

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func trayQuotaTester(d *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Background(widgets.Paper).PaddingX(16).Font(widgets.Tokens.Font.En).Children(func() {
			d.trayQuotas(c)
		})
	}, trayWidth, 160)
}

func TestAllQuotaEntrances(t *testing.T) {
	widgets.LoadDesign()
	for _, entry := range []string{"概览", "托盘设置", "快速面板"} {
		d := newDesktop()
		d.Ctx, d.Section, d.Tab = context.Background(), "01-Usage", "概览"
		d.Quotas = []provider.SubscriptionQuota{{Provider: "studio", Balance: "$11"}, {Provider: "lab", Balance: "$23"}}
		d.Options.HiddenCards = []string{allowance.CardID(d.Quotas[1])}
		d.Options.HiddenWindows = []string{"lab|weekly"}
		d.QuotaQuery, d.QuotaJump, d.QuotaScroll.Y = "old", "stale", 270
		d.ShowHiddenCards, d.FocusQuotaSearch = true, true
		var tt *ui.Tester
		switch entry {
		case "概览":
			tt = ui.NewTester(d.view, minWidth, minHeight)
		case "托盘设置":
			d.Section = "Advanced"
			tt = ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().Children(func() { d.TraySettings(c, minWidth) })
			}, minWidth, minHeight)
		case "快速面板":
			d.Tab = "额度"
			tt = trayQuotaTester(d)
		}
		if err := tt.Click("全部额度"); err != nil {
			t.Fatalf("%s: %v", entry, err)
		}
		if d.Section != "01-Usage" || d.Tab != "额度" || d.QuotaQuery != "" || d.QuotaJump != "" ||
			d.QuotaScroll.Y != 0 || d.FocusQuotaSearch || d.ShowHiddenCards || len(d.VisibleCards()) != 1 ||
			len(d.Options.HiddenCards) != 1 || len(d.Options.HiddenWindows) != 1 {
			t.Fatalf("%s retained a filter or jump, or changed saved visibility", entry)
		}
	}
}

func TestQuotaTemporaryVisibility(t *testing.T) {
	widgets.LoadDesign()
	d := newDesktop()
	d.Ctx, d.Section, d.Tab = context.Background(), "01-Usage", "额度"
	d.Options.QuotaTable = true
	d.Quotas = []provider.SubscriptionQuota{{Provider: "studio", Balance: "$11"}}
	d.Options.HiddenCards = []string{allowance.CardID(d.Quotas[0])}
	d.Options.HiddenWindows = []string{"studio|weekly"}
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "临时显示已隐藏的项目")
	if !tt.HasText("$11") || len(d.TrayCards(nil)) != 0 || len(d.Options.HiddenWindows) != 1 {
		t.Fatal("temporary display changed the tray or saved window visibility")
	}
	clickOn(t, tt, "全部取消隐藏")
	if d.ShowHiddenCards || len(d.TrayCards(nil)) != 1 || len(d.Options.HiddenWindows)+len(d.Options.HiddenCards) != 0 {
		t.Fatal("permanent unhide did not restore cards and windows")
	}
}

func TestTrayLegacyVisibility(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Quotas = []provider.SubscriptionQuota{{Provider: "studio", Name: "工作室", User: "sample", Balance: "$11"}}
	d.TrayPrefs.Hidden = []string{"studio"}
	d.TrayPrefs.Picks = []string{"studio|*", "lab|private@example.com"}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { d.TraySettings(c, 393) })
	}, 393, 360)
	clickOn(t, tt, "托盘显示")
	if d.Dialog == nil {
		t.Fatal("hidden providers cannot be managed")
	}
	tt = ui.NewTester(d.Dialog.Body, 458, 440)
	if !tt.HasText("跟随 工作室") || !tt.HasText("取消固定") || tt.HasText("private@example.com") {
		t.Fatal("missing or exposed legacy pins")
	}
}

func TestTrayQuotaSuffix(t *testing.T) {
	widgets.LoadDesign()
	d := newDesktop()
	now := time.Now()
	start, end := now.Add(-time.Hour), now.Add(4*time.Hour)
	q := provider.SubscriptionQuota{
		Name: "Studio Development Long Provider Name", Provider: "studio", User: "one", Alias: "••• 11111", Named: true, Balance: "$50",
		Windows: []provider.QuotaWindow{{Name: "5 小时", Used: 24, StartsAt: &start, ResetsAt: &end}},
	}
	d.Quotas = []provider.SubscriptionQuota{q}
	d.QuotaDisplay.Shared = map[string]int{allowance.CardID(q): 2}
	d.TrayPrefs.Picks = []string{provider.QuotaCardID(q)}
	d.TrayPrefs.Pace = true
	tt := trayQuotaTester(d)
	name, ok := tt.Find(d.TrayCardName(q))
	if !ok {
		t.Fatal("pinned account missing")
	}
	before := tt.Image()
	d.Quotas[0].Alias = "••• 88888"
	tt.Frame()
	after := tt.Image()
	for y := int(name.Y); y < int(name.Y+name.H); y++ {
		left, right := before.PixOffset(int(name.X), y), before.PixOffset(int(name.X+name.W), y)
		if !bytes.Equal(before.Pix[left:right], after.Pix[left:right]) {
			return
		}
	}
	t.Fatal("the rendered account did not change when only its suffix changed")
}
