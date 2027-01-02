package connections

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func (h *queuedModelHost) interruptWrite() {
	h.t.Helper()
	h.fail = errors.New("disk full")
	if h.finish == nil || h.finish() == nil {
		h.t.Fatal("expected a failed write")
	}
}

func reopenModels(e *modelEditor, p ProviderInfo) {
	e.resetProviderDetail("other")
	e.resetProviderDetail(p.ID)
	e.Providers.Data.Sources[p.ID] = p
	e.info, e.providerModelPanel = p, e.modelPanel(p)
}

func TestAutosaveDuringCatalogRefresh(t *testing.T) {
	read, _ := seedDraftList(t, []string{"x"}, nil, "x", "y")
	optIntoModelPicks(t)
	e, h := queuedEditor(t, read())
	before := savedSelection(t, e.info.ID)
	e.toggleModels([]string{"y"}, true)

	// Pause a refresh between reading the providers and building the
	// listing. Finish both reads after SavePicks invalidates the catalog.
	defer provider.Hold()()
	_, previous := catalogProviders()
	changed := catalog.Changed
	defer func() { catalog.Changed = changed }()
	catalog.Changed = func() {
		provider.KeptListing(*before)
		previous.listing(before)
	}
	if err := h.finish(); err != nil {
		t.Errorf("readback rejected a successful write: %v", err)
	}
	catalog.Changed = changed
	if got := read(); !got.Allowed["y"] || !slices.Equal(got.picks, []string{"x", "y"}) {
		t.Errorf("refreshed selection and exposed models disagree: %v, %v", got.picks, got.Allowed)
	}
	h.drain()
	if e.HasUnsavedModels() || !e.draft.view.Allowed["y"] {
		t.Error("saved selection incorrectly marked as a conflict")
	}
	if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, []string{"keep", before.ID + "/y"}) {
		t.Errorf("client did not receive the saved selection: %v", got)
	}
}

func TestAutosaveResumeFailedChanges(t *testing.T) {
	for _, mode := range []string{"click", "twice", "enter", "click after input", "between writes", "after sync failure"} {
		t.Run(mode, func(t *testing.T) {
			read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b", "c")
			optIntoModelPicks(t)
			e, h := queuedEditor(t, read())
			id := e.info.ID
			if mode == "click after input" {
				e.input = "b"
				if err := e.addInput(); err != nil {
					t.Fatal(err)
				}
			} else {
				e.toggleModels([]string{"b"}, true)
			}
			add := func() { e.toggleModels([]string{"c"}, true) }
			want := "c"
			if mode == "enter" {
				want, e.input = "custom", "custom"
				add = func() {
					tt := modelEditorTester(e)
					clickModelControl(t, tt, "模型 ID")
					tt.Key(0, ui.KeyEnter)
					tt.Frame()
				}
				add()
			}
			if mode == "between writes" {
				h.afterWrite = add
			}
			if mode == "between writes" || mode == "after sync failure" {
				if err := h.finish(); err != nil {
					t.Fatal(err)
				}
			}
			h.interruptWrite()
			reopenModels(&e, read())
			if mode != "between writes" {
				add()
			}
			if mode == "twice" {
				h.interruptWrite()
				reopenModels(&e, read())
			}
			if mode == "twice" || mode == "between writes" {
				clickModelControl(t, modelEditorTester(e), "重试")
			}
			h.drain()
			if got := read(); !slices.Equal(got.picks, []string{"a", "b", want}) || e.HasUnsavedModels() || e.input != "" {
				t.Errorf("lost pending changes or failed to clear them: %v %q", got.picks, e.input)
			}
			if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, []string{"keep", id + "/b", id + "/" + want}) {
				t.Errorf("lost client picks across retry: %v", got)
			}
		})
	}
}

func TestAutosaveClientRetryDoesNotRewriteProvider(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	optIntoModelPicks(t)
	e, h := queuedEditor(t, read())
	e.toggleModels([]string{"b"}, true)
	if err := h.finish(); err != nil {
		t.Fatal(err)
	}
	before := readSelectionFile(t, provider.Path())
	path := settings.Path()
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0600)
	if err := h.finish(); err == nil {
		t.Fatal("read-only settings accepted a write")
	}
	if !e.HasUnsavedModels() || !e.draft.view.Allowed["b"] || !read().Allowed["b"] {
		t.Fatal("client failure forgotten or saved provider selection rolled back")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	reopenModels(&e, read())
	clickModelControl(t, modelEditorTester(e), "重试")
	writes := h.writes
	h.drain()
	if h.writes != writes || e.HasUnsavedModels() || !bytes.Equal(before, readSelectionFile(t, provider.Path())) {
		t.Fatal("retry should only synchronize clients")
	}
	if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, []string{"keep", e.info.ID + "/b"}) {
		t.Fatal("retry did not synchronize the saved selection", got)
	}
}

func TestAutosaveFailedInputStaysWithOriginalTarget(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	e, h := queuedEditor(t, read())
	e.input = "submitted"
	if err := e.addInput(); err != nil {
		t.Fatal(err)
	}
	h.interruptWrite()
	e.input = "typing-after-error"
	reopenModels(&e, read())
	if e.input != "typing-after-error" {
		t.Error("lost the new input when reopening a failed selection", e.input)
	}
	live := savedSelection(t, e.info.ID)
	live.Key = "another-synthetic-key"
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	e.info = read()
	e.providerModelPanel = e.modelPanel(e.info)
	if e.input != "" || modelEditorTester(e).HasText("重试") {
		t.Error("offered the previous target's input to a replacement credential")
	}
	e.toggleModels([]string{"b"}, true)
	if h.finish != nil || !e.HasUnsavedModels() {
		t.Fatal("overwrote the conflict without a review")
	}
}

func TestAutosaveClientRetryUsesLatestOptIn(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	optIntoModelPicks(t)
	e, h := queuedEditor(t, read())
	e.toggleModels([]string{"b"}, true)
	if err := h.finish(); err != nil {
		t.Fatal(err)
	}
	h.interruptWrite()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.PicksJoin = []string{"new", "all"}
		s.PickedModels["new"] = []string{"custom"}
		s.PickedModels["linked"] = []string{"keep", "side"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reopenModels(&e, read())
	clickModelControl(t, modelEditorTester(e), "重试")
	h.drain()
	got := settings.Load().PickedModels
	if !slices.Equal(got["linked"], []string{"keep", "side"}) || !slices.Equal(got["new"], []string{"custom", e.info.ID + "/b"}) || got["all"] != nil || e.HasUnsavedModels() {
		t.Fatal("replaced manual selections or ignored the client's current visibility", got)
	}
}

func TestAutosaveRecheckBeforeJoining(t *testing.T) {
	for _, mode := range []string{"undo", "external", "replace"} {
		t.Run(mode, func(t *testing.T) {
			read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b", "c")
			optIntoModelPicks(t)
			e, h := queuedEditor(t, read())
			e.toggleModels([]string{"b"}, true)
			if err := h.finish(); err != nil {
				t.Fatal(err)
			}
			want := []string{"keep"}
			if mode == "external" {
				p := savedSelection(t, e.info.ID)
				p.Models = []string{"a", "c"}
				if err := provider.SavePicks(*p); err != nil {
					t.Fatal(err)
				}
				if err := h.finish(); err != nil && !errors.Is(err, core.ErrChanged) {
					t.Fatal(err)
				}
			} else {
				e.toggleModels([]string{"b"}, false)
				if mode == "replace" {
					e.toggleModels([]string{"c"}, true)
					want = append(want, e.info.ID+"/c")
				}
			}
			h.drain()
			if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, want) || read().Allowed["b"] {
				t.Fatal("stale selection joined the client", got, read().picks)
			}
		})
	}
}

func TestAutosaveLegacyFixedSelection(t *testing.T) {
	for _, mode := range []string{"immediate", "during write", "later"} {
		t.Run(mode, func(t *testing.T) {
			read, _ := seedDraftList(t, []string{"a", "b"}, nil, "a", "b")
			e, h := queuedEditor(t, read())
			p := savedSelection(t, e.info.ID)
			if p.PickedFrom != nil {
				t.Fatal("expected a legacy fixed selection")
			}
			before := readSelectionFile(t, provider.Path())
			e.toggleModels([]string{"a"}, false)
			restore := func() { e.toggleModels([]string{"a"}, true) }
			switch mode {
			case "during write":
				h.afterWrite = restore
			case "later":
				h.drain()
				reopenModels(&e, read())
				restore()
			default:
				restore()
			}
			h.drain()
			if mode == "immediate" && !bytes.Equal(before, readSelectionFile(t, provider.Path())) {
				t.Error("undo rewrote providers.json")
			}
			after := savedSelection(t, p.ID)
			if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "a"}, {ID: "b"}, {ID: "c"}}); err != nil {
				t.Fatal(err)
			}
			if after.PickedFrom != nil || !slices.Equal(after.Models, p.Models) || read().Allowed["c"] {
				t.Fatal("undo silently enabled automatic additions or reordered the selection", after.Models, after.PickedFrom)
			}
		})
	}
}

func readSelectionFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
