package tray

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Use Magpie's real Codex reader, catalog, wiring and TOML writer. Guard the
// resolved path before allowing a UI event to change any Agent configuration.
func TestSwitchInTray(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	path := filepath.Join(root, "config.toml")
	if err := os.WriteFile(path, []byte("model = \"original\"\n# preserve\n"), 0600); err != nil {
		t.Fatal(err)
	}
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	live, err := agent.Find("codex")
	if err != nil || !strings.EqualFold(live.Path, path) {
		t.Fatal("expected isolated Codex", err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Test Provider", Chat: "http://127.0.0.1:1/v1", Key: "sample", Models: []string{"first", "second"}}); err != nil {
		t.Fatal(err)
	}
	read := func() *connections.AgentCatalog {
		t.Helper()
		cat, err := connections.ReadAgents(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := cat.Agents["codex"]; !ok {
			t.Fatal("isolated Codex was not detected")
		}
		return cat
	}
	catalog := read()
	start := catalog.Agents["codex"]
	widgets.LoadDesign()
	var s Switcher
	var writes int
	blocked := ""
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		s.Navigate(c)
		ui.Column(c).FillWidth().Children(func() {
			manage := func() { t.Error("restored main window") }
			if !s.Open() {
				s.Home(c, catalog, manage)
				return
			}
			s.View(c, catalog, blocked, func(a connections.AgentInfo, f widgets.Item, v agent.Option) {
				if a.ID != "codex" || v.Ref != "relay/second" || f.ID != "model" {
					t.Fatal("unexpected assignment", a.ID, f.ID, v.Ref)
				}
				if err := a.SaveChoice(f, v.Value); err != nil {
					t.Fatal(err)
				}
				writes++
			}, manage)
		})
	}, 358, 488)
	if err := tt.Click("切换模型 codex"); err != nil {
		t.Fatal(err)
	}
	tt.TypeKey(0, ui.KeyR, "relay/")
	tt.Frame()
	if len(s.visible) != 2 {
		t.Fatalf("expected two matches, got %d", len(s.visible))
	}
	tt.Key(0, ui.KeyDown)
	blocked = "正在保存"
	tt.Key(0, ui.KeyEnter)
	if writes != 0 {
		t.Fatal("busy selection was written")
	}
	blocked = ""
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if writes != 1 {
		t.Fatal("keyboard selection not applied exactly once", writes)
	}
	catalog = read()
	if got := catalog.Agents["codex"]; !got.Connected || got.Primary().Note != "relay/second" {
		t.Fatal("model did not survive re-read", got.Primary().Note)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "# preserve") {
		t.Fatal("unrelated TOML lost", err)
	}
	if err := start.SaveChoice(start.Primary(), "relay/first"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted superseded model", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if s.Open() {
		t.Fatal("Escape left the picker open")
	}
	current := catalog.Agents["codex"]
	effort, ok := current.QuickField("effort")
	if !ok {
		t.Fatal("Codex effort control missing")
	}
	if err := current.SaveChoice(effort, "high"); err != nil {
		t.Fatal(err)
	}
	got := read().Agents["codex"]
	if level, ok := got.QuickField("effort"); !ok || level.Note != "high" || got.Primary().Note != "relay/second" {
		t.Fatalf("effort change lost the model or level: %q %q", got.Primary().Note, level.Note)
	}
	if err := current.SaveChoice(current.Primary(), "relay/first"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale picker overwrote a changed effort", err)
	}
	if err := provider.SetHiddenModels("codex", []string{"relay/first"}); err != nil {
		t.Fatal(err)
	}
	catalog = read()
	s.Select("codex", "model")
	tt.Frame()
	tt.TypeKey(0, ui.KeyR, "relay/")
	tt.Frame()
	opts := catalog.Agents["codex"].Options["model"]
	if len(s.visible) != 1 || opts[s.visible[0]].Ref != "relay/second" {
		t.Fatal("the tray still offered a model hidden for Codex")
	}
	if err := got.SaveChoice(got.Primary(), "relay/first"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("a previously open tray could assign a hidden model", err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.AgentsHidden = []string{"codex"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	catalog = read()
	s.Select("codex", "model")
	tt.Frame()
	if s.AgentID() != "" || !tt.HasText("选择 Agent") {
		t.Fatal("hidden Agent kept its old tray model picker")
	}
}

func TestRefreshDuringSelection(t *testing.T) {
	widgets.LoadDesign()
	list := func(names ...string) *connections.AgentCatalog {
		a := connections.AgentInfo{ID: "cli", Name: "CLI", Fields: []widgets.Item{{ID: "model", Name: "主模型", Note: "base"}}, Options: map[string][]agent.Option{}}
		for _, name := range names {
			a.Options["model"] = append(a.Options["model"], agent.Option{Value: name})
		}
		return &connections.AgentCatalog{Quick: []string{a.ID}, Agents: map[string]connections.AgentInfo{a.ID: a}}
	}
	catalog := list("base", "alt-a", "alt-b")
	var s Switcher
	s.Select("cli", "model")
	var pick string
	tt := ui.NewTester(func(c *ui.Context) {
		s.Navigate(c)
		ui.Column(c).FillWidth().Children(func() {
			s.View(c, catalog, "", func(_ connections.AgentInfo, _ widgets.Item, o agent.Option) {
				pick = o.Value
			}, func() { t.Error("opened main window") })
		})
	}, 358, 488)
	tt.TypeKey(0, ui.KeyA, "alt-")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	catalog = list("alt-b", "base", "alt-a")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if pick != "alt-b" {
		t.Fatalf("refresh moved the keyboard selection to %q", pick)
	}
	s.Select("other", "effort")
	s.Result("cli", "model", "saved", true)
	if s.AgentID() != "other" {
		t.Fatal("late save dismissed a different picker")
	}
}

func TestTrayEffortUsesAgentCaption(t *testing.T) {
	for _, id := range []string{"effort", "reasoning_effort"} {
		field := widgets.Item{ID: id, Note: "high"}
		a := connections.AgentInfo{
			Options: map[string][]agent.Option{id: {{Value: "high", Label: "High"}}},
			Choices: map[string][]widgets.NamedValue{id: {{Value: "high", Name: "高"}}},
		}
		if got := current(a, field); got != "高" {
			t.Fatal(id, got)
		}
	}
}
