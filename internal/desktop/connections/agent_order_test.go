package connections

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentOrderDrag(t *testing.T) {
	testenv.IsolateMagpie(t)
	widgets.LoadDesign()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.AgentOrder = []string{"codex", "offline", "claude"}
		s.AgentsHidden = []string{"remote", "claude"}
		s.AgentsShown = []string{"codex", "other"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	read := func() *agentOrder {
		s := settings.Ref()
		cat := &AgentCatalog{
			detected: []string{"claude", "codex", "pi"}, order: s.AgentOrder, hidden: s.AgentsHidden, shown: s.AgentsShown,
			Agents: map[string]AgentInfo{},
		}
		for _, id := range cat.detected {
			cat.Agents[id] = AgentInfo{ID: id, Name: id, Hidden: slices.Contains(cat.hidden, id), Options: map[string][]agent.Option{"model": {{Value: "demo"}}}}
		}
		return newAgentOrder(cat)
	}
	edit, stale := read(), read()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { edit.view(c) })
	}, 458, 420)
	if !slices.Equal(edit.ids, []string{"codex", "claude", "pi"}) || !tt.HasText("已隐藏") {
		t.Fatal("hidden row did not keep its place")
	}
	from, ok := tt.Find("拖动排序 pi")
	to, found := tt.Find("拖动排序 codex")
	if !ok || !found {
		t.Fatal("missing drag handles")
	}
	tt.Press(from.X+8, from.Y+from.H/2)
	tt.Move(from.X+8, from.Y)
	tt.Move(to.X+8, to.Y+2)
	tt.Release(to.X+8, to.Y+2)
	tt.Frame()
	if !slices.Equal(edit.ids, []string{"pi", "codex", "claude"}) {
		t.Fatalf("drag did not change order: %v", edit.ids)
	}
	for _, action := range []string{"显示 Agent claude", "隐藏 Agent codex"} {
		if err := tt.Click(action); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := edit.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := settings.Ref()
	if !slices.Equal(got.AgentOrder, []string{"pi", "offline", "codex", "claude"}) ||
		!slices.Equal(got.AgentsHidden, []string{"remote", "codex"}) || !slices.Equal(got.AgentsShown, []string{"other", "claude"}) {
		t.Fatal("lost order or settings outside this edit", got.AgentOrder, got.AgentsHidden, got.AgentsShown)
	}
	if _, err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale editor accepted", err)
	}
	edit = read()
	tt.Frame()
	if err := tt.Click("恢复默认顺序"); err != nil {
		t.Fatal(err)
	}
	if _, err := edit.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	got = settings.Ref()
	if !slices.Equal(got.AgentOrder, []string{"offline"}) || !slices.Equal(got.AgentsHidden, []string{"remote", "codex"}) ||
		!slices.Equal(read().ids, []string{"claude", "codex", "pi"}) {
		t.Fatal("reset did not preserve hidden and offline preferences")
	}
}
