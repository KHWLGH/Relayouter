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

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func stageProviderModels(t *testing.T, v *providerEditor, ids ...string) {
	t.Helper()
	v.modelPanel = &providerModelPanel{draft: newProviderModelDraft(ProviderInfo{ID: v.id})}
	if err := v.modelPanel.draft.addInput(strings.Join(ids, "\n")); err != nil {
		t.Fatal(err)
	}
}

func TestProviderOptionsAddPartialResults(t *testing.T) {
	testenv.IsolateAccounts(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/models" || r.Method != http.MethodGet {
			t.Error("unexpected model-list probe")
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-good" {
			http.Error(w, "synthetic-private-response", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"server-model"}]}`)
	}))
	defer server.Close()
	cfg := settings.Load()
	cfg.PicksJoin = []string{"fixture-agent", "other-agent"}
	cfg.PickedModels = map[string][]string{"fixture-agent": {"old/kept"}, "static-agent": {"old/kept"}}
	if settings.Save(cfg) != nil {
		t.Fatal("isolated pick settings failed")
	}
	// Add will allocate another ID. Neither the list nor the picks may end
	// up under the originally requested ID.
	p := provider.Provider{ID: "fixture", Name: "Fixture", Chat: server.URL + "/v1", Key: "synthetic-original"}
	if provider.Save(p) != nil {
		t.Fatal("ID collision fixture failed")
	}
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.name, v.id = true, p.Name, p.ID
	v.field("chat").text = p.Chat + "/chat/completions"
	v.key = "synthetic-good, synthetic-bad"
	stageProviderModels(t, v, "manual-model")
	id, notice, err := v.addProvider(t.Context())
	if err != nil || id == p.ID || !strings.Contains(notice, "读取 1 个模型") || !strings.Contains(notice, "1/2 把密钥未读") ||
		strings.Contains(notice, "synthetic") || calls.Load() != 2 {
		t.Fatal("a partial list was lost, disclosed or returned as a failed addition")
	}
	got := savedProviderOptions(t, id)
	if len(got.Keys) != 1 || len(got.AccountModels) != 0 || !slices.Equal(got.Models, []string{"manual-model"}) ||
		savedProviderOptions(t, p.ID).Key != p.Key {
		t.Fatal("a failed list narrowed an unknown key or replaced the other provider")
	}
	picks := settings.Load().PickedModels
	if !slices.Contains(picks["fixture-agent"], id+"/manual-model") || len(picks["fixture-agent"]) != 2 ||
		!slices.Equal(picks["static-agent"], []string{"old/kept"}) || picks["other-agent"] != nil {
		t.Fatal("explicit models were not joined to precisely the opted-in agent")
	}
	v.key, v.modelPanel = "synthetic-bad-1,synthetic-bad-2", nil
	id, notice, err = v.addProvider(t.Context())
	if err != nil || !strings.Contains(notice, "2/2 把密钥未读") || !strings.Contains(notice, "重新拉取") ||
		strings.Contains(notice, "synthetic") || len(savedProviderOptions(t, id).Keys) != 1 {
		t.Fatal("failed fetch did not leave a retryable saved provider")
	}
	calls.Store(0)
	v.listOff, v.key = true, "synthetic-no-list, synthetic-none"
	id, _, err = v.addProvider(t.Context())
	if err != nil || !savedProviderOptions(t, id).ListOff || calls.Load() != 0 {
		t.Fatal("disabled lists triggered a model request")
	}
	v.listOff, v.key = false, "synthetic-only, synthetic-only"
	id, _, err = v.addProvider(t.Context())
	if err != nil || savedProviderOptions(t, id).Key != "synthetic-only" || calls.Load() != 0 {
		t.Fatal("duplicate copies of one key triggered a multi-key request")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v.key, v.id = "synthetic-1, synthetic-2", "cancelled"
	if id, _, err = v.addProvider(ctx); !errors.Is(err, context.Canceled) || id != "" || calls.Load() != 0 {
		t.Fatal("cancelled form continued")
	}
	if _, err := provider.Find(v.id); err == nil {
		t.Fatal("cancelled form wrote a provider")
	}
}

func TestProviderOptionsAddRecheck(t *testing.T) {
	testenv.IsolateAccounts(t)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("stale or cancelled draft contacted a server")
	}))
	defer server.Close()
	p := provider.Provider{
		ID: "changed", Name: "Fixture", Chat: server.URL + "/v1", Key: "synthetic-key",
		Keys: []provider.KeyAccount{{Key: "synthetic-other"}},
	}
	if provider.Save(p) != nil {
		t.Fatal("recheck fixture failed")
	}
	for _, change := range []func(*provider.Provider){
		func(q *provider.Provider) { q.Key = "synthetic-was" },
		func(q *provider.Provider) { q.Chat = "http://127.0.0.1:4350/v1" },
		func(q *provider.Provider) { q.Chat = server.URL + "/other/v1" },
		func(q *provider.Provider) { q.ModelsURL = server.URL + "/other" },
		func(q *provider.Provider) { q.Proxy = "direct" },
	} {
		q := p
		change(&q)
		if note := addedProviderNotice(t.Context(), p.ID, &q, false); !strings.Contains(note, "配置已变化") || strings.Contains(note, "synthetic") {
			t.Fatal("a stale submission was not detected")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !strings.Contains(addedProviderNotice(ctx, p.ID, &p, false), "取消") || len(savedProviderOptions(t, p.ID).Keys) != 1 {
		t.Fatal("post-save cancellation lost the added provider")
	}
}
