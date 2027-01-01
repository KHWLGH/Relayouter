package clientprefs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func profile(t *testing.T) string {
	t.Helper()
	testenv.IsolateMagpie(t)
	root := filepath.Dir(settings.Dir())
	t.Setenv("APPDATA", root)
	name, err := path()
	if err != nil || name != filepath.Join(root, "Relayouter", "display.json") {
		t.Fatal("expected an isolated Relayouter profile", err)
	}
	for _, dir := range []string{settings.Dir(), filepath.Dir(name)} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return name
}

func writeFixture(t *testing.T, name, raw string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDisplayMigration(t *testing.T) {
	name := profile(t)
	const raw = `{
		"theme":"light", "contrast":"more", "reduceMotion":true, "onTop":true, "openInTray":true,
		"uiFont":{"family":"Segoe UI","name":"SemiBold","weight":600,"style":"normal","stretch":100},
		"codeFont":{"family":"Consolas","name":"Italic","weight":400,"style":"italic","stretch":100},
		"tray":"window", "trayUsageEvery":10, "trayNoNumber":true, "trayPace":true,
		"trayNoCost":true, "trayCurrency":"cny", "trayUsage":"first|legacy",
		"trayWindows":{"first":["7d","5h"]}, "panelUsageHidden":["other"],
		"name":"not-a-display-value", "currency":"usd"
	}`
	writeFixture(t, settings.Path(), "\xef\xbb\xbf"+raw)
	p, err := LoadOrMigrate(true)
	if err != nil {
		t.Fatal(err)
	}
	if p.Theme != "light" || p.Contrast != "more" || !p.ReduceMotion || !p.OnTop || !p.OpenInTray ||
		p.UIFont == nil || p.UIFont.Family != "Segoe UI" || p.UIFont.Weight != 600 ||
		p.CodeFont == nil || p.CodeFont.Family != "Consolas" || p.CodeFont.Style != "italic" ||
		p.Tray != "window" || p.TrayUsageEvery != 10 || !p.TrayNoNumber || !p.TrayPace || !p.TrayNoCost ||
		p.TrayCurrency != "cny" || !slices.Equal(p.TrayUsages, []string{"first|legacy"}) ||
		!slices.Equal(p.TrayWindows["first"], []string{"7d", "5h"}) || !slices.Equal(p.PanelUsageHidden, []string{"other"}) {
		t.Fatal("legacy choices did not survive migration")
	}
	if data, err := os.ReadFile(name); err != nil || bytes.Contains(data, []byte("not-a-display-value")) || bytes.Contains(data, []byte(`"currency"`)) {
		t.Fatal("unrelated settings included in display.json", err)
	}
	if data, err := os.ReadFile(settings.Path()); err != nil || string(data) != "\xef\xbb\xbf"+raw {
		t.Fatal("migration changed the original", err)
	}
	writeFixture(t, settings.Path(), `{"theme":"dark","tray":"panel"}`)
	if again, err := LoadOrMigrate(false); err != nil || !reflect.DeepEqual(p, again) {
		t.Fatal("a second launch re-imported Magpie settings", err)
	}
	writeFixture(t, settings.Path(), "{")
	if err := Edit(func(current *Display) error {
		current.OnTop, current.OpenInTray = false, false
		current.TrayUsages = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again, err := LoadOrMigrate(true)
	if err != nil || again.OnTop || again.OpenInTray || len(again.TrayUsages) != 0 || again.Theme != "light" {
		t.Fatal("local edit was lost with unreadable Magpie settings", err)
	}
	if data, err := os.ReadFile(settings.Path()); err != nil || string(data) != "{" {
		t.Fatal("editing a local choice rewrote Magpie settings", err)
	}
}

func TestDisplayMigrationKeepsUnpin(t *testing.T) {
	profile(t)
	writeFixture(t, settings.Path(), `{"trayUsage":"first|legacy","trayUsages":[]}`)
	p, err := LoadOrMigrate(false)
	if err != nil || len(p.TrayUsages) != 0 || p.Theme != "system" || p.Tray != "panel" || p.TrayUsageEvery != 3 {
		t.Fatal("empty picks or defaults did not survive migration", err)
	}
}

func TestLanguageMigrationAndLocalEdits(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{true: "upgrade", false: "new"}[legacy], func(t *testing.T) {
			name := profile(t)
			if legacy {
				writeFixture(t, name, `{"theme":"dark","tray":"window","trayUsageEvery":3}`)
			}
			writeFixture(t, settings.Path(), `{"theme":"light","lang":"ja"}`)
			p, err := LoadOrMigrate(false)
			if err != nil || p.Lang != "ja" || legacy && (p.Theme != "dark" || p.Tray != "window") {
				t.Fatal("language migration lost display preferences", err)
			}
			const external = `{"lang":"de"}`
			writeFixture(t, settings.Path(), external)
			if p, err = LoadOrMigrate(false); err != nil || p.Lang != "ja" {
				t.Fatal("the local language must win on subsequent launches", err)
			}
			for _, lang := range settings.Langs {
				if err := Edit(func(p *Display) error { p.Lang = lang; return nil }); err != nil {
					t.Fatal(lang, err)
				}
				if p, err = LoadOrMigrate(false); err != nil || p.Lang != lang {
					t.Fatal("language lost on restart", lang, err)
				}
			}
			for _, invalid := range []string{"", "not-a-locale"} {
				if err := Edit(func(p *Display) error { p.Lang = invalid; return nil }); err == nil {
					t.Fatal("invalid language accepted", invalid)
				}
			}
			if b, err := os.ReadFile(settings.Path()); err != nil || string(b) != external {
				t.Fatal("editing language changed Magpie", err)
			}
		})
	}
}

func TestDamagedDisplayMigration(t *testing.T) {
	name := profile(t)
	for _, raw := range []string{"", "{", "null", "[]", `{"theme":42}`, `{"tray":"bad"}`, `{"uiFont":{}}`} {
		writeFixture(t, settings.Path(), raw)
		if _, err := LoadOrMigrate(false); err == nil {
			t.Fatalf("migrated damaged settings %q", raw)
		}
		if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("marked migration complete after a failed read", err)
		}
		if data, err := os.ReadFile(settings.Path()); err != nil || string(data) != raw {
			t.Fatal("overwrote damaged source", err)
		}
	}
	writeFixture(t, settings.Path(), `{"theme":"dark"}`)
	if p, err := LoadOrMigrate(false); err != nil || p.Theme != "dark" {
		t.Fatal("could not retry after repair", err)
	}
	for _, raw := range []string{"", "{", "null", "{}", `{"theme":"light","tray":"window","trayUsageEvery":7}`} {
		writeFixture(t, name, raw)
		if _, err := LoadOrMigrate(false); err == nil {
			t.Fatalf("re-imported over damaged display.json %q", raw)
		}
		if err := Edit(func(p *Display) error {
			p.OnTop = true
			return nil
		}); err == nil {
			t.Fatal("accepted an edit over damaged display.json")
		}
		if data, err := os.ReadFile(name); err != nil || string(data) != raw {
			t.Fatal("overwrote damaged display.json", err)
		}
	}
}
