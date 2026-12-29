package magpieapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestProviderKeyIsBoundToRow(t *testing.T) {
	const fake = "synthetic-credential-second"
	ref := provider.KeyID(fake)
	calls := 0
	client := Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var in map[string]string
		if r.Method != "POST" || r.URL.Path != "/api/provider/key" || json.NewDecoder(r.Body).Decode(&in) != nil ||
			len(in) != 2 || in["id"] != "fixture" || in["account"] != ref {
			t.Fatal("expected a request for the chosen key only")
		}
		switch calls {
		case 1:
			json.NewEncoder(w).Encode(map[string]string{"key": fake})
		case 2:
			json.NewEncoder(w).Encode(map[string]string{"key": "synthetic-credential-first"})
		default:
			http.Error(w, fake, http.StatusBadRequest)
		}
	})}
	if value, err := client.ProviderKey(t.Context(), "fixture", ""); err == nil || value != "" || calls != 0 {
		t.Fatal("an empty key ID could read the preferred credential")
	}
	if value, err := client.ProviderKey(t.Context(), "fixture", ref); err != nil || value != fake {
		t.Fatal("did not receive the chosen credential")
	}
	for range 2 {
		if value, err := client.ProviderKey(t.Context(), "fixture", ref); err == nil || value != "" || strings.Contains(err.Error(), fake) {
			t.Fatal("response exposed a mismatched credential or server error body")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.ProviderKey(ctx, "fixture", ref); !errors.Is(err, context.Canceled) || calls != 3 {
		t.Fatal("canceled read reached the handler")
	}
}

func TestProviderKeyTestsRequireMatchingAnswers(t *testing.T) {
	result := provider.Result{OK: true, Model: "m"}
	a := provider.KeyTest{ID: "a", Results: []provider.Result{result}}
	b := provider.KeyTest{ID: "b", Results: []provider.Result{{Status: 401, Model: "m"}}}
	keys := []provider.KeyTest{b, a}
	client := Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID, Account string
			Test        []string
			Every       bool
		}
		if r.Method != "POST" || r.URL.Path != "/api/provider/test" || json.NewDecoder(r.Body).Decode(&in) != nil ||
			in.ID != "fixture" || len(in.Test) != 1 || in.Test[0] != "m" {
			t.Fatal("bad upstream model test request")
		}
		if in.Every && in.Account == "" {
			json.NewEncoder(w).Encode(map[string]any{"keys": keys})
			return
		}
		if in.Every || in.Account != "b" {
			t.Fatal("single test was not pinned to the selected key")
		}
		json.NewEncoder(w).Encode(map[string]any{"results": b.Results})
	})}
	ask := func(refs ...string) (map[string]provider.Result, error) {
		return client.TestProviderKeys(t.Context(), "fixture", "m", refs)
	}
	if got, err := ask("b"); err != nil || len(got) != 1 || got["b"].Status != 401 {
		t.Fatal("missing single test answer")
	}
	if got, err := ask("a", "b"); err != nil || !got["a"].OK || got["b"].Status != 401 {
		t.Fatal("results were associated by position")
	}
	for _, replies := range [][]provider.KeyTest{
		{a}, {a, a}, {b, {ID: "c", Results: a.Results}}, {a, {ID: "b"}},
		{a, {ID: "b", Results: []provider.Result{{Model: "stale"}}}},
	} {
		keys = replies
		if got, err := ask("a", "b"); err == nil || got != nil {
			t.Fatal("accepted an incomplete, duplicate or unrelated test response")
		}
	}
}
