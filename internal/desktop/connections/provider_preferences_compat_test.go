package connections

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Context is stored on the provider, image capability in settings. Saving
// both must not turn the currently visible list into a new set of picks.
func TestProviderPreferencesMagpieRoundTrip(t *testing.T) {
	for _, mode := range []string{"listed", "best", "free", "none", "selected"} {
		t.Run(mode, func(t *testing.T) {
			read, _ := seedDraftList(t, nil, nil, "one", "two")
			p, err := provider.Find(read().ID)
			if err != nil {
				t.Fatal(err)
			}
			k := provider.KeyID(p.Key)
			p.AccountModels = map[string][]string{k: {"one"}}
			p.AccountAdded = map[string][]string{k: {"extra"}}
			p.AgentAccounts = map[string]string{"codex": k}
			p.Contexts = map[string]int{"two": 8192}
			p.RefreshEvery, p.AutoInclude = "1d", []string{"new-*"}
			p.HideGrouped = true
			p.BestInFamily, p.FreeOnly, p.NoModels = mode == "best", mode == "free", mode == "none"
			if mode == "selected" {
				p.Models, p.Match = []string{"one", "manual"}, []string{"other-*"}
				p.ByHand, p.Delisted = []string{"manual"}, []string{"missing"}
			}
			if err := provider.SavePicks(*p); err != nil {
				t.Fatal(err)
			}
			// Leave the catalog newer than PickedFrom to catch a spurious
			// SavePicks call even when all explicit IDs stayed unchanged.
			if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "one", Free: true}, {ID: "two"}, {ID: "other-new"}}); err != nil {
				t.Fatal(err)
			}
			ref := p.ID + "/one"
			if err := settings.Edit(func(s *settings.Settings) error {
				s.PicksJoin = []string{"codex"}
				s.PickedModels = map[string][]string{"codex": {"elsewhere/model"}}
				s.ModelTiers = map[string]string{ref: "priority"}
				s.ModelEffortOverrides = map[string][]string{ref: {"low", "high"}}
				s.ModelEfforts = map[string][]string{ref: {"low"}}
				s.ModelImages = map[string]bool{p.ID + "/two": true}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			before, err := provider.Find(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			info := read()
			rows := preferenceRows(info, settings.Ref(), "one")
			if info.Mode != mode || len(rows) != 1 || mode == "selected" && (len(before.PickedFrom) == 0 || slices.Contains(before.PickedFrom, "other-new")) {
				t.Fatal("fixture lost the original policy or catalog baseline")
			}
			rows[0].value.window, rows[0].value.images = 65536, "off"
			d := newProviderModelDraft(info)
			d.stagePreferences(rows)
			commitDraft(t, d)

			after, err := provider.Find(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if read().Mode != mode || !maps.Equal(after.Contexts, map[string]int{"one": 65536, "two": 8192}) ||
				!slices.Equal(after.Models, before.Models) || !slices.Equal(after.PickedFrom, before.PickedFrom) ||
				!slices.Equal(after.ByHand, before.ByHand) || !slices.Equal(after.Delisted, before.Delisted) ||
				!slices.Equal(after.Match, before.Match) || !slices.Equal(after.AutoInclude, before.AutoInclude) ||
				after.RefreshEvery != before.RefreshEvery || after.HideGrouped != before.HideGrouped ||
				!reflect.DeepEqual(after.AccountModels, before.AccountModels) || !reflect.DeepEqual(after.AccountAdded, before.AccountAdded) ||
				!maps.Equal(after.AgentAccounts, before.AgentAccounts) {
				t.Fatal("model preference changed provider policy, routing or unrelated limits")
			}
			cfg := settings.Load()
			if !maps.Equal(cfg.ModelImages, map[string]bool{ref: false, p.ID + "/two": true}) ||
				!slices.Equal(cfg.ModelEfforts[ref], []string{"low"}) || !slices.Equal(cfg.ModelEffortOverrides[ref], []string{"low", "high"}) ||
				cfg.ModelTiers[ref] != "priority" || !slices.Equal(cfg.PicksJoin, []string{"codex"}) ||
				!slices.Equal(cfg.PickedModels["codex"], []string{"elsewhere/model"}) {
				t.Fatal("model preference changed another capability or joined an agent's picks")
			}
		})
	}
}
