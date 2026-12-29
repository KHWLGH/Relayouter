package preferences

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	_ "github.com/yetone/magpie/plugins/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestPluginReadFailure(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	skipAgentFiles := func() bool { return true }
	previous := sessions.OwnOff.Swap(&skipAgentFiles)
	t.Cleanup(func() { sessions.OwnOff.Store(previous) })
	writePluginFixture(t, settings.Path(), "{")
	writePluginFixture(t, plugin.ListPath(), `{"plugins":[{"spec":"sample@1.0.0","off":true}]}`)
	if _, err := ReadSettings(t.Context()); err == nil {
		t.Fatal("expected unreadable settings")
	}
	has := func(catalog *Configuration, id string) bool {
		return slices.ContainsFunc(catalog.plugins, func(p extension) bool { return p.id == id })
	}
	catalog, err := readPlugins(t.Context())
	if err != nil || catalog.pluginIssue != "" || !has(catalog, "sessions") || !has(catalog, "sample@1.0.0") {
		t.Fatalf("plugin lists need to remain available: %v %+v", err, catalog)
	}
	writePluginFixture(t, pluginrt.Path(), "plugins: [")
	catalog, err = readPlugins(t.Context())
	if err != nil || catalog.pluginIssue == "" || has(catalog, "sessions") || !has(catalog, "sample@1.0.0") {
		t.Fatalf("failed to isolate built-in error: %v %+v", err, catalog)
	}
	writePluginFixture(t, pluginrt.Path(), "preset: all")
	writePluginFixture(t, plugin.ListPath(), `{"plugins":false}`)
	catalog, err = readPlugins(t.Context())
	if err != nil || catalog.pluginIssue == "" || !has(catalog, "sessions") || has(catalog, "sample@1.0.0") {
		t.Fatalf("failed to isolate installed error: %v %+v", err, catalog)
	}
	tt := ui.NewTester(func(c *ui.Context) { d.SettingView(c, catalog) }, 366, 350)
	for _, label := range []string{"搜索插件", "安装插件", "插件市场"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("missing plugin toolbar action", label)
		}
	}
	if data, err := os.ReadFile(settings.Path()); err != nil || string(data) != "{" {
		t.Fatal("unreadable settings modified", err)
	}
}

func TestPluginBuiltinInUse(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	skipAgentFiles := func() bool { return true }
	previous := sessions.OwnOff.Swap(&skipAgentFiles)
	t.Cleanup(func() { sessions.OwnOff.Store(previous) })
	if err := pluginrt.Set("sessions", true); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(pluginrt.Path())
	if err != nil {
		t.Fatal(err)
	}
	read := func() extension {
		t.Helper()
		cfg, err := readPlugins(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range cfg.plugins {
			if p.builtin && p.id == "sessions" {
				return p
			}
		}
		t.Fatal("sessions missing", cfg.pluginIssue)
		return extension{}
	}
	stale := read()
	if !stale.enabled || stale.inUse {
		t.Fatal("unused sessions plugin should be switchable")
	}
	if err := settings.SetGatewayConversations(true); err != nil {
		t.Fatal(err)
	}
	current := read()
	if !current.enabled || !current.inUse {
		t.Fatal("recording did not lock the sessions switch")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		d.plugins(c, &Configuration{plugins: []extension{current}})
	}, 366, 250)
	if !slices.Contains(tt.Texts(), "使用中，请先停用关联功能") {
		t.Fatal("missing usage explanation", tt.Texts())
	}
	if _, ok := tt.Find("启用 会话管理"); !ok {
		t.Fatal("missing sessions switch")
	}
	_ = tt.Click("启用 会话管理")
	for _, p := range []extension{current, stale} {
		if err := p.toggle(t.Context()); err == nil {
			t.Fatal("disabled a plugin in use")
		}
	}
	if after, err := os.ReadFile(pluginrt.Path()); err != nil || !bytes.Equal(before, after) {
		t.Fatal("refused toggle changed plugins.yml", err)
	}
	if err := settings.SetGatewayConversations(false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{false, true} {
		p := read()
		if err := p.toggle(t.Context()); err != nil {
			t.Fatal(err)
		}
		rt := pluginrt.Running()
		if read().enabled != want || rt == nil || rt.Active("sessions") != want {
			t.Fatalf("saved and running states should both be %t", want)
		}
	}
}

func TestPluginBuiltinOTelSettings(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	p := extension{id: "otel", builtin: true, enabled: true, inUse: true, settings: "otel #otelList"}
	tt := ui.NewTester(func(c *ui.Context) {
		d.plugins(c, &Configuration{plugins: []extension{p}})
	}, 366, 250)
	if err := tt.Click("设置 可观测性"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	to := h.location
	if to.Section != "Advanced" || to.Sub != "Magpie 设置" || to.SettingsGroup != "隐私与安全" || to.SettingsFilter != "OpenTelemetry" {
		t.Fatal("wrong settings destination", to.Section, to.Sub, to.SettingsGroup, to.SettingsFilter)
	}
	if !slices.ContainsFunc(SettingsFields(settings.Settings{}), func(f Preference) bool {
		return f.Key == "otel" && f.Category == to.SettingsGroup && widgets.Matches(to.SettingsFilter, f.Title, f.Key)
	}) {
		t.Fatal("OpenTelemetry is missing from the selected settings")
	}
}

func TestPluginBuiltinRedactDestinations(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	p := extension{
		id: "redact", builtin: true, enabled: true, essential: true, settings: "privacy #maskMasterList",
		parts: []pluginrt.Part{{Slot: "nav.page", Key: "masking"}},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		d.SettingView(c, &Configuration{plugins: []extension{p}})
	}, 366, 250)
	for _, target := range []struct{ label, sub string }{
		{"打开脱敏记录", "脱敏记录"},
		{"设置 请求脱敏", "脱敏规则"},
	} {
		if err := tt.Click(target.label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		if h.section != "02-Requests" || h.sub != target.sub {
			t.Fatal(target.label, "opened", h.section, h.sub)
		}
	}
}
