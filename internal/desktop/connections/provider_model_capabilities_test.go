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
)

func TestProviderCapabilitiesDraft(t *testing.T) {
	server, _ := testDraftServer(t, "solo", "other")
	read := modelFixture(t, server.URL, []string{"solo", "other"}, nil)
	p := read()
	ref := p.ID + "/solo"
	if err := catalog.SaveLive(p.ID, server.URL+"/v1", []catalog.Model{{ID: "solo", Efforts: []string{"low", "high"}}, {ID: "other"}}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelTiers = map[string]string{ref: "priority"}
		s.ModelEfforts = map[string][]string{ref: {"low"}}
		s.ModelFastOffered = map[string]bool{p.ID + "/other": true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p = read()
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	mgr := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(&mgr, p)
	e.editModelPreferences("solo")
	tt := modelSheetTester(h.sheet)
	clickModelControl(t, tt, "补充模型能力 solo")
	clickModelControl(t, tt, "推理等级 medium")
	clickModelControl(t, tt, "支持快速模式")
	saveRoutePreview(t, "model-capabilities", tt)
	clickModelControl(t, tt, "返回模型设置")
	h.sheet.SubmitLocal()
	change := e.draft.view.preferences["solo"]
	if !change.after.fast || change.after.levels != "low,medium,high" || settings.Ref().ModelFastOffered[ref] {
		t.Fatal("capabilities were not staged independently", change)
	}
	e.editModelPreferences("solo")
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "补充模型能力 solo")
	clickModelControl(t, tt, "沿用供应商列表")
	if !h.sheet.Dirty() {
		t.Fatal("list reset was not tracked")
	}
	// Discard the child. A refresh that no longer declares the levels must
	// preserve the reviewed draft and every other model's preferences.
	next, err := e.draft.preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, next)
	cfg := settings.Ref()
	if !cfg.ModelFastOffered[ref] || !cfg.ModelFastOffered[p.ID+"/other"] || cfg.ModelTiers[ref] != "priority" ||
		!slices.Equal(cfg.ModelEfforts[ref], []string{"low"}) || !slices.Equal(cfg.ModelEffortOverrides[ref], []string{"low", "medium", "high"}) {
		t.Fatal("refresh or commit lost configured levels, speed or another model")
	}
	e = mountedModelEditor(&mgr, read())
	e.editModelPreferences("solo")
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "补充模型能力 solo")
	clickModelControl(t, tt, "沿用供应商列表")
	clickModelControl(t, tt, "支持快速模式")
	h.sheet.SubmitLocal()
	commitDraft(t, e.draft)
	cfg = settings.Ref()
	if cfg.ModelFastOffered[ref] || len(cfg.ModelEffortOverrides[ref]) != 0 || cfg.ModelTiers[ref] != "priority" || !cfg.ModelFastOffered[p.ID+"/other"] {
		t.Fatal("reset removed a speed setting or another model's capabilities")
	}
}

func TestProviderCapabilitiesConflictAndRollback(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"one"}, nil)
	p := read()
	ref := p.ID + "/one"
	if err := provider.SetModelReasonless(ref, true); err != nil {
		t.Fatal(err)
	}
	rows := preferenceRows(p, settings.Ref(), "one")
	rows[0].value.levels, rows[0].value.fast = "medium,high", true
	d := newProviderModelDraft(p)
	d.stagePreferences(rows)
	patch := modelPreferencePatch{ref: d.view.preferences["one"]}
	failure := errors.New("write failed")
	err := patch.save(func() error {
		if settings.Ref().ModelReasonless[ref] || !settings.Ref().ModelFastOffered[ref] {
			t.Fatal("levels or speed not applied")
		}
		return failure
	})
	if !errors.Is(err, failure) || !settings.Ref().ModelReasonless[ref] || len(settings.Ref().ModelEffortOverrides[ref]) > 0 || settings.Ref().ModelFastOffered[ref] {
		t.Fatal("could not restore disabled reasoning and previous capabilities", err)
	}
	if err := provider.SetModelFastOffered(ref, true); err != nil {
		t.Fatal(err)
	}
	if err := d.save(t.Context()); !errors.Is(err, core.ErrChanged) || !settings.Ref().ModelFastOffered[ref] || !settings.Ref().ModelReasonless[ref] {
		t.Fatal("stale capability edit applied", err)
	}
}

func TestProviderCapabilitiesFollowDraftAPI(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"one"}, nil)
	p := read()
	live, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Responses = live.Chat
	rows := preferenceRows(p, settings.Ref(), "one")
	prepareCapabilities(live, []catalog.Model{{ID: "one", Efforts: []string{"high"}}}, rows)
	r := &rows[0]
	r.value.api = string(provider.Chat)
	if slices.Contains(r.supportedLevels(), provider.PersistentEffort) {
		t.Fatal("Chat offered Persistent")
	}
	r.value.api = string(provider.Responses)
	r.toggleLevel(provider.PersistentEffort)
	if r.value.levels != "high,persistent" {
		t.Fatal(r.value.levels)
	}
	change := preferenceChange{before: r.saved, after: r.value}
	if err := change.validateCapabilities(live, "one"); err != nil {
		t.Fatal(err)
	}
	sheet := modelPreferenceSheet(p, rows, modelProtocolOptions(live))
	if issue := sheet.Validate(); issue != "" {
		t.Fatal(issue)
	}
	r.value.api = string(provider.Chat)
	if sheet.Validate() == "" {
		t.Fatal("no warning after changing the draft API")
	}
	change.after.api = string(provider.Chat)
	if !errors.Is(change.validateCapabilities(live, "one"), core.ErrChanged) {
		t.Fatal("saved a new Persistent override on Chat")
	}
}

func TestProviderCapabilitiesKeepImportedAlias(t *testing.T) {
	p := modelFixture(t, "http://127.0.0.1:1", []string{"one"}, nil)()
	ref := p.ID + "/one"
	cfg := &settings.Settings{ModelNames: map[string]string{ref: "Old  name"}}
	rows := preferenceRows(p, cfg, "one")
	rows[0].value.fast = true
	d := newProviderModelDraft(p)
	d.stagePreferences(rows)
	if d.view.preferences["one"].after.name != "Old  name" {
		t.Fatal("a capability edit rewrote the imported name")
	}
}
