package connections

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Seed through Magpie's backup API, including choices made against an older
// catalog. A connection edit must not re-stamp PickedFrom or flatten a rule
// into whichever models happen to be offered today.
func TestProviderEditorMagpieRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*provider.Provider)
	}{
		{"default", func(*provider.Provider) {}},
		{"family", func(p *provider.Provider) { p.BestInFamily = true }},
		{"free", func(p *provider.Provider) { p.FreeOnly = true }},
		{"usage", func(p *provider.Provider) { p.NoModels = true }},
		{"waiting", func(p *provider.Provider) {
			p.Delisted, p.DelistedAt = []string{"gone"}, time.Now().UTC().Add(-time.Minute)
		}},
		{"manual and matched", func(p *provider.Provider) {
			p.Models, p.Match = []string{"alpha", "hand"}, []string{"family-*"}
			p.PickedFrom, p.ByHand, p.Delisted = []string{"alpha", "beta", "gone"}, []string{"hand"}, []string{"gone"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testenv.IsolateAccounts(t)
			const key = "synthetic-first"
			ref := provider.KeyID(key)
			p := provider.Provider{
				ID: "roundtrip", Name: "Before", Chat: "http://127.0.0.1:1/v1",
				Key: key, Keys: []provider.KeyAccount{{Key: "synthetic-other", Off: true}},
				AccountModels: map[string][]string{ref: {"alpha", "beta"}},
				AccountAdded:  map[string][]string{ref: {"extra"}},
				AgentAccounts: map[string]string{"claude": ref},
				Contexts:      map[string]int{"alpha": 65536},
				Unlisted:      true, HideGrouped: true,
				AutoInclude: []string{"auto-*"}, RefreshEvery: "1d",
			}
			tc.set(&p)
			if _, _, err := provider.Restore([]provider.Provider{p}); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "alpha"}, {ID: "beta"}, {ID: "family-new", Free: true}}); err != nil {
				t.Fatal(err)
			}
			load := func() *provider.Provider {
				t.Helper()
				filememo.Forget()
				live, err := provider.Find(p.ID)
				if err != nil {
					t.Fatal(err)
				}
				return live
			}
			before := load()
			if !slices.Equal(before.PickedFrom, p.PickedFrom) || !slices.Equal(before.ByHand, p.ByHand) || !slices.Equal(before.Delisted, p.Delisted) {
				t.Fatal("fixture lost the imported selection")
			}
			editor := newProviderEditor(before)
			editor.name = "After"
			if err := editor.saveContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			got, want := load(), *before
			want.Name, want.Edited = editor.name, got.Edited
			if !reflect.DeepEqual(*got, want) {
				a, b := reflect.ValueOf(*got), reflect.ValueOf(want)
				for i := range a.NumField() {
					if a.Field(i).CanInterface() && !reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()) {
						t.Errorf("unrelated edit changed %s", a.Type().Field(i).Name)
					}
				}
				t.Fail()
			}
		})
	}
}

func TestProviderEditorMagpieConcurrentPicksAndKey(t *testing.T) {
	read, _ := seedDraftList(t, []string{"alpha"}, nil, "alpha", "beta")
	id := read().ID
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	v := newProviderEditor(p)
	v.name = "Renamed"
	next := *p
	next.Models, next.Match = []string{"beta"}, []string{"family-*"}
	if err := provider.SavePicks(next); err != nil {
		t.Fatal(err)
	}
	if err := v.saveContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	p, err = provider.Find(id)
	if err != nil || p.Name != v.name || !slices.Equal(p.Models, next.Models) || !slices.Equal(p.Match, next.Match) {
		t.Fatal("connection edit overwrote changes made in Magpie", err)
	}
	stale := newProviderEditor(p)
	stale.name = "Stale"
	next = *p
	next.Key = "synthetic-rotated"
	if err := provider.Save(next); err != nil {
		t.Fatal(err)
	}
	if err := stale.saveContext(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("connection edit missed a concurrent key rotation", err)
	}
	p, err = provider.Find(id)
	if err != nil || p.Name != v.name || p.Key != next.Key || !slices.Equal(p.Models, next.Models) {
		t.Fatal("stale edit changed the saved provider", err)
	}
}
