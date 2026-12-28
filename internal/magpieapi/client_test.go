package magpieapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestSessionHeaders(t *testing.T) {
	for _, tag := range []string{"", "v1"} {
		client := Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("label") != "项目 A&B" || r.Header.Get("X-Magpie-Had") != tag {
				t.Fatalf("unexpected query or previous tag: %s %v", r.URL, r.Header)
			}
			w.Header().Set("X-Magpie-Same", "1")
			w.Header().Set("X-Magpie-Tag", "v2")
			w.Header().Set("X-Magpie-Delta", "sessions")
		})}
		result, err := client.Get(t.Context(), "sessions", url.Values{"label": {"项目 A&B"}}, tag)
		if err != nil {
			t.Fatal(err)
		}
		// An initial read has no prior view to reuse, even if the server says same.
		if result.Same != (tag != "") || result.Tag != "v2" || result.Delta != "sessions" {
			t.Fatalf("wrong session metadata for previous tag %q: %+v", tag, result)
		}
	}
}

func TestCancellationDuringRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		_, _ = w.Write([]byte("42"))
	})}
	var value int
	err := client.Call(ctx, "context", nil, nil, &value)
	if !errors.Is(err, context.Canceled) || value != 0 {
		t.Fatalf("canceled read published data: %d, %v", value, err)
	}
}
