package connections

import (
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Delay the background write while the UI remains interactive.
type queuedModelHost struct {
	*providerEditorHost
	finish     func() error
	afterWrite func()
	fail       error
	writes     int
}

func (h *queuedModelHost) FetchSection(bool) {}

func (h *queuedModelHost) WriteProviderModels(apply func() error, done func(bool)) {
	if h.finish != nil {
		h.t.Fatal("overlapping model writes")
	}
	h.writes++
	h.finish = func() error {
		h.finish = nil
		err := h.fail
		h.fail = nil
		if err == nil {
			err = apply()
		}
		if h.afterWrite != nil {
			f := h.afterWrite
			h.afterWrite = nil
			f()
		}
		done(err == nil)
		return err
	}
}

func TestSelectionCoalescesAndChecksTarget(t *testing.T) {
	read, _ := seedDraftList(t, nil, nil, "a", "b", "c", "d")
	p := read()
	h := &queuedModelHost{providerEditorHost: &providerEditorHost{t: t}}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Providers.Data = &ProviderCatalog{Sources: map[string]ProviderInfo{p.ID: p}}
	e := mountedModelEditor(d, p)
	e.toggleModels([]string{"b"}, false)
	e.toggleModels([]string{"c"}, false)
	e.toggleModels([]string{"b"}, true)
	e.toggleModels([]string{"d"}, false)
	if e.writing == nil || h.writes != 1 || len(read().Models) != 4 || len(e.draft.view.Models) != 2 || !e.draft.view.Allowed["a"] || !e.draft.view.Allowed["b"] {
		t.Fatal("a default click removed unrelated models or wrote too early")
	}
	if err := h.finish(); err != nil || h.writes != 1 || h.finish != nil || e.writing != nil || !slices.Equal(read().picks, []string{"a", "b"}) {
		t.Fatal("unexpected saved picks", read().picks, err)
	}
	if len(d.Providers.Data.Sources[p.ID].Models) != 2 || len(p.Models) != 4 || h.sheet != nil {
		t.Fatal("catalog changed in place or prompted for ordinary clicks")
	}
	e.toggleModels([]string{"c"}, true)
	e.toggleModels([]string{"d"}, true)
	live := savedSelection(t, p.ID)
	live.Key = "other-synthetic-key"
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if err := h.finish(); !errors.Is(err, core.ErrChanged) || h.finish != nil || e.writing != nil || d.activeModels != nil || len(read().Models) != 2 || len(e.draft.view.Models) != 2 {
		t.Fatal("replayed edits on a different credential or kept optimistic state after error", err)
	}
}

func TestSelectionStopAfterQueuedWrite(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a", "b"}, nil, "a", "b")
	h := &queuedModelHost{providerEditorHost: &providerEditorHost{t: t}}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	e.toggleModels([]string{"a"}, false)
	e.toggleModels([]string{"b"}, false)
	s := h.sheet
	if s == nil || s.Title != "仅看用量" || !e.draft.view.Allowed["b"] {
		t.Fatal("the final click bypassed review")
	}
	if err := h.finish(); err != nil || h.finish != nil || !slices.Equal(read().picks, []string{"b"}) {
		t.Fatal("stop was saved with ordinary picks", err)
	}
	if issue := s.Problem(); issue != "" {
		t.Fatal(issue)
	}
	applyModelSheet(t, s)
	if read().Mode != "none" {
		t.Fatal("confirmation used a stale baseline")
	}
}

func TestSelectionImportedStrategyAndRules(t *testing.T) {
	for _, mode := range []string{"best", "free", "none"} {
		t.Run(mode, func(t *testing.T) {
			read, _ := seedDraftList(t, nil, nil, "a", "b")
			id := read().ID
			p := savedSelection(t, id)
			p.BestInFamily, p.FreeOnly, p.NoModels = mode == "best", mode == "free", mode == "none"
			p.AutoInclude = []string{"later-*"}
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			h := &providerEditorHost{t: t}
			d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
			e := mountedModelEditor(d, read())
			e.batchEdit()
			changeCredentialField(t, modelSheetTester(h.sheet), "自动匹配条件   /   如 gpt-*、free:* 或 re:^claude-.*", "   ")
			applyModelSheet(t, h.sheet)
			if read().Mode != mode {
				t.Fatal("blank rule changed automatic policy")
			}
			h.sheet = nil
			e.input = "manual"
			if err := e.addInput(); err != nil {
				t.Fatal(err)
			}
			if h.sheet == nil || read().Mode != mode || read().Allowed["manual"] {
				t.Fatal("imported strategy was overwritten without review")
			}
			applyModelSheet(t, h.sheet)
			got := read()
			if got.Mode != "selected" || !got.Allowed["manual"] || len(got.Models) != len(e.info.Models)+1 || !slices.Equal(got.modelState.auto, p.AutoInclude) {
				t.Fatal("lost imported scope or auto rule", got.picks)
			}
		})
	}
}

func TestSelectionRuleChangesAreIsolated(t *testing.T) {
	widgets.LoadDesign()
	read, _ := seedDraftList(t, []string{"a"}, []string{"b-*"}, "a", "b-x", "c-x")
	id := read().ID
	p := savedSelection(t, id)
	p.AutoInclude = []string{"future-*"}
	if err := provider.SavePicks(*p); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	mountedModelEditor(d, read()).batchEdit()
	s := h.sheet
	tt := modelSheetTester(s)
	const label = "自动匹配条件   /   如 gpt-*、free:* 或 re:^claude-.*"
	changeCredentialField(t, tt, label, "re:[")
	if s.Problem() == "" || !read().Allowed["b-x"] {
		t.Fatal("invalid rule accepted or saved before submit", s.Problem(), s.Dirty(), tt.Texts(), read().Allowed)
	}
	changeCredentialField(t, tt, label, "c-*")
	applyModelSheet(t, s)
	got := savedSelection(t, id)
	if !slices.Equal(got.Models, p.Models) || !slices.Equal(got.AutoInclude, p.AutoInclude) || !slices.Equal(got.Match, []string{"c-*"}) || !read().Allowed["c-x"] || read().Allowed["b-x"] {
		t.Fatal("editing a rule replaced picks or auto inclusion")
	}
	mountedModelEditor(d, read()).batchEdit()
	clickModelControl(t, modelSheetTester(h.sheet), "关闭自动加入")
	applyModelSheet(t, h.sheet)
	after := savedSelection(t, id)
	if len(after.AutoInclude) > 0 || !slices.Equal(got.Models, after.Models) || !slices.Equal(got.Match, after.Match) || !slices.Equal(got.PickedFrom, after.PickedFrom) {
		t.Fatal("disabling legacy AutoInclude changed selection")
	}
}
