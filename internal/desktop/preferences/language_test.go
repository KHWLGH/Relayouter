package preferences

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func TestLanguagePicker(t *testing.T) {
	isolateDisplay(t)
	widgets.LoadDesign()
	t.Cleanup(func() { i18n.Set("zh") })
	display, err := clientprefs.LoadOrMigrate(false)
	if err != nil {
		t.Fatal(err)
	}
	d := &Editor{Host: displayHost{t: t}, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Settings.Data = &Configuration{Fields: settingsFields(settings.Defaults(), display)}
	fields := d.Settings.Data.Fields
	pos := slices.IndexFunc(fields, func(f Preference) bool { return f.Key == "lang" })
	if pos < 0 {
		t.Fatal("missing language control")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.settingRow(c, fields[pos], 350) })
	}, 350, 390)
	options := settingOptions("lang")
	if len(options) != len(settings.Langs) {
		t.Fatal("language options differ from Magpie")
	}
	for _, code := range []string{"ja", "zh-TW", "de", "en", "ko", "zh", "system", "ko"} {
		tt.Frame()
		if err := tt.Click(i18n.T(widgets.NameOf(options, fields[pos].Inline.(string)))); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		for _, opt := range options {
			if opt.Value != "system" && !tt.HasText(opt.Name) {
				t.Fatalf("cannot find native language name %s in %s: %v", opt.Name, i18n.Lang(), tt.Texts())
			}
		}
		switch {
		case code == "system":
			tt.Key(0, ui.KeyHome)
			tt.Key(0, ui.KeyEnter)
		case code == "ko" && fields[pos].Inline != "system":
			tt.Key(0, ui.KeyEnd)
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
		default:
			if err := tt.Click(widgets.NameOf(options, code)); err != nil {
				t.Fatal(err)
			}
		}
		current := loadDisplay(t)
		if current.Lang != code {
			t.Fatalf("selected %s but saved %s", code, current.Lang)
		}
		d.SetDisplay(current)
		i18n.Set(current.Lang)
		tt.Frame()
		if !tt.HasText(i18n.T(widgets.NameOf(options, code))) {
			t.Fatalf("lost selected language after refresh: %v", tt.Texts())
		}
	}
	if err := saveDisplaySetting("lang", "ja", json.RawMessage(`"de"`)); !errors.Is(err, core.ErrChanged) {
		t.Fatal("a stale change should not overwrite the language", err)
	}
	for _, bad := range []string{`"fr"`, `""`, "null"} {
		if err := saveDisplaySetting("lang", "ko", json.RawMessage(bad)); err == nil || loadDisplay(t).Lang != "ko" {
			t.Fatal("accepted invalid language", bad)
		}
	}
}

func TestLanguageMarketAndReleaseNotes(t *testing.T) {
	t.Cleanup(func() { i18n.Set("zh") })
	m := &pluginMarket{tab: "发现", query: "Beispiel"}
	m.catalog.Data = &marketResults{items: []marketItem{{
		spec: "example", summaries: map[string]string{"zh": "样本", "de-DE": "Beispiel", "en": "Example"},
	}}}
	for _, lang := range []string{"zh", "de", "en", "zh-TW", "de"} {
		i18n.Set(lang)
		items := m.visibleItems()
		if (lang == "de") != (len(items) == 1) {
			t.Fatal("market filter reused a different language", lang)
		}
		if chinese := lang == "zh" || lang == "zh-TW"; chinese != (notesLanguage() == "简体中文") {
			t.Fatal("wrong default language for release notes", lang)
		}
	}
}

func TestLanguageMarketLayout(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	t.Cleanup(func() { i18n.Set("zh") })
	m := &pluginMarket{editor: d, tab: "发现"}
	m.catalog.Data = &marketResults{items: []marketItem{{
		title: "Daily report", spec: "daily-report", kind: "page", source: "Magpie 社区",
		summaries: map[string]string{"zh": "统计每日用量", "en": "Daily usage totals", "de": "Tägliche Nutzung"},
	}}}
	m.installed.Data = &marketInstalls{}
	tt := pluginTester(m.body, 420, 330, false, 1.5)
	for _, lang := range []string{"en", "de", "ja", "ko", "zh-TW", "zh"} {
		i18n.Set(lang)
		tt.Frame()
		pluginScreenshot(t, tt, "market-language-"+lang)
		if !tt.HasText(m.catalog.Data.items[0].localSummary()) {
			t.Fatalf("missing plugin summary in %s: %v", lang, tt.Texts())
		}
		if !strings.Contains(strings.Join(tt.Texts(), "\n"), i18n.T("Magpie 社区")) {
			t.Fatalf("missing localized plugin source in %s: %v", lang, tt.Texts())
		}
		end := float32(0)
		for _, label := range []string{"插件类别", "安装状态", "排序方式"} {
			r, ok := tt.Find(i18n.T(label))
			if !ok || r.X < end || r.W < 40 || r.X+r.W > 420 {
				t.Fatalf("market filter %s in %s misplaced: %+v", label, lang, r)
			}
			end = r.X + r.W
		}
	}
}
