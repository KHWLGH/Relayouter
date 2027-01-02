package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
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
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	mgr := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	open := func() *ui.Tester {
		e := mountedModelEditor(&mgr, read())
		e.editModelPreferences("solo")
		tt := modelSheetTester(h.sheet)
		tt.SetSize(720, 900)
		tt.Frame()
		return tt
	}
	tt := open()
	if tt.HasText("补充模型能力 solo") || !tt.HasText("支持的推理等级") {
		t.Fatal("capabilities should be part of model settings")
	}
	clickModelControl(t, tt, "推理等级 medium")
	clickModelControl(t, tt, "支持快速模式")
	saveRoutePreview(t, "model-capabilities", tt)
	if !h.sheet.Dirty() || settings.Ref().ModelFastOffered[ref] {
		t.Fatal("capabilities were written before saving")
	}
	applyModelSheet(t, h.sheet)
	if cfg := settings.Ref(); !cfg.ModelFastOffered[ref] || !slices.Equal(cfg.ModelEffortOverrides[ref], []string{"low", "medium", "high"}) {
		t.Fatal("a single save did not persist the capabilities")
	}
	tt = open()
	clickModelControl(t, tt, "沿用供应商列表")
	if !h.sheet.Dirty() {
		t.Fatal("list reset was not tracked")
	}
	// Discard the second edit and refresh against a list with no levels.
	next, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, next)
	cfg := settings.Ref()
	if !cfg.ModelFastOffered[ref] || !cfg.ModelFastOffered[p.ID+"/other"] || cfg.ModelTiers[ref] != "priority" ||
		!slices.Equal(cfg.ModelEfforts[ref], []string{"low"}) || !slices.Equal(cfg.ModelEffortOverrides[ref], []string{"low", "medium", "high"}) {
		t.Fatal("refresh or commit lost configured levels, speed or another model")
	}
	tt = open()
	clickModelControl(t, tt, "沿用供应商列表")
	clickModelControl(t, tt, "支持快速模式")
	applyModelSheet(t, h.sheet)
	cfg = settings.Ref()
	if cfg.ModelFastOffered[ref] || len(cfg.ModelEffortOverrides[ref]) != 0 || cfg.ModelTiers[ref] != "priority" || !cfg.ModelFastOffered[p.ID+"/other"] {
		t.Fatal("reset removed a speed setting or another model's capabilities")
	}
}

func TestProviderCapabilitiesModalities(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"opaque"}, nil)
	p := read()
	ref := p.ID + "/opaque"
	m := catalog.Model{
		ID: "opaque", Context: 64000, MaxContext: 128000, Output: 8192,
		InputModalities: []string{"text", "audio", "pdf"}, OutputModalities: []string{"text", "video"},
		Images: true, ImageInput: new(false),
	}
	if err := catalog.SaveLive(p.ID, "http://127.0.0.1:1/v1", []catalog.Model{m}); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	e := mountedModelEditor(&Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}, read())
	e.editModelPreferences("opaque")
	tt := modelSheetTester(h.sheet)
	tt.SetSize(720, 900)
	tt.Frame()
	for _, label := range []string{"自动 · 不支持", "文本 · 音频 · PDF", "文本 · 视频", "128000"} {
		if !strings.Contains(strings.Join(tt.Texts(), " "), label) {
			t.Fatal("missing catalog capability", label, tt.Texts())
		}
	}
	clickModelControl(t, tt, "图片输入 opaque")
	clickModelControl(t, tt, "选择图片输入 on")
	if !strings.Contains(strings.Join(tt.Texts(), " "), "文本 · 图片 · 音频 · PDF") {
		t.Fatal("input modalities did not follow the pending override", tt.Texts())
	}
	clickModelControl(t, tt, "推理等级 high")
	applyModelSheet(t, h.sheet)
	cfg := settings.Ref()
	got := read()
	if !cfg.ModelImages[ref] || !slices.Equal(cfg.ModelEffortOverrides[ref], []string{"high"}) || got.contexts["opaque"] != 0 || got.outputs[ref] != 0 {
		t.Fatal("saving overrides also wrote detected defaults")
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
	rows[0].setLevels("medium,high")
	rows[0].value.fast = true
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

func TestProviderCapabilitiesApplyWithModelDefaults(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"opaque"}, nil)
	ref := read().ID + "/opaque"
	if err := provider.SetModelReasonless(ref, true); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	e := mountedModelEditor(&Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}, read())
	e.editModelPreferences("opaque")
	s := h.sheet
	tt := modelSheetTester(s)
	tt.SetSize(720, 1000)
	tt.Frame()
	clickModelControl(t, tt, "推理等级 high")
	clickModelControl(t, tt, "沿用供应商列表")
	if s.Dirty() {
		t.Fatal("reverting the levels left a pending change to disabled reasoning")
	}
	clickModelControl(t, tt, "推理等级 high")
	clickModelControl(t, tt, "推理等级 opaque")
	clickModelControl(t, modelSheetTester(h.sheet), "推理等级 禁用")
	h.sheet.SubmitLocal()
	tt.Frame()
	clickModelControl(t, tt, "支持快速模式")
	clickModelControl(t, tt, "服务速度 opaque")
	clickModelControl(t, modelSheetTester(h.sheet), "服务速度 Fast")
	h.sheet.SubmitLocal()
	if h.sheet != s || settings.Ref().ModelFastOffered[ref] {
		t.Fatal("a nested default was saved separately")
	}
	applyModelSheet(t, s)
	cfg := settings.Ref()
	if !cfg.ModelReasonless[ref] || !slices.Equal(cfg.ModelEffortOverrides[ref], []string{"high"}) ||
		!cfg.ModelFastOffered[ref] || cfg.ModelTiers[ref] != "priority" {
		t.Fatal("the saved capabilities or defaults did not reflect the final choices")
	}

	// Explicitly choosing Auto must survive clearing the capability override.
	e = mountedModelEditor(e.Manager, read())
	e.editModelPreferences("opaque")
	s = h.sheet
	tt = modelSheetTester(s)
	tt.SetSize(720, 1000)
	tt.Frame()
	clickModelControl(t, tt, "推理等级 opaque")
	clickModelControl(t, modelSheetTester(h.sheet), "推理等级 自动")
	h.sheet.SubmitLocal()
	tt.Frame()
	clickModelControl(t, tt, "沿用供应商列表")
	applyModelSheet(t, s)
	if cfg := settings.Ref(); cfg.ModelReasonless[ref] || len(cfg.ModelEffortOverrides[ref]) != 0 {
		t.Fatal("clearing levels reverted the explicit reasoning mode")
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
