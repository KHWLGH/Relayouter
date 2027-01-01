package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestLanguageNativeOverrides(t *testing.T) {
	catalog := nativeCatalog()
	for _, lang := range []string{"de", "ko"} {
		data, err := nativeFiles.ReadFile("locales/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var messages map[string]string
		if err := json.Unmarshal(data, &messages); err != nil {
			t.Fatal(err)
		}
		if messages["@@locale"] != lang || len(messages) <= 1 {
			t.Fatalf("invalid native catalog for %s", lang)
		}
		for key, value := range messages {
			if key == "@@locale" {
				continue
			}
			if !strings.HasPrefix(key, "mygo.") || strings.TrimSpace(value) == "" {
				t.Errorf("%s: invalid override %q", lang, key)
			}
			// MyGo silently falls back to English on malformed ICU messages.
			for _, target := range []string{"de", "ko"} {
				if _, got, ok := catalog.Message(target, key); !ok || got != target {
					t.Errorf("%s: missing or invalid native translation %q", target, key)
				}
			}
		}
	}
}

func TestLanguageNativeCalendar(t *testing.T) {
	day := time.Date(2026, 10, 15, 9, 41, 0, 0, time.UTC)
	tt := ui.NewTester(func(c *ui.Context) { ui.Calendar(c, &day) }, 400, 400)
	for _, tc := range []struct{ lang, next string }{
		{"zh", "下个月"}, {"zh-TW", "下個月"}, {"ja", "次の月"},
		{"de", "Nächster Monat"}, {"ko", "다음 달"}, {"en", "Next month"},
	} {
		tt.SetLocale(tc.lang)
		tt.Frame()
		if _, ok := tt.Find(tc.next); !ok {
			t.Errorf("%s: missing calendar control %q", tc.lang, tc.next)
		}
	}
}

func TestLanguageStartup(t *testing.T) {
	testenv.IsolateAccounts(t)
	root := filepath.Dir(settings.Dir())
	t.Setenv("APPDATA", root)
	t.Cleanup(func() { i18n.Set("zh") })
	i18n.Set(startupLanguage())
	if _, err := clientprefs.Load(); !errors.Is(err, os.ErrNotExist) || i18n.Lang() != i18n.Pick("system") {
		t.Fatal("startup before choosing a profile should use system language without creating preferences", err)
	}
	shared := settings.Defaults()
	shared.Lang = "ja"
	if err := settings.Save(shared); err != nil {
		t.Fatal(err)
	}
	if _, err := clientprefs.LoadOrMigrate(false); err != nil {
		t.Fatal(err)
	}
	i18n.Set(startupLanguage())
	if i18n.Lang() != "ja" {
		t.Fatal("failed to use imported language")
	}
	for _, lang := range []string{"zh-TW", "de", "system"} {
		if err := clientprefs.Edit(func(p *clientprefs.Display) error {
			p.Lang = lang
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		i18n.Set(startupLanguage())
		if i18n.Lang() != i18n.Pick(lang) || settings.Load().Lang != shared.Lang {
			t.Fatal("startup lost local choice or changed Magpie", lang)
		}
	}
}

func TestLanguageSettingsGroups(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	d := fixture()
	d.Settings.Data.Fields = preferences.SettingsFields(settings.Defaults())
	d.OpenSettings("通用")
	tt := ui.NewTester(d.view, 1200, 1250)
	for _, lang := range []string{"en", "de", "ko", "ja", "zh-TW", "zh"} {
		i18n.Set(lang)
		tt.SetLocale(lang)
		for _, group := range []string{"通用", "托盘", "用量与通知", "网络与共享", "模型与路由", "隐私与安全", "备份与恢复", "运行诊断", preferences.AboutGroup} {
			d.RestoreSettings(group, "")
			tt.Frame()
			saveUIPreview(t, tt, "fields-"+lang+"-"+group)
			if group == "用量与通知" && !tt.HasText(i18n.F("跟随费用货币（%s）", i18n.T("美元"))) {
				t.Errorf("%s: missing effective currency", lang)
			}
			if group == "用量与通知" && lang != "zh" && !tt.HasText(i18n.T("关")) {
				t.Errorf("%s: disabled alerts must use a state label", lang)
			}
			for _, text := range tt.Texts() {
				if strings.Contains(text, "%!") || strings.Contains(text, " · ") {
					t.Errorf("%s %s: invalid formatting in %q", lang, group, text)
				}
				if (lang == "en" || lang == "de" || lang == "ko") && strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					t.Errorf("%s %s: untranslated %q", lang, group, text)
				}
			}
		}
	}
}

func TestLanguageCompactActions(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	d := fixture()
	d.Settings.Data.Fields = preferences.SettingsFields(settings.Defaults())
	// A user may give a key a name which is itself a translated control.
	const name = "设置"
	catalog := d.Providers.Data
	catalog.Sources[catalog.Items[0].ID].Keys[0].Name = name
	tt := ui.NewTester(d.view, minWidth, minHeight)
	for _, lang := range []string{"de", "ja", "zh-TW", "ko", "en", "zh"} {
		i18n.Set(lang)
		tt.SetLocale(lang)
		d.Section, d.Sub = "03-Providers", ""
		tt.Frame()
		if _, ok := tt.Find(i18n.T("启用") + " " + name); !ok || !tt.HasText(name) {
			t.Errorf("%s: provider switch must localize the verb and keep the name", lang)
		}
		field, ok := tt.Find(i18n.T("筛选密钥"))
		if !ok || field.W < 90 || field.X+field.W > minWidth {
			t.Errorf("%s: provider key filter too narrow %v", lang, field)
		}
		saveUIPreview(t, tt, "compact-keys-"+lang)
		d.OpenSettings("备份与恢复")
		tt.Frame()
		saveUIPreview(t, tt, "compact-backup-"+lang)
		if !tt.HasText(i18n.T("本机快照")) || !tt.HasText(i18n.T("不含密钥")) {
			t.Errorf("%s: missing snapshot scope", lang)
		}
		for _, key := range []string{"备份设置", "立即备份"} {
			r, ok := tt.Find(i18n.T(key))
			if !ok || r.W < 32 || r.X+r.W > minWidth || r.Y+r.H > minHeight {
				t.Errorf("%s: inaccessible %s at %v", lang, key, r)
			}
		}
	}
}

func TestLanguageSettingsLayout(t *testing.T) {
	widgets.LoadDesign()
	t.Cleanup(func() { i18n.Set("zh") })
	d := fixture()
	d.Settings.Data.Fields = preferences.SettingsFields(settings.Defaults())
	d.OpenSettings("通用")
	tt := ui.NewTester(d.view, 560, 420)
	tt.SetScale(1.5)
	for _, lang := range []string{"de", "ja", "en", "zh-TW", "ko", "zh"} {
		i18n.Set(lang)
		tt.Frame()
		saveUIPreview(t, tt, "language-"+lang)
		title := i18n.T("界面语言")
		picker, ok := tt.Find(i18n.T("跟随系统"))
		if !ok || picker.W < 80 || picker.X+picker.W > 560 || !tt.HasText(title) {
			t.Fatalf("%s language picker unusable at minimum size: %+v %v", lang, picker, tt.Texts())
		}
		for _, group := range []string{"通用", "用量与通知", "模型与路由", "备份与恢复", "关于与更新"} {
			if r, ok := tt.Find(i18n.T(group)); !ok || r.X+r.W > picker.X || r.Y+r.H > 420 {
				t.Fatalf("%s settings group %q misplaced: %+v", lang, group, r)
			}
		}
		if err := tt.Click(i18n.T("跟随系统")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		saveUIPreview(t, tt, "language-picker-"+lang)
		for _, name := range []string{"简体中文", "繁體中文", "English", "日本語", "Deutsch", "한국어"} {
			r, ok := tt.Find(name)
			if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 560 || r.Y+r.H > 420 || r.Y+r.H > picker.Y && r.Y < picker.Y+picker.H {
				t.Fatalf("language option %q in %s outside minimum window: %+v", name, lang, r)
			}
		}
		tt.Key(0, ui.KeyEscape)
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type(title)
		if _, ok := tt.Find(title); !ok || tt.HasText(i18n.T("暂无匹配的设置")) {
			t.Fatalf("settings search missed %s in %s", title, lang)
		}
		tt.Key(0, ui.KeyEscape)
	}
}
