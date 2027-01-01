package preferences

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPluginMarket(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		_, _ = io.WriteString(w, `{"plugins":[
			{"package":"@example/glance","community":true,"kind":"page","name":"概览","icon":"opencode","summary":{"zh":"本地样本"}},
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
	if items := m.filtered(); len(items) != 1 || items[0].localSummary() != "本地样本" || items[0].icon != "opencode" {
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

func TestPluginMarketArtwork(t *testing.T) {
	isolatedPluginEditor(t)
	t.Setenv("RELAYOUTER_ICON_PROXY", "off")
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	t.Setenv("MAGPIE_ICON_PROXY", server.URL)
	if icon := pluginIcon("file:../icons/other.png", "https://example.org/icon.png", "unknown-bundled-icon", "kiro-color"); icon != "kiro-color" {
		t.Fatal("did not use the bundled fallback", icon)
	}
	if pluginIcon("data:image/png;base64,%%%%", "file:local") != "" {
		t.Fatal("invalid icon displaced the category mark")
	}
	raw := magpieapi.Icon("zcode")
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	icon := pluginIcon(data)
	if len(raw) == 0 || !strings.HasPrefix(icon, "file:") || !slices.Equal(magpieapi.Icon(icon), raw) || pluginIcon(data) != icon {
		t.Fatal("inline image was not served by the content-addressed cache")
	}
	if reads.Load() != 0 {
		t.Fatal("offline catalog contacted a proxy")
	}
}

func TestPluginMarketFilters(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	m := &pluginMarket{editor: d, tab: "发现"}
	m.installed.Data = &marketInstalls{"beta": {off: true}}
	m.catalog.Data = &marketResults{items: []marketItem{
		{spec: "zoom", title: "Zoom", source: "Magpie 社区", kind: "page", summary: "发布本周的用量报告与趋势。", icon: "kiro-color"},
		{spec: "beta", title: "Beta", source: "Magpie 社区", kind: "provider", icon: "opencode"},
	}}
	m.hits.Data = &marketResults{items: []marketItem{
		{spec: "beta", title: "beta", source: "npm", malware: &plugin.Malware{ID: "sample"}},
		{spec: "alpha", title: "alpha", source: "npm", kind: "tools"},
	}}
	m.order = "name"
	if items := m.filtered(); len(items) != 3 || items[0].spec != "alpha" || items[1].icon != "opencode" || items[1].blocked() == "" {
		t.Fatalf("metadata lost during sort and merge: %+v", items)
	}
	m.scope = "new"
	if items := m.filtered(); len(items) != 2 || items[1].spec != "zoom" {
		t.Fatal("inactive plugin appeared in uninstalled results")
	}
	m.scope, m.order = "", "installed"
	if items := m.filtered(); items[0].spec != "beta" || items[1].spec != "zoom" {
		t.Fatal("installed-first sort failed")
	}
	tt := pluginTester(m.body, 366, 425, true, 1.5)
	pluginScreenshot(t, tt, "plugins-market-compact")
	for _, label := range []string{"排序方式", "安装状态", "插件类别", "已停用", "市场详情 beta"} {
		if r, ok := tt.Find(label); !ok || r.X < 12 || r.X+r.W > 378 {
			t.Fatal("missing or clipped", label, r, tt.Texts())
		}
	}
	if err := tt.Click("安装状态"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("未安装"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if m.scope != "new" || tt.HasText("已停用") {
		t.Fatal("installation filter did not update the results", tt.Texts())
	}
}

func TestPluginMarketSnapshot(t *testing.T) {
	m, _ := openTestMarket(t)
	m.tab, m.query, m.order = "发现", "", "name"
	for i := range 1000 {
		name := fmt.Sprintf("catalog-%04d", i)
		m.catalog.Data.items = append(m.catalog.Data.items, marketItem{spec: name, kind: "page"})
	}
	if got := len(m.visibleItems()); got != 1014 {
		t.Fatal("catalog merge", got)
	}
	if n := testing.AllocsPerRun(50, func() { m.visibleItems() }); n != 0 {
		t.Fatal("repeated market frame allocated", n)
	}
	m.query = "catalog-0999"
	if got := m.visibleItems(); len(got) != 15 || got[0].spec != m.query {
		t.Fatal("query or order ignored")
	}
	m.hits.Data = &marketResults{items: []marketItem{{spec: m.query, malware: &plugin.Malware{ID: "sample"}}}}
	if got := m.visibleItems(); len(got) != 1 || got[0].blocked() == "" {
		t.Fatal("refresh lost npm advisory")
	}
	m.scope = "installed"
	if len(m.visibleItems()) != 0 {
		t.Fatal("cached items survived a scope change")
	}
	m.installed.Data = &marketInstalls{m.query: {}}
	if len(m.visibleItems()) != 1 {
		t.Fatal("installation refresh did not invalidate the cache")
	}
	m.kind = "agent"
	if len(m.visibleItems()) != 0 {
		t.Fatal("cached items survived a kind change")
	}
}

func TestPluginMarketNarrow(t *testing.T) {
	m, _ := openTestMarket(t)
	defer widgets.Theme(false)
	m.order = "installed"
	p := &m.hits.Data.items[0]
	p.title = longPluginTitle
	p.summary = strings.Repeat("导出分析报告和趋势图。", 7)
	p.npm.Weekly = 123456789
	p.npm.Version = "1.0.0-development.20261231"
	tt := pluginTester(m.body, 320, 460, true, 2)
	pluginScreenshot(t, tt, "plugins-market-narrow")
	for _, label := range []string{"插件类别", "安装状态", "排序方式", "14 项（含 npm）", "市场详情 " + p.spec, p.title, p.npm.Version, "周下载 123,456,789"} {
		if r, ok := tt.Find(label); !ok || r.W < 16 || r.X < 12 || r.X+r.W > 332.5 {
			t.Fatalf("clipped or missing %s: %v, %v", label, r, tt.Texts())
		}
	}
	title, _ := tt.Find(p.title)
	version, _ := tt.Find(p.npm.Version)
	if title.X+title.W > version.X {
		t.Fatal("version overlaps the plugin name", title, version)
	}
	if err := tt.Click("市场详情 " + p.spec); err != nil || m.detail == nil || m.detail.item.spec != p.spec {
		t.Fatal("wrong detail opened", err)
	}
	tt.Frame()
	if err := tt.Click("返回市场"); err != nil || m.detail != nil {
		t.Fatal("failed to leave market detail", err)
	}
}

func TestPluginMarketAfterInstall(t *testing.T) {
	m, h := openTestMarket(t)
	defer widgets.Theme(false)
	dir := t.TempDir()
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"audit-01","version":"1.0.0","magpie":{"options":{"mode":"sample"},"page":{"file":"index.html","title":"用量速览"}}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<h1>Local</h1>")
	item := m.hits.Data.items[1]
	item.market = m
	f := pluginInstallForm{item: &item, spec: item.spec, add: func(ctx context.Context, spec string) (plugin.Entry, error) {
		if spec != "npm:audit-01" {
			t.Fatal("unexpected install source", spec)
		}
		return plugin.Add(ctx, dir)
	}}
	f.show(m.editor)
	s := h.sheet
	result, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.PromptSheet(nil)
	s.Success(result)
	h.flush()
	if h.sheet == nil || h.sheet.Title != "插件市场" || m.detail == nil || m.detail.info.Data.installed.id != dir || !m.has(item.spec) {
		t.Fatal("install did not return to the installed package")
	}
	pages, err := magpieapi.Local.PluginPages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	m.editor.PluginPages.Data = &pages
	tt := pluginTester(h.render, 366, 420, false, 1)
	pluginScreenshot(t, tt, "plugins-market-installed")
	for _, label := range []string{"打开插件", "配置已安装插件", "返回市场", "在插件管理中查看"} {
		if r, ok := tt.Find(label); !ok || r.X+r.W > 378 {
			t.Fatal("missing installed action", label, tt.Texts())
		}
	}
	p := *m.detail.info.Data.installed
	if err := tt.Click("返回市场"); err != nil || m.query != "audit" || m.tab != "GitHub" || m.detail != nil {
		t.Fatal("failed to return to search", err)
	}
	m.editor.editPluginOptions(p)
	tt = pluginTester(h.render, 366, 380, false, 1)
	if err := tt.Click("填入插件示例"); err != nil || !h.sheet.Dirty() {
		t.Fatal("cannot preview package options", err)
	}
	tt.Frame()
	pluginScreenshot(t, tt, "plugins-option-example")
	if entry, err := p.entry(); err != nil || entry.Options != nil {
		t.Fatal("preview saved settings", err)
	}
	if err := tt.Click("还原"); err != nil || h.sheet.Dirty() {
		t.Fatal("revert lost initial settings", err)
	}
}

func TestPluginInstallAndUpdateFeedback(t *testing.T) {
	m, h := openTestMarket(t)
	defer widgets.Theme(false)
	m.editor.installPlugin()
	if h.sheet.Problem() == "" || h.sheet.Progress == nil {
		t.Fatal("manual install accepted empty source or lacked progress")
	}
	tt := pluginTester(h.render, 366, 380, false, 1)
	if err := tt.Click("输入插件来源"); err != nil {
		t.Fatal(err)
	}
	tt.Type("github:example/plugin")
	tt.Frame()
	if h.sheet.Problem() != "" {
		t.Fatal("valid source still blocked")
	}
	pluginScreenshot(t, tt, "plugins-manual-install")
	for _, info := range []*pluginInfo{nil, {}} {
		m.afterInstall(m.hits.Data.items[0], info, "插件已安装")
		tt = pluginTester(h.render, 366, 480, false, 1)
		if tt.HasText("安装插件…") || !tt.HasText("重试") || !tt.HasText("返回市场") {
			t.Fatal("missing details allowed retrying a committed install", tt.Texts())
		}
	}
	check := plugin.VersionCheck{Spec: "@magpie-community/test", Package: "@magpie-community/test", Status: "update", Version: "1", Latest: "2"}
	m.confirmPluginUpgrade(check)
	tt = pluginTester(h.render, 366, 380, true, 1.5)
	if !tt.HasText("查看更新说明") || h.sheet.Progress == nil {
		t.Fatal("missing community notes or progress", tt.Texts())
	}
	pluginScreenshot(t, tt, "plugins-upgrade")
	if status := pluginVersionStatus(plugin.VersionCheck{Status: "unknown", Limited: &plugin.GitHubLimit{Until: "2027-01-01T08:30:00Z"}}); !strings.Contains(status, "GitHub 请求受限") || !strings.Contains(status, "后重试") {
		t.Fatal("rate limit recovery time missing", status)
	}
	check.Off = true
	m.chooseUpgrades([]plugin.VersionCheck{check}, nil)
	if h.sheet.Problem() == "" {
		t.Fatal("empty batch passed validation")
	}
}

func TestPluginMarketBatch(t *testing.T) {
	m, h := openTestMarket(t)
	defer widgets.Theme(false)
	m.tab = "检查更新"
	checks := []plugin.VersionCheck{
		{Package: "alpha", Spec: "alpha", Status: "update", Version: "1", Latest: "2"},
		{Package: "beta", Spec: "beta", Status: "update", Version: "1", Latest: "2", Off: true},
		{Package: "pinned", Spec: "pinned@1", Status: "update", Version: "1", Latest: "2"},
		{Package: "other", Spec: "other", Status: "update", Version: "1", Latest: "2"},
	}
	var called []string
	m.chooseUpgrades(checks, func(_ context.Context, check plugin.VersionCheck) error {
		called = append(called, check.Spec)
		if check.Package == "other" {
			return core.ErrChanged
		}
		return nil
	})
	tt := pluginTester(h.render, 366, 425, true, 1.5)
	pluginScreenshot(t, tt, "plugins-update-batch")
	if err := tt.Click("选择更新 alpha"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := tt.Click("选择更新 beta"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	s := h.sheet
	result, err := s.Apply(t.Context())
	if err != nil || !slices.Equal(called, []string{"beta", "other"}) {
		t.Fatal("updated unselected packages", called, err)
	}
	h.PromptSheet(nil)
	s.Success(result)
	h.flush()
	if h.sheet == nil || len(m.updateReport) != 2 || !strings.Contains(m.updateReport[1], "other") {
		t.Fatal("lost failure after partial update", m.updateReport)
	}
}

func TestPluginReadme(t *testing.T) {
	isolatedPluginEditor(t)
	defer widgets.Theme(false)
	page := plugin.Page{Readme: "# 本地说明\r\n\r\n- 支持多种模型\n- 不自动加载图片\n\n## 安装\n\n~~~json\n  {\"mode\":\"sample\"}\n~~~\n\n![图片](https://example.invalid/image)"}
	var doc pluginDocument
	tt := pluginTester(func(c *ui.Context) { doc.render(c, &page) }, 366, 400, false, 1)
	pluginScreenshot(t, tt, "plugins-readme")
	if !tt.HasText("本地说明") || !tt.HasText("• 支持多种模型") || !tt.HasText("  {\"mode\":\"sample\"}") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("查看原文"); err != nil || !doc.raw {
		t.Fatal("raw Markdown inaccessible", err)
	}
	long := readmeBlocks(strings.Repeat("# a\n", 250) + "末尾")
	if len(long) > 202 || !strings.HasSuffix(long[len(long)-1].text, "末尾") {
		t.Fatal("readme block cap lost the tail")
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
	if err != nil || !m.has(name) || !m.local(name).off || len(m.filtered()) != 1 {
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
	if _, found := (*installed)["sample"]; err != nil || !found || !pluginMatchesLink("git+https://github.com/Demo/Sample.git#main", "github:demo/sample") {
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
