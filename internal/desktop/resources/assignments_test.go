package resources

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// A click changes one pairing. A second agent added to the library after the
// page was read must survive both the first click and its reversal.
func TestQuickAssignment(t *testing.T) {
	testenv.IsolateMagpie(t)
	root := t.TempDir()
	for _, name := range []string{"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA", "PATH"} {
		t.Setenv(name, root)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(root, ".codex"))
	if appdir.CodexHome() != filepath.Join(root, ".codex") || appdir.ClaudeDir() != filepath.Join(root, ".claude") {
		t.Fatal("expected isolated agent directories")
	}
	for _, name := range []string{"codex.exe", "claude.exe", ".codex/config.toml", ".claude/settings.json"} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const name = "relay-sample"
	if err := libraryResult(library.CreateSkill(name, "Local test", []string{"claude"})); err != nil {
		t.Fatal(err)
	}
	server := library.Server{Name: name, Transport: "stdio", Command: "example", Agents: []string{"claude"}}
	if err := libraryResult(library.SaveServer("", server)); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"技能", "MCP 服务"} {
		for _, on := range []bool{true, false} {
			if err := setAssignment(kind, name, "codex", on); err != nil {
				t.Fatal(kind, err)
			}
			lib, err := ReadLibrary(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(lib.Categories[kind]) != 1 {
				t.Fatal("missing saved resource", kind)
			}
			agents := lib.Categories[kind][0].Agents
			if !slices.Contains(agents, "claude") || slices.Contains(agents, "codex") != on {
				t.Fatalf("%s toggle %v: %v", kind, on, agents)
			}
		}
	}

	catalog, err := ReadLibrary(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	skill := catalog.Categories["技能"][0]
	serverRow := catalog.Categories["MCP 服务"][0]
	if err := catalog.remove("MCP 服务", serverRow); err != nil {
		t.Fatal(err)
	}
	if err := catalog.remove("技能", skill); err == nil {
		t.Fatal("accepted old catalog")
	}
	catalog, err = ReadLibrary(t.Context())
	if err != nil || len(catalog.Categories["MCP 服务"]) != 0 || len(catalog.Categories["技能"]) != 1 {
		t.Fatal("removed wrong resource", err)
	}
	if err := catalog.remove("技能", skill); err != nil {
		t.Fatal(err)
	}
	catalog, err = ReadLibrary(t.Context())
	if err != nil || len(catalog.Categories["技能"]) != 0 {
		t.Fatal("skill remained", err)
	}
}

func TestSharedAssignmentTargets(t *testing.T) {
	widgets.LoadDesign()
	agents := []widgets.Item{{ID: "codex", Name: "Codex"}, {ID: "claude", Name: "Claude Code"}}
	lib := &ResourceLibrary{Agents: agents, Targets: map[string][]widgets.Item{"技能": agents}, shared: map[string]map[string][]string{
		"技能": {"codex": {"claude"}, "claude": {"codex"}},
	}}
	options := lib.resourceAssignments("技能", []string{"claude"}, false)
	form := &core.Sheet{Body: func(c *ui.Context) { pickAgents(c, options) }}
	v := editorView(form)
	if len(chosenAgents(options)) != 2 {
		t.Fatal("legacy single assignment not expanded")
	}
	groupTestClick(t, v, "选择 codex")
	if len(chosenAgents(options)) != 0 {
		t.Fatal("one shared grant would survive removal")
	}
	groupTestClick(t, v, "选择 claude")
	if len(chosenAgents(options)) != 2 {
		t.Fatal("a shared reader was missing")
	}
	options = lib.resourceAssignments("技能", nil, true)
	groupTestClick(t, v, "选择 claude")
	if !slices.Equal(chosenAgents(options), []string{"claude"}) {
		t.Fatal("different project directories linked")
	}
}
