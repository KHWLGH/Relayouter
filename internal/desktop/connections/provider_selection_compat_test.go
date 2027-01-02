package connections

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Read back through Magpie (with the file memo discarded), never through
// the editor which produced the change.
func savedSelection(t *testing.T, id string) *provider.Provider {
	t.Helper()
	filememo.Forget()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSelectionRoundTripThroughMagpie(t *testing.T) {
	read, _ := seedDraftList(t, []string{"one", "local"}, []string{"rule-*"}, "one", "two", "rule-a", "other")
	id := read().ID
	p := savedSelection(t, id)
	p.RefreshEvery, p.AutoInclude = "12h", []string{"extra-*"}
	p.ByHand, p.Delisted = []string{"local"}, []string{"temporarily-away"}
	p.Unlisted, p.HideGrouped = true, true
	if err := provider.SavePicks(*p); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.PicksJoin = []string{"linked"}
		s.PickedModels = map[string][]string{"linked": {"keep"}, "separate": {"keep"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := savedSelection(t, id)
	edit := newProviderModelDraft(read())
	edit.toggle([]string{"two", "rule-a"}, true)
	commitDraft(t, edit)
	got := savedSelection(t, id)
	if !slices.Equal(got.Models, []string{"one", "local", "two"}) ||
		!slices.Equal(got.Match, before.Match) || !slices.Equal(got.ByHand, before.ByHand) ||
		!slices.Equal(got.Delisted, before.Delisted) || !slices.Equal(got.AutoInclude, before.AutoInclude) ||
		got.RefreshEvery != before.RefreshEvery || got.Unlisted != before.Unlisted || got.HideGrouped != before.HideGrouped ||
		len(got.PickedFrom) != 4 {
		t.Errorf("selection did not round-trip: picks=%v hand=%v away=%v from=%v", got.Models, got.ByHand, got.Delisted, got.PickedFrom)
	}
	agents := settings.Load().PickedModels
	if !slices.Contains(agents["linked"], id+"/two") || len(agents["linked"]) != 2 || !slices.Equal(agents["separate"], []string{"keep"}) {
		t.Fatal("only explicit additions should reach opted-in clients", agents)
	}
}

func TestSelectionPreservesLegacyRecordAndConcurrentEdits(t *testing.T) {
	read, _ := seedDraftList(t, []string{"one"}, nil, "one", "two", "three")
	id := read().ID
	// Stamp the initial list. Magpie migrates an unstamped legacy list on
	// its first save, which is itself a change to the selection baseline.
	if err := provider.SavePicks(*savedSelection(t, id)); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"` + id + `":{"previous":{"picks":["old"],"match":["custom-*"],"previous":{"picks":["older"]}},"manual":["local"]}}`)
	if err := os.WriteFile(memoryPath(), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	d := newProviderModelDraft(read())
	d.toggle([]string{"two"}, true)
	p := savedSelection(t, id)
	p.RefreshEvery = "off"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	commitDraft(t, d)
	if got := savedSelection(t, id); got.RefreshEvery != "off" || !slices.Equal(got.Models, []string{"one", "two"}) {
		t.Fatal("overwrote a concurrent unrelated Magpie change", got.RefreshEvery, got.Models)
	}
	if raw, err := os.ReadFile(memoryPath()); err != nil || string(raw) != string(legacy) {
		t.Fatal("rewrote unrelated legacy history", err)
	}
	stale := newProviderModelDraft(read())
	stale.toggle([]string{"three"}, true)
	p = savedSelection(t, id)
	p.Match = []string{"new-*"}
	if err := provider.SavePicks(*p); err != nil {
		t.Fatal(err)
	}
	if err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("missed changed rule", err)
	}
	got := savedSelection(t, id)
	if !slices.Equal(got.Match, []string{"new-*"}) || slices.Contains(got.Models, "three") {
		t.Fatal("stale selection landed on top of changed rules")
	}
}

func (h *providerEditorHost) ChangeAfter(_ string, apply func() error, after func()) {
	h.t.Helper()
	if err := apply(); err != nil {
		h.t.Fatal(err)
	}
	if after != nil {
		after()
	}
}
func (h *providerEditorHost) WriteProviderModels(apply func() error, done func(bool)) {
	h.ChangeAfter("", apply, func() { done(true) })
}
func (h *providerEditorHost) RepriceUsage() {}
