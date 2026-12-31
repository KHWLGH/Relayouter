package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestDisplayExistingWindow(t *testing.T) {
	testenv.IsolateMagpie(t)
	root := filepath.Dir(settings.Dir())
	t.Setenv("APPDATA", root)
	if dir, err := os.UserConfigDir(); err != nil || dir != root {
		t.Fatal("expected an isolated Relayouter profile", err)
	}
	dir := filepath.Join(root, "Relayouter")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "window.json"), []byte(`{"Night":true,"Zoom":110,"Width":940,"Height":670}`), 0600); err != nil {
		t.Fatal(err)
	}
	shared := settings.Defaults()
	shared.OnTop, shared.ReduceMotion, shared.OpenInTray = true, true, true
	shared.Tray, shared.TrayNoNumber, shared.TrayPace, shared.TrayNoCost = "window", true, true, true
	shared.TrayUsageEvery, shared.TrayUsages = 5, []string{"one|*"}
	if err := settings.Save(shared); err != nil {
		t.Fatal(err)
	}
	units := widgets.UsageUnits.Swap(nil)
	t.Cleanup(func() { widgets.UsageUnits.Store(units) })
	d := newDesktop()
	d.loadPreferences()
	p := d.readDisplay()
	d.loadTrayPreferences(p)
	if p.Theme != "dark" || !p.ReduceMotion || !p.OnTop || !p.OpenInTray ||
		p.Tray != "window" || !d.TrayPrefs.HideNumber || !d.TrayPrefs.Pace || !d.TrayPrefs.HideCost ||
		d.TrayPrefs.Interval != 5*time.Minute || !slices.Equal(d.TrayPrefs.Picks, shared.TrayUsages) {
		t.Fatal("existing user did not receive the original window and tray choices")
	}
	d.SavePreferences()
	if err := settings.Save(settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	again := newDesktop()
	again.loadPreferences()
	again.readDisplay()
	if again.zoomPercent != 110 || again.savedWidth != 940 || again.savedHeight != 670 ||
		!again.Display.OnTop || again.Display.Theme != "dark" || again.Display.Tray != "window" {
		t.Fatal("a restart or a shared edit displaced the migrated choices")
	}
	if err := clientprefs.Edit(func(p *clientprefs.Display) error {
		p.OnTop, p.ReduceMotion, p.Tray, p.Theme = false, false, "panel", "light"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p = again.readDisplay()
	if p.OnTop || p.ReduceMotion || p.Tray != "panel" || p.Theme != "light" {
		t.Fatal("refresh ignored the local edit")
	}
	if err := os.WriteFile(filepath.Join(dir, "display.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	again.loadTrayPreferences(again.readDisplay())
	if again.Display.Theme != "light" || !again.TrayPrefs.Pace {
		t.Fatal("a damaged display file displaced the last good choices")
	}
	if err := os.Remove(filepath.Join(dir, "display.json")); err != nil {
		t.Fatal(err)
	}
	if p := again.readDisplay(); p.Theme != "light" || !p.TrayPace {
		t.Fatal("a missing local file triggered another import during refresh")
	}
}

func TestDisplayTrayCurrency(t *testing.T) {
	original := widgets.UsageUnits.Swap(nil)
	t.Cleanup(func() { widgets.UsageUnits.Store(original) })
	d := newDesktop()
	d.Display = &clientprefs.Display{}
	shared := settings.Defaults()
	shared.TrayCurrency = "cny"
	for _, choice := range []struct{ currency, want string }{{"", "$"}, {"cny", "¥"}, {"usd", "$"}} {
		u := widgets.ReadUnits(&shared)
		u.Rate.CNYPerUSD = 7
		d.Display.TrayCurrency = choice.currency
		d.ApplyUnits(u)
		if !strings.HasPrefix(widgets.TrayCost(1, false), choice.want) || !strings.HasPrefix(widgets.Money(1, "", 2), "$") {
			t.Fatal("tray and shared currency choices did not stay independent", choice)
		}
	}
}

func TestDisplayControlsWithUnreadableSharedSettings(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.SetDisplay(&clientprefs.Display{Theme: "dark", Tray: "window", TrayUsageEvery: 3})
	d.Settings.Data, d.Settings.Issue = nil, "无法读取设置"
	d.OpenSettings("通用")
	tt := ui.NewTester(d.view, 900, 700)
	if _, ok := tt.Find("主题 深色"); !ok {
		t.Fatal("local theme missing", tt.Texts())
	}
	clickOn(t, tt, "托盘")
	if _, ok := tt.Find("左键操作 主窗口"); !ok {
		t.Fatal("local tray action missing", tt.Texts())
	}
}
