package preferences

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/pii"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestMaskingSwitchAndFields(t *testing.T) {
	testenv.IsolateMagpie(t)
	s := settings.Defaults()
	s.RedactRules = []redact.Rule{{Kind: "BUILD", Prefix: "demo-local-"}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		current := settings.Load()
		conf := Configuration{Fields: SettingsFields(current)}
		if conf.maskEnabled() != want || conf.maskEnabled() != masking.Wanted(current) {
			t.Fatal("mask switch disagrees with the gateway")
		}
		for _, f := range conf.Fields {
			if (strings.HasPrefix(f.Key, "redact") || f.Key == "maskAlert" || f.Key == "maskingOff") && f.Category != "脱敏" {
				t.Fatalf("%s still shown outside the masking workspace", f.Key)
			}
			if strings.Contains(f.Value, "demo-local-") {
				t.Fatal("secret rule or term present in the settings index")
			}
		}
	}
	check(false)
	if err := setMasking(false, true); err != nil {
		t.Fatal(err)
	}
	check(true)
	if !settings.Load().Redact || previewMask("demo-local-1234ABCD", settings.Load()).replaced != 1 {
		t.Fatal("enabling an empty policy did not activate custom secret rules")
	}
	if err := setMasking(false, true); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale master toggle accepted", err)
	}
	if err := setMasking(true, false); err != nil {
		t.Fatal(err)
	}
	check(false)
	if !settings.Load().Redact || len(settings.Load().RedactRules) != 1 {
		t.Fatal("turning masking off discarded the user's choices")
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Redact, s.RedactWords = false, []string{"demo-local-"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := setMasking(false, true); err != nil || settings.Load().Redact {
		t.Fatal("existing word-only choice was changed", err)
	}
	check(true)
}

func TestMaskRuleEditor(t *testing.T) {
	rules := []redact.Rule{{Kind: "BUILD", Prefix: "demo-"}, {Kind: "CODE", Regex: "ticket-[0-9]+"}}
	var editor ruleEditor
	editor.populate(rules)
	if err := editor.switchMode(); err != nil {
		t.Fatal(err)
	}
	if err := editor.switchMode(); err != nil {
		t.Fatal(err)
	}
	if out, err := editor.rules(); err != nil || !slices.Equal(out, rules) {
		t.Fatal("form did not preserve the JSON rules", err)
	}
	editor.raw = true
	for _, text := range []string{"null", "[null]", "[{}]", "[{\"kind\":\"A\",\"regex\":\" \"}]", "[{\"prefix\":\"demo-\",\"unknown\":1}]", "[] []"} {
		editor.text = text
		if _, err := editor.rules(); err == nil {
			t.Fatalf("accepted %q", text)
		}
	}
	editor.text = "[]"
	if out, err := editor.rules(); err != nil || len(out) != 0 {
		t.Fatal("explicitly clearing the rules failed", err)
	}
	for _, input := range []string{
		`[{"prefix":"demo-"},{"regex":"internal-value("}]`,
		`[{"prefix":"demo-"},{"regex":"internal-value","prefix":"other-"}]`,
		`[{"prefix":"internal-value"},{"prefix":"internal-value"}]`,
	} {
		editor.text = input
		if _, err := editor.rules(); err == nil || !strings.Contains(err.Error(), "第 2 条") || strings.Contains(err.Error(), "internal-value") {
			t.Fatal("expected a rule number and a private diagnostic", err)
		}
	}
}

func TestMaskPreviewActions(t *testing.T) {
	testenv.IsolateMagpie(t)
	s := settings.Defaults()
	s.RedactPersonal = true
	s.RedactWords = []string{"DemoProject"}
	s.RedactAllow = []string{"team.inbox@kelvarn.io"}
	s.RedactActions = map[string]string{"EMAIL": redact.Block, "TERM": redact.Warn}
	result := previewMask("Team.Inbox@kelvarn.io and DemoProject other.person@kelvarn.io", s)
	if result.blocked != 1 || result.warned != 1 || result.replaced != 0 ||
		!strings.Contains(result.text, "Team.Inbox@kelvarn.io and DemoProject") || strings.Contains(result.text, "other.person@kelvarn.io") {
		t.Fatalf("preview disagrees with the saved policy: %+v", result)
	}
	s.RedactAllow = []string{"DemoProject"}
	s.RedactActions = nil
	if result := previewMask("DemoProject", s); result.replaced != 1 || strings.Contains(result.text, "DemoProject") {
		t.Fatal("a custom masked word must take precedence over an allow entry")
	}
}

type maskFormHost struct {
	Host
	t         *testing.T
	form      *core.Sheet
	hideCount int
	saveErr   error
}

func (h *maskFormHost) ChangeAfter(_ string, apply func() error, after func()) {
	h.saveErr = apply()
	if h.saveErr == nil && after != nil {
		after()
	}
}

func (h *maskFormHost) SetAccountVisibility(reveal bool) {
	if reveal {
		h.t.Fatal("masking revealed accounts")
	}
	h.hideCount++
}

func TestMaskActivationHidesAccounts(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &maskFormHost{t: t}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	s := settings.Defaults()
	s.MaskingOff, s.RedactModelOff = true, true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	f := Preference{Key: "redactPersonal", Title: "个人信息脱敏", Inline: false}
	d.chooseSetting(f, "true")
	if h.saveErr != nil || h.hideCount != 1 || !settings.Load().RedactPersonal {
		t.Fatal("personal masking failed to hide accounts", h.saveErr, h.hideCount)
	}
	d.chooseSetting(f, "true")
	if !errors.Is(h.saveErr, core.ErrChanged) || h.hideCount != 1 {
		t.Fatal("a rejected edit affected account visibility", h.saveErr, h.hideCount)
	}
	for i, want := range []bool{true, false} {
		d.Settings.Data = &Configuration{Fields: SettingsFields(settings.Load())}
		tt := ui.NewTester(func(c *ui.Context) { ui.Row(c).Children(func() { d.MaskingSwitch(c) }) }, 250, 48)
		if err := tt.Click([]string{"启用脱敏", "开关 启用脱敏"}[i]); err != nil {
			t.Fatal(err)
		}
		if h.saveErr != nil || h.hideCount != 2 || masking.Wanted(settings.Load()) != want {
			t.Fatal("unexpected account state on master switch", i, h.saveErr, h.hideCount)
		}
	}
}

func TestMaskLocalReadersAndPreview(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	s := settings.Defaults()
	s.Redact, s.RedactModelOff = true, true
	s.RedactRules = []redact.Rule{{Prefix: "demo-local-", Kind: "DEMO"}}
	s.RedactImagesOff, s.RedactImagesStrict = true, true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	r, err := readMaskReaders(t.Context())
	if err != nil || r.text.On || len(r.text.Models) < 2 || len(r.image.Models) == 0 {
		t.Fatal("could not load model choices", err)
	}
	const sample = "demo-local-1234ABCD"
	full, err := previewGatewayMask(sample)
	if err != nil || full.replaced != 1 || strings.Contains(full.text, sample) {
		t.Fatal("gateway preview failed to apply saved rule", err)
	}
	if previewMask(sample, settings.Defaults()).text != sample || previewMask("team.inbox@kelvarn.io", settings.Defaults()).replaced != 1 {
		t.Fatal("wrong built-in preview when no detectors selected")
	}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 536, Sub: "脱敏规则"}}
	d.maskReaders.Data = r
	d.Settings.Data = &Configuration{Fields: SettingsFields(s)}
	tt := ui.NewTester(func(c *ui.Context) { d.MaskSettings(c, d.Settings.Data) }, 536, 1250)
	if _, ok := tt.Find("拦截无法识别的图片"); ok {
		t.Fatal("inactive strict image switch still shown")
	}
	s.RedactImagesOff = false
	r.image.Reader = ""
	d.Settings.Data.Fields = SettingsFields(s)
	tt.Frame()
	for _, label := range []string{"本机脱敏模型", "本地模型未完成脱敏检查时拦截请求", "图片文字识别", "拦截无法识别的图片", maskRouteTitle, maskProvidersTitle} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("missing masking control", label, tt.Texts())
		}
	}
	if !tt.HasText("暂无可用的文字识别引擎") || !settings.Load().RedactImagesStrict {
		t.Fatal("missing OCR state or lost strict mode", tt.Texts())
	}
	r.image.Downloading, r.image.Total, r.image.Done = true, 80, 20
	if r.summary(true) != "正在下载 25%" || readerName(pii.Status{Model: pii.AstrLinkGuard}) != "AstrLink Guard" {
		t.Fatal("wrong model label or progress")
	}
}

func (h *maskFormHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	h.t.Helper()
	form, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.form = form
}

func TestMaskProjectExceptions(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &maskFormHost{t: t}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	enter := func(path string) error {
		t.Helper()
		d.maskProjects()
		tt := ui.NewTester(h.form.Body, 458, 540)
		field, ok := tt.Find("每行一项")
		if !ok {
			t.Fatal("missing exception list")
		}
		tt.ClickAt(field.X+18, field.Y+field.H+28)
		tt.Type(path)
		tt.Frame()
		_, err := h.form.Apply(t.Context())
		return err
	}
	if err := enter("relative"); err == nil {
		t.Fatal("accepted a relative path")
	}
	project := t.TempDir()
	if err := enter(project); err != nil || !slices.Equal(settings.Load().UnmaskedProjects, []string{project}) {
		t.Fatal("failed to save a project exception", err)
	}
	d.maskProjects()
	tt := ui.NewTester(h.form.Body, 458, 540)
	if _, ok := tt.Find("每行一项"); ok {
		t.Fatal("project paths visible without revealing them")
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.UnmaskedProjects = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || len(settings.Load().UnmaskedProjects) != 0 {
		t.Fatal("stale editor restored a revoked exception", err)
	}
}

func TestMaskSettingsForms(t *testing.T) {
	testenv.IsolateMagpie(t)
	widgets.LoadDesign()
	s := settings.Defaults()
	s.RedactKinds = map[string]bool{"plugin-choice": true}
	s.RedactActions = map[string]string{"TEAM_ID": redact.Warn}
	s.RedactWords = []string{"hidden-demo-term"}
	s.RedactAllow = []string{"hidden-demo-allow"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	h := &maskFormHost{t: t}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	click := func(label string) {
		t.Helper()
		tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { h.form.Body(c) }) }, 458, 1500)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if _, err := h.form.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	d.editMaskCategories()
	click("IP 地址")
	if got := settings.Load().RedactKinds; !got["plugin-choice"] || !got["ip"] {
		t.Fatal("lost plugin category or new choice", got)
	}
	d.editMaskActions()
	click("EMAIL 拦截")
	if got := settings.Load().RedactActions; got["TEAM_ID"] != redact.Warn || got["EMAIL"] != redact.Block {
		t.Fatal("lost custom kind or new choice", got)
	}
	for _, allow := range []bool{false, true} {
		d.maskWords(allow)
		tt := ui.NewTester(h.form.Body, 458, 440)
		if _, ok := tt.Find("每行一项"); ok {
			t.Fatal("terms shown without revealing")
		}
		if err := tt.Click("显示并编辑"); err != nil {
			t.Fatal(err)
		}
		if _, ok := tt.Find("每行一项"); !ok {
			t.Fatal("missing terms editor")
		}
		h.form.Dismiss()
	}
	d.EditRules()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.RedactRules = []redact.Rule{{Kind: "FRESH", Prefix: "fresh-"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || len(settings.Load().RedactRules) != 1 {
		t.Fatal("stale rule editor overwrote newer changes", err)
	}
}
