package connections

import (
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestConfirmationLanguagePreservesNames(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	const name = "team 设置 100% %s"
	const key = "删除「%s」的密钥 %s 并终止其访问权限。"
	sheet := core.Confirmation("删除网关密钥", key, "删除", nil, name, "•••456")
	for _, lang := range []string{"zh", "zh-TW", "ja", "en", "de", "ko"} {
		i18n.Set(lang)
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { sheet.Body(c); widgets.RawKeyValue(c, i18n.T("应用名称"), "设置") })
		}, 420, 280)
		if !tt.HasText(i18n.F(key, name, "•••456")) || !tt.HasText("设置") {
			t.Fatalf("%s: translated the name or mask", lang)
		}
	}
}

func TestLanguageModelSnapshot(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	const title = "设置，删除"
	const info = "400K 上下文，16K 输出，图片输入已启用，" + title
	p := ProviderInfo{catalogNames: map[string]string{"id": title}, AllModels: []widgets.Item{{ID: "id", Name: "id", Note: info}}}
	var list modelList
	for _, lang := range []string{"zh", "en", "ja", "ko", "de", "zh-TW", "zh"} {
		i18n.Set(lang)
		note := p.modelNote(p.AllModels[0])
		if !strings.HasSuffix(note, title) || !strings.Contains(note, i18n.F("%s 上下文", "400K")) || p.AllModels[0].Note != info {
			t.Fatalf("%s: invalid model label or modified catalog %q", lang, note)
		}
		if rows := list.rows(p, "400K context"); (len(rows) > 0) != (lang == "en") {
			t.Fatalf("%s: stale model search: %v", lang, rows)
		}
	}
}

func TestLanguageTrafficBounds(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	for _, lang := range []string{"en", "de", "ko"} {
		i18n.Set(lang)
		for _, message := range []string{
			(providerTraffic{rpm: "-1"}).limits(nil),
			(providerTraffic{requests: concurrencyChoice{mode: "custom", amount: "-1"}}).limits(nil),
			(groupOptions{patience: waitOption{mode: "custom", seconds: "-1"}}).waitProblem(),
		} {
			if message == "" || strings.ContainsFunc(message, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || strings.Contains(message, "%!") {
				t.Errorf("%s: untranslated validation %q", lang, message)
			}
		}
	}
}
