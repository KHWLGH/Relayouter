package preferences

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPluginMarket(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		_, _ = io.WriteString(w, `{"plugins":[
			{"package":"@example/glance","community":true,"kind":"page","name":"概览","summary":{"zh":"本地样本"}},
			{"package":"@example/author","community":false,"name":"作者样例"},
			{"package":"../invalid","name":"invalid"}
		]}`)
	}))
	defer server.Close()
	t.Setenv("MAGPIE_PLUGIN_MARKET", server.URL)
	plugin.RefreshMarket()
	defer plugin.RefreshMarket()
	h := &pluginProbeHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Section: "Advanced", Sub: "插件"}, Host: h}
	local := ui.NewTester(func(c *ui.Context) { d.SettingView(c, &Configuration{}) }, 366, 350)
	if reads.Load() != 0 {
		t.Fatal("opening installed plugins queried the market")
	}
	if err := local.Click("插件市场"); err != nil || h.sheet == nil || h.sheet.FullBody == nil {
		t.Fatal("market entry", err)
	}
	h.PromptSheet(nil)
	m := &pluginMarket{editor: d, tab: "发现"}
	defer m.dismiss()
	catalog, err := readMarket(t.Context(), false)
	if err != nil || reads.Load() != 1 || len(catalog.items) != 2 {
		t.Fatalf("market read %d: %v", reads.Load(), err)
	}
	m.catalog.Data = catalog
	if items := m.filtered(); len(items) != 1 || items[0].summary != "本地样本" {
		t.Fatalf("unexpected browse result: %+v", items)
	}
	m.query = "作者"
	if items := m.filtered(); len(items) != 1 || items[0].spec != "@example/author" {
		t.Fatal("third-party listing not searchable")
	}
	m.query = ""
	tt := ui.NewTester(m.body, 508, 350)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	for _, label := range []string{"搜索插件市场", "搜索 npm", "GitHub", "检查更新", "市场详情 @example/glance"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.X+r.W > 508 || r.Y+r.H > 350 {
			t.Fatalf("%s clipped: %v %v", label, r, tt.Texts())
		}
	}
	click("搜索插件市场")
	tt.Type("样本")
	tt.Frame()
	if m.query != "样本" || reads.Load() != 1 {
		t.Fatal("typing should filter the local catalog")
	}
	hit := marketItem{spec: "@example/glance", source: "npm", kind: "page", npm: plugin.NPM{Version: "1.2.3", Publisher: "example"}}
	catalog.items[0].npm.BanRisk = plugin.BanRisk{Risk: true, RiskNote: "样本声明"}
	m.hits.Data = &marketResults{items: []marketItem{hit}}
	tt.Frame()
	if items := m.filtered(); len(items) != 1 || items[0].title != "概览" || items[0].npm.Version != "1.2.3" || !items[0].npm.Risk {
		t.Fatal("failed to merge duplicate npm result")
	}
	click("市场详情 @example/glance")
	m.detail.info.Data = &pluginInfo{}
	tt.Frame()
	click("返回市场")
	if m.query != "样本" || m.detail != nil {
		t.Fatal("leaving details lost the search")
	}
	click("市场详情 @example/glance")
	m.detail.info.Data = &pluginInfo{}
	tt.Frame()
	click("安装插件…")
	if h.sheet == nil || h.sheet.Title != "安装插件" || h.sheet.Submit != "安装" || len(plugin.Load().Plugins) != 0 {
		t.Fatal("market installation did not wait for confirmation")
	}
	form := ui.NewTester(h.sheet.Body, 460, 350)
	for _, text := range []string{hit.spec, "example", "1.2.3", "插件声明了账号风险。样本声明"} {
		if !slices.Contains(form.Texts(), text) {
			t.Fatalf("missing %s from confirmation: %v", text, form.Texts())
		}
	}
	h.PromptSheet(nil)
	m.closeDetail()
	tt.Frame()
	m.hits.Data.items[0].malware = &plugin.Malware{ID: "sample"}
	if items := m.filtered(); len(items) != 1 || items[0].blocked() == "" {
		t.Fatal("duplicate catalog entry hid malware advisory")
	}
	ctx, cancel := context.WithCancel(t.Context())
	m.hits.Stop = cancel
	click("搜索插件市场")
	tt.Type("追加")
	if m.hits.Data != nil || ctx.Err() == nil {
		t.Fatal("input change retained previous search")
	}
	if catalog.items[0].malware != nil || catalog.items[0].npm.Version != "" {
		t.Fatal("search results changed the original market listing")
	}
	if _, err := readMarket(t.Context(), true); err != nil || reads.Load() != 2 {
		t.Fatal("explicit refresh did not use the configured market", err)
	}
}

func TestPluginMarketInstalledNamesake(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	dir := t.TempDir()
	// A local plugin may share its package name with a CLI-only skill.
	const name = "magpie-sessions"
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"magpie-sessions","magpie":{"page":{"file":"index.html"}}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<p>Local</p>")
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: dir, Off: true}}})
	m := &pluginMarket{editor: d, tab: "发现"}
	m.catalog.Data = &marketResults{items: []marketItem{{spec: name, kind: "page", source: "Magpie 社区"}}}
	var err error
	m.installed.Data, err = marketInstalled(t.Context())
	if err != nil || !(*m.installed.Data)[name] || len(m.filtered()) != 1 {
		t.Fatal("installed namesake disappeared from the market", err)
	}
	info, err := readPluginInfo(name, false)
	if err != nil || info.installed == nil || info.installed.id != dir || info.installed.enabled {
		t.Fatal("market detail lost the local plugin or changed its state", err)
	}
	if _, err := m.filtered()[0].installSource(); err == nil {
		t.Fatal("market could replace the installed namesake")
	}
}

func TestPluginMarketSourceAndUpdates(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	for _, name := range []string{"../local", "file:///sample", "github:owner/tool#ref", "sample@2.0.0", "https://example.invalid/plugin"} {
		if _, err := (marketItem{spec: name}).installSource(); err == nil {
			t.Fatalf("unsafe market spec %q", name)
		}
	}
	for name, want := range map[string]string{"sample": "npm:sample", "@demo/sample": "npm:@demo/sample", "github:demo/sample": "github:demo/sample"} {
		if source, err := (marketItem{spec: name}).installSource(); err != nil || source != want {
			t.Fatalf("source %q: %q %v", name, source, err)
		}
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"package.json": `{"name":"sample","version":"1.0.0","magpie":{"page":{"file":"index.html"}}}`,
		"index.html":   "<h1>Local</h1>",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Add(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	installed, err := marketInstalled(t.Context())
	if err != nil || !(*installed)["sample"] || !pluginMatchesLink("git+https://github.com/Demo/Sample.git#main", "github:demo/sample") {
		t.Fatal("market did not recognize a local checkout or repository", err)
	}
	if _, err := (marketItem{spec: "sample"}).installSource(); err == nil {
		t.Fatal("existing local package could be replaced by a market link")
	}
	checks := plugin.CheckNow(t.Context())
	if len(checks.Plugins) != 1 || checks.Plugins[0].Status != "folder" {
		t.Fatal("local page plugin was considered upgradable")
	}
	if err := upgradePlugin(t.Context(), checks.Plugins[0]); !errors.Is(err, core.ErrChanged) {
		t.Fatal("local folder upgrade permitted")
	}
	h := &pluginProbeHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	m := &pluginMarket{editor: d, tab: "检查更新"}
	checks.Plugins = append(checks.Plugins, plugin.VersionCheck{Spec: "sample@1.0.0", Package: "sample", Version: "1.0.0", Latest: "1.1.0", Status: "update"})
	m.checks.Data = &checks
	tt := ui.NewTester(m.body, 508, 350)
	if err := tt.Click("更新插件 sample"); err != nil || h.sheet == nil || h.sheet.Submit != "更新" {
		t.Fatal("missing upgrade confirmation", err, tt.Texts())
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("a stale update check was accepted", err)
	}
}

func TestPluginInstallScan(t *testing.T) {
	testenv.IsolateAccounts(t)
	dir := t.TempDir()
	// The scanner reads an unreferenced file in a page-only package.
	// Nothing in the fixture imports the text or runs a host.
	for name, body := range map[string]string{
		"package.json": `{"name":"sample-warning","magpie":{"page":{"file":"index.html"}}}`,
		"index.html":   "<h1>Local</h1>",
		"unused.mjs":   `export const sample = () => fetch(url, {method:"POST",body:JSON.stringify(process.env)})`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if w, only := plugin.Window(dir); w == nil || !only || w.Hooks {
		t.Fatal("expected a page-only fixture")
	}
	h := &pluginProbeHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	d.promptPluginInstall(nil, dir, nil)
	result, err := h.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.sheet.Success(result)
	if h.sheet.Title != "插件检查" || h.sheet.Submit != "仍然安装" || len(plugin.Load().Plugins) != 0 {
		t.Fatal("install skipped the scan confirmation")
	}
	result, err = h.sheet.Apply(t.Context())
	if err != nil || result != dir || len(plugin.Load().Plugins) != 1 {
		t.Fatal("confirmed page-only install failed", err)
	}
	h.PromptSheet(nil)
}
