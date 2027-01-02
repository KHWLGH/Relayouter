package connections

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestProviderCategoriesUseMagpieCapabilities(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a", "hand"}, nil, "a", "b")
	p := savedSelection(t, read().ID)
	hand := p.ID + "/hand"
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelEffortOverrides = map[string][]string{hand: {"low", "high"}}
		s.ModelImages = map[string]bool{hand: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Efforts("hand"), []string{"low", "high"}) {
		t.Fatal("Magpie did not recognize the manual model's reasoning levels")
	}
	view := read()
	if !view.inCategory("hand", "reasoning") || !view.inCategory("hand", "images") {
		t.Error("filter ignored overrides on a model absent from the provider list")
	}

	list := []catalog.Model{
		{ID: "a", ImageInput: new(true), Reasoning: true},
		{ID: "b", ImageInput: new(false)},
		{ID: "c", Efforts: []string{"low"}, Images: true},
	}
	if err := catalog.SaveLive(p.ID, p.Chat, list); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelReasonless = map[string]bool{hand: true, p.ID + "/c": true}
		s.ModelEfforts = map[string][]string{p.ID + "/b": {"medium"}}
		s.ModelImages = map[string]bool{hand: false, p.ID + "/b": true, p.ID + "/c": false}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	view = read()
	for _, entry := range provider.EntriesOf(*p, append(list, catalog.Model{ID: "hand"})) {
		if got := view.inCategory(entry.Model, "reasoning"); got != entry.Reasoning {
			t.Errorf("%s reasoning = %t, Magpie reports %t", entry.Model, got, entry.Reasoning)
		}
		if got := view.inCategory(entry.Model, "images"); got != entry.Images {
			t.Errorf("%s image input = %t, Magpie reports %t", entry.Model, got, entry.Images)
		}
	}
}

func TestProviderCategoriesInferManualImageSupport(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a", "hand"}, nil, "a", "b")
	path := catalog.CachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	cache := []byte(`{"maker":{"id":"maker","name":"Maker","models":{"hand":{"id":"hand","name":"Hand","modalities":{"input":["text","image"]}}}}}`)
	if err := os.WriteFile(path, cache, 0600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	view := read()
	if !catalog.SeesImages("hand") || !view.inCategory("hand", "images") || view.modelState.vendor["hand"] {
		t.Fatal("manual ID lost its catalog image support or became a vendor model")
	}
}

func TestProviderSelectionKeepsLegacyRootHistory(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, []string{"park-*"}, "a", "b", "c")
	d := newProviderModelDraft(read())
	d.mode("listed")
	commitDraft(t, d)
	p := savedSelection(t, d.base.ID)
	before, err := os.ReadFile(memoryPath())
	if err != nil {
		t.Fatal(err)
	}
	parked, err := readModelMemory(p)
	if err != nil || !slices.Equal(parked.Picks, []string{"a"}) || !slices.Equal(parked.Rules, []string{"park-*"}) {
		t.Fatal("invalid legacy fixture", parked, err)
	}

	// Magpie has no knowledge of Relayouter's parked selection.
	p.Models = []string{"b"}
	if err := provider.SavePicks(*p); err != nil {
		t.Fatal(err)
	}
	d = newProviderModelDraft(read())
	d.toggle([]string{"c"}, true)
	commitDraft(t, d)
	got := savedSelection(t, p.ID)
	if !slices.Equal(got.Models, []string{"b", "c"}) || len(got.Match) != 0 {
		t.Fatal("an ordinary edit activated dormant IDs or rules", got.Models, got.Match)
	}
	if after, err := os.ReadFile(memoryPath()); err != nil || string(after) != string(before) {
		t.Fatal("an ordinary edit rewrote the legacy selection", string(after), err)
	}
	d = newProviderModelDraft(read())
	d.toggle([]string{"b", "c"}, false)
	commitDraft(t, d)
	d = newProviderModelDraft(read())
	d.toggle([]string{"b"}, true)
	commitDraft(t, d)
	got = savedSelection(t, p.ID)
	memory, err := readModelMemory(got)
	if err != nil || memory.Previous == nil || !memory.Previous.equal(parked) ||
		!slices.Equal(got.Models, []string{"b"}) || len(got.Match) != 0 {
		t.Fatal("turning all models off and back on lost or activated dormant settings", memory, err)
	}
}
