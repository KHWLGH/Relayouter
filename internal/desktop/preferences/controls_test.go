package preferences

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type diagnosticHost struct{ Host }

func (diagnosticHost) GatewayStatus() string { return "网关未运行" }

func TestDiagnosticSummary(t *testing.T) {
	const private = "sensitive-placeholder"
	d := &Editor{Host: diagnosticHost{}, Runtime: &core.Runtime{ReadError: private}}
	v := &Configuration{address: private, pluginIssue: private, providerIssue: private}
	for _, local := range []bool{false, true} {
		if local {
			v.localOnly = true
			d.Settings.Issue = private
		}
		summary := d.diagnosticSummary(v)
		if strings.Contains(summary, private) || !strings.Contains(summary, "用量索引 读取失败") ||
			!strings.Contains(summary, "Relayouter "+clientVersion) || !strings.Contains(summary, "网关未运行") {
			t.Fatal("diagnostic copy lost its status or leaked an error")
		}
	}
}

func TestAllowanceSettings(t *testing.T) {
	testenv.IsolateMagpie(t)
	if err := saveSetting("quotaEvery", 0, json.RawMessage("10")); err != nil || provider.QuotaEvery() != 10*time.Minute {
		t.Fatal("background interval", err)
	}
	if err := saveSetting("quotaEvery", 0, json.RawMessage("5")); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale interval accepted", err)
	}
	if err := saveSetting("quotaEvery", 10, json.RawMessage("3")); err == nil {
		t.Fatal("invalid interval accepted")
	}
	for _, key := range []string{"quotaReads", "claudeReads"} {
		if err := saveSetting(key, "", json.RawMessage(`"asked"`)); err != nil {
			t.Fatal(key, err)
		}
	}
	if provider.QuotaEvery() != 0 || !provider.ClaudeReadsAsked() {
		t.Fatal("manual-only mode did not take precedence")
	}
	for key, input := range map[string]string{"usageAlert": " 085 ", "balanceAlert": "2.50", "resetReminder": "24", "turnDoneAlert": "90"} {
		value, err := alertLimits[key].parse(input)
		if err != nil {
			t.Fatal(key, err)
		}
		old, _ := settingsapi.Value(settings.Load(), key)
		if err := saveSetting(key, old, json.RawMessage(value)); err != nil {
			t.Fatal(key, err)
		}
	}
	for key, invalid := range map[string]string{"usageAlert": "101", "balanceAlert": "NaN", "resetReminder": "-1", "turnDoneAlert": "1.1"} {
		if _, err := alertLimits[key].parse(invalid); err == nil {
			t.Fatal("invalid threshold accepted", key)
		}
	}
	s := settings.Load()
	if s.UsageAlert != 85 || s.BalanceAlert != 2.5 || s.ResetReminder != 24 || s.TurnDoneAlert != 90 || s.QuotaEvery != 10 || s.QuotaReads != "asked" {
		t.Fatal("threshold or interval lost")
	}
	if err := saveSetting("quotaReads", "asked", json.RawMessage(`""`)); err != nil || provider.QuotaEvery() != 10*time.Minute || !provider.ClaudeReadsAsked() {
		t.Fatal("failed to restore the original interval and Claude override", err)
	}
}

func TestFontAndThemeSettings(t *testing.T) {
	testenv.IsolateMagpie(t)
	editor := &Editor{ThemeMode: "system", LegacyNight: true}
	if editor.SelectedTheme() != "dark" {
		t.Fatal("lost legacy local night preference")
	}
	editor.ThemeMode = "light"
	if editor.SelectedTheme() != "light" {
		t.Fatal("explicit saved theme ignored")
	}
	for _, key := range []string{"uiFont", "codeFont"} {
		fields := SettingsFields(settings.Defaults())
		field := fields[slices.IndexFunc(fields, func(f Preference) bool { return f.Key == key })]
		if err := saveSetting(key, field.Inline, settingValue(field, "Consolas")); err != nil {
			t.Fatal(err)
		}
		latest := settings.Load()
		face := latest.UIFont
		if key == "codeFont" {
			face = latest.CodeFont
		}
		if face == nil || face.Family != "Consolas" {
			t.Fatal("selected family was not saved", key)
		}
		if err := saveSetting(key, face, settingValue(field, "")); err != nil {
			t.Fatal(err)
		}
		if s := settings.Load(); s.UIFont != nil || s.CodeFont != nil {
			t.Fatal("reset did not return to the default fonts")
		}
	}
}

func TestInlineSetting(t *testing.T) {
	testenv.IsolateMagpie(t)
	initial, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	old, ok := settingsapi.Value(initial, "noBird")
	if !ok {
		t.Fatal("missing boolean setting")
	}
	raw, _ := json.Marshal(!old.(bool))
	if err := saveSetting("noBird", old, raw); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("noBird", old, raw); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale setting update accepted", err)
	}
	current, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	theme, _ := settingsapi.Value(current, "theme")
	if err := saveSetting("theme", theme, json.RawMessage(`"dark"`)); err != nil {
		t.Fatal(err)
	}
	current, err = settings.LoadChecked()
	if err != nil || current.Theme != "dark" {
		t.Fatal("picker value not saved", err)
	}
	if err := saveSetting("openInTray", false, json.RawMessage("true")); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("tray", current.Tray, json.RawMessage(`"window"`)); err != nil {
		t.Fatal(err)
	}
	current, err = settings.LoadChecked()
	if err != nil || !current.OpenInTray || current.Tray != "window" {
		t.Fatal("tray preferences did not survive a general setting update", err)
	}
}

func TestTrayChoicesRoundTrip(t *testing.T) {
	testenv.IsolateMagpie(t)
	initial := settings.Defaults()
	initial.TrayUsage = "first|legacy"
	initial.PanelUsageHidden = []string{"private"}
	if err := settings.Save(initial); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	if err := saveSetting("trayUsages", s.TrayUsages, json.RawMessage(`["second|account","first|legacy"]`)); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("trayWindows", s.TrayWindows, json.RawMessage(`{"second":["7d"]}`)); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("trayNoCost", false, json.RawMessage("true")); err != nil {
		t.Fatal(err)
	}
	s = settings.Load()
	if !s.TrayNoCost || s.TrayUsage != "second|account" || !slices.Equal(s.TrayWindows["second"], []string{"7d"}) || !slices.Equal(s.PanelUsageHidden, initial.PanelUsageHidden) {
		t.Fatal("tray preferences lost while editing another option")
	}
	if err := saveSetting("trayUsages", s.TrayUsages, json.RawMessage("[]")); err != nil {
		t.Fatal(err)
	}
	if s = settings.Load(); len(s.TrayUsages) != 0 || s.TrayUsage != "" {
		t.Fatal("legacy alias brought back an unpinned account")
	}
	if err := saveSetting("panelUsageHidden", s.PanelUsageHidden, json.RawMessage("[]")); err != nil || len(settings.Load().PanelUsageHidden) != 0 {
		t.Fatal("hidden provider could not be restored", err)
	}
	if err := saveSetting("panelUsageHidden", s.PanelUsageHidden, json.RawMessage("[]")); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale tray settings", err)
	}
}
