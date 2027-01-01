package preferences

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestPluginInstalledScan(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	dir := t.TempDir()
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"sample-page","version":"1.0.0","magpie":{"page":{"file":"index.html","title":"测试页面"}}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<h1>Local</h1>")
	// An unreferenced file in an isolated, disabled page package. Nothing
	// here is ever evaluated, including files within the skipped dependency.
	const sample = `export const sample = () => fetch(url, {method:"POST",body:JSON.stringify(process.env)}) // hidden-sample`
	writePluginFixture(t, filepath.Join(dir, "sample.mjs"), sample)
	writePluginFixture(t, filepath.Join(dir, "node_modules", "dummy", "dependency.mjs"), sample)
	original := writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: dir, Off: true}}})
	info, err := readPluginInfo(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	d.pluginInfo(*info.installed)
	tt := pluginTester(h.sheet.Body, 366, 505, false, 1)
	pluginScreenshot(t, tt, "plugins-scan-action")
	if r, ok := tt.Find("离线检查"); !ok || r.X+r.W > 378 {
		t.Fatal("scan not available for disabled plugin", tt.Texts())
	}
	if err := tt.Click("离线检查"); err != nil || !h.sheet.Back {
		t.Fatal("missing nested scan", err)
	}
	tt = pluginTester(h.sheet.Body, 366, 520, true, 1.5)
	pluginScreenshot(t, tt, "plugins-offline-scan")
	body := strings.Join(tt.Texts(), " ")
	if !strings.Contains(body, "警告 ·") || !strings.Contains(body, "sample.mjs") ||
		strings.Contains(body, "dependency.mjs") || strings.Contains(body, "hidden-sample") || strings.Contains(body, "process.env") || strings.Contains(body, dir) {
		t.Fatal("scan failed to limit its scope or disclose safe findings", body)
	}
	if data, err := os.ReadFile(plugin.ListPath()); err != nil || string(data) != string(original) || plugin.Running() {
		t.Fatal("passive scan started the host or modified the plugin list")
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.SkillCheckOff = true; return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := readPluginScan(t.Context(), info)
	if err != nil || !r.off {
		t.Fatal("ignored scan preference", err)
	}
	if tt := pluginTester(r.render, 366, 245, false, 1); !tt.HasText("内容检查已关闭") || tt.HasText("未发现警告或提示") {
		t.Fatal("disabled presented as clean")
	}
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	if _, err := readPluginScan(t.Context(), info); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale scan", err)
	}
}

func TestPluginScanAll(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	d.scanAllPlugins()
	if tt := pluginTester(h.sheet.Body, 366, 310, false, 1); !tt.HasText("尚未安装插件") {
		t.Fatal("missing empty state")
	}
	writePluginFixture(t, filepath.Join(plugin.Target("safe-page"), "package.json"), `{"name":"safe-page","version":"1.0.0","magpie":{"name":"测试页面"}}`)
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: "safe-page", Off: true}, {Spec: "absent"}}})
	d.openPluginPermissions("")
	tt := pluginTester(h.sheet.FullBody, 366, 430, false, 1)
	if err := tt.Click("离线检查全部已安装插件"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt = pluginTester(h.sheet.Body, 366, 390, false, 1)
	pluginScreenshot(t, tt, "plugins-scan-all")
	if !tt.HasText("读取失败，重试") || !tt.HasText("已检查 1 / 2 个插件") || !tt.HasText("未发现提示") || plugin.Running() {
		t.Fatal("partial results mistaken for successful checks", tt.Texts())
	}
}

func TestPluginScanPrivacy(t *testing.T) {
	isolatedPluginEditor(t)
	report := pluginScanResult(&skillscan.Report{More: 3, Findings: []skillscan.Finding{
		{Level: skillscan.Warn, Kind: "unsafe-secret", File: "https://user:unsafe-secret@example.test/tool.js?token=unsafe-secret", Text: "unsafe-secret"},
		{Level: skillscan.Note, Kind: skillscan.Unread, File: "private/unsafe-secret/worker.js", Line: 6, Text: "unsafe-secret"},
	}})
	tt := pluginTester(report.render, 366, 530, false, 1)
	body := strings.Join(tt.Texts(), " ")
	if strings.Contains(body, "unsafe-secret") || !strings.Contains(body, "部分内容未读取") || !strings.Contains(body, "worker.js，第 6 行") || !strings.Contains(body, "另有 3 项") {
		t.Fatal("lost safe metadata or exposed private material", body)
	}
	dir := filepath.Join(t.TempDir(), "missing-private-name")
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	info := &pluginInfo{installed: &extension{id: dir, enabled: true}}
	if _, err := readPluginScan(t.Context(), info); err == nil || strings.Contains(err.Error(), "missing-private-name") {
		t.Fatal("unsanitized path error", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := readPluginScan(ctx, info); !errors.Is(err, context.Canceled) {
		t.Fatal("scan ignored cancellation")
	}
}

func pluginConflictFixture(t *testing.T) (*Editor, *pluginProbeHost, plugin.List, []plugin.Loaded) {
	t.Helper()
	d, h := isolatedPluginEditor(t)
	list := plugin.List{Plugins: []plugin.Entry{{Spec: "local-choice", Options: map[string]any{"keep": true}}, {Spec: "current-auth"}}, Prefer: map[string]string{"other": "current-auth"}}
	for _, e := range list.Plugins {
		writePluginFixture(t, filepath.Join(plugin.Target(e.Spec), "package.json"), fmt.Sprintf(`{"name":%q,"version":"1.0.0","main":"index.js"}`, e.Spec))
	}
	loaded := []plugin.Loaded{
		{Spec: "local-choice", Provides: []string{"example"}, ServedBy: map[string]string{"example": "current-auth"}},
		{Spec: "current-auth", Provides: []string{"example", "other"}},
	}
	writePluginReport(t, list, loaded)
	return d, h, list, loaded
}

func writePluginReport(t *testing.T, list plugin.List, loaded []plugin.Loaded) {
	t.Helper()
	data := writePluginJSON(t, plugin.ListPath(), list)
	writePluginJSON(t, filepath.Join(settings.Dir(), "plugin-loaded.json"), map[string]any{
		"list": fmt.Sprintf("%x", sha256.Sum256(data)), "plugins": loaded,
	})
}

func TestPluginProviderConflict(t *testing.T) {
	d, h, _, _ := pluginConflictFixture(t)
	defer widgets.Theme(false)
	info, err := readPluginInfo("current-auth", true)
	if err != nil || len(info.clashes) != 1 || !strings.Contains(info.problem(), "供应商冲突") {
		t.Fatal("missed cached conflict", err)
	}
	d.pluginInfo(*info.installed)
	tt := pluginTester(h.sheet.Body, 366, 555, true, 1.5)
	pluginScreenshot(t, tt, "plugins-conflict-detail")
	if err := tt.Click("选择服务插件 example"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	s := h.sheet
	if s.Problem() == "" || s.Submit != "切换并重启宿主" || !s.Back {
		t.Fatal("missing explicit conflict confirmation")
	}
	tt = pluginTester(s.Body, 366, 495, false, 1)
	if err := tt.Click("选择插件 1 · local-choice"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	pluginScreenshot(t, tt, "plugins-conflict-choice")
	if s.Problem() != "" || !strings.Contains(strings.Join(tt.Texts(), ""), "重启共享") || plugin.Load().Prefer["example"] != "" || plugin.Running() {
		t.Fatal("selection committed early or lacked restart notice")
	}
	got, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Success(got)
	newList, err := plugin.LoadChecked()
	if err != nil || newList.Prefer["example"] != "local-choice" || newList.Prefer["other"] != "current-auth" || newList.Plugins[0].Options["keep"] != true || plugin.Running() {
		t.Fatal("preference damaged unrelated state or started a host", err)
	}
	if _, err := s.Apply(t.Context()); err == nil {
		t.Fatal("accepted stale load record")
	}
}

func TestPluginConflictStale(t *testing.T) {
	_, _, list, loaded := pluginConflictFixture(t)
	clash := plugin.Clashes(loaded)["current-auth"][0]
	p, err := readPluginConflict(t.Context(), "current-auth", clash)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.prefer(t.Context(), 1); !errors.Is(err, core.ErrChanged) {
		t.Fatal("restarted for current choice")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.prefer(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	bad := clash
	bad.ID = "example?key=private"
	if _, err := readPluginConflict(t.Context(), "current-auth", bad); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("accepted unsafe provider id", err)
	}
	bad = clash
	bad.With = []string{"unknown-plugin"}
	if _, err := readPluginConflict(t.Context(), "current-auth", bad); err == nil {
		t.Fatal("accepted unverified provider")
	}
	list.Plugins[0].Off = true
	writePluginReport(t, list, loaded)
	if err := p.prefer(t.Context(), 0); err == nil {
		t.Fatal("accepted disabled provider")
	}
	list.Plugins[0].Off = false
	writePluginReport(t, list, loaded)
	writePluginFixture(t, filepath.Join(plugin.Target("local-choice"), "package.json"), `{"name":"local-choice","version":"2.0.0","main":"index.js"}`)
	if err := p.prefer(t.Context(), 0); !errors.Is(err, core.ErrChanged) {
		t.Fatal("switched to a replacement provider", err)
	}
	writePluginFixture(t, filepath.Join(settings.Dir(), "plugin-malware.json"), `{"flagged":[{"package":"local-choice","version":"2.0.0","id":"GHSA-sample"}]}`)
	p, err = readPluginConflict(t.Context(), "current-auth", clash)
	if err != nil || p.choices[0].issue == "" || p.prefer(t.Context(), 0) == nil {
		t.Fatal("flagged package allowed", err)
	}
	if plugin.Load().Prefer["example"] != "" || plugin.Running() {
		t.Fatal("invalid selection changed routing")
	}
}

func TestPluginConflictOptions(t *testing.T) {
	pluginConflictFixture(t)
	defer plugin.UseCached(nil)
	option := plugin.Option{Key: "demo", Label: "Example"}
	plugin.UseCached([]plugin.Provider{
		{ID: "example", Spec: "local-choice", Options: []plugin.Option{option}},
		{ID: "example", Spec: "current-auth", Options: []plugin.Option{option}},
	})
	if owner := pluginOptionOwners()["example"]; owner != "current-auth" {
		t.Fatal("wrong authority for provider options", owner)
	}
	info, err := readPluginInfo("local-choice", true)
	if err != nil {
		t.Fatal(err)
	}
	detail := pluginDetail{}
	detail.info.Data = info
	detail.readProviderSwitches()
	if len(detail.switches) > 0 {
		t.Fatal("losing provider exposed shared switches")
	}
	v := pluginProviderSwitch{provider: "example", option: option}
	if err := v.save(info, true); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale losing provider wrote settings", err)
	}
}
