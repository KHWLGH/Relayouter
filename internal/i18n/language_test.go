package i18n

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/yetone/magpie/internal/uilang"
)

func TestCatalogs(t *testing.T) {
	files, err := catalogs.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]string)
	verbs := regexp.MustCompile(`%(?:\[\d+\])?[+\-#0]*\d*(?:\.\d+)?[qwsdftvXxg%]`)
	for _, file := range files {
		data, err := catalogs.ReadFile(file.Name())
		if err != nil {
			t.Fatal(err)
		}
		// Read key by key, since unmarshalling to a map hides duplicates.
		dec := json.NewDecoder(strings.NewReader(string(data)))
		if _, err := dec.Token(); err != nil {
			t.Fatal(err)
		}
		for dec.More() {
			token, err := dec.Token()
			if err != nil {
				t.Fatal(err)
			}
			k := token.(string)
			if prev := seen[k]; prev != "" {
				t.Errorf("duplicate %q in %s and %s", k, prev, file.Name())
			}
			seen[k] = file.Name()
			var row []string
			if err := dec.Decode(&row); err != nil || len(row) != len(locales) {
				t.Fatalf("%s %q: %v (%d entries)", file.Name(), k, err, len(row))
			}
			want := verbs.FindAllString(k, -1)
			for i, text := range row {
				lang := locales[i]
				if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "·�") || !slices.Equal(verbs.FindAllString(text, -1), want) {
					t.Errorf("%s %q: invalid translation %q", lang, k, text)
				}
				if lang != "ja" && lang != "zh-TW" && !slices.Contains([]string{"简体中文", "繁體中文", "日本語"}, k) && strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					t.Errorf("%s %q: untranslated text %q", lang, k, text)
				}
				if next := words()[text]; next != nil && next[i] != text {
					t.Errorf("%s retranslation changes %q to %q", lang, text, next[i])
				}
			}
		}
	}
}

func TestLanguageSelection(t *testing.T) {
	defer Set(Lang())
	Set("system")
	if Lang() != uilang.Pick("system", uilang.System) {
		t.Fatal("system locale differs from Magpie")
	}
	names := map[string]string{"zh": "设置", "en": "Settings", "zh-TW": "設定", "ja": "設定", "de": "Einstellungen", "ko": "설정"}
	for lang, want := range names {
		Set(lang)
		if Lang() != lang || T("设置") != want {
			t.Errorf("%s: %q", lang, T("设置"))
		}
		for _, s := range []string{"Example: 100%", "自定义（名称），样例", "https://example.test/设置", `C:\项目\设置 2027`, "日本語", "简体中文", "테스트"} {
			if T(s) != s {
				t.Errorf("%s changed %q to %q", lang, s, T(s))
			}
		}
	}
	Set("en")
	for s, want := range map[string]string{"1 项": "1 item", "已选 2,320 项": "2,320 selected", "\n设置  ": "\nSettings  ", "前往模型": "Go to Models"} {
		if v := T(s); v != want {
			t.Errorf("%s: %q, want %q", s, v, want)
		}
	}
	Set("zh-TW")
	if v := Localized(map[string]string{"zh-Hant": "繁體", "en": "English"}, "原文"); v != "繁體" {
		t.Error(v)
	}
	Set("ja")
	if v := Localized(map[string]string{"ja-JP": "日本語", "en": "English"}, "原文"); v != "日本語" {
		t.Error(v)
	}
	if v := Localized(map[string]string{"en": "English"}, "原文"); v != "原文" {
		t.Error(v)
	}
	if v := Localized(map[string]string{"en-US": "English"}, ""); v != "English" {
		t.Error(v)
	}
}

func TestConcurrentSwitch(t *testing.T) {
	defer Set(Lang())
	var wg sync.WaitGroup
	for _, lang := range []string{"zh", "zh-TW", "en", "ko", "ja", "de"} {
		wg.Go(func() {
			for range 100 {
				Set(lang)
				if T("设置") == "" || !strings.Contains(F("已选 %d 项", 37), "37") {
					t.Error("incomplete catalog")
					return
				}
			}
		})
	}
	wg.Wait()
}
