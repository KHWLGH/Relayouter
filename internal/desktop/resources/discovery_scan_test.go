package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
)

func TestDiscoveryContentCheck(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	root := appdir.ClaudeDir()
	project := t.TempDir()
	catalog.Projects = []*library.Project{{Dir: project}}
	writeCatalog(t, catalog)
	shared := filepath.Join(root, ".agents", "skills", "local-demo")
	writeFixtureSkill(t, shared, "local-demo", checkFixture)
	writeFixtureSkill(t, filepath.Join(project, ".claude", "skills", "project-demo"), "project-demo", checkFixture)
	plugin := t.TempDir()
	write := func(file, value string) {
		t.Helper()
		if err := edit.WritePrivate(file, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	record := filepath.Join(root, "plugins", "installed_plugins.json")
	write(record, fmt.Sprintf(`{"plugins":{"tools@demo":[{"scope":"user","installPath":%q}]}}`, plugin))
	write(filepath.Join(plugin, ".claude-plugin", "plugin.json"), `{"name":"tools"}`)
	write(filepath.Join(plugin, "commands", "setup.md"), checkFixture)
	mcp := filepath.Join(root, ".claude.json")
	write(mcp, `{"mcpServers":{"local-mcp":{"type":"http","url":"http://example.invalid/mcp?key=private-fixture"}}}`)
	command := filepath.Join(root, "commands", "local-cmd.md")
	write(command, checkFixture)
	d.Discover()
	h.submit("开始扫描")
	selection := h.sheet
	// Only another explicit discovery may adopt this unrelated directory.
	writeFixtureSkill(t, library.SkillPath("manual"), "manual", "pending")
	v := groupTestView(selection)
	groupTestClick(t, v, "内容检查")
	summary := h.sheet
	for _, name := range []string{"local-demo", "project-demo", "tools@demo", "local-mcp", "local-cmd"} {
		v := groupTestView(summary)
		if !v.HasText(name) || strings.Contains(strings.Join(v.Texts(), " "), "private-fixture") {
			t.Fatal("missing or unsafe discovery result", name, v.Texts())
		}
		groupTestClick(t, v, name)
		detail := strings.Join(groupTestView(h.sheet).Texts(), " ")
		if name != "local-mcp" && !strings.Contains(detail, "下载并运行程序") || strings.Contains(detail, "private-fixture") || strings.Contains(detail, root) {
			t.Fatal("unexpected findings", name, detail)
		}
		h.back(t)
	}
	h.back(t)
	if h.sheet != selection {
		t.Fatal("lost discovery selection")
	}
	if saved, err := storedLibrary(); err != nil || len(saved.Skills) != len(catalog.Skills) {
		t.Fatal("content check changed skill ownership", err)
	}
	groupTestClick(t, groupTestView(selection), "内容检查 技能  local-demo 新发现  共享目录")
	if !groupTestView(h.sheet).HasText("下载并运行程序") {
		t.Fatal("missing single check in discovery")
	}
	h.back(t)
	view, err := library.Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := library.ProbeCommands()
	if err != nil {
		t.Fatal(err)
	}
	items := append(newDiscovery(view, probe).items, nativeDiscoveries(library.ReadNative(), "")...)
	lib := readCatalog(t)
	write(mcp, `{"mcpServers":{"local-mcp":{"type":"http","url":"https://changed.invalid/mcp"}}}`)
	write(command, "changed")
	write(record, fmt.Sprintf(`{"plugins":{"tools@demo":[{"scope":"user","installPath":%q}]}}`, t.TempDir()))
	for _, kind := range []string{"mcp", "command", "native"} {
		i := slices.IndexFunc(items, func(item discoveryItem) bool { return item.kind == kind })
		if i < 0 || verifyFound(t.Context(), lib, items[i:i+1]) == nil {
			t.Fatal("accepted changed source", kind)
		}
	}
}

func TestDiscoveryRechecksSkillFilesBeforeMixedImport(t *testing.T) {
	d, h, _ := skillManagerFixture(t)
	root := appdir.ClaudeDir()
	dir := filepath.Join(root, ".agents", "skills", "sample")
	writeFixtureSkill(t, dir, "sample", "original")
	file := filepath.Join(dir, "scripts", "setup.txt")
	if err := edit.WritePrivate(file, []byte("before")); err != nil {
		t.Fatal(err)
	}
	if err := edit.WritePrivate(filepath.Join(root, "commands", "local-cmd.md"), []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	d.Discover()
	h.submit("开始扫描")
	groupTestClick(t, groupTestView(h.sheet), "全选无提示项")
	h.sheet.SubmitLocal()
	v := groupTestView(h.sheet)
	if !v.HasText("local-cmd") || !v.HasText("sample") {
		t.Fatal("missing mixed selection", v.Texts())
	}
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted changed non-manifest skill file")
	}
	saved, err := storedLibrary()
	if err != nil || len(saved.Commands) != 0 || len(saved.Skills) != 4 {
		t.Fatal("mixed import started before verification", err)
	}
}

func TestDiscoveryHookMergeAndSkip(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	catalog.Hooks = []*library.Hook{{Name: "finish", Event: "turn-end", Command: "say private-fixture"}}
	writeCatalog(t, catalog)
	if err := edit.WritePrivate(filepath.Join(appdir.ClaudeDir(), "claude.exe"), []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(appdir.ClaudeDir(), "settings.json")
	const hooks = `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say private-fixture"}]},{"hooks":[{"type":"prompt","prompt":"private-fixture"}]}]}}`
	if err := edit.WritePrivate(file, []byte(hooks)); err != nil {
		t.Fatal(err)
	}
	d.Discover()
	h.submit("开始扫描")
	v := groupTestView(h.sheet)
	if !v.HasText("沿用已有 Hook，补分配") || !v.HasText("仅支持命令类型") || v.HasText("private-fixture") {
		t.Fatal("missing merge or skip reason", v.Texts())
	}
	groupTestClick(t, v, "全选无提示项")
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("bulk selection included skipped hooks or merges")
	}
	for _, label := range v.Texts() {
		if strings.HasPrefix(label, "选择 Hooks  Stop") {
			groupTestClick(t, v, label)
			break
		}
	}
	h.sheet.SubmitLocal()
	if !groupTestView(h.sheet).HasText("finish") {
		t.Fatal("missing merge target in preview")
	}
	h.submit("确认导入")
	saved, err := storedLibrary()
	if err != nil || len(saved.Hooks) != 1 || !slices.Contains(saved.Hooks[0].Agents, "claude") || !groupTestView(h.sheet).HasText("补分配") {
		t.Fatal("hook was not merged", err, groupTestView(h.sheet).Texts())
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != hooks {
		t.Fatal("merge changed original hooks", err)
	}
}
