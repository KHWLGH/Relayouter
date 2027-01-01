package preferences

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func modelSettingsFixture(t *testing.T) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	p := provider.Provider{ID: "studio", Name: "Test Studio", Chat: "http://127.0.0.1:1/v1", Key: "example",
		Models: []string{"text", "sight", "gpt-image-1", "clip", "whisper-1", "gpt-4o-mini-tts"}, NoBalanceProbe: true, Searches: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelKind("studio/clip", provider.KindVideo); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelImages = map[string]bool{"studio/sight": true, "studio/text": false}
		s.ModelNames = map[string]string{"studio/sight": "Look here"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func modelField(t *testing.T, key string) Preference {
	t.Helper()
	for _, field := range SettingsFields(settings.Load()) {
		if field.Key == key {
			return field
		}
	}
	t.Fatalf("missing setting %s", key)
	return Preference{}
}

func TestJobModelCatalogs(t *testing.T) {
	modelSettingsFixture(t)
	if err := provider.Save(provider.Provider{ID: "find", Name: "Test search", Anthropic: "http://127.0.0.1:1",
		Key: "example", Searches: true, Models: []string{"lookup"}, NoBalanceProbe: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "draw", Members: []string{"studio/gpt-image-1"}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, yes, no string }{
		{"vision", "studio/sight", "studio/text"},
		{"imageGen", "studio/gpt-image-1", "studio/clip"},
		{"imageGen", "group/draw", "studio/text"},
		{"videoGen", "studio/clip", "studio/gpt-image-1"},
		{"speechToText", "studio/whisper-1", "studio/gpt-4o-mini-tts"},
		{"textToSpeech", "studio/gpt-4o-mini-tts", "studio/whisper-1"},
		{"groupDraft", "studio/text", "studio/clip"},
		{"translate", "studio/text", "studio/gpt-image-1"},
		{"searcher", "find", "gone/model"},
	} {
		f := modelField(t, tc.key)
		s := settings.Load()
		j := readJobModels(s, f.Key)
		if !j.offers(tc.yes) || j.offers(tc.no) {
			t.Errorf("wrong %s options: %v", tc.key, j.options)
			continue
		}
		old, _ := settingsapi.Value(s, tc.key)
		p := newJobPicker(f, j, old.(string))
		p.choice = tc.yes
		if _, err := p.save(t.Context()); err != nil {
			t.Fatal(tc.key, err)
		}
		got, _ := settingsapi.Value(settings.Load(), tc.key)
		if got != tc.yes {
			t.Fatal(tc.key, "save didn't stick", got)
		}
	}
	if gateway.Drawer() != "group/draw" || gateway.Videomaker() != "studio/clip" {
		t.Fatal("saved choices not used by gateway")
	}
	if err := saveSetting("imageGen", "group/draw", []byte(`"off"`)); err != nil {
		t.Fatal(err)
	}
	if modelField(t, "videoGen").blocked == "" || gateway.Videomaker() != "" || settings.Load().VideoGen != "studio/clip" {
		t.Fatal("video should be paused with the selection preserved")
	}
}

type jobFormHost struct {
	*maskFormHost
	mcp string
}

func (h *jobFormHost) PromptSheet(s *core.Sheet) { h.form = s }
func (h *jobFormHost) OpenModelMCP(name string)  { h.mcp = name }

func formTester(h *maskFormHost, width, height int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			if h.form != nil {
				h.form.Body(c)
			}
		})
	}, width, height)
}

func TestJobModelPicker(t *testing.T) {
	modelSettingsFixture(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Vision = "gone/vision"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := &jobFormHost{maskFormHost: &maskFormHost{t: t}}
	d := Editor{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editPreference(modelField(t, "vision"))
	tt := formTester(h.maskFormHost, 420, 470)
	if !strings.Contains(strings.Join(tt.Texts(), ""), "gone/vision 已不可用") || h.form.Dirty() {
		t.Fatal("missing fallback explanation", tt.Texts())
	}
	if err := tt.Click("查找可用模型"); err != nil {
		t.Fatal(err)
	}
	tt.Type("LOOK")
	if _, ok := tt.Find("选择模型 studio/sight"); !ok {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if !h.form.Dirty() || settings.Load().Vision != "gone/vision" {
		t.Fatal("selection not staged", tt.Texts())
	}
	if _, err := h.form.Apply(t.Context()); err != nil || settings.Load().Vision != "studio/sight" {
		t.Fatal("vision save failed", err)
	}
	d.editPreference(modelField(t, "vision"))
	tt = formTester(h.maskFormHost, 458, 420)
	if err := tt.Click("分配 MCP 服务"); err != nil || h.form != nil || h.mcp != "magpie-vision" {
		t.Fatal("MCP destination", err, h.mcp)
	}
	d.editPreference(modelField(t, "imageGen"))
	tt = formTester(h.maskFormHost, 458, 420)
	if err := tt.Click("选择模型 studio/gpt-image-1"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := provider.SetOff("studio", true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.form.Apply(t.Context()); err == nil || settings.Load().ImageGen != "" {
		t.Fatal("offline model accepted", err)
	}
}

func TestSkillConsentRemoval(t *testing.T) {
	modelSettingsFixture(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.TranslateSkills = map[string]string{"studio": "yes", "gone": "was", "other": "no"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := &maskFormHost{t: t}
	d := Editor{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editPreference(modelField(t, "translateSkills"))
	tt := formTester(h, 458, 600)
	if tt.HasText("was") || !tt.HasText("历史授权已失效") {
		t.Fatal("historical consent exposed the internal value", tt.Texts())
	}
	if err := tt.Click("移除翻译记录 studio"); err != nil || !h.form.Dirty() {
		t.Fatal(err, tt.Texts())
	}
	if _, err := h.form.Apply(t.Context()); err != nil || !maps.Equal(settings.Load().TranslateSkills, map[string]string{"gone": "was", "other": "no"}) {
		t.Fatal("old consent returned", err, settings.Load().TranslateSkills)
	}
	if _, err := h.form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale snapshot", err)
	}
	d.editPreference(modelField(t, "translateSkills"))
	tt = formTester(h, 458, 420)
	if err := tt.Click("清除全部记录"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.form.Apply(t.Context()); err != nil || len(settings.Load().TranslateSkills) != 0 {
		t.Fatal("clear failed", err)
	}
	d.editPreference(modelField(t, "translateSkills"))
	tt = formTester(h, 458, 420)
	if err := tt.Click("技能翻译 studio 允许"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if _, err := h.form.Apply(t.Context()); err != nil || settings.Load().TranslateSkills["studio"] != settings.SkillsTranslated {
		t.Fatal("explicit grant didn't persist", err)
	}
}

func TestJobModelEffort(t *testing.T) {
	modelSettingsFixture(t)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	levels := []string{"low", "high"}
	if err := catalog.SaveLive("studio", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "sight", Images: true, Reasoning: true, Efforts: levels}}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.GroupDraft = "studio/sight"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e, err := readJobEffort(settings.Load(), "groupDraftEffort")
	if err != nil || !slices.Equal(e.levels, levels) {
		t.Fatal("missing model levels", e, err)
	}
	h := &maskFormHost{t: t}
	d := Editor{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editPreference(modelField(t, "groupDraftEffort"))
	tt := formTester(h, 458, 420)
	if err := tt.Click("推理强度 高"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if _, err := h.form.Apply(t.Context()); err != nil || settings.Load().GroupDraftEffort != "high" {
		t.Fatal("effort save", err)
	}
}

func TestModelSettingPresentation(t *testing.T) {
	modelSettingsFixture(t)
	seen := map[string]bool{}
	for _, section := range modelGroups {
		for field := range strings.FieldsSeq(section.keys) {
			if seen[field] {
				t.Fatal("duplicate in sections", field)
			}
			seen[field] = true
		}
	}
	fields := SettingsFields(settings.Load())
	for _, f := range fields {
		if f.Category == "模型与路由" && !seen[f.Key] {
			t.Fatal("missing section", f.Key)
		}
	}
	for _, width := range []int{560, 660, 1220} {
		d := Editor{Runtime: &core.Runtime{ContentWidth: float32(width), ContentHeight: 420}, settingsGroup: "模型与路由"}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			d.settingsView(c, &Configuration{Fields: fields})
		}, width, 420)
		for _, q := range []string{"图像模型", "生图", "magpie-image"} {
			d.settingsFilter = q
			tt.Frame()
			if !tt.HasText("图像生成模型") {
				t.Fatal(width, q, tt.Texts())
			}
		}
	}
	for key, want := range map[string]string{"imageTimeout": "5 分钟", "classifyTimeout": "15 秒", "keepHeldAfter": "3 秒", "groupPatience": "60 秒"} {
		if !strings.Contains(modelField(t, key).Value, want) {
			t.Fatal(key, modelField(t, key).Value)
		}
	}
	for key, n := range modelLimits {
		old, _ := settingsapi.Value(settings.Load(), key)
		if _, err := n.parse("abc", old); err == nil {
			t.Fatal(key, "invalid number accepted")
		}
		for _, v := range []string{"1", ""} {
			value, err := n.parse(v, old)
			if err != nil {
				t.Fatal(err)
			}
			if err := saveSetting(key, old, value); err != nil {
				t.Fatal(key, err)
			}
			old, _ = settingsapi.Value(settings.Load(), key)
			if limitValue(old) != v {
				t.Fatal(key, "lost value", old)
			}
		}
	}
	if validateCodes("400-399") == nil || validateCodes("429, 500-599") != nil {
		t.Fatal("HTTP status ranges")
	}
	if span, err := quietHours(true, "23:00", "06:00"); err != nil || span != "23:00-06:00" {
		t.Fatal(span, err)
	}
	if _, err := quietHours(true, "01:00", "01:00"); err == nil {
		t.Fatal("accepted empty interval")
	}
	for _, key := range []string{settings.ClockCodexQuiet, settings.ClockClaudeQuiet} {
		if !slices.Contains(settingsapi.Keys, key) {
			t.Fatal("unsupported quiet time")
		}
		h := &maskFormHost{t: t}
		d := Editor{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
		d.editPreference(modelField(t, key))
		tt := formTester(h, 458, 420)
		if err := tt.Click("启用静默时段"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		if _, err := h.form.Apply(t.Context()); err != nil || modelField(t, key).Value != "01:00-06:00" {
			t.Fatal(key, err)
		}
	}
}
