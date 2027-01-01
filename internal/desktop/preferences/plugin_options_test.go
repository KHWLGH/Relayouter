package preferences

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func TestPluginOptionsFields(t *testing.T) {
	isolatedPluginEditor(t)
	defer widgets.Theme(false)
	saved, _ := parsePluginOptions(`{
		"apiKey":"saved-secret",
		"enabled":false,
		"models":["small","large"],
		"network":{"retries":2,"unknown":[null,1,{"mode":"keep"}]},
		"timeout":null
	}`)
	draft := formatOptions(saved, false)
	example, _ := parsePluginOptions(`{
		"enabled":true,"apiKey":"example","network":{"retries":3,"proxy":"auto"},"timeout":30
	}`)
	f := newPluginOptions(saved, example)
	tt := pluginTester(func(c *ui.Context) {
		widgets.ScrollPage(c, "form", func() { f.body(c, extension{name: "网络适配器"}) })
	}, 366, 610, true, 1.5)
	click := func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	pluginScreenshot(t, tt, "plugins-options-fields")
	for _, label := range []string{"高级 JSON", "补充示例字段", "还原", "开关 enabled", "编辑 models", "编辑 network  /  retries"} {
		if r, ok := tt.Find(label); !ok || r.X < 12 || r.X+r.W > 378 {
			t.Fatalf("%s missing or clipped %v", label, r)
		}
	}
	click("补充示例字段")
	if f.values["apiKey"] != "saved-secret" || f.values["enabled"] != false || f.values["timeout"] != nil ||
		f.values["network"].(map[string]any)["retries"] != float64(2) || f.values["network"].(map[string]any)["proxy"] != "auto" {
		t.Fatal("example replaced saved values")
	}
	if f.fields[0].text != "" || !f.fields[0].secret || strings.Contains(strings.Join(tt.Texts(), ""), "saved-secret") {
		t.Fatal("existing secret was shown in the form")
	}
	click("开关 enabled")
	if f.values["enabled"] != true {
		t.Fatal("switch did not write a boolean")
	}
	change := func(key, text string) {
		t.Helper()
		for j := range f.fields {
			v := &f.fields[j]
			if v.key == key {
				v.text = text
				f.change(v)
				return
			}
		}
		t.Fatal("missing field", key)
	}
	change("retries", "null")
	if f.validate() == "" {
		t.Fatal("invalid number passed")
	}
	change("retries", "0")
	change("models", "one\r\ntwo\n")
	change("apiKey", "replaced")
	if f.values["apiKey"] != "replaced" {
		t.Fatal("secret edit was ignored")
	}
	change("apiKey", "")
	if f.validate() != "" || !f.dirty() || draft != formatOptions(saved, false) {
		t.Fatal("edits mutated original or left invalid state")
	}
	click("高级 JSON")
	if !f.source || f.revealed || strings.Contains(strings.Join(tt.Texts(), ""), "saved-secret") {
		t.Fatal("source appeared before opting in")
	}
	click("显示并编辑源码")
	if !f.revealed {
		t.Fatal("cannot open source")
	}
	click("按字段编辑")
	expected, _ := parsePluginOptions(`{
		"apiKey":"saved-secret","enabled":true,"models":["one","two"],
		"network":{"retries":0,"proxy":"auto","unknown":[null,1,{"mode":"keep"}]},"timeout":null
	}`)
	if !reflect.DeepEqual(f.values, expected) {
		t.Fatal("source transition lost types, nested unknowns or masked secret")
	}
	click("还原")
	if f.dirty() || !reflect.DeepEqual(f.values, saved) {
		t.Fatal("reset failed")
	}
}

func TestPluginOptionsValidation(t *testing.T) {
	for _, invalid := range []string{"null", "[]", `{"large":"` + strings.Repeat("x", plugin.MaxOptions) + `"}`, "{\n  nope}"} {
		if _, why := parsePluginOptions(invalid); why == "" || strings.Contains(why, "nope") {
			t.Fatal("missing or unsafe validation")
		}
	}
	if _, why := parsePluginOptions("{" + strings.Repeat(" ", plugin.MaxOptions) + "}"); why != "" {
		t.Fatal("rejected small compact JSON", why)
	}
	d, h := isolatedPluginEditor(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "package.json")
	writePluginFixture(t, path, `{"name":"local-test","version":"1.0.0"}`)
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	d.editPluginOptions(extension{id: dir, name: "local-test", enabled: true})
	writePluginFixture(t, path, `{"name":"local-test","version":"2.0.0"}`)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("saved over a replaced plugin", err)
	}
}

func TestPluginOptionSheetSave(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	dir := t.TempDir()
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"form","version":"1.0.0","magpie":{"page":{"file":"index.html"}}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<h1>Local</h1>")
	saved, _ := parsePluginOptions(`{"auth":{"apiKey":"keep-me"},"enabled":false,"mode":"","retries":2,"rules":[{"x":null}]}`)
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: dir, Options: saved}}})
	p := extension{id: dir, enabled: true, name: "本机表单"}
	d.editPluginOptions(p)
	s := h.sheet
	tt := pluginTester(s.Body, 366, 640, false, 1)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("编辑 retries")
	tt.Type("bad")
	tt.Frame()
	if s.Problem() == "" || !s.Dirty() {
		t.Fatal("invalid numeric input did not block saving")
	}
	click("还原")
	click("高级 JSON")
	click("显示并编辑源码")
	click("插件选项 JSON")
	tt.Type("!")
	tt.Frame()
	if s.Problem() == "" || strings.Contains(s.Problem(), "keep-me") {
		t.Fatal("invalid JSON did not block saving or exposed secret")
	}
	click("还原")
	click("编辑 mode")
	tt.Type("auto")
	tt.Frame()
	click("开关 enabled")
	if !s.Dirty() || s.Problem() != "" {
		t.Fatal("valid draft was blocked")
	}
	spec, err := s.Apply(t.Context())
	if err != nil || spec != dir {
		t.Fatal("failed to save options", err)
	}
	entry, err := p.entry()
	saved["mode"], saved["enabled"] = "auto", true
	if err != nil || !reflect.DeepEqual(entry.Options, saved) {
		t.Fatal("save dropped fields or changed their types", err)
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("old draft was accepted again", err)
	}
}

func TestPluginProviderSwitches(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	defer plugin.UseCached(nil)
	const spec = "sample-auth"
	writePluginFixture(t, filepath.Join(plugin.Target(spec), "package.json"), `{"name":"sample-auth","version":"1.0.0"}`)
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: spec}}})
	provider := plugin.Provider{Spec: spec, ID: "example", Name: "示例服务", Options: []plugin.Option{
		{Key: "free_only", Default: true, FiltersModels: true, Labels: map[string]string{"zh": "仅显示免费模型"}},
		{Key: "extra", Label: "Extra", Labels: map[string]string{"zh": "启用扩展功能"}, Confirm: "Confirm",
			Confirms: map[string]string{"zh": "启用后可能产生额外费用。"}, Description: "提供更多模型。"},
		{Key: "bad.key", Label: "Invalid"},
	}}
	plugin.UseCached([]plugin.Provider{provider})
	info, err := readPluginInfo(spec, true)
	if err != nil {
		t.Fatal(err)
	}
	detail := pluginDetail{}
	detail.info.Data = info
	detail.readProviderSwitches()
	if len(detail.switches) != 2 || !detail.switches[0].on || detail.switches[1].on || detail.switchIssue != "" {
		t.Fatal("provider defaults or validation", detail.switches, detail.switchIssue)
	}
	tt := pluginTester(func(c *ui.Context) { detail.providerSwitches(c, d) }, 366, 325, false, 1)
	pluginScreenshot(t, tt, "plugins-provider-options")
	if err := tt.Click("开关 启用扩展功能"); err != nil || h.sheet == nil || h.sheet.Submit != "开启" {
		t.Fatal("did not request consent", err)
	}
	if tt := pluginTester(h.sheet.Body, 366, 235, false, 1); !strings.Contains(strings.Join(tt.Texts(), ""), "额外费用") {
		t.Fatal("missing localized consent")
	}
	if settings.Load().PluginOptions["example"]["extra"] {
		t.Fatal("applied before confirmation")
	}
	// Preserve independent settings modified while the sheet was open.
	if err := settings.Edit(func(s *settings.Settings) error {
		s.PluginOptions = map[string]map[string]bool{"other": {"keep": true}, "example": {"unrelated": true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	old := detail.switches[1]
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.sheet.Success("")
	opts := settings.Load().PluginOptions
	if !detail.switches[1].on || !opts["example"]["extra"] || !opts["other"]["keep"] || !opts["example"]["unrelated"] {
		t.Fatal("provider setting not merged")
	}
	plugin.UseCached([]plugin.Provider{provider})
	if err := old.save(info, false); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale provider setting accepted", err)
	}
	d.PluginPages.Data = &[]magpieapi.PluginPage{}
	d.pluginOptionOwners = pluginOptionOwners()
	row := pluginTester(func(c *ui.Context) {
		d.PluginActions(c, "provider", "example", "示例服务")
	}, 366, 56, false, 1)
	if err := row.Click("供应商插件选项"); err != nil || h.sheet.Title != "供应商插件选项" {
		t.Fatal("provider detail did not offer the same controls", err, row.Texts())
	}
	controls := pluginTester(h.sheet.Body, 366, 350, true, 1.5)
	pluginScreenshot(t, controls, "plugins-provider-controls")
	if err := controls.Click("开关 启用扩展功能"); err != nil || settings.Load().PluginOptions["example"]["extra"] {
		t.Fatal("provider action did not update the saved setting", err)
	}
	plugin.UseCached([]plugin.Provider{provider})
	reopened := pluginDetail{}
	reopened.info.Data = info
	reopened.readProviderSwitches()
	if len(reopened.switches) != 2 || reopened.switches[1].on {
		t.Fatal("installed plugin does not reflect provider setting")
	}
	provider.Options = []plugin.Option{{Key: "extra", Label: "Changed"}}
	plugin.UseCached([]plugin.Provider{provider})
	if err := reopened.switches[1].save(info, true); !errors.Is(err, core.ErrChanged) {
		t.Fatal("replacement declaration accepted", err)
	}
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: spec, Off: true}}})
	plugin.UseCached([]plugin.Provider{provider})
	if pluginOptionOwners()["example"] != "" || plugin.Running() {
		t.Fatal("inactive plugin received provider actions or browsing started a host")
	}
}
