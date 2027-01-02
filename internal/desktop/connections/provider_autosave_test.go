package connections

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func queuedEditor(t *testing.T, p ProviderInfo) (modelEditor, *queuedModelHost) {
	t.Helper()
	h := &queuedModelHost{providerEditorHost: &providerEditorHost{t: t}}
	m := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	m.Providers.Data = &ProviderCatalog{Sources: map[string]ProviderInfo{p.ID: p}}
	return mountedModelEditor(m, p), h
}

func (h *queuedModelHost) drain() {
	h.t.Helper()
	for h.finish != nil {
		if h.writes > 8 {
			h.t.Fatal("model writes didn't settle")
		}
		if err := h.finish(); err != nil {
			h.t.Fatal(err)
		}
	}
}

func optIntoModelPicks(t *testing.T) {
	t.Helper()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.PicksJoin = []string{"linked"}
		s.PickedModels = map[string][]string{"linked": {"keep"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAutosaveReversingToggleKeepsDefault(t *testing.T) {
	var ids []string
	for i := range 30 {
		ids = append(ids, fmt.Sprintf("model-%02d", i))
	}
	read, set := seedDraftList(t, nil, nil, ids...)
	before := read()
	if before.Mode != "listed" || len(before.Models) != 24 {
		t.Fatal("expected Magpie's capped vendor list")
	}
	e, h := queuedEditor(t, before)
	id := before.Models[1].ID
	e.toggleModels([]string{id}, false)
	e.toggleModels([]string{id}, true)
	h.drain()
	if p := savedSelection(t, before.ID); len(p.Models)+len(p.PickedFrom) != 0 || read().Mode != "listed" || h.sheet != nil {
		t.Error("reversing a toggle froze the default list", p.Models, p.PickedFrom)
	}
	set(append([]string{"new-id"}, ids...)...)
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil || !d.view.Allowed["new-id"] {
		t.Fatal("vendor additions must still follow the default", err)
	}
}

func TestAutosaveClicksAcrossWriteBoundary(t *testing.T) {
	for _, tc := range []string{"undo", "later", "manual", "typed", "unchanged"} {
		t.Run(tc, func(t *testing.T) {
			var picks []string
			if tc == "manual" {
				picks = []string{"a", "b"}
			}
			read, _ := seedDraftList(t, picks, nil, "a", "b", "c")
			e, h := queuedEditor(t, read())
			e.toggleModels([]string{"b"}, false)
			if tc == "unchanged" {
				e.toggleModels([]string{"b"}, true)
			}
			next := func() {
				switch tc {
				case "typed":
					e.input = "custom"
					if err := e.addInput(); err != nil {
						t.Fatal(err)
					}
				case "unchanged":
					e.toggleModels([]string{"c"}, false)
				default:
					e.toggleModels([]string{"b"}, true)
				}
			}
			if tc == "later" {
				h.drain()
				next()
			} else {
				h.afterWrite = next
			}
			h.drain()
			got := read()
			switch tc {
			case "typed":
				if !got.Allowed["custom"] || got.Allowed["b"] || e.input != "" {
					t.Fatal("lost typed model", got.picks)
				}
			case "unchanged":
				if !got.Allowed["b"] || got.Allowed["c"] {
					t.Fatal("lost edit following a reverted toggle", got.picks)
				}
			case "manual":
				if got.Mode != "selected" || !got.Allowed["b"] || got.Allowed["c"] {
					t.Fatal("changed existing manual selection", got.picks)
				}
			default:
				if got.Mode != "listed" || len(got.Models) != 3 {
					t.Fatal("lost default policy across writes", got.picks)
				}
			}
		})
	}
}

func TestAutosaveJoinsOnlyFinalExplicitAdditions(t *testing.T) {
	for _, tc := range []string{"reversed", "replaced", "inferred"} {
		t.Run(tc, func(t *testing.T) {
			read, _ := seedDraftList(t, []string{"a", "d"}, nil, "a", "d")
			p := savedSelection(t, read().ID)
			if tc == "inferred" {
				if err := provider.SavePicks(*p); err != nil {
					t.Fatal(err)
				}
			}
			if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "a"}, {ID: "d"}, {ID: "b"}, {ID: "c"}}); err != nil {
				t.Fatal(err)
			}
			optIntoModelPicks(t)
			e, h := queuedEditor(t, read())
			want := []string{"keep"}
			if tc == "inferred" {
				if !e.info.Allowed["b"] || !e.info.Allowed["c"] {
					t.Fatal("expected both newly listed models")
				}
			} else {
				e.toggleModels([]string{"b"}, true)
			}
			e.toggleModels([]string{"b"}, false)
			if tc == "replaced" {
				e.toggleModels([]string{"c"}, true)
				want = append(want, p.ID+"/c")
			}
			h.drain()
			if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, want) {
				t.Error("unexpected client picks", got, "want", want)
			}
			if got := read(); got.Allowed["b"] || got.Allowed["c"] != (tc != "reversed") {
				t.Fatal("wrong provider selection", got.Allowed)
			}
		})
	}
}

func TestAutosaveRefreshDoesNotJoinDefaultAdditions(t *testing.T) {
	var ids []string
	for i := range 25 {
		ids = append(ids, fmt.Sprintf("model-%02d", i))
	}
	read, set := seedDraftList(t, nil, nil, ids...)
	p := savedSelection(t, read().ID)
	p.AutoInclude = []string{"extra-*"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	optIntoModelPicks(t)
	updated := append([]string{"first"}, ids...)
	set(append(updated, "extra-new")...)
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, d)
	if got := read(); !got.Allowed["first"] || !got.Allowed["extra-new"] {
		t.Fatal("expected the default and automatic additions", got.picks)
	}
	if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, []string{"keep"}) {
		t.Fatal("a refresh alone added client picks", got)
	}
}

func TestAutosaveAccountAddedStaysSeparate(t *testing.T) {
	for _, tc := range []string{"last", "waiting", "waiting-queued", "typed"} {
		t.Run(tc, func(t *testing.T) {
			read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b", "c")
			p := savedSelection(t, read().ID)
			key := provider.KeyID(p.Key)
			p.AccountAdded = map[string][]string{key: {"b"}}
			if tc == "waiting" || tc == "waiting-queued" {
				p.Delisted = []string{"gone"}
			}
			if err := provider.SavePicks(*p); err != nil {
				t.Fatal(err)
			}
			optIntoModelPicks(t)
			e, h := queuedEditor(t, read())
			if tc == "typed" {
				e.input = "b"
				if err := e.addInput(); err == nil || h.finish != nil {
					t.Fatal("typing an account-only model promoted it to a provider pick")
				}
				return
			}
			e.toggleModels([]string{"a"}, false)
			if tc == "last" {
				if h.sheet == nil || h.sheet.Title != "仅看用量" || h.finish != nil || !read().Allowed["a"] {
					t.Fatal("last manual pick must use the existing stop confirmation")
				}
				applyModelSheet(t, h.sheet)
			} else {
				if len(e.draft.view.Allowed) != 0 {
					t.Error("while waiting Magpie serves no models", e.draft.view.Allowed)
				}
				if tc == "waiting-queued" {
					e.toggleModels([]string{"c"}, true)
				}
				h.drain()
			}
			q := savedSelection(t, p.ID)
			want := tc == "waiting-queued"
			if q.NoModels != (tc == "last") || !slices.Equal(q.AccountAdded[key], []string{"b"}) ||
				!slices.Equal(p.Delisted, q.Delisted) || slices.Contains(q.Models, "b") ||
				read().Allowed["b"] != want || read().Allowed["c"] != want || read().Allowed["a"] {
				t.Fatal("changed account-only picks or dropped a queued edit", q.Models, read().Allowed)
			}
			if linked := settings.Load().PickedModels["linked"]; slices.Contains(linked, p.ID+"/b") {
				t.Fatal("account-only model joined the client", linked)
			}
		})
	}
}

func TestAutosaveConcurrentLabel(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b", "c")
	e, h := queuedEditor(t, read())
	e.toggleModels([]string{"b"}, true)
	e.toggleModels([]string{"c"}, true)
	ref := e.info.ID + "/a"
	if err := provider.SetModelName(ref, "Alias"); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if got := read(); !got.Allowed["b"] || !got.Allowed["c"] || settings.Load().ModelNames[ref] != "Alias" {
		t.Fatal("unrelated edits should coexist", got.Allowed)
	}
}

func TestAutosaveAddClearsOnlyOnSuccess(t *testing.T) {
	for _, tc := range []string{"confirm", "conflict", "success", "typing"} {
		t.Run(tc, func(t *testing.T) {
			read, _ := seedDraftList(t, nil, nil, "a", "b")
			p := savedSelection(t, read().ID)
			if tc == "confirm" {
				p.FreeOnly = true
				if err := provider.Save(*p); err != nil {
					t.Fatal(err)
				}
			}
			e, h := queuedEditor(t, read())
			e.input, *e.search, e.list.filter = "custom", "query", "free"
			if err := e.addInput(); err != nil {
				t.Fatal(err)
			}
			check := func() {
				t.Helper()
				if e.input != "custom" || *e.search != "query" || e.list.filter != "free" {
					t.Fatal("cleared input or filters before success")
				}
			}
			check()
			switch tc {
			case "confirm":
				if h.sheet == nil || read().Allowed["custom"] {
					t.Fatal("missing policy review")
				}
				applyModelSheet(t, h.sheet)
			case "conflict":
				p.Match = []string{"other-*"}
				if err := provider.SavePicks(*p); err != nil {
					t.Fatal(err)
				}
				if err := h.finish(); !errors.Is(err, core.ErrChanged) {
					t.Fatal("expected conflict", err)
				}
				check()
				return
			case "typing":
				e.input, *e.search = "second", "changed"
				h.drain()
				if e.input != "second" || *e.search != "changed" {
					t.Fatal("cleared a newer input")
				}
				return
			default:
				h.drain()
			}
			if e.input != "" || *e.search != "" || e.list.filter != "" || !read().Allowed["custom"] {
				t.Fatal("successful addition did not clear input and reveal the model")
			}
		})
	}
}
