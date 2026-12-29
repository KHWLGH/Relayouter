package preferences

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func isolatedPluginEditor(t *testing.T) (*Editor, *pluginProbeHost) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	t.Setenv("MAGPIE_NO_STATS", "1")
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	widgets.LoadDesign()
	h := &pluginProbeHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Section: "Advanced", Sub: "插件"}, Host: h}
	return d, h
}

func writePluginFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPluginReinstallPicks(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	dir := t.TempDir()
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"sample-page","magpie":{"page":{"file":"index.html"}}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<h1>Local</h1>")
	writePluginFixture(t, plugin.ListPath(), `{"left":[{"package":"sample-page","off":true,"options":{"keep":true}}]}`)
	writePluginFixture(t, provider.Path(), `{
		"providers":[{"id":"occupied","models":["new"]}],
		"pluginLeft":[
			{"package":"sample-page","provider":{"id":"sample-provider","models":["pick"]}},
			{"package":"sample-page","provider":{"id":"occupied","models":["old"]}},
			{"package":"another-page","provider":{"id":"other","models":["unrelated"]}}
		]
	}`)
	for range 2 {
		d.promptPluginInstall(nil, dir, nil)
		result, err := h.sheet.Apply(t.Context())
		if err != nil || result != dir {
			t.Fatal("reinstall local page", result, err)
		}
		h.sheet.Success(result)
		if d.Notice != "插件已安装" {
			t.Fatal(d.Notice)
		}
		list, err := plugin.LoadNow()
		if err != nil || len(list.Plugins) != 1 || !list.Plugins[0].Off || list.Plugins[0].Options["keep"] != true {
			t.Fatal("reinstall lost plugin options or disabled state", err)
		}
		stored, err := provider.Stored()
		if err != nil || len(stored) != 2 {
			t.Fatal("expected the existing provider and the restored one", err)
		}
		picks := map[string][]string{}
		for _, p := range stored {
			picks[p.ID] = p.Models
		}
		if !slices.Equal(picks["occupied"], []string{"new"}) || !slices.Equal(picks["sample-provider"], []string{"pick"}) {
			t.Fatal("wrong restored picks", picks)
		}
	}
}

func TestPluginInstallPartialSuccess(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	dir := t.TempDir()
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"sample-page","magpie":{"page":{"file":"index.html"}}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<h1>Local</h1>")
	writePluginFixture(t, provider.Path(), "{")
	d.promptPluginInstall(nil, dir, nil)
	result, err := h.sheet.Apply(t.Context())
	if err != nil || result != dir || len(plugin.Load().Plugins) != 1 {
		t.Fatal("a committed plugin install should close the install form", result, err)
	}
	h.sheet.Success(result)
	if !strings.Contains(d.Notice, "恢复供应商模型选择失败") {
		t.Fatal("missing partial success notice", d.Notice)
	}
	if data, err := os.ReadFile(provider.Path()); err != nil || string(data) != "{" {
		t.Fatal("unreadable provider config was overwritten", err)
	}
}

func TestPluginManualReplacement(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	const installed = `{"plugins":[{"spec":"github:sample/old","off":true,"options":{"keep":true}}]}`
	writePluginFixture(t, plugin.ListPath(), installed)
	writePluginFixture(t, filepath.Join(plugin.Dir(), "package.json"), `{"dependencies":{"@sample/page":"github:sample/old"}}`)
	// KeepHere must stop on the local package identity before any download.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	prompt := func() {
		t.Helper()
		d.installPlugin()
		tt := ui.NewTester(h.sheet.Body, 420, 240)
		if err := tt.Click("输入插件来源"); err != nil {
			t.Fatal(err)
		}
		tt.Type("npm:@sample/page@1.2.3")
		result, err := h.sheet.Apply(ctx)
		if err != nil {
			t.Fatal(err)
		}
		h.sheet.Success(result)
		if h.sheet.Title != "替换插件来源" || h.sheet.Submit != "替换" {
			t.Fatal("missing source confirmation", h.sheet.Title)
		}
		form := ui.NewTester(h.sheet.Body, 420, 350)
		body := strings.Join(form.Texts(), "")
		for _, want := range []string{"github:sample/old", "npm:@sample/page@1.2.3", "选项和登录记录", "已停用"} {
			if !strings.Contains(body, want) {
				t.Fatal("missing replacement detail", want, body)
			}
		}
	}
	prompt()
	h.PromptSheet(nil)
	if data, err := os.ReadFile(plugin.ListPath()); err != nil || string(data) != installed {
		t.Fatal("cancelling changed the plugin list", err)
	}
	d.confirmPluginInstall(marketItem{spec: "@sample/page"})
	if _, err := h.sheet.Apply(ctx); err == nil {
		t.Fatal("market item could replace an installed repository")
	}
	prompt()
	writePluginFixture(t, plugin.ListPath(), `{"plugins":[{"spec":"github:sample/old","off":false}]}`)
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, core.ErrChanged) {
		t.Fatal("changed switch accepted", err)
	}
	writePluginFixture(t, plugin.ListPath(), installed)
	writePluginFixture(t, filepath.Join(plugin.Dir(), "package.json"), `{"dependencies":{"@sample/different":"github:sample/old"}}`)
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, core.ErrChanged) {
		t.Fatal("changed repository package accepted", err)
	}
}

func TestPluginReplacementCommit(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	const old = "@sample/page@1"
	const source = "github:sample/new"
	writePluginFixture(t, plugin.ListPath(), `{"plugins":[{"spec":"@sample/page@1"}]}`)
	dir := plugin.Target(old)
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"@sample/page","magpie":{"page":{"file":"index.html","keepAlive":true}}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<h1>Local</h1>")
	pages, err := magpieapi.Local.PluginPages(t.Context())
	if err != nil || len(pages) != 1 {
		t.Fatal("expected one local page", err)
	}
	frame, err := magpieapi.Local.Frame(t.Context(), pages[0], false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.PluginPages.Data = &pages
	d.pluginViews = map[string]*pluginView{pages[0].URL: {frame: frame, id: "replacement"}}
	defer d.ClosePluginPages()

	// Stand in for a repository whose package name is known only after fetch.
	here := &plugin.HereError{Name: "@sample/page", Spec: old}
	commits := 0
	form := pluginInstallForm{spec: source, add: func(ctx context.Context, spec string) (plugin.Entry, error) {
		if spec != source {
			t.Fatal("source changed", spec)
		}
		if plugin.KeepsHere(ctx) {
			return plugin.Entry{}, here
		}
		commits++
		return plugin.Entry{Spec: spec}, nil
	}}
	market := form
	market.item = &marketItem{spec: source}
	market.show(d)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, here) {
		t.Fatal("market install bypassed the collision guard", err)
	}
	form.show(d)
	submit := func() {
		t.Helper()
		result, err := h.sheet.Apply(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		h.sheet.Success(result)
	}
	request := h.sheet
	submit()
	if commits != 0 || !request.Transient || h.sheet.Submit != "替换" || len(d.pluginViews) != 1 {
		t.Fatal("old page changed before approval")
	}
	writePluginFixture(t, filepath.Join(plugin.Dir(), "package.json"), `{"dependencies":{"other":"github:sample/new"}}`)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || commits != 0 {
		t.Fatal("approved repository now identifies a different package", err)
	}
	writePluginFixture(t, filepath.Join(plugin.Dir(), "package.json"), "{}")
	submit()
	if commits != 1 || h.sheet.Transient || len(d.pluginViews) != 0 || len(*d.PluginPages.Data) != 0 || d.Notice != "插件已安装" {
		t.Fatal("replacement did not revoke the old page after approval", commits, d.Notice)
	}
}

func TestPluginReplacementSources(t *testing.T) {
	isolatedPluginEditor(t)
	writePluginFixture(t, plugin.ListPath(), `{"plugins":[{"spec":"github:sample/old"},{"spec":"@sample/npm@1"}]}`)
	writePluginFixture(t, filepath.Join(plugin.Dir(), "package.json"), `{"dependencies":{"@sample/page":"github:sample/old"}}`)
	git := &plugin.HereError{Name: "@sample/page", Spec: "github:sample/old"}
	npm := &plugin.HereError{Name: "@sample/npm", Spec: "@sample/npm@1"}
	for _, tc := range []struct {
		here          *plugin.HereError
		typed, source string
		same          bool
	}{
		{git, "alias@next", "npm:@sample/page@next", false},
		{git, "npm:@sample/page", "npm:@sample/page", false},
		{git, "git+https://demo@github.com/sample/other.git", "git+https://github.com/sample/other.git", false},
		{git, "github:sample/old#main", "github:sample/old#main", true},
		{npm, "npm:@sample/npm@2", "npm:@sample/npm@2", true},
		{npm, "github:sample/new", "github:sample/new", false},
	} {
		change, err := replacementFor(tc.typed, tc.here)
		if err != nil || change.source != tc.source || change.sameSource() != tc.same {
			t.Fatalf("%q: %+v %v", tc.typed, change, err)
		}
	}
}
