package connections

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func testDraftServer(t *testing.T, ids ...string) (*httptest.Server, func(...string)) {
	t.Helper()
	var data atomic.Value
	set := func(list ...string) { data.Store(slices.Clone(list)) }
	set(ids...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var models []map[string]string
		for _, id := range data.Load().([]string) {
			models = append(models, map[string]string{"id": id})
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": models})
	}))
	t.Cleanup(server.Close)
	return server, set
}

func commitDraft(t *testing.T, d *providerModelDraft) {
	t.Helper()
	if err := d.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
}

func TestProviderDraftReversibleModes(t *testing.T) {
	server, _ := testDraftServer(t, "a", "gpt-1", "alt-1", "b")
	rules := []string{"gpt-*", "alt-*"}
	read := modelFixture(t, server.URL, []string{"a", "manual"}, rules)
	base := read()
	p, err := provider.Find(base.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.AutoInclude = []string{"new-*"}
	p.Contexts = map[string]int{"a": 8192}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := catalog.Live(base.ID); ok {
		t.Fatal("preview published a live catalog")
	}
	if d.view.matched["gpt-1"] != true || !d.view.Allowed["alt-1"] || !d.view.hand["manual"] {
		t.Fatal("incomplete preview")
	}
	clone := d.clone()
	clone.toggle([]string{"manual", "gpt-1"}, false)
	if !d.view.Allowed["manual"] || clone.view.Allowed["manual"] || !clone.view.Allowed["gpt-1"] || !slices.Equal(clone.view.patterns, rules) {
		t.Fatal("draft mutated the source, or unchecking one item erased rules")
	}
	d.setListing("grouped")
	commitDraft(t, d)
	for _, mode := range []string{"best", "free", "listed", "none"} {
		d = newProviderModelDraft(read())
		d.mode(mode)
		commitDraft(t, d)
		if got := read(); got.Mode != mode || len(got.picks)+len(got.patterns) != 0 || got.listing != "grouped" {
			t.Fatalf("failed mode %s: %v", mode, got.Mode)
		}
		d = newProviderModelDraft(read())
		d.mode("selected")
		if !d.view.Allowed["manual"] || !d.view.matched["alt-1"] || !d.view.matched["gpt-1"] {
			t.Fatalf("lost parked selection after %s", mode)
		}
		commitDraft(t, d)
		got := read()
		if !slices.Equal(got.picks, []string{"a", "manual"}) || !slices.Equal(got.patterns, rules) || !slices.Equal(got.modelState.auto, []string{"new-*"}) || got.contexts["a"] != 8192 {
			t.Fatal("lost model configuration", got.picks, got.patterns)
		}
	}
	d = newProviderModelDraft(read())
	d.toggle([]string{"manual"}, false)
	commitDraft(t, d)
	if got := read(); got.Allowed["manual"] || !got.hand["manual"] || !slices.Contains(modelIDs(got.AllModels), "manual") {
		t.Fatal("unchecking a manual ID removed its record")
	}
	d = newProviderModelDraft(read())
	d.remove("manual")
	commitDraft(t, d)
	if got := read(); slices.Contains(modelIDs(got.AllModels), "manual") {
		t.Fatal("explicit remove did not forget the manual ID")
	}
	data, err := os.ReadFile(memoryPath())
	if err != nil || strings.Contains(string(data), p.Key) || strings.Contains(string(data), server.URL) {
		t.Fatal("an endpoint or credential was written to the saved selection", err)
	}
}

func TestProviderDraftLastDelistedRecovers(t *testing.T) {
	server, set := testDraftServer(t, "first", "second")
	read := modelFixture(t, server.URL, nil, nil)
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	d.toggle([]string{"first"}, true)
	if !slices.Equal(d.view.picks, []string{"first"}) || d.view.Allowed["second"] {
		t.Fatal("clicking a default chip did not pick just it")
	}
	commitDraft(t, d)
	set("second")
	d, err = newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !d.view.away["first"] || len(d.view.Models) != 0 || !slices.Equal(d.missing, []string{"first"}) || !read().Allowed["first"] {
		t.Fatal("preview discarded or published a missing pick")
	}
	commitDraft(t, d)
	got := read()
	if got.Mode != "selected" || !got.away["first"] || got.Allowed["second"] {
		t.Fatal("last delisted model exposed defaults", got.Mode, got.away, got.Models)
	}
	d = newProviderModelDraft(got)
	d.mode("free")
	commitDraft(t, d)
	d = newProviderModelDraft(read())
	d.mode("selected")
	commitDraft(t, d)
	got = read()
	if got.Mode != "selected" || !got.away["first"] || got.Allowed["second"] {
		t.Fatal("mode switch forgot a delisted pick", got.Mode, got.away)
	}
	set("second", "first")
	d, err = newProviderModelDraft(got).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, d)
	if got := read(); got.away["first"] || !got.Allowed["first"] || got.Allowed["second"] {
		t.Fatal("relisted pick not restored", got.Mode, got.picks, got.away)
	}
}

func TestProviderDraftStaleCancelledOrUnreadable(t *testing.T) {
	server, _ := testDraftServer(t, "a", "b")
	read := modelFixture(t, server.URL, []string{"a"}, nil)
	d := newProviderModelDraft(read())
	d.mode("free")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.save(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if read().Mode != "selected" {
		t.Fatal("cancelled draft saved")
	}
	newer := newProviderModelDraft(read())
	newer.setListing("only")
	commitDraft(t, newer)
	if err := d.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale visibility overwritten", err)
	}
	if err := os.WriteFile(memoryPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	d = newProviderModelDraft(read())
	d.mode("none")
	if err := d.save(t.Context()); err == nil {
		t.Fatal("corrupt history overwritten")
	}
	data, _ := os.ReadFile(memoryPath())
	if string(data) != "{" || read().Mode != "selected" {
		t.Fatal("failed save destroyed an existing record")
	}
}

func TestProviderDraftNewProviderPreview(t *testing.T) {
	testenv.IsolateAccounts(t)
	server, _ := testDraftServer(t, "a", "b")
	p := provider.Provider{ID: "new-preview", Name: "New", Chat: server.URL + "/v1", Key: "only-a-test-key", NoBalanceProbe: true}
	d, err := newProviderModelDraft(ProviderInfo{ID: p.ID}).preview(t.Context(), &p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Find(p.ID); err == nil {
		t.Fatal("preview registered a provider")
	}
	if _, _, ok := catalog.Live(p.ID); ok {
		t.Fatal("preview wrote a cache entry")
	}
	d.toggle([]string{"b"}, true)
	other := p
	other.Key = "different"
	if err := d.applyNew(&other); !errors.Is(err, core.ErrChanged) {
		t.Fatal("used old preview for changed key", err)
	}
	if err := d.applyNew(&p); err != nil {
		t.Fatal(err)
	}
	id, err := provider.Add(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.afterAdd(t.Context(), id, &p); err != nil {
		t.Fatal(err)
	}
	live, err := provider.Find(id)
	if err != nil || !slices.Equal(live.Models, []string{"b"}) || len(live.Available()) != 2 {
		t.Fatal("new provider lost preview", err)
	}
}

func TestProviderDraftChatGPTManualID(t *testing.T) {
	home := testenv.IsolateAccounts(t)
	token := func(claims string) string { return "x." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".x" }
	data, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]string{
		"access_token":  token(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(24*time.Hour).Unix())),
		"id_token":      token(`{"email":"test@example.com","https://api.openai.com/auth":{"chatgpt_plan_type":"pro","chatgpt_account_id":"synthetic"}}`),
		"refresh_token": "synthetic", "account_id": "synthetic",
	}})
	if err := os.WriteFile(filepath.Join(home, "auth.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("codex", provider.CodexBase, []catalog.Model{{ID: "gpt-listed"}}); err != nil {
		t.Fatal(err)
	}
	read := func() ProviderInfo {
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		p, ok := cat.Sources["codex"]
		if !ok {
			t.Fatal("missing isolated ChatGPT subscription")
		}
		return p
	}
	d := newProviderModelDraft(read())
	if !d.view.refreshOnly {
		t.Fatal("subscription exposed stateless API fetch")
	}
	legacy, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	legacy.Models = []string{"gpt-listed", "gpt-private-test"}
	if err := provider.SavePicks(*legacy); err != nil {
		t.Fatal(err)
	}
	d = newProviderModelDraft(read())
	if d.view.Allowed["gpt-private-test"] || !d.view.away["gpt-private-test"] {
		t.Fatal("old unlisted model should be visible in the editor but unavailable")
	}
	if err := d.add([]string{"gpt-private-test"}); err != nil {
		t.Fatal(err)
	}
	commitDraft(t, d)
	p := read()
	if !p.Allowed["gpt-private-test"] || !slices.Contains(p.modelState.stored.Hand, "gpt-private-test") {
		t.Fatal("manual ChatGPT ID did not survive SavePicks", p.picks, p.modelState.stored.Hand)
	}
	d = newProviderModelDraft(p)
	d.toggle([]string{"gpt-private-test"}, false)
	commitDraft(t, d)
	p = read()
	if p.Allowed["gpt-private-test"] || !p.hand["gpt-private-test"] {
		t.Fatal("manual ID did not remain selectable")
	}
	d = newProviderModelDraft(p)
	d.toggle([]string{"gpt-private-test"}, true)
	commitDraft(t, d)
	if !read().Allowed["gpt-private-test"] {
		t.Fatal("manual ChatGPT ID could not be re-enabled")
	}
}

func TestProviderDraftJoinExplicitOnly(t *testing.T) {
	server, _ := testDraftServer(t, "new-manual", "auto-new", "old")
	read := modelFixture(t, server.URL, []string{"old"}, []string{"auto-*"})
	if err := settings.Edit(func(s *settings.Settings) error {
		s.PicksJoin = []string{"sample"}
		s.PickedModels = map[string][]string{"sample": {"keep"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	d.toggle([]string{"new-manual"}, true)
	commitDraft(t, d)
	got := settings.Load().PickedModels["sample"]
	if !slices.Equal(got, []string{"keep", d.view.ID + "/new-manual"}) {
		t.Fatal("did not join only explicit picks", got)
	}
}

func TestProviderDraftConflictDuringRefresh(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		t.Run(fmt.Sprintf("other-edit-%v", concurrent), func(t *testing.T) {
			var calls atomic.Int32
			const id = "synthetic-models"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/models" {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if calls.Add(1) > 1 {
					if !concurrent {
						fmt.Fprint(w, `{"data":[{"id":"different"}]}`)
						return
					}
					q, err := provider.Find(id)
					if err != nil {
						t.Error(err)
						http.Error(w, "read failed", 500)
						return
					}
					q.Models = append(slices.Clone(q.Models), "external")
					if err := provider.SavePicks(*q); err != nil {
						t.Error(err)
					}
				}
				fmt.Fprint(w, `{"data":[{"id":"other"}]}`)
			}))
			t.Cleanup(server.Close)
			read := modelFixture(t, server.URL, []string{"old"}, []string{"never-*"})
			if err := catalog.SaveLive(id, server.URL+"/v1", []catalog.Model{{ID: "old"}, {ID: "other"}}); err != nil {
				t.Fatal(err)
			}
			d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := d.add([]string{"new-pending"}); err != nil {
				t.Fatal(err)
			}
			if err := d.save(t.Context()); err == nil {
				t.Fatal("accepted a different list or replaced another editor's change")
			}
			got := read()
			if (!got.away["old"] && !slices.Contains(got.picks, "old")) || !slices.Equal(got.patterns, []string{"never-*"}) || slices.Contains(got.picks, "new-pending") || concurrent && !slices.Contains(got.picks, "external") {
				t.Fatal("conflict discarded selections, recovery or rules", got.picks, got.patterns, got.away)
			}
		})
	}
}

func TestProviderDraftNewProviderReusedID(t *testing.T) {
	testenv.IsolateAccounts(t)
	server, _ := testDraftServer(t, "a", "b")
	p := provider.Provider{ID: "new-preview", Name: "New", Chat: server.URL + "/v1", Key: "only-a-test-key", NoBalanceProbe: true}
	d, err := newProviderModelDraft(ProviderInfo{ID: p.ID}).preview(t.Context(), &p)
	if err != nil {
		t.Fatal(err)
	}
	other := p
	other.Key = "changed"
	if err := provider.Save(other); err != nil {
		t.Fatal(err)
	}
	if err := d.afterAdd(t.Context(), p.ID, &p); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a provider with a different key", err)
	}
	if _, _, ok := catalog.Live(p.ID); ok {
		t.Fatal("stale add form published models for a different key")
	}
}

func TestProviderDraftAutoIncludeNotManual(t *testing.T) {
	server, set := testDraftServer(t, "old", "other", "auto-1")
	read := modelFixture(t, server.URL, []string{"old"}, []string{"auto-*"})
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.AutoInclude = []string{"new-*"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, d)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.PicksJoin = []string{"sample"}
		s.PickedModels = map[string][]string{"sample": {"keep"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	set("old", "other", "auto-1", "auto-2", "new-test", "normal")
	d, err = newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !d.view.matched["auto-2"] || !d.view.Allowed["new-test"] || d.view.Allowed["normal"] {
		t.Fatal("wrong projected selection", d.view.picks, d.view.patterns)
	}
	d.toggle([]string{"normal"}, true)
	commitDraft(t, d)
	got := read()
	if !got.Allowed["new-test"] || !got.Allowed["normal"] || slices.Contains(got.picks, "auto-1") || slices.Contains(got.picks, "auto-2") || !slices.Equal(got.patterns, []string{"auto-*"}) {
		t.Fatal("refresh froze a rule or lost new picks", got.picks, got.patterns)
	}
	if joined := settings.Load().PickedModels["sample"]; !slices.Equal(joined, []string{"keep", got.ID + "/normal"}) {
		t.Fatal("auto-included ID joined the agent", joined)
	}
}

func TestProviderDraftRejectReusedHistory(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", nil, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	memory := modelMemories{p.ID: {Hand: []string{"old-manual"}}, "other": {Picks: []string{"keep"}}}
	b, _ := json.Marshal(memory)
	if err := os.WriteFile(memoryPath(), b, 0600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	d := newProviderModelDraft(ProviderInfo{})
	if err := d.afterAdd(t.Context(), p.ID, p); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a late history restore for a newly allocated ID", err)
	}
	got, err := readModelMemories()
	if err != nil || len(got) != 2 || !got[p.ID].equal(memory[p.ID]) || !got["other"].equal(memory["other"]) {
		t.Fatal("overwrote another editor's history", got, err)
	}
}

func TestProviderDraftFilteredBatchKeepsParkedModels(t *testing.T) {
	server, _ := testDraftServer(t, "a", "b", "rule-1")
	read := modelFixture(t, server.URL, []string{"a", "private-id"}, []string{"rule-*"})
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	d.mode("listed")
	commitDraft(t, d)
	d = newProviderModelDraft(read())
	if d.view.Allowed["private-id"] || !d.view.Allowed["b"] {
		t.Fatal("expected an inactive manual ID and a default chip")
	}
	// A filtered edit starts from the active offer. Previously parked
	// private models and rules must stay recoverable but inactive.
	d.toggle([]string{"b", "private-id"}, false)
	if !d.view.Allowed["a"] || d.view.Allowed["b"] || d.view.Allowed["private-id"] || !d.view.Allowed["rule-1"] || len(d.view.patterns) > 0 {
		t.Fatal("filtered edit woke parked models or changed unrelated selections", d.view.picks, d.view.patterns)
	}
	d.toggle([]string{"a", "rule-1", "b"}, false)
	if d.view.Mode != "none" || len(d.view.Models) > 0 {
		t.Fatal("all off reactivated a parked pick or rule")
	}
	commitDraft(t, d)
	d = newProviderModelDraft(read())
	d.restorePrevious()
	if !slices.Equal(d.view.picks, []string{"a", "private-id"}) || !slices.Equal(d.view.patterns, []string{"rule-*"}) || !d.view.matched["rule-1"] {
		t.Fatal("lost explicit picks or rules after restoring the older selection", d.view.picks, d.view.patterns)
	}
}

func BenchmarkProviderDraftBatch(b *testing.B) {
	for _, count := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			v := ProviderInfo{ID: "sample", Mode: "selected"}
			for i := range count {
				id := fmt.Sprintf("model-%d", i)
				v.AllModels = append(v.AllModels, widgets.Item{ID: id, Name: id})
			}
			ids := modelIDs(v.AllModels)
			base := newProviderModelDraft(v)
			b.ReportAllocs()
			for b.Loop() {
				d := base.clone()
				d.toggle(ids, true)
				if len(d.view.Models) != count {
					b.Fatal(len(d.view.Models))
				}
			}
		})
	}
}
