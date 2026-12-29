package preferences

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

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
