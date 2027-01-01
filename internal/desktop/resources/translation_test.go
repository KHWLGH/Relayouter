package resources

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func TestTranslationScopeAndWithdrawal(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	i18n.Set("zh")
	isolateResources(t)
	if err := provider.Save(provider.Provider{ID: "local", Name: "Local", Chat: "http://127.0.0.1:1", Key: "fixture", Models: []string{"model"}, NoBalanceProbe: true}); err != nil {
		t.Fatal(err)
	}
	const src = "Inspect the current folder."
	rows := []Resource{{Name: "private", Note: src}, {Name: "second", Note: src}, {Note: "文件说明"}}
	if err := settings.Edit(func(s *settings.Settings) error { s.Translate = "local/model"; return nil }); err != nil {
		t.Fatal(err)
	}
	page := marketResults{entries: []marketEntry{{title: "public", skill: &library.MarketSkill{Description: src}}, {title: "custom", custom: &library.Custom{}, server: &library.MarketServer{Description: "Do not share"}}}}
	market, err := prepareTranslation(false, page.abouts(nil))
	if err != nil || len(market.items) != 1 || market.items[0].Name != "public" {
		t.Fatal("market selection", err, market)
	}
	blocked, err := prepareTranslation(true, skillAbouts(rows))
	if err != nil || blocked.target.reason == "" || len(blocked.items) != 0 {
		t.Fatal("market authorized installed skills", blocked, err)
	}
	consent := func(value string) {
		t.Helper()
		if err := settings.Edit(func(s *settings.Settings) error { s.TranslateSkills = map[string]string{"local": value}; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	consent(settings.SkillsTranslated)
	plan, err := prepareTranslation(true, skillAbouts(rows))
	if err != nil || len(plan.items) != 1 || plan.items[0].Name != "" {
		t.Fatal(err, plan)
	}
	calls := 0
	client := magpieapi.Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var in struct {
			Lang      string
			Installed bool
			Items     []library.TranslateItem
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Lang != i18n.Lang() || !in.Installed || len(in.Items) != 1 || in.Items[0].Name != "" {
			t.Fatal("private text", err, in)
		}
		json.NewEncoder(w).Encode(map[string]any{"texts": []string{"查看当前目录。"}})
	})}
	consent(settings.SkillsAsWritten)
	if _, err := plan.run(t.Context(), client, nil); !errors.Is(err, core.ErrChanged) || calls != 0 {
		t.Fatal("consent withdrawal ignored", err, calls)
	}
	consent(settings.SkillsTranslated)
	got, err := plan.run(t.Context(), client, nil)
	if err != nil || calls != 1 {
		t.Fatal("translation failed", err, calls)
	}
	lib := ResourceLibrary{skillTexts: translations{lang: "zh", byText: got}}
	d := Library{ResourceQuery: "当前目录"}
	if len(d.filtered("技能", &lib, rows)) != 2 || rows[0].Note != src {
		t.Fatal("translated search or source lost")
	}
	i18n.Set("de")
	if lib.skillTexts.available() || lib.skillTexts.show(src) != src || len(d.filtered("技能", &lib, rows)) != 0 {
		t.Fatal("previous language leaked into a new search")
	}
	german, err := prepareTranslation(true, skillAbouts(rows[:1]))
	if err != nil || german.lang != "de" || len(german.items) != 1 {
		t.Fatal("incorrect target language", err, german)
	}
	if _, err := german.run(t.Context(), client, nil); err != nil || calls != 2 {
		t.Fatal("translation in new language failed", err, calls)
	}
	i18n.Set("ko")
	if _, err := german.run(t.Context(), client, nil); !errors.Is(err, core.ErrChanged) || calls != 2 {
		t.Fatal("a stale plan sent private text after a language switch", err, calls)
	}
	i18n.Set("zh")
	lib.skillTexts.original = true
	if len(d.filtered("技能", &lib, rows)) != 0 || lib.skillTexts.show(src) != src {
		t.Fatal("original not restored")
	}
}
