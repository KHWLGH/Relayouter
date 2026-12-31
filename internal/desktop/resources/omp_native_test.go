package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Use the temporary library revision but skip all real Agent discovery.
func ompFixture(t *testing.T) (*Library, *resourceDialog, *library.OmpPlugins) {
	t.Helper()
	d, h := editorFixture(t, &library.Library{})
	raw, err := libraryBytes()
	if err != nil {
		t.Fatal(err)
	}
	profiles := &library.OmpPlugins{Omps: []library.OmpHere{
		{ID: "omp", Name: "OMP", Dir: t.TempDir(), Plugins: []library.OmpPlugin{{ID: "@me/tools", Version: "1.3", About: "Language tools", Linked: true}}},
		{ID: "omp#work", Name: "Work", Dir: t.TempDir(), CLI: true, Plugins: []library.OmpPlugin{
			{ID: "@me/tools", Version: "2.0", On: true},
			{ID: "review@mk", Marketplace: true, On: true},
		}},
		{ID: "omp#lab", Name: "Lab", Dir: t.TempDir(), CLI: true, Err: "bad lock file", Plugins: []library.OmpPlugin{{ID: "unread"}}},
		{ID: "omp#empty", Name: "Empty", Dir: t.TempDir(), CLI: true},
	}}
	oldRead, oldSet, oldInstall, oldRemove := ompRead, ompSet, ompInstall, ompRemove
	t.Cleanup(func() { ompRead, ompSet, ompInstall, ompRemove = oldRead, oldSet, oldInstall, oldRemove })
	ompRead = func() *library.OmpPlugins { return profiles }
	ompSet = func(string, string, bool) (*library.OmpPlugins, error) { t.Fatal("unexpected set"); return nil, nil }
	ompInstall = func(string, string) (*library.OmpPlugins, error) { t.Fatal("unexpected install"); return nil, nil }
	ompRemove = func(string, string) (*library.OmpPlugins, error) { t.Fatal("unexpected remove"); return nil, nil }
	d.ContentWidth = 536
	d.Shelf.Data = &ResourceLibrary{dir: settings.Dir(), revision: sha256.Sum256(raw), omp: profiles,
		Menu: []widgets.Item{{ID: ompKind, Name: ompKind}}}
	d.OpenResourceKind(ompKind)
	return d, h, profiles
}

func ompScreen(d *Library) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.LibraryView(c, d.Shelf.Data) })
	}, 536, 730)
}

func TestOmpNativeLockRoundTrip(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	for _, env := range []string{"PI_CONFIG_DIR", "PI_CODING_AGENT_DIR", "OMP_PROFILE", "PI_PROFILE"} {
		t.Setenv(env, "")
	}
	root := filepath.Join(os.Getenv("USERPROFILE"), ".omp")
	plugins := filepath.Join(root, "plugins")
	lock := filepath.Join(plugins, "omp-plugins.lock.json")
	for path, content := range map[string]string{
		filepath.Join(root, "agent", "config.yml"):                            "{}",
		filepath.Join(plugins, "package.json"):                                `{"name":"omp-plugins","dependencies":{"local-probe":"1.0.0"}}`,
		filepath.Join(plugins, "node_modules", "local-probe", "package.json"): `{"name":"local-probe","version":"1.0.0","description":"Local fixture"}`,
		lock: `{"plugins":{"local-probe":{"enabled":false,"version":"1.0.0"}},"settings":{"local-probe":{"port":4321}}}`,
	} {
		if err := edit.WritePrivate(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	for _, enabled := range []bool{true, false} {
		lib := readCatalog(t)
		p := ompProfile(lib.omp, "omp")
		if p == nil || p.Dir != plugins || len(p.Plugins) != 1 || p.Plugins[0].ID != "local-probe" || p.Plugins[0].On == enabled {
			t.Fatal("incorrect detection or toggle in isolated profile")
		}
		d.Shelf.Data, d.ContentWidth = lib, 536
		d.OpenResourceKind(ompKind)
		action := widgets.SwitchText(!enabled)
		groupTestClick(t, ompScreen(d), action+" omp local-probe")
		h.submit(action)
		data, err := os.ReadFile(lock)
		var saved struct {
			Plugins  map[string]struct{ Enabled bool }
			Settings map[string]struct{ Port int }
		}
		if err != nil || json.Unmarshal(data, &saved) != nil || saved.Plugins["local-probe"].Enabled != enabled || saved.Settings["local-probe"].Port != 4321 {
			t.Fatal("lock file missed change or lost unrelated settings", err)
		}
	}
}

func TestOmpProfilesAndSearch(t *testing.T) {
	d, _, data := ompFixture(t)
	v := ompScreen(d)
	for _, key := range []string{"重新核对", "安装插件到 omp#work", "安装插件到 omp#empty", "启用 omp @me/tools", "停用 omp#work @me/tools", "卸载 omp#work review@mk"} {
		rect, ok := v.Find(key)
		if !ok || rect.X < 0 || rect.X+rect.W > 536 {
			t.Fatalf("%s missing or clipped: %v %v", key, rect, v.Texts())
		}
	}
	for _, key := range []string{"安装插件到 omp", "卸载 omp @me/tools", "安装插件到 omp#lab", "unread"} {
		if _, ok := v.Find(key); ok {
			t.Fatal("unexpected control", key)
		}
	}
	all := strings.Join(v.Texts(), " ")
	for _, s := range []string{"本地链接", "1.3", "插件市场", "bad lock file", "未找到 omp 命令", "暂无插件"} {
		if !strings.Contains(all, s) {
			t.Fatalf("missing %q in %s", s, all)
		}
	}
	groupTestClick(t, v, "OMP 配置档")
	groupTestClick(t, v, "选择OMP 配置档 omp#work")
	if _, ok := v.Find("启用 omp @me/tools"); ok || d.AgentFilter != "" {
		t.Fatal("wrong profile or assignment filter changed")
	}
	if err := v.Click("搜索 OMP 插件"); err != nil {
		t.Fatal(err)
	}
	v.Type("REVIEW")
	v.Frame()
	if !v.HasText("review@mk") || v.HasText("@me/tools") {
		t.Fatal(v.Texts())
	}
	groupTestClick(t, v, "清空资源搜索")
	if !v.HasText("@me/tools") {
		t.Fatal(v.Texts())
	}
	var b ompBrowser
	b.load(data, []string{"omp#work"})
	if item, visible := ompMenuItem(data, []string{"omp#work"}); !visible || item.Note != "1" {
		t.Fatal("menu count includes hidden or unreadable profiles", item)
	}
	if _, visible := ompMenuItem(data, []string{"omp", "omp#work", "omp#lab", "omp#empty"}); visible {
		t.Fatal("menu visible with all profiles hidden")
	}
	if got := b.filter("LANGUAGE"); len(got) != 2 || got[0].profile.ID != "omp" || got[1].plugin.ID != "@me/tools" {
		t.Fatal("description match lost profile", got)
	}
	if len(b.filter("review")) != 0 || len(b.filter("unread")) != 0 {
		t.Fatal("hidden or unreadable profile exposed")
	}
	d.Shelf.Data.omp = &library.OmpPlugins{}
	v.Frame()
	if _, ok := v.Find("安装插件到 omp#work"); ok {
		t.Fatal("orphaned control")
	}
}

func TestOmpToggleAndUninstall(t *testing.T) {
	d, h, data := ompFixture(t)
	v := ompScreen(d)
	groupTestClick(t, v, "启用 omp @me/tools")
	changed := 0
	ompSet = func(id, name string, on bool) (*library.OmpPlugins, error) {
		if id != "omp" || name != "@me/tools" || !on {
			t.Fatal("wrong toggle", id, name, on)
		}
		changed++
		data.Omps[0].Plugins[0].On = true
		return data, nil
	}
	if data.Omps[0].Plugins[0].On || h.sheet == nil || h.sheet.Submit != "启用" {
		t.Fatal("toggle before confirmation")
	}
	h.submit("启用")
	if changed != 1 || !strings.Contains(d.Notice, "已启用") {
		t.Fatal("toggle result", d.Notice)
	}
	groupTestClick(t, v, "停用 omp#work @me/tools")
	ompSet = func(id, name string, on bool) (*library.OmpPlugins, error) {
		if id != "omp#work" || name != "@me/tools" || on {
			t.Fatal("wrong profile for disabled plugin", id, name, on)
		}
		data.Omps[1].Plugins[0].On = false
		return data, nil
	}
	h.submit("停用")
	if !strings.Contains(d.Notice, "已停用") || !data.Omps[0].Plugins[0].On {
		t.Fatal("same-name plugin changed across profiles", d.Notice)
	}
	groupTestClick(t, v, "卸载 omp#work review@mk")
	preview := h.sheet
	text := strings.Join(editorView(preview).Texts(), " ")
	for _, want := range []string{"omp#work", data.Omps[1].Dir, "review@mk", "插件市场", "omp plugin uninstall"} {
		if !strings.Contains(text, want) {
			t.Fatal("missing uninstall preview", want, text)
		}
	}
	ompRemove = func(id, name string) (*library.OmpPlugins, error) {
		if id != "omp#work" || name != "review@mk" {
			t.Fatal("wrong target", id, name)
		}
		data.Omps[1].Plugins = data.Omps[1].Plugins[:1]
		return data, nil
	}
	h.submit("卸载")
	if !strings.Contains(d.Notice, "已卸载") {
		t.Fatal(d.Notice)
	}
	if _, err := preview.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("replayed uninstall", err)
	}
}

func TestOmpInstallPreviewAndBack(t *testing.T) {
	d, h, data := ompFixture(t)
	groupTestClick(t, ompScreen(d), "安装插件到 omp#empty")
	draft := h.sheet
	const source = "@scope/plugin@1.2.3[lsp,tools]"
	enterEditorText(t, editorView(draft), "插件来源", "  "+source+" ")
	h.submit("预览安装")
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	for _, s := range []string{source, data.Omps[3].Dir, "omp#empty", "omp plugin install"} {
		if !strings.Contains(text, s) {
			t.Fatal("preview missing", s)
		}
	}
	h.back(t)
	if draft != h.sheet {
		t.Fatal("lost draft")
	}
	h.submit("预览安装")
	data.Omps[0].Plugins[0].Version = "2.1"
	ompInstall = func(id, s string) (*library.OmpPlugins, error) {
		if id != "omp#empty" || s != source {
			t.Fatal("wrong target", id, s)
		}
		data.Omps[3].Plugins = []library.OmpPlugin{{ID: "@scope/plugin", Version: "1.2.3", On: true}}
		return data, nil
	}
	h.submit("安装")
	if !strings.Contains(d.Notice, "已安装") {
		t.Fatal(d.Notice)
	}
}

func TestOmpCheckBeforeChange(t *testing.T) {
	d, _, data := ompFixture(t)
	p := data.Omps[1]
	lib := d.Shelf.Data
	for _, a := range []ompChange{{profile: p, source: "pkg"}, {profile: p, plugin: p.Plugins[0]}, {profile: p, plugin: p.Plugins[0], remove: true}} {
		preview := d.ompPreview(lib, a)
		for _, mutate := range []func(*library.OmpHere){
			func(q *library.OmpHere) { q.Dir = t.TempDir() },
			func(q *library.OmpHere) { q.ID = "omp#new" },
			func(q *library.OmpHere) { q.CLI = false },
			func(q *library.OmpHere) { q.Err = "unreadable" },
			func(q *library.OmpHere) { q.Plugins = nil },
			func(q *library.OmpHere) { q.Plugins[0].On = false },
			func(q *library.OmpHere) { q.Plugins[0].Version = "3.0" },
			func(q *library.OmpHere) { q.Plugins[0].Linked = true },
		} {
			q := p
			q.Plugins = slices.Clone(p.Plugins)
			mutate(&q)
			data.Omps[1] = q
			if _, err := preview.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
				t.Fatal("accepted stale preview", q, err)
			}
		}
		data.Omps[1] = p
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := preview.Apply(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal("cancellation", err)
		}
	}
	preview := d.ompPreview(lib, ompChange{profile: p, source: "example"})
	writeCatalog(t, &library.Library{MCPHub: true})
	if _, err := preview.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted new library", err)
	}
}

func TestOmpUnavailableAndFailedOperations(t *testing.T) {
	d, _, data := ompFixture(t)
	lib := d.Shelf.Data
	for _, a := range []ompChange{
		{profile: data.Omps[0], source: "example"},
		{profile: data.Omps[0], plugin: data.Omps[0].Plugins[0], remove: true},
		{profile: data.Omps[2], source: "example"},
		{profile: data.Omps[2], plugin: data.Omps[2].Plugins[0]},
	} {
		if _, err := d.ompPreview(lib, a).Apply(t.Context()); err == nil {
			t.Fatal("accepted unavailable operation", a)
		}
	}
	for _, opErr := range []error{nil, errors.New("private CLI output")} {
		ompRemove = func(string, string) (*library.OmpPlugins, error) { return data, opErr }
		p := data.Omps[1]
		preview := d.ompPreview(lib, ompChange{profile: p, plugin: p.Plugins[0], remove: true})
		msg, err := preview.Apply(t.Context())
		want := "未确认"
		if opErr != nil {
			want = "失败"
		}
		if err != nil || !strings.Contains(msg, want) || strings.Contains(msg, "private") || preview.Transient {
			t.Fatal("unconfirmed operation", msg, err)
		}
		if _, err := preview.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatal("replayed failed operation")
		}
	}
}

func TestOmpVerifyResult(t *testing.T) {
	_, _, data := ompFixture(t)
	p := data.Omps[1]
	for _, source := range []string{"@me/tools@2.0[lsp]", "review@mk"} {
		a := ompChange{profile: p, source: source}
		if !a.confirmed(data) {
			t.Fatal("reinstall not recognized", source)
		}
	}
	a := ompChange{profile: p, source: "https://example.invalid/repo.git"}
	if a.confirmed(nil) || a.confirmed(data) {
		t.Fatal("unchanged catalog confirmed as installation")
	}
	data.Omps[1].Plugins = append(data.Omps[1].Plugins, library.OmpPlugin{ID: "other-name"})
	if !a.confirmed(data) {
		t.Fatal("Git package name need not match the repository")
	}
	data.Omps[1].Err = "unreadable"
	if a.confirmed(data) {
		t.Fatal("unreadable profile confirmed after installation")
	}
}

func TestOmpSources(t *testing.T) {
	for _, s := range []string{"@me/tools@1.2.3", "tool@1.2[lsp]", "review@market", "https://git.example.invalid/owner/repo.git", "git@github.com:owner/tool.git"} {
		if !validOmpSource(s) {
			t.Errorf("rejected %q", s)
		}
	}
	for _, s := range []string{"", "-g", "a b", "x;cmd", "a|b", "x\ncmd", "x[;]", "pkg[broken", "[foo]", "x[]", "x]", "https://git.example.invalid/repo?token=abc", "https://me:pass@example.invalid/repo.git"} {
		if validOmpSource(s) {
			t.Errorf("accepted %q", s)
		}
	}
}
