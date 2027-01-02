package connections

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderEditorPublishesFetchedDirectoryOnSave(t *testing.T) {
	server, _ := testDraftServer(t, "new", "kept")
	read := modelFixture(t, server.URL+"/original", []string{"kept", "manual"}, []string{"family-*"})
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	v := newProviderEditor(p)
	v.field("chat").text = server.URL + "/v1"
	sheet, err := v.preview.review(v)
	if err != nil {
		t.Fatal(err)
	}
	clickModelControl(t, modelSheetTester(sheet), previewAuthorization)
	applyModelSheet(t, sheet)
	if _, _, ok := catalog.Live(p.ID); ok {
		t.Fatal("fetched list was published before saving the connection")
	}
	v.field("chat").text = server.URL + "/other/v1"
	if err := v.saveContext(t.Context()); err == nil {
		t.Fatal("stale list was accepted")
	}
	v.field("chat").text = server.URL + "/v1"
	server.Close() // Saving must not ask the vendor again.
	if err := v.saveContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := provider.Find(p.ID)
	if err != nil || got.Chat != v.field("chat").text || !slices.Equal(got.Models, p.Models) || !slices.Equal(got.Match, p.Match) {
		t.Fatal("publishing changed the selection or lost the connection", err)
	}
	if models, _, ok := catalog.Live(p.ID); !ok || len(models) != 2 || !slices.Contains(modelIDs(read().AllModels), "new") {
		t.Fatal("one connection save must publish the fetched directory")
	}
}

func TestDraftBatchModelAndKeyConfirmation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
			t.Error("unexpected request", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		var req struct{ Model string }
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "a" && req.Model != "b" {
			t.Error("unselected model")
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"yes"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()
	read := modelFixture(t, server.URL, []string{"a"}, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.Keys = []provider.KeyAccount{{Key: "synthetic-second"}, {Key: "synthetic-off", Off: true}}
	if err = provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	e.creating = newProviderEditor(p)
	e.creating.adding, e.creating.modelPanel = true, e.providerModelPanel
	e.form = &core.Sheet{}
	if err := e.draft.addInput("b"); err != nil {
		t.Fatal(err)
	}
	e.testDraftBatch([]string{"b"})
	if !modelSheetTester(h.sheet).HasText("1 × 2 = 2 组") {
		t.Fatal("single selected model must still show both keys")
	}
	e.testDraftBatch([]string{"a", "b"})
	if calls.Load() != 0 || !modelSheetTester(h.sheet).HasText("2 × 2 = 4 组") {
		t.Fatal("batch scope was not confirmed")
	}
	h.sheet.SubmitLocal()
	if calls.Load() != 4 || !modelSheetTester(h.sheet).HasText("可用 4   失败 0   跳过 0") {
		t.Fatal("incomplete draft test", calls.Load(), modelSheetTester(h.sheet).Texts())
	}
	if !slices.Equal(read().picks, []string{"a"}) || !e.draft.dirty() {
		t.Fatal("probe saved the draft")
	}
}

func TestProviderNamespaceGuardsHistory(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelHeaders = map[string]map[string]string{"sample/a": {"X-Fixture": "private"}}
		s.HiddenModels = map[string][]string{"codex": {"magpie/sample-2/a"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(memoryPath(), []byte(`{"sample-3":{"picks":["off"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.name, v.key = true, "Sample", "synthetic"
	v.field("chat").text = "http://127.0.0.1:1/v1"
	stageProviderModels(t, v, "a")
	id, _, err := v.addProvider(t.Context())
	if err != nil || id != "sample-4" || provider.ModelHeaders(id, "a") != nil {
		t.Fatal("used a reserved provider id", id, err)
	}
	raw, err := os.ReadFile(memoryPath())
	if err != nil || !strings.Contains(string(raw), "sample-3") || provider.ModelHeaders("sample", "a")["X-Fixture"] != "private" {
		t.Fatal("original settings lost")
	}
}
