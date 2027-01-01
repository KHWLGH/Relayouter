package preferences

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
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

func TestModelSettingDefaults(t *testing.T) {
	testenv.IsolateMagpie(t)
	for _, key := range []string{"codexWarmup", "claudeWarmup", "replyModel", "imageResolution", "searchFirst"} {
		options := settingOptions(key)
		if len(options) < 2 || options[0].Value != "" || options[0].Name == "" {
			t.Fatal(key, "missing default selection", options)
		}
		for _, option := range slices.Concat(options[1:], options[:1]) {
			old, _ := settingsapi.Value(settings.Load(), key)
			value := settingValue(Preference{Inline: old}, option.Value)
			if err := saveSetting(key, old, value); err != nil {
				t.Fatal(key, option, err)
			}
			if got, ok := settingsapi.Value(settings.Load(), key); !ok || fmt.Sprint(got) != option.Value {
				t.Fatal(key, "selection changed on reload", option, got)
			}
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

func isolateDisplay(t *testing.T) {
	t.Helper()
	testenv.IsolateAccounts(t)
	root := filepath.Dir(settings.Dir())
	t.Setenv("APPDATA", root)
	if dir, err := os.UserConfigDir(); err != nil || dir != root {
		t.Fatal("expected an isolated Relayouter profile", err)
	}
}

func loadDisplay(t *testing.T) *clientprefs.Display {
	t.Helper()
	p, err := clientprefs.Load()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type displayHost struct {
	Host
	t *testing.T
}

func (h displayHost) ChangeDisplay(key, message string, apply func() error) {
	h.t.Helper()
	if err := apply(); err != nil {
		h.t.Fatal(key, err)
	}
}

func TestTotalCurrencyControl(t *testing.T) {
	isolateDisplay(t)
	widgets.LoadDesign()
	d := &Editor{Host: displayHost{t: t}, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Settings.Data = &Configuration{Fields: SettingsFields(settings.Load())}
	field := func(key string) Preference {
		t.Helper()
		for _, f := range d.Settings.Data.Fields {
			if f.Key == key {
				return f
			}
		}
		t.Fatal("missing setting", key)
		return Preference{}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.settingRow(c, field("totalCurrency"), 400) })
	}, 400, 140)
	setCurrency := func(value string) {
		t.Helper()
		d.chooseSetting(field("currency"), value)
		s := settings.Load()
		d.UpdateDisplayField(&s, "currency")
		tt.Frame()
	}
	choose := func(label string) settings.Settings {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		s := settings.Load()
		d.UpdateDisplayField(&s, "totalCurrency")
		tt.Frame()
		return s
	}
	if !tt.HasText("跟随费用货币（美元）") {
		t.Fatal(tt.Texts())
	}
	setCurrency(settings.CurrencyByProvider)
	if s := choose("总费用货币 美元"); s.TotalCurrency != "" {
		t.Fatal("clicking the effective default wrote an override")
	}
	if s := choose("总费用货币 人民币"); s.TotalCostIn() != "cny" {
		t.Fatal("could not override provider totals")
	}
	setCurrency("usd")
	if _, ok := tt.Find("总费用货币 人民币"); ok || !tt.HasText("跟随费用货币（美元）") {
		t.Fatal("inactive override was editable", tt.Texts())
	}
	setCurrency(settings.CurrencyByProvider)
	if settings.Load().TotalCostIn() != "cny" {
		t.Fatal("saved override lost when switching back")
	}
}

func TestDisplayControlsRoundTrip(t *testing.T) {
	isolateDisplay(t)
	shared := settings.Defaults()
	if err := settings.Save(shared); err != nil {
		t.Fatal(err)
	}
	p, err := clientprefs.LoadOrMigrate(false)
	if err != nil {
		t.Fatal(err)
	}
	d := &Editor{Host: displayHost{t: t}}
	d.Settings.Data = &Configuration{Fields: settingsFields(shared, p)}
	choices := map[string]string{
		"lang": "ja", "theme": "dark", "contrast": "more", "reduceMotion": "true", "openInTray": "true",
		"tray": "window", "trayUsageEvery": "10", "trayNoNumber": "true",
		"trayPace": "true", "trayNoCost": "true", "trayCurrency": "cny",
	}
	for _, f := range d.Settings.Data.Fields {
		if choice, ok := choices[f.Key]; ok {
			d.chooseSetting(f, choice)
		}
	}
	d.TogglePin(false, "置顶窗口")
	d.SaveTray("trayUsages", p.TrayUsages, []string{"one|*"})
	current := loadDisplay(t)
	if !current.OnTop || !slices.Equal(current.TrayUsages, []string{"one|*"}) {
		t.Fatal("pin button or tray selection skipped the local writer")
	}
	d.SetDisplay(current)
	v, err := ReadSettings(t.Context())
	if err != nil || v.displayIssue != "" {
		t.Fatal("could not reopen settings", err)
	}
	for _, rows := range [][]Preference{d.Settings.Data.Fields, v.Fields} {
		found := 0
		for _, f := range rows {
			if want, ok := choices[f.Key]; ok {
				found++
				if fmt.Sprint(f.Inline) != want {
					t.Fatalf("%s: got %v, want %s", f.Key, f.Inline, want)
				}
			}
		}
		if found != len(choices) {
			t.Fatalf("found %d local controls, want %d", found, len(choices))
		}
	}
	original, err := settings.LoadChecked()
	if err != nil || !reflect.DeepEqual(clientprefs.FromSettings(&original), p) {
		t.Fatal("local controls changed the shared configuration", err)
	}
	for key, invalid := range map[string]string{
		"theme": `"invalid"`, "tray": `"invalid"`, "trayUsageEvery": "7", "contrast": `"bad"`,
		"uiFont": `{"family":"test"}`, "reduceMotion": "null", "trayCurrency": `"bad"`,
	} {
		if err := saveSetting(key, displayValue(current, key), json.RawMessage(invalid)); err == nil {
			t.Fatal("accepted invalid choice", key)
		}
	}
	if !reflect.DeepEqual(loadDisplay(t), current) {
		t.Fatal("invalid edits changed saved choices")
	}
	d.Settings.Data = &Configuration{Fields: settingsFields(shared, nil), displayIssue: "damaged"}
	for _, field := range d.Settings.Data.Fields {
		if _, local := displayKeys[field.Key]; local {
			t.Fatal("unreadable local file exposed a shared value", field.Key)
		}
	}
	d.SetDisplay(current)
	if d.Settings.Data.displayIssue != "" || !slices.ContainsFunc(d.Settings.Data.Fields, func(f Preference) bool {
		return f.Key == "theme" && f.Inline == "dark"
	}) {
		t.Fatal("repaired local preferences did not restore the controls")
	}
}

func TestFontAndThemeSettings(t *testing.T) {
	isolateDisplay(t)
	p, err := clientprefs.LoadOrMigrate(true)
	if err != nil || p.Theme != "dark" {
		t.Fatal("lost legacy local night preference")
	}
	if err := saveSetting("theme", "dark", json.RawMessage(`"system"`)); err != nil {
		t.Fatal(err)
	}
	if p, err = clientprefs.LoadOrMigrate(true); err != nil || p.Theme != "system" {
		t.Fatal("legacy night overrode an explicit theme reset", err)
	}
	for _, key := range []string{"uiFont", "codeFont"} {
		fields := settingsFields(settings.Defaults(), p)
		field := fields[slices.IndexFunc(fields, func(f Preference) bool { return f.Key == key })]
		if err := saveSetting(key, field.Inline, settingValue(field, "Consolas")); err != nil {
			t.Fatal(err)
		}
		latest := loadDisplay(t)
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
		if s := loadDisplay(t); s.UIFont != nil || s.CodeFont != nil {
			t.Fatal("reset did not return to the default fonts")
		}
	}
	if _, err := os.Stat(settings.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("local selections created Magpie settings", err)
	}
}

func TestInlineSetting(t *testing.T) {
	isolateDisplay(t)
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
	current, err := clientprefs.LoadOrMigrate(false)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("theme", current.Theme, json.RawMessage(`"dark"`)); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("theme", current.Theme, json.RawMessage(`"light"`)); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale theme accepted", err)
	}
	if err := saveSetting("openInTray", false, json.RawMessage("true")); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("tray", current.Tray, json.RawMessage(`"window"`)); err != nil {
		t.Fatal(err)
	}
	current = loadDisplay(t)
	if !current.OpenInTray || current.Tray != "window" || current.Theme != "dark" {
		t.Fatal("theme and tray preferences did not survive another edit")
	}
	if after, err := os.ReadFile(settings.Path()); err != nil || string(after) != string(before) {
		t.Fatal("local selections changed Magpie settings", err)
	}
}

func TestTrayChoicesRoundTrip(t *testing.T) {
	isolateDisplay(t)
	initial := settings.Defaults()
	initial.TrayUsage = "first|legacy"
	initial.PanelUsageHidden = []string{"private"}
	if err := settings.Save(initial); err != nil {
		t.Fatal(err)
	}
	s, err := clientprefs.LoadOrMigrate(false)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("trayUsages", s.TrayUsages, json.RawMessage(`["second|account","first|legacy"]`)); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("trayWindows", s.TrayWindows, json.RawMessage(`{"second":["7d"]}`)); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("trayNoCost", false, json.RawMessage("true")); err != nil {
		t.Fatal(err)
	}
	s = loadDisplay(t)
	if !s.TrayNoCost || !slices.Equal(s.TrayUsages, []string{"second|account", "first|legacy"}) || !slices.Equal(s.TrayWindows["second"], []string{"7d"}) || !slices.Equal(s.PanelUsageHidden, initial.PanelUsageHidden) {
		t.Fatal("tray preferences lost while editing another option")
	}
	if err := saveSetting("trayWindows", s.TrayWindows, json.RawMessage(`{}`)); err != nil || len(loadDisplay(t).TrayWindows) != 0 {
		t.Fatal("tray window reset retained a provider", err)
	}
	if err := saveSetting("trayUsages", s.TrayUsages, json.RawMessage("[]")); err != nil {
		t.Fatal(err)
	}
	if s = loadDisplay(t); len(s.TrayUsages) != 0 {
		t.Fatal("legacy alias brought back an unpinned account")
	}
	if err := saveSetting("panelUsageHidden", s.PanelUsageHidden, json.RawMessage("[]")); err != nil || len(loadDisplay(t).PanelUsageHidden) != 0 {
		t.Fatal("hidden provider could not be restored", err)
	}
	if err := saveSetting("panelUsageHidden", s.PanelUsageHidden, json.RawMessage("[]")); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale tray settings", err)
	}
}
