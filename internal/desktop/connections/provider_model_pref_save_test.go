package connections

import (
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderDraftSettingsAreReversible(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"manual", "untouched"}, []string{"future-*"})
	widgets.LoadDesign()
	p := read()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(&d, p)
	e.editModelPreferences("manual")
	tt := modelSheetTester(h.sheet)
	changeModelField(t, tt, "模型别名 manual", "Beta")
	if !h.sheet.Dirty() || e.draft.dirty() || settings.Ref().ModelNames[p.ID+"/manual"] != "" {
		t.Fatal("an in-progress edit left the model settings form")
	}
	clickModelControl(t, tt, "撤销模型设置 manual")
	if h.sheet.Dirty() || e.draft.dirty() {
		t.Fatal("undo left an edit in the form or panel")
	}
	changeModelField(t, tt, "模型别名 manual", "Wrong")
	live, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Match = []string{"changed-*"}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || !h.sheet.Dirty() || e.draft.dirty() {
		t.Fatal("a stale settings form was committed or lost its edits", err)
	}
	if !slices.Equal(read().patterns, live.Match) || settings.Ref().ModelNames[p.ID+"/manual"] != "" {
		t.Fatal("a stale settings form overwrote the profile")
	}
}

func TestProviderDraftSettingsSurviveRefresh(t *testing.T) {
	server, set := testDraftServer(t, "a", "b", "future-c")
	read := modelFixture(t, server.URL, []string{"a", "b"}, []string{"future-*"})
	p := read()
	if err := catalog.SaveLive(p.ID, server.URL+"/v1", []catalog.Model{{ID: "a"}, {ID: "b"}}); err != nil {
		t.Fatal(err)
	}
	p = read()
	d := newProviderModelDraft(p)
	rows := preferenceRows(p, settings.Ref(), "a")
	rows[0].value.name = "My   alias"
	d.stagePreferences(rows)
	set("b", "future-c")
	preview, err := d.preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := preview.save(t.Context()); err == nil {
		t.Fatal("saved preferences for a row that vanished from the reviewed list")
	}
	if len(preferenceRows(preview.view, settings.Ref(), "a")) != 1 || !slices.Equal(read().picks, p.picks) {
		t.Fatal("a missing model's edit or saved selection became inaccessible")
	}
	set("a", "b", "future-c")
	again, err := preview.preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.add([]string{"typed"}); err != nil {
		t.Fatal(err)
	}
	typed := preferenceRows(again.view, settings.Ref(), "typed")
	typed[0].value.images = "off"
	again.stagePreferences(typed)
	again.view.media.setKind("typed", provider.KindImage)
	again.setListing("grouped")
	commitDraft(t, again)
	live := read()
	cfg := settings.Ref()
	if cfg.ModelNames[p.ID+"/a"] != "My alias" || cfg.ModelKinds[p.ID+"/typed"] != provider.KindImage ||
		readOverrides(cfg, p.ID+"/typed").images != "off" || !slices.Equal(live.patterns, p.patterns) ||
		!live.Allowed["typed"] || !live.Allowed["b"] || !live.matched["future-c"] || live.listing != "grouped" {
		t.Fatal("combined refresh lost a rule, a pick or a model preference")
	}
}

func TestProviderDraftPreferenceRollback(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"one", "two"}, nil)
	p := read()
	one, two := p.ID+"/one", p.ID+"/two"
	if err := provider.SetModelName(one, "First"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelImage(two, new(true)); err != nil {
		t.Fatal(err)
	}
	patch := modelPreferencePatch{
		one: {before: modelOverrides{name: "First"}, after: modelOverrides{name: "Edited"}},
		two: {before: modelOverrides{images: "on"}, after: modelOverrides{images: "off"}},
	}
	failure := errors.New("simulated provider write failure")
	err := patch.save(func() error {
		if settings.Ref().ModelNames[one] != "Edited" || settings.Ref().ModelImages[two] {
			t.Fatal("not all edits reached the save boundary")
		}
		if err := provider.SetModelName(two, "Another window"); err != nil {
			t.Fatal(err)
		}
		return failure
	})
	if !errors.Is(err, failure) || settings.Ref().ModelNames[one] != "First" ||
		!settings.Ref().ModelImages[two] || settings.Ref().ModelNames[two] != "Another window" {
		t.Fatal("rollback lost another field or failed to restore a changed one", err)
	}
	err = patch.save(func() error {
		if err := provider.SetModelName(one, "New"); err != nil {
			t.Fatal(err)
		}
		return failure
	})
	if !errors.Is(err, failure) || !errors.Is(err, core.ErrChanged) || settings.Ref().ModelNames[one] != "New" ||
		!settings.Ref().ModelImages[two] || settings.Ref().ModelNames[two] != "Another window" {
		t.Fatal("concurrent rename blocked recovery of unrelated settings", err)
	}
	if err := patch.save(func() error { t.Fatal("saved picks after a conflict"); return nil }); !errors.Is(err, core.ErrChanged) ||
		!settings.Ref().ModelImages[two] || settings.Ref().ModelNames[one] != "New" {
		t.Fatal("a stale multi-model update partially committed", err)
	}
}

func TestProviderDraftPreferencesUseAllocatedID(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "occupied", Name: "Original", Chat: "http://127.0.0.1:1/v1", Key: "test-only", Models: []string{"one"}, NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelName(p.ID+"/one", "Original"); err != nil {
		t.Fatal(err)
	}
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.id, v.name, v.key = true, p.ID, "Added", "second-test"
	v.field("chat").text = "http://127.0.0.1:2/v1"
	stageProviderModels(t, v, "one")
	h := &providerEditorHost{t: t}
	mgr := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	parent := &core.Sheet{}
	e := modelEditor{Manager: mgr, providerModelPanel: v.modelPanel, creating: v, form: parent}
	widgets.LoadDesign()
	e.editModelPreferences("one")
	s := h.sheet
	if s == nil {
		t.Fatal(parent.Issue)
	}
	tt := modelSheetTester(s)
	if field, ok := tt.Access("模型别名 one"); !ok || field.Value != "" {
		t.Fatal("add form exposed a different provider's settings")
	}
	clickModelControl(t, tt, "模型别名 one")
	tt.Type("Second")
	s.SubmitLocal()
	if h.sheet != parent || settings.Ref().ModelNames[p.ID+"/one"] != "Original" {
		t.Fatal("child changed existing profile")
	}
	id, _, err := v.addProvider(t.Context())
	if err != nil || id == p.ID || settings.Ref().ModelNames[id+"/one"] != "Second" || settings.Ref().ModelNames[p.ID+"/one"] != "Original" {
		t.Fatal("preferences did not follow the allocated ID", id, err)
	}
}
