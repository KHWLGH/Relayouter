package sessionstats

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func TestSessionDeltaRecovery(t *testing.T) {
	const full = `{"sessions":[{"agent":"codex","id":"a"},{"agent":"codex","id":"b"},{"agent":"claude","id":"c"}]}`
	const delta = `{"sessions":[[2,1],{"agent":"codex","id":"d"},[0,1]]}`
	const refreshed = `{"sessions":[{"agent":"claude","id":"c"},{"agent":"codex","id":"d"},{"agent":"codex","id":"a"}]}`
	saved := magpieapi.Local
	t.Cleanup(func() { magpieapi.Local = saved })
	for _, tc := range []struct {
		name, format, body string
		retry, badFull     bool
	}{
		{"reorder-add-remove", "sessions", delta, false, false},
		{"range-past-end", "sessions", `{"sessions":[[2,2]]}`, true, false},
		{"missing-entry", "sessions", `{"sessions":[null]}`, true, false},
		{"unknown-delta", "next-format", delta, true, false},
		{"incomplete", "sessions", `{}`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests int
			magpieapi.Local.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.URL.Path != "/api/sessions" || r.URL.Query().Get("effort") != "0" {
					t.Fatal("unexpected request", r.URL)
				}
				had := r.Header.Get("X-Magpie-Had")
				switch requests {
				case 1:
					if had != "" {
						t.Fatal("unexpected initial tag")
					}
					w.Header().Set("X-Magpie-Tag", "initial")
					fmt.Fprint(w, full)
				case 2:
					if had != "initial" {
						t.Fatal("lost previous tag")
					}
					w.Header().Set("X-Magpie-Tag", "current")
					w.Header().Set("X-Magpie-Delta", tc.format)
					fmt.Fprint(w, tc.body)
				case 3:
					if !tc.retry || had != "" {
						t.Fatal("expected one untagged recovery")
					}
					w.Header().Set("X-Magpie-Tag", "current")
					if tc.badFull {
						w.Header().Set("X-Magpie-Delta", tc.format)
					}
					fmt.Fprint(w, refreshed)
				default:
					t.Fatal("unbounded fallback")
				}
			})
			old, err := ReadActivityList(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			next, err := ReadActivityList(t.Context(), old)
			if old.tag != "initial" || len(old.Sessions) != 3 || old.Sessions[0].ID != "a" || old.Sessions[1].ID != "b" {
				t.Fatal("a visible snapshot was changed")
			}
			if tc.badFull {
				if next != nil || err == nil {
					t.Fatal("published an unusable recovery")
				}
				return
			}
			if err != nil || next.tag != "current" || (requests == 3) != tc.retry {
				t.Fatal("recovery", err, requests)
			}
			var ids []string
			for _, s := range next.Sessions {
				ids = append(ids, s.ID)
			}
			if !slices.Equal(ids, []string{"c", "d", "a"}) {
				t.Fatal("reordered session rows", ids)
			}
		})
	}
}

func TestSessionEmptyList(t *testing.T) {
	saved := magpieapi.Local
	t.Cleanup(func() { magpieapi.Local = saved })
	body := `{"sessions":[]}`
	magpieapi.Local.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Magpie-Had") != "" {
			w.Header().Set("X-Magpie-Delta", "sessions")
		}
		fmt.Fprint(w, body)
	})
	old := &ActivityList{tag: "previous", Sessions: []LocalConversation{{Name: "previous"}}}
	for _, prev := range []*ActivityList{nil, old} {
		list, err := ReadActivityList(t.Context(), prev)
		if err != nil || list == nil || len(list.Sessions) != 0 || len(old.Sessions) != 1 {
			t.Fatal("valid empty list", err)
		}
	}
	for _, invalid := range []string{`{}`, `{"sessions":[null]}`, `{"sessions":[{"agent":"codex"}]}`} {
		body = invalid
		if list, err := ReadActivityList(t.Context(), old); err == nil || list != nil {
			t.Fatal("invalid full response replaced an existing list", body)
		}
	}
}
