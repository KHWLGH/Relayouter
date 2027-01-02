package connections

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestConnectionModelPreviewEditor(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/tenant/v1/models" {
			t.Error("did not preview the edited path")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer synthetic-provider-1234":
			fmt.Fprint(w, `{"data":[{"id":"first"}]}`)
		case "Bearer synthetic-second":
			fmt.Fprint(w, `{"data":[{"id":"second"}]}`)
		default:
			t.Error("queried an unexpected or disabled key")
		}
	}))
	t.Cleanup(server.Close)
	read := modelFixture(t, server.URL, []string{"saved"}, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.Keys = []provider.KeyAccount{{Key: "synthetic-second"}, {Key: "synthetic-off", Off: true}}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editAddresses(p.ID)
	form := h.sheet
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { form.Body(c) })
	}, 580, 790)
	changeModelField(t, tt, "OpenAI Chat", server.URL+"/tenant/v1")
	clickModelControl(t, tt, "拉取模型")
	if calls.Load() != 0 || h.sheet == form || h.sheet.Problem() == "" {
		t.Fatal("missing confirmation", form.Issue)
	}
	clickModelControl(t, modelSheetTester(h.sheet), previewAuthorization)
	applyModelSheet(t, h.sheet)
	tt.Frame()
	if calls.Load() != 2 || !tt.HasText("first") || !tt.HasText("second") || !form.Dirty() {
		t.Fatal("preview lost the draft or the merged list", tt.Texts())
	}
	clickModelControl(t, tt, "移除拉取结果")
	if tt.HasText("first") || !form.Dirty() {
		t.Fatal("closing the preview discarded the edits")
	}
}

func TestConnectionOneClickFetchRejectsNewerDirectory(t *testing.T) {
	server, _ := testDraftServer(t, "a", "from-form")
	read := modelFixture(t, server.URL, []string{"a"}, nil)
	id := read().ID
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editAddresses(id)
	form := h.sheet
	tt := modelSheetTester(form)
	clickModelControl(t, tt, "拉取模型")
	if h.sheet.Opened == nil {
		t.Fatal("saved connection unnecessarily requested authorization")
	}
	h.sheet.Opened()
	tt.Frame()
	if h.sheet != form || !form.Dirty() || !tt.HasText("from-form") || tt.HasText("保存连接后带回模型草稿") {
		t.Fatal("fetch should return directly to the edited form")
	}
	changeModelField(t, tt, "显示名称", "New name")
	if err := catalog.SaveLive(id, server.URL+"/v1", []catalog.Model{{ID: "from-magpie"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale directory was not rejected", err)
	}
	if got := read(); got.Name == "New name" || !slices.Contains(modelIDs(got.AllModels), "from-magpie") {
		t.Fatal("stale directory overwrote the connection or Magpie's update")
	}
	clickModelControl(t, tt, "移除拉取结果")
	applyModelSheet(t, form)
	if got := read(); got.Name != "New name" || !slices.Contains(modelIDs(got.AllModels), "from-magpie") {
		t.Fatal("saving only the edited name lost the new directory")
	}
}

func TestConnectionModelPreviewMatchesModelPage(t *testing.T) {
	read, set := seedDraftList(t, []string{"a"}, nil, "a", "b")
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.AutoInclude = []string{"new-*"}
	if err = provider.SavePicks(*p); err != nil {
		t.Fatal(err)
	}
	set("b", "new-x")
	check := func(d *providerModelDraft) {
		t.Helper()
		next, err := d.preview(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(next.selection.Picks, []string{"new-x"}) || !slices.Equal(next.selection.Away, []string{"a"}) {
			t.Errorf("model page proposed picks %v, delisted %v", next.selection.Picks, next.selection.Away)
		}
	}
	check(newProviderModelDraft(read()))
	v := newProviderEditor(savedProviderOptions(t, p.ID))
	v.name = "Updated"
	s, err := v.preview.review(v)
	if err != nil {
		t.Fatal(err)
	}
	applyModelSheet(t, s)
	if got := read(); !got.Allowed["a"] || got.Allowed["new-x"] || got.Name == v.name {
		t.Fatal("preview published the changes before Save")
	}
	widgets.LoadDesign()
	form := &core.Sheet{}
	form.Body = func(c *ui.Context) { v.preview.row(c, nil, form, v) }
	if tt := modelSheetTester(form); !tt.HasText("a") || !tt.HasText("new-x") {
		t.Error("connection preview did not identify lost and newly listed models", tt.Texts())
	}
	if err := v.saveContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := savedProviderOptions(t, p.ID)
	if got.Name != v.name || !slices.Equal(got.Models, []string{"new-x"}) || !slices.Equal(got.Delisted, []string{"a"}) || !slices.Equal(got.AutoInclude, p.AutoInclude) {
		t.Errorf("connection save wrote picks %v, delisted %v, auto-add %v", got.Models, got.Delisted, got.AutoInclude)
	}
	check(newProviderModelDraft(read()))
}

func TestConnectionModelPreviewShowsDisplacedModel(t *testing.T) {
	var ids []string
	for i := 1; i <= 30; i++ {
		ids = append(ids, fmt.Sprintf("model-%02d", i))
	}
	read, set := seedDraftList(t, nil, nil, ids...)
	before := read()
	if len(before.Models) != 24 || !before.Allowed["model-24"] {
		t.Fatal("fixture must use Magpie's capped default list")
	}
	set(append([]string{"model-00"}, ids...)...)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	modelEditFixture(d, before).fetch()
	if h.sheet.Opened != nil {
		t.Fatal("refresh applied the smaller selection without review")
	}
	if tt := modelSheetTester(h.sheet); !tt.HasText("model-24") {
		t.Error("model page omitted the displaced model", tt.Texts())
	}
	v := newProviderEditor(savedProviderOptions(t, before.ID))
	s, err := v.preview.review(v)
	if err != nil {
		t.Fatal(err)
	}
	applyModelSheet(t, s)
	form := &core.Sheet{}
	form.Body = func(c *ui.Context) { v.preview.row(c, d, form, v) }
	if tt := modelSheetTester(form); !tt.HasText("model-24") {
		t.Error("connection editor omitted the displaced model", tt.Texts())
	}
	if !read().Allowed["model-24"] {
		t.Fatal("review changed the active selection")
	}
}

func TestConnectionModelPreviewLastPickAndNewTarget(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	p := savedProviderOptions(t, read().ID)
	server, _ := testDraftServer(t, "b")
	v := newProviderEditor(p)
	v.name = "Renamed"
	v.field("chat").text = server.URL + "/v1"
	s, err := v.preview.review(v)
	if err != nil || s.Problem() == "" {
		t.Fatal("the new destination must be authorized", err)
	}
	widgets.LoadDesign()
	clickModelControl(t, modelSheetTester(s), previewAuthorization)
	applyModelSheet(t, s)
	server.Close()
	if err = v.saveContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := savedProviderOptions(t, p.ID)
	if got.Name != v.name || got.Chat != v.field("chat").text || got.Key != p.Key {
		t.Fatal("saving the last delisted pick dropped the connection edit")
	}
	if len(got.Models) != 0 || !slices.Equal(got.Delisted, []string{"a"}) || got.DelistedAt.IsZero() || len(read().Models) != 0 {
		t.Fatal("the last delisted pick must wait for relisting", got.Models, got.Delisted)
	}
}

func TestConnectionModelPreviewRejectsConcurrentPicks(t *testing.T) {
	read, set := seedDraftList(t, []string{"a"}, nil, "a", "b")
	p := savedProviderOptions(t, read().ID)
	v := newProviderEditor(p)
	v.name = "Stale"
	set("b", "c")
	s, err := v.preview.review(v)
	if err != nil {
		t.Fatal(err)
	}
	applyModelSheet(t, s)
	concurrent := *p
	concurrent.Models = []string{"b"}
	if err = provider.SavePicks(concurrent); err != nil {
		t.Fatal(err)
	}
	if err := v.saveContext(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a preview based on a different selection", err)
	}
	got := read()
	if got.Name != p.Name || !slices.Equal(got.picks, concurrent.Models) || slices.Contains(modelIDs(got.AllModels), "c") {
		t.Fatal("stale preview changed the selection, connection, or directory")
	}
}

func TestConnectionModelPreviewRollbackOnValidationFailure(t *testing.T) {
	read, set := seedDraftList(t, []string{"a"}, nil, "a", "b")
	p := savedProviderOptions(t, read().ID)
	v := newProviderEditor(p)
	set("b")
	s, err := v.preview.review(v)
	if err != nil {
		t.Fatal(err)
	}
	applyModelSheet(t, s)
	// Force Magpie's final connection validation to fail after staging
	// the waiting selection, even though the list itself was valid.
	invalid := *p
	invalid.Chat = ""
	if err = v.preview.plan.commitProvider(t.Context(), p, &invalid); err == nil || errors.Is(err, core.ErrChanged) {
		t.Fatal("expected Magpie's connection validation error", err)
	}
	got := savedProviderOptions(t, p.ID)
	p.Edited = got.Edited // Magpie stamps both the update and its rollback.
	if !sameProviderForSave(p, got) || !read().Allowed["a"] {
		t.Fatal("failed connection save changed the provider or selection")
	}
	if list, _, ok := catalog.Live(p.ID); !ok || len(list) != 2 {
		t.Fatal("failed connection save replaced the live list")
	}
}

func TestConnectionModelPreviewConsent(t *testing.T) {
	var calls atomic.Int32
	var refuse atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/draft/models" || r.Header.Get("Authorization") != "Bearer synthetic-provider-1234" || r.Header.Get("X-Preview") != "edited" {
			t.Error("unexpected list target or headers")
		}
		if refuse.Load() {
			http.Error(w, "synthetic-provider-1234", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"added-chat"},{"id":"synthetic-provider-1234"}]}`)
	}))
	t.Cleanup(server.Close)
	read := modelFixture(t, "http://127.0.0.1:1", []string{"saved"}, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "saved"}}); err != nil {
		t.Fatal(err)
	}
	v := newProviderEditor(p)
	v.field("models").text = server.URL + "/draft/models"
	v.options.headers = append(v.options.headers, &providerParam{name: "X-Preview", providerValue: providerValue{text: "edited"}})
	widgets.LoadDesign()
	var preview connectionModelPreview
	confirm := func() *core.Sheet {
		t.Helper()
		s, err := preview.review(v)
		if err != nil {
			t.Fatal(err)
		}
		if !s.Resume || !s.Transient || s.Problem() == "" {
			t.Fatal("preview must require consent")
		}
		tt := modelSheetTester(s)
		if !tt.HasText(v.field("models").text) || tt.HasText(p.Key) {
			t.Fatal("wrong target or exposed credential", tt.Texts())
		}
		clickModelControl(t, tt, previewAuthorization)
		if s.Problem() != "" {
			t.Fatal(s.Problem())
		}
		return s
	}
	denied, err := preview.review(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = denied.Apply(t.Context()); err == nil {
		t.Fatal("unconfirmed request")
	}
	review := confirm()
	if calls.Load() != 0 {
		t.Fatal("preview sent the key before confirmation")
	}
	applyModelSheet(t, review)
	if calls.Load() != 1 || !slices.Equal(preview.ids, []string{"added-chat"}) || preview.plan != nil {
		t.Fatal("preview did not filter echoed credentials", calls.Load())
	}
	if !v.detectCurrent() {
		t.Fatal("changed saved provider")
	}
	ms, _, ok := catalog.Live(p.ID)
	if !ok || len(ms) != 1 || ms[0].ID != "saved" {
		t.Fatal("published the model preview")
	}
	refuse.Store(true)
	preview.query = "keep"
	if _, err = confirm().Apply(t.Context()); err == nil || strings.Contains(err.Error(), p.Key) {
		t.Fatal("failed preview exposed an error body")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = confirm().Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored")
	}
	stale := confirm()
	next := *p
	next.Key = "rotated-synthetic-key"
	if err := provider.Save(next); err != nil {
		t.Fatal(err)
	}
	if _, err = stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("used stale credentials", err)
	}
	if calls.Load() != 2 || !slices.Equal(preview.ids, []string{"added-chat"}) || preview.query != "keep" {
		t.Fatal("overwrote a previous preview or retried the stale request")
	}
}

func TestConnectionModelPreviewGuard(t *testing.T) {
	var calls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	t.Cleanup(other.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/models", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)
	read := modelFixture(t, server.URL, []string{"saved"}, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	v := newProviderEditor(p)
	var preview connectionModelPreview
	review, err := preview.review(v)
	if err != nil || review.Problem() != "" {
		t.Fatal("unchanged list should be available", err)
	}
	if _, err := review.Apply(t.Context()); err == nil || calls.Load() != 0 {
		t.Fatal("followed a cross-origin redirect")
	}
	if v.dirty() {
		t.Fatal("preview changed draft")
	}
	for _, url := range []string{server.URL + "/v1?token=test", server.URL + "/" + p.Key, "http://guest:credential@127.0.0.1:1/"} {
		v.field("models").text = url
		if _, err := preview.review(v); err == nil || strings.Contains(err.Error(), p.Key) {
			t.Fatal("unsafe destination")
		}
	}
	v.field("models").text = ""
	v.options.proxyMode = "custom"
	v.options.proxy = providerValue{text: other.URL, replace: true}
	if _, err := preview.review(v); err == nil {
		t.Fatal("sent a saved key through a new proxy")
	}
}
