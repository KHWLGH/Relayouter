package preferences

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	_ "github.com/yetone/magpie/plugins/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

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
		cfg, err := ReadSettings(t.Context())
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
	if h.section != "Advanced" || h.sub != "Magpie 设置" || d.settingsGroup != "隐私与安全" || d.settingsFilter != "OpenTelemetry" {
		t.Fatal("wrong settings destination", h.section, h.sub, d.settingsGroup, d.settingsFilter)
	}
	if !slices.ContainsFunc(SettingsFields(settings.Settings{}), func(f Preference) bool {
		return f.Key == "otel" && f.Category == d.settingsGroup && widgets.Matches(d.settingsFilter, f.Title, f.Key)
	}) {
		t.Fatal("OpenTelemetry is missing from the selected settings")
	}
}
