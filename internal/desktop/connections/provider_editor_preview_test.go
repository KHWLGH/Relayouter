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
	clickModelControl(t, tt, "预览模型列表")
	if calls.Load() != 0 || h.sheet == form || h.sheet.Problem() == "" {
		t.Fatal("missing confirmation", form.Issue)
	}
	clickModelControl(t, modelSheetTester(h.sheet), previewAuthorization)
	applyModelSheet(t, h.sheet)
	tt.Frame()
	if calls.Load() != 2 || !tt.HasText("first") || !tt.HasText("second") || !form.Dirty() {
		t.Fatal("preview lost the draft or the merged list", tt.Texts())
	}
	clickModelControl(t, tt, "关闭预览")
	if tt.HasText("first") || !form.Dirty() {
		t.Fatal("closing the preview discarded the edits")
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
	if calls.Load() != 1 || !slices.Equal(preview.ids, []string{"added-chat"}) {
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
