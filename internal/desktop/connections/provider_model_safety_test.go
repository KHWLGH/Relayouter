package connections

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func seedDraftList(t *testing.T, picks, rules []string, ids ...string) (func() ProviderInfo, func(...string)) {
	t.Helper()
	server, set := testDraftServer(t, ids...)
	read := modelFixture(t, server.URL, picks, rules)
	var list []catalog.Model
	for _, id := range ids {
		list = append(list, catalog.Model{ID: id})
	}
	if err := catalog.SaveLive(read().ID, server.URL+"/v1", list); err != nil {
		t.Fatal(err)
	}
	return read, set
}

func TestProviderDraftRememberAfterAdd(t *testing.T) {
	read, _ := seedDraftList(t, []string{"alpha", "manual"}, []string{"never-*"}, "alpha", "beta")
	d := newProviderModelDraft(read())
	d.mode("listed")
	commitDraft(t, d)
	for _, id := range []string{"new1", "new2"} {
		d = newProviderModelDraft(read())
		d.mode("listed")
		if err := d.addInput(id); err != nil {
			t.Fatal(err)
		}
		commitDraft(t, d)
		p := read()
		if !p.Allowed["beta"] || !p.Allowed[id] || p.Allowed["manual"] || len(p.patterns) != 0 {
			t.Fatal(p.picks, p.patterns)
		}
	}
	d = newProviderModelDraft(read())
	for _, id := range []string{"new1", "manual", "new2"} {
		d.restorePrevious()
		if !d.view.Allowed[id] || id == "manual" && !slices.Equal(d.view.patterns, []string{"never-*"}) {
			t.Fatal(id, d.view.picks, d.view.patterns)
		}
	}
	commitDraft(t, d)
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.id, v.name, v.key = true, "from-input", "Example", "example-key"
	v.field("chat").text = "http://127.0.0.1:1/v1"
	stageProviderModels(t, v, "initial")
	v.modelPanel.input = "typed-later"
	p, err := v.proposedProvider(true)
	if err != nil || !slices.Equal(p.Models, []string{"initial", "typed-later"}) || v.modelPanel.draft.view.Allowed["typed-later"] || v.modelPanel.input == "" {
		t.Fatal("form snapshot", err, p.Models)
	}
}

func TestProviderDraftRefreshRejectedBeforeWrite(t *testing.T) {
	read, set := seedDraftList(t, []string{"a", "b"}, []string{"keep-*"}, "a", "b", "c")
	p := read()
	before, _ := liveBytes(p.ID)
	set("a", "c")
	d, err := newProviderModelDraft(p).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	set("b", "c", "unexpected")
	if err = d.save(t.Context()); err == nil {
		t.Fatal("accepted changed response")
	}
	after, _ := liveBytes(p.ID)
	got := read()
	if !bytes.Equal(before, after) || !slices.Equal(got.picks, p.picks) || len(got.away) != 0 || !slices.Equal(got.patterns, p.patterns) {
		t.Fatal("rejected refresh changed provider")
	}
	set("a", "b", "c", "extra")
	d, err = newProviderModelDraft(p).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := preferenceRows(d.view, settings.Ref(), "a")
	rows[0].value.note = "draft"
	rows[0].value.window = 10000
	d.stagePreferences(rows)
	if err := provider.SetModelNote(p.ID+"/a", "external"); err != nil {
		t.Fatal(err)
	}
	if err := d.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal(err)
	}
	after, _ = liveBytes(p.ID)
	if !bytes.Equal(before, after) || read().contexts["a"] != 0 || provider.ModelNote(p.ID, "a") != "external" || d.view.preferences["a"].after.note != "draft" {
		t.Fatal("stale form wrote catalog or lost changes")
	}
	plan := modelPublication{base: "local", list: d.fetched}
	failed := errors.New("write failed")
	if err := plan.publish(p.ID, func() error { return failed }); !errors.Is(err, core.ErrChanged) {
		t.Fatal("late catalog was overwritten", err)
	}
	plan.before = before
	if err := plan.publish(p.ID, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	after, _ = liveBytes(p.ID)
	if !bytes.Equal(before, after) {
		t.Fatal("cache rollback failed")
	}
}

func TestProviderDraftRefreshExclusions(t *testing.T) {
	read, set := seedDraftList(t, []string{"old"}, nil, "old", "other")
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.AutoInclude = []string{"new-*"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	set("old", "other", "new-a", "new-b")
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	d.toggle([]string{"new-a"}, false)
	again, err := d.preview(t.Context(), nil)
	if err != nil || again.view.Allowed["new-a"] || !again.view.Allowed["new-b"] {
		t.Fatal("repeat lost manual exclusion", err)
	}
	set("old", "other", "new-a")
	last, err := again.preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, last)
	if got := read(); got.Allowed["new-a"] || got.Allowed["new-b"] || got.away["new-b"] || !got.Allowed["old"] {
		t.Fatal(got.picks, got.away)
	}
}

func TestProviderDraftForgetOnlyCatalog(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a", "manual"}, []string{"match-*"}, "a", "b")
	p := read()
	if err := provider.SetModelNote(p.ID+"/a", "keep"); err != nil {
		t.Fatal(err)
	}
	p = read()
	if err := p.forgetFetched(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := catalog.Live(p.ID); ok {
		t.Fatal("catalog still present")
	}
	got := read()
	if !slices.Equal(p.picks, got.picks) || !slices.Equal(p.patterns, got.patterns) || provider.ModelNote(p.ID, "a") != "keep" {
		t.Fatal(got.picks, got.patterns)
	}
}

func TestProviderDraftKeyPartitions(t *testing.T) {
	var swap atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one := r.Header.Get("Authorization") == "Bearer synthetic-provider-1234"
		id := "a"
		if one == swap.Load() {
			id = "b"
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":[{"id":%q},{"id":"both"}]}`, id)
	}))
	defer server.Close()
	read := modelFixture(t, server.URL, []string{"a"}, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.Keys = []provider.KeyAccount{{Key: "synthetic-second"}}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	swap.Store(true)
	if err = d.save(t.Context()); err == nil {
		t.Fatal("accepted a change in key membership")
	}
	if _, _, ok := catalog.Live(p.ID); ok {
		t.Fatal("published rejected list")
	}
	swap.Store(false)
	commitDraft(t, d)
	got, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for key, id := range map[string]string{p.Key: "a", p.Keys[0].Key: "b"} {
		k := provider.KeyID(key)
		if own := got.AccountModels[k]; len(own) != 2 || !slices.Contains(own, id) || !slices.Contains(own, "both") {
			t.Fatal("key lost model partition", own)
		}
	}
}

func TestProviderDraftSingleModelOptions(t *testing.T) {
	read, _ := seedDraftList(t, []string{"alpha", "beta"}, nil, "alpha", "beta")
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	e := modelEditor{Manager: &d, providerModelPanel: d.modelPanel(p), info: p}
	e.draftOption("alpha", "模型备注", parameterEditor("模型备注"))
	changeModelField(t, modelSheetTester(h.sheet), "编辑模型备注", "draft note")
	h.sheet.SubmitLocal()
	e.editDraftLimit("alpha", false)
	changeModelField(t, modelSheetTester(h.sheet), "上下文窗口 alpha", "128k")
	h.sheet.SubmitLocal()
	e.editDraftProxy("alpha")
	if h.sheet.SubmitLocal == nil || h.sheet.Apply != nil {
		t.Fatal("proxy not staged")
	}
	if read().contexts["alpha"] != 0 || provider.ModelNote(p.ID, "alpha") != "" {
		t.Fatal("staging wrote provider")
	}
	commitDraft(t, e.draft)
	p = read()
	if p.contexts["alpha"] < 128000 || provider.ModelNote(p.ID, "alpha") != "draft note" {
		t.Fatal("combined save", p.contexts, provider.ModelNote(p.ID, "alpha"), e.draft.view.preferences["alpha"].after.window)
	}
	e = modelEditor{Manager: &d, providerModelPanel: &providerModelPanel{draft: newProviderModelDraft(p)}, info: p}
	d.modelPanels[p.ID] = e.providerModelPanel
	e.resetDraftOptions("alpha")
	h.sheet.SubmitLocal()
	if read().contexts["alpha"] == 0 {
		t.Fatal("reset was not staged")
	}
	commitDraft(t, e.draft)
	if p = read(); p.contexts["alpha"] != 0 || provider.ModelNote(p.ID, "alpha") != "" || !p.Allowed["alpha"] || !p.Allowed["beta"] {
		t.Fatal("reset damaged selection or left overrides")
	}
}

func TestProviderDraftNestedOptions(t *testing.T) {
	read, _ := seedDraftList(t, []string{"alpha"}, nil, "alpha", "beta")
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	e := modelEditor{Manager: &d, providerModelPanel: d.modelPanel(p), info: p}
	e.editModelPreferences("alpha")
	sheet := h.sheet
	tt := modelSheetTester(sheet)
	changeModelField(t, tt, "模型别名 alpha", "display")
	clickModelControl(t, tt, "模型操作 alpha")
	clickModelControl(t, tt, "模型参数")
	clickModelControl(t, tt, "模型备注")
	if h.sheet == sheet || h.sheet.SubmitLocal == nil {
		t.Fatal("no nested form")
	}
	changeModelField(t, modelSheetTester(h.sheet), "编辑模型备注", "nested")
	h.sheet.SubmitLocal()
	if h.sheet != sheet || e.draft.dirty() {
		t.Fatal("child bypassed the parent")
	}
	sheet.SubmitLocal()
	if got := e.draft.view.preferences["alpha"].after; got.name != "display" || got.note != "nested" {
		t.Fatal("lost sibling edits", got.name, got.note)
	}
	commitDraft(t, e.draft)
}

func TestProviderDraftLateEditGuard(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	p := read()
	d := newProviderModelDraft(p)
	old, err := p.currentModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := *old
	now.Contexts = map[string]int{"b": 32000}
	if err := provider.Save(now); err != nil {
		t.Fatal(err)
	}
	called := false
	err = d.withMemory(old, false, func() error { called = true; return nil })
	if called || !errors.Is(err, core.ErrChanged) || read().contexts["b"] != 32000 {
		t.Fatal("did not reject late edit", err)
	}
	old, err = provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	old.Headers = map[string]string{"X-Test": "tenant"}
	if err := provider.Save(*old); err != nil {
		t.Fatal(err)
	}
	if _, err := d.preview(t.Context(), nil); !errors.Is(err, core.ErrChanged) {
		t.Fatal("preview accepted different headers", err)
	}
}

func TestProviderDraftReconcile(t *testing.T) {
	read, set := seedDraftList(t, []string{"a"}, nil, "a", "b")
	set("a", "b", "new")
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := preferenceRows(d.view, settings.Ref(), "a")
	rows[0].value.name = "draft"
	rows[0].value.note = "unrelated"
	d.stagePreferences(rows)
	if err := provider.SetModelName(d.base.ID+"/a", "external"); err != nil {
		t.Fatal(err)
	}
	next, affected, err := d.reviewOptions(t.Context())
	if err != nil || len(affected) != 1 || affected[0].id != "a" || !slices.Equal(affected[0].conflicts, []string{"模型别名"}) || d.view.preferences["a"].after.name != "draft" {
		t.Fatal(err, affected)
	}
	if next.view.preferences["a"].after.name != "external" || next.view.preferences["a"].after.note != "unrelated" || read().modelState.vendor["new"] {
		t.Fatal("review wrote or lost draft")
	}
	commitDraft(t, next)
	if provider.ModelNote(d.base.ID, "a") != "unrelated" || settings.Ref().ModelNames[d.base.ID+"/a"] != "external" || !read().modelState.vendor["new"] {
		t.Fatal("lost concurrent edit")
	}
}

func TestProviderDraftRefreshCatalogRevision(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	p := read()
	d, err := newProviderModelDraft(p).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// IDs are identical. Another client refreshed a capability.
	if err := catalog.SaveLive(p.ID, catalog.LiveBase(p.ID), []catalog.Model{{ID: "a", ImageInput: new(true)}, {ID: "b"}}); err != nil {
		t.Fatal(err)
	}
	before, err := liveBytes(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale metadata accepted", err)
	}
	after, err := liveBytes(p.ID)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("overwrote external refresh", err)
	}
}

func TestProviderDraftReviewFields(t *testing.T) {
	// Conflicts are grouped by editor, without exposing a request credential.
	change := preferenceChange{before: modelOverrides{price: "base"}, after: modelOverrides{
		headers: "draft-secret", price: "draft", name: "same", output: 8192, levels: "low,high", note: "mine",
	}}
	saved := modelOverrides{headers: "saved-secret", price: "published", name: "same", output: 4096, off: true, window: 65536}
	var review modelOptionReview
	updated := change.reconcile(saved, &review)
	if !slices.Equal(review.conflicts, []string{"推理等级", "模型请求头", "单模型价格", "最大输出"}) {
		t.Fatal(review.conflicts)
	}
	want := saved
	want.note = "mine"
	if updated.before != saved || updated.after != want {
		t.Fatal("review lost saved fields or an unrelated draft change")
	}
}
