package connections

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentModelWidenProtectsInUseAndFamilyAliases(t *testing.T) {
	read := isolatedAgentCatalog(t)
	a := read().Agents["codex"]
	if err := os.WriteFile(a.path, []byte("model = \"magpie/localtest/demo\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "other", Family: "LOCALTEST", Name: "Other", Key: "sample",
		Chat: "http://127.0.0.1:1/v1", Models: []string{"sibling"}, NoBalanceProbe: true}); err != nil {
		t.Fatal(err)
	}
	for _, only := range []bool{false, true} {
		names := []string{"elsewhere"}
		if _, err := provider.SetModelLists(map[string]provider.ModelList{"codex": {Visible: &names, Only: only}}); err != nil {
			t.Fatal(err)
		}
		l, err := readAgentModelsFor(t.Context(), a)
		if err != nil {
			t.Fatal(err)
		}
		l.query = "localtest/other"
		l.filter()
		l.selectMatching(true)
		if _, err := l.save(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := provider.ModelListOf("codex")
		if got.Visible != nil || got.Only != only || provider.PicksOff("codex")("localtest/demo") ||
			provider.PicksOff("codex")("localtest/other") || !provider.PicksOff("codex")("other/sibling") {
			t.Fatalf("widen changed an in-use or unrelated model, only=%v: %+v", only, got)
		}
	}
}

func TestAgentModelUnsortedOfflineLists(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.HiddenModels = map[string][]string{"codex": {"z/model", "a/model"}, "claude": {"untouched"}}
		s.Visible = map[string][]string{"codex": {}}
		s.OrderedModels = map[string][]string{"codex": {"z/model", "a/model"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, only := range []bool{true, false} {
		l, err := readAgentModels(t.Context(), "codex")
		if err != nil {
			t.Fatal(err)
		}
		l.only = only
		if _, err := l.save(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := provider.ModelListOf("codex")
		if got.Only != only || got.Visible == nil || len(*got.Visible) != 0 || !slices.Equal(got.Order, []string{"z/model", "a/model"}) ||
			!provider.HiddenModels("claude")["untouched"] || !only && !slices.Equal(got.Hidden, []string{"a/model", "z/model"}) {
			t.Fatalf("lost an unsorted list, empty filter or offline choices: %+v", got)
		}
	}
}

func TestAgentModelListLockedWrites(t *testing.T) {
	detect, _ := globalAgentFixture(t)
	ctx := t.Context()
	l, err := readAgentModels(ctx, "codex")
	if err != nil {
		t.Fatal(err)
	}
	l.selectMatching(false)
	if _, err := l.live(ctx); err != nil {
		t.Fatal(err)
	}
	// A second writer commits between the catalog recheck and the
	// actual settings edit. Exercise the lock itself, bypassing preflight.
	if err := provider.SetHiddenModels("codex", []string{"relay/other"}); err != nil {
		t.Fatal(err)
	}
	if err := l.writeList(ctx, l.nextList(), nil); !errors.Is(err, core.ErrChanged) || !provider.HiddenModels("codex")["relay/other"] {
		t.Fatal("overwrote a later agent edit", err)
	}
	g, err := readGlobalAgentModels(ctx, detect)
	if err != nil {
		t.Fatal(err)
	}
	b := g.batch(g.filtered, false, true)
	if err := provider.SetAgentsOff([]string{"other/offline"}, true); err != nil {
		t.Fatal(err)
	}
	if err := b.writeGlobal(ctx); !errors.Is(err, core.ErrChanged) || !provider.AgentsOff()["other/offline"] || provider.AgentsOff()["relay/fast"] {
		t.Fatal("overwrote a later global edit", err)
	}
}

func TestGlobalAgentModelsGroupedPerAgent(t *testing.T) {
	detect, _ := globalAgentFixture(t)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	p.HideGrouped = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	check := func(want bool) *globalAgentModels {
		t.Helper()
		l, err := readGlobalAgentModels(t.Context(), detect)
		if err != nil {
			t.Fatal(err)
		}
		l.query, l.exact = "relay/fast-2", true
		l.filter()
		_, shown := provider.ShownEntry("codex", l.query)
		b := l.batch(l.filtered, false, true)
		if len(l.filtered) != 1 || shown != want || b.selected[l.query] != want {
			t.Fatalf("actual visibility %v, gateway batch %v, want %v", shown, b.selected, want)
		}
		return b
	}
	check(false)
	if err := provider.SetHiddenModels("codex", []string{"group/routing"}); err != nil {
		t.Fatal(err)
	}
	b := check(true)
	if err := provider.SetHiddenModels("codex", nil); err != nil {
		t.Fatal(err)
	}
	if err := b.writeGlobal(t.Context()); !errors.Is(err, core.ErrChanged) || provider.AgentsOff()["relay/fast-2"] {
		t.Fatal("stale group membership accepted", err)
	}
	p.Unlisted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestAgentModelRestoreGroupAndUndo(t *testing.T) {
	read := isolatedAgentCatalog(t)
	const ref = "group/restore"
	group := provider.Group{ID: "restore", Members: []string{"localtest/demo", "localtest/other"}}
	if err := provider.SaveGroup(group); err != nil {
		t.Fatal(err)
	}
	names := []string{"localtest"}
	if _, err := provider.SetModelLists(map[string]provider.ModelList{
		"codex": {Visible: &names, Only: true, Picked: []string{"offline/model", "localtest/demo"}, Order: []string{"localtest/demo", ref}},
	}); err != nil {
		t.Fatal(err)
	}
	a := read().Agents["codex"]
	before := provider.ModelListOf("codex")
	if err := a.RestorePickerGroup("localtest/other"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a provider model", err)
	}
	undo, err := a.RestorePickerGroupWithUndo(ref)
	if err != nil {
		t.Fatal(err)
	}
	after := provider.ModelListOf("codex")
	if _, shown := provider.ShownEntry("codex", ref); !shown || !slices.Equal(after.Order, before.Order) ||
		!slices.Equal(after.Picked, []string{ref, "localtest/demo", "offline/model"}) {
		t.Fatalf("wrong restoration: %+v", after)
	}
	if err := a.RestorePickerGroup(ref); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted an already visible group", err)
	}
	if err := undo(); err != nil || !reflect.DeepEqual(before, provider.ModelListOf("codex")) {
		t.Fatal("failed to roll back group visibility", err)
	}
	undo, err = a.RestorePickerGroupWithUndo(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelOrder("codex", []string{ref}); err != nil {
		t.Fatal(err)
	}
	if err := undo(); !errors.Is(err, core.ErrChanged) || !slices.Equal(provider.ModelOrder("codex"), []string{ref}) {
		t.Fatal("undo overwrote a concurrent edit", err)
	}
	if _, err := provider.SetModelLists(map[string]provider.ModelList{"codex": before}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SwitchGroup(group.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := a.RestorePickerGroup(ref); !errors.Is(err, core.ErrChanged) || !reflect.DeepEqual(before, provider.ModelListOf("codex")) {
		t.Fatal("restored unavailable group", err)
	}
}
