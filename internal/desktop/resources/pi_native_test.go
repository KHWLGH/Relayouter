package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func piFixture(t *testing.T, pis ...library.PiHere) (*Library, *resourceDialog, *ResourceLibrary) {
	t.Helper()
	isolateResources(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	widgets.LoadDesign()
	read, search, install, remove := piRead, piSearch, piInstall, piRemove
	copyPi, setExt, setPkg := piCopy, piSetExtension, piSetPackage
	t.Cleanup(func() {
		piRead, piSearch, piInstall, piRemove = read, search, install, remove
		piCopy, piSetExtension, piSetPackage = copyPi, setExt, setPkg
	})
	piRead = func() *library.PiExtensions { return &library.PiExtensions{Pis: pis} }
	// Any unexpected network, CLI or file-copy operation must fail the test.
	piSearch, piInstall, piRemove, piCopy, piSetExtension, piSetPackage = nil, nil, nil, nil, nil, nil
	h := &resourceDialog{t: t}
	writeCatalog(t, &library.Library{Projects: []*library.Project{{Dir: t.TempDir(), MainOnly: true}}})
	return &Library{Runtime: &core.Runtime{}, Host: h}, h, readCatalog(t)
}

func piPanel(t *testing.T, h *resourceDialog, clicks ...string) *ui.Tester {
	t.Helper()
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c.Key(h.sheet.Title)).Fill().Children(func() { h.sheet.Body(c) })
	}, 254, 820)
	view.Frame()
	for _, label := range clicks {
		if err := view.Click(label); err != nil {
			t.Fatal(err, view.Texts())
		}
		view.Frame()
	}
	return view
}

func TestPiNativeInstall(t *testing.T) {
	pis := []library.PiHere{
		{ID: "pi", Packages: []library.PiPackage{{Source: "npm:demo@1", ID: "npm:demo"}}},
		{ID: "pi@wsl:Sleep", Asleep: true}, {ID: "pi@wsl:Bad", Err: "secret"},
		{ID: "pi@wsl:Dev", WSL: "Dev", Dir: "secret"},
	}
	d, h, lib := piFixture(t, pis...)
	searches := 0
	piSearch = func(q string) ([]library.PiMarketPackage, error) {
		searches++
		if q != "demo" {
			t.Fatal("submitted something other than the public search term")
		}
		return []library.PiMarketPackage{
			{Name: "demo", Source: "npm:demo", Downloads: 512},
			{Name: "secret", Source: "https://secret@host/repo"},
		}, errors.New("secret")
	}
	var installed string
	piInstall = func(pi, source string) (*library.PiInstalled, error) {
		installed = pi + " " + source
		return &library.PiInstalled{Pending: true}, nil
	}
	d.installPi(lib)
	enterEditorText(t, piPanel(t, h), "npm 市场关键词", "https://secret@host/repo")
	if _, err := h.sheet.Apply(t.Context()); err == nil || searches != 0 || strings.Contains(err.Error(), "secret") {
		t.Fatal("sent private source to npm", err)
	}
	d.installPi(lib)
	enterEditorText(t, piPanel(t, h), "npm 市场关键词", "demo")
	h.submit("搜索")
	if v := piPanel(t, h); v.HasText("secret") || !v.HasText("已有结果") {
		t.Fatal(v.Texts())
	}
	if v := piPanel(t, h, "demo"); !v.HasText("已配置此包") || !v.HasText("未运行") || v.HasText("secret") {
		t.Fatal(v.Texts())
	}
	if v := piPanel(t, h, "pi@wsl:Dev"); installed != "" || !v.HasText("npm:demo") || !v.HasText("pi@wsl:Dev") {
		t.Fatal("missing target confirmation", v.Texts())
	}
	pis[3].Asleep = true
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || installed != "" {
		t.Fatal("accepted unavailable target", err)
	}
	pis[3].Asleep = false
	h.submit("安装")
	if installed != "pi@wsl:Dev npm:demo" || !strings.Contains(d.Notice, "下次") || h.sheet != nil {
		t.Fatal(installed, d.Notice)
	}
	for input, want := range map[string]string{
		"@demo/tools@^2.0":                           "npm:@demo/tools@^2.0",
		"git:team/tools@v2":                          "git:github.com/team/tools@v2",
		"https://github.com/team/tools/tree/release": "https://github.com/team/tools@release",
	} {
		d.installPi(lib)
		v := piPanel(t, h, "直接安装")
		enterEditorText(t, v, "npm 包或 Git 仓库", input)
		h.submit("下一步")
		piPanel(t, h, "pi")
		h.submit("安装")
		if installed != "pi "+want || searches != 1 {
			t.Fatal(input, installed)
		}
	}
	for _, s := range []string{"npm:-flag", "../local", "https://secret@example.org/u/repo", "ssh://git:secret@host/team/r", "git:host/owner/repo?token=secret", "npm:bad\nname"} {
		if piDirect(s) != nil {
			t.Fatal("accepted invalid source", s)
		}
	}
}

func TestPiNativeRows(t *testing.T) {
	pis := []library.PiHere{
		{ID: "pi", Extensions: []library.PiExt{{ID: "secret/tool.ts", Path: "secret", Name: "tool.ts", Listed: true, On: true}},
			Packages: []library.PiPackage{
				{Source: "npm:demo@1", Kind: "npm", Name: "demo", Installed: true},
				{Source: "git:github.com/team/filtered", Name: "filtered", Kind: "git", Filtered: true, On: true},
				{Source: "https://secret@example.org/u/hidden?token=secret", Kind: "git", Name: "hidden?token=secret"},
			}},
		{ID: "pi@wsl:Dev", WSL: "Dev"},
	}
	d, h, lib := piFixture(t, pis...)
	show := func() {
		h.sheet = &core.Sheet{Title: "列表", Body: func(c *ui.Context) {
			pi := pis[0]
			d.nativePiRow(c, lib, pi, &pi.Extensions[0], nil)
			for i := range pi.Packages {
				d.nativePiRow(c, lib, pi, nil, &pi.Packages[i])
			}
		}}
	}
	var calls int
	piSetExtension = func(id, ext string, on bool) (*library.PiExtensions, error) {
		if id != "pi" || ext != "secret/tool.ts" || on {
			t.Fatal("unexpected extension switch")
		}
		calls++
		return nil, nil
	}
	piSetPackage = func(id, pkg string, on bool) (*library.PiExtensions, error) {
		if id != "pi" || pkg != "npm:demo@1" || !on {
			t.Fatal("unexpected package switch")
		}
		calls++
		return nil, nil
	}
	show()
	if v := piPanel(t, h); !v.HasText("npm") || !v.HasText("Git") || !v.HasText("独立扩展") || v.HasText("secret") {
		t.Fatal(v.Texts())
	}
	if v := piPanel(t, h, "tool.ts", "停用扩展"); calls != 0 || v.HasText("secret") {
		t.Fatal(v.Texts())
	}
	h.submit("停用扩展")
	show()
	piPanel(t, h, "demo@1", "启用整个包")
	pis[0].Packages[0].Filtered = true
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || calls != 1 {
		t.Fatal("accepted changed package filters", err)
	}
	pis[0].Packages[0].Filtered = false
	h.submit("启用整个包")
	if calls != 2 {
		t.Fatal("did not dispatch switches")
	}
	piCopy = func(from, to, ext, pkg string) (*library.PiCopied, error) {
		if from != "pi" || to != "pi@wsl:Dev" || !(ext == "secret/tool.ts" && pkg == "" || ext == "" && pkg == "git:github.com/team/filtered") {
			t.Fatal("wrong copy parameters")
		}
		calls++
		return &library.PiCopied{Install: "secret"}, nil
	}
	for _, name := range []string{"tool.ts", "filtered"} {
		show()
		if v := piPanel(t, h, name); v.HasText("停用整个包") {
			t.Fatal("offered to overwrite package filters")
		}
		if name == "tool.ts" {
			pis[1].Extensions = []library.PiExt{{ID: "extensions/tool.ts", Name: "tool.ts"}}
			if v := piPanel(t, h, "复制到其他实例"); !v.HasText("已存在同名扩展") || !v.HasText("暂无可用") {
				t.Fatal("offered to overwrite extension", v.Texts())
			}
			pis[1].Extensions = nil
			show()
			piPanel(t, h, name)
		}
		piPanel(t, h, "复制到其他实例", "pi@wsl:Dev")
		pis[1].Dir = "changed"
		if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatal("accepted a different destination", err)
		}
		pis[1].Dir = ""
		h.submit("复制")
		if strings.Contains(d.Notice, "secret") || name == "tool.ts" && !strings.Contains(d.Notice, "npm install") {
			t.Fatal(d.Notice)
		}
	}
	if calls != 4 {
		t.Fatal("unexpected copy count", calls)
	}
	show()
	piPanel(t, h, "demo@1", "卸载原生包")
	piRemove = func(id, pkg string) (*library.PiInstalled, error) {
		if id != "pi" || pkg != "npm:demo@1" {
			t.Fatal("wrong removal")
		}
		return nil, errors.New("secret")
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("raw CLI error", err)
	}
	piRemove = func(string, string) (*library.PiInstalled, error) { return &library.PiInstalled{Pending: true}, nil }
	h.submit("卸载")
	if !strings.Contains(d.Notice, "下次") {
		t.Fatal(d.Notice)
	}
	pis[0].Packages = append(pis[0].Packages, library.PiPackage{Source: "npm:demo@2", Kind: "npm"})
	show()
	if v := piPanel(t, h, "demo@1"); !v.HasText("来源重复") || v.HasText("卸载") {
		t.Fatal("offered removal across pins", v.Texts())
	}
}

func TestPiNativeAssignment(t *testing.T) {
	const source = "git:github.com/team/demo@v2"
	pi := library.PiHere{ID: "pi", Packages: []library.PiPackage{{Source: source, Kind: "git", Name: "demo"}}}
	d, h, lib := piFixture(t, pi)
	show := func() {
		h.sheet = &core.Sheet{Title: "列表", Body: func(c *ui.Context) {
			d.nativePiRow(c, lib, pi, nil, &pi.Packages[0])
		}}
	}
	show()
	if v := piPanel(t, h, "demo", "在项目中启用"); !v.HasText(source) || !v.HasText(lib.projects[0].Dir) {
		t.Fatal(v.Texts())
	}
	h.submit("添加并启用")
	lib = readCatalog(t)
	show()
	piPanel(t, h, "demo", "管理分配 · 已启用", "暂停")
	h.submit("暂停")
	lib = readCatalog(t)
	show()
	piPanel(t, h, "demo", "管理分配 · 已暂停", "重新启用")
	h.submit("重新启用")
	lib = readCatalog(t)
	if lib.projects[0].Pi[source] != "on" {
		t.Fatal("lost pinned git source")
	}
	d.projectPi(lib, lib.projects[0])
	enterEditorText(t, piPanel(t, h, "添加来源"), "npm 包或 Git 仓库", "https://github.com/team/demo.git")
	h.submit("下一步")
	if v := piPanel(t, h); !v.HasText(source) || !v.HasText("撤下") || h.sheet.Apply != nil {
		t.Fatal("offered to duplicate the Git identity", v.Texts())
	}
}

func TestPiNativeProject(t *testing.T) {
	d, h, lib := piFixture(t)
	dir := lib.projects[0].Dir
	file := filepath.Join(dir, ".pi", "settings.json")
	const original = `{"theme":"dark","packages":[{"source":"npm:mine","extra":42},{"source":"npm:picked","skills":["one"]},"https://secret@host/team/private"]}`
	put := func(data string) {
		t.Helper()
		if err := edit.WritePrivate(file, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	put(original)
	open := func() {
		lib = readCatalog(t)
		d.projectPi(lib, lib.projects[0])
	}
	open()
	if v := piPanel(t, h); v.HasText("secret") || !v.HasText("项目自有") {
		t.Fatal(v.Texts())
	}
	if v := piPanel(t, h, "npm:picked"); v.HasText("接管") || !v.HasText("pi config") {
		t.Fatal(v.Texts())
	}
	open()
	piPanel(t, h, "npm:mine", "接管")
	put(original + " ")
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("adopted a changed project file", err)
	}
	put(original)
	h.submit("接管")
	if data, err := os.ReadFile(file); err != nil || string(data) != original {
		t.Fatal("adoption rewrote the project", err)
	}
	for _, step := range []struct{ verb, state string }{{"暂停", "off"}, {"重新启用", "on"}, {"撤下", ""}} {
		open()
		piPanel(t, h, "npm:mine", step.verb)
		h.submit(step.verb)
		if readCatalog(t).projects[0].Pi["npm:mine"] != step.state {
			t.Fatal(step.verb, "incorrect catalog state")
		}
	}
	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(strings.Join(strings.Fields(string(data)), ""), `"extra":42`) || !strings.Contains(string(data), "npm:picked") {
		t.Fatal("lost project-owned settings", err)
	}
	open()
	enterEditorText(t, piPanel(t, h, "添加来源"), "npm 包或 Git 仓库", "npm:@demo/test@1")
	h.submit("下一步")
	h.submit("添加并启用")
	open()
	if lib.projects[0].Pi["npm:@demo/test@1"] != "on" {
		t.Fatal("missing added source")
	}
	piPanel(t, h, "npm:@demo/test@1", "撤下")
	h.submit("撤下")
	if data, err := os.ReadFile(file); err != nil || strings.Contains(string(data), "@demo/test") {
		t.Fatal("withdrawal kept managed package", err)
	}
	open()
	enterEditorText(t, piPanel(t, h, "添加来源"), "npm 包或 Git 仓库", "git:team/demo")
	h.submit("下一步")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	writeCatalog(t, &library.Library{})
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale catalog", err)
	}
}
