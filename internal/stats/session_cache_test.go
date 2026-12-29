package stats

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

func TestSessionCacheHistory(t *testing.T) {
	x := testIndex(t)
	now := time.Now().Truncate(time.Second)
	id := SessionID("codex", "session")
	var rows []usage.Row
	// A 60 percentage point drop across a page boundary, a loss of
	// reporting and several larger differences across unrelated identities.
	for i := range InputPageSize + 4 {
		r := usage.Record{NativeSession: "session", Agent: "codex", Model: "Model-A", Provider: "test", Status: 200,
			Time: now.Add(-time.Duration(i) * time.Minute), RouteID: int64(100 - i), Input: 20, CacheRead: 80}
		switch i {
		case 0:
			r.Input, r.CacheRead, r.CacheWrite = 0, 0, 50
		case 1:
			r.CacheUnknown, r.Input, r.CacheRead = true, 2000, 0
		case 3:
			r.ProviderAccount, r.Input, r.CacheRead = "different", 100, 0
		case 5:
			r.Model, r.Input, r.CacheRead = "other", 100, 0
		case 7:
			r.ProviderKeyID, r.Input, r.CacheRead = "other", 100, 0
		case 9:
			r.Input, r.CacheRead = 100, 0
		case 10:
			r.Time = now.Add(-9 * time.Minute)
		case InputPageSize - 1:
			r.Input, r.CacheRead = 400, 100
		case InputPageSize + 1:
			r.NativeSession = "another-session"
		case InputPageSize + 2:
			r.Input, r.CacheRead, r.Output = 0, 0, 50
		case InputPageSize + 3:
			r.Input, r.CacheRead, r.NativeSession, r.CacheUnknown = 30, 0, "unknown", true
		}
		rows = append(rows, usage.Row{Record: r})
	}
	if err := x.publish(t.Context(), rows, now, clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	p := allRows(t, x, Query{})
	s, err := x.SessionCache(t.Context(), p, id)
	if err != nil {
		t.Fatal(err)
	}
	if s.Known != InputPageSize || s.Unknown != 1 || s.Misses != 5 || s.Peak.Total() != 2000 || !s.Peak.Unknown {
		t.Fatalf("cache coverage %+v", s)
	}
	if s.Before.Route != 100-InputPageSize || s.After.Route != 101-InputPageSize || s.Before.HitRate() != .8 || s.After.HitRate() != .2 {
		t.Fatalf("unexpected pair %+v -> %+v", s.Before, s.After)
	}
	if hit, ok := s.HitRate(); !ok || s.Read != 1540 || s.Write != 50 || s.Input != 1160 || hit != 1540.0/2750 {
		t.Fatalf("incorrect weighted hit rate %v, %+v", hit, s)
	}
	for measure, count := range map[string]int{"cache-miss": s.Misses, "cache-unknown": s.Unknown} {
		if got := allRows(t, x, Query{Session: id, Measure: measure}).Total; got != count {
			t.Fatalf("%s filtered %d, diagnostic showed %d", measure, got, count)
		}
	}
	for _, r := range []CacheReading{s.Peak, s.Before, s.After} {
		q := Query{Session: id, Since: r.At.UnixNano(), Before: r.At.UnixNano() + 1, Route: r.Route, Model: r.Model, Provider: r.Provider}
		if got := allRows(t, x, q); got.Total != 1 || got.Rows[0].Route != r.Route {
			t.Fatalf("unreachable cache reading %+v", r)
		}
	}
	partial, err := x.SessionInputs(t.Context(), p, id, 0)
	if err != nil || !partial.More || !partial.Prompts[1].Unknown || partial.Prompts[0].Unknown || partial.Prompts[0].Total() != 50 {
		t.Fatalf("page %+v, %v", partial, err)
	}
	unknown, err := x.SessionCache(t.Context(), p, SessionID("codex", "unknown"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := unknown.HitRate(); ok || unknown.Misses != 0 || unknown.Unknown != 1 || !unknown.After.At.IsZero() {
		t.Fatalf("unknown input %+v", unknown)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := x.SessionCache(ctx, p, id); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	if err := x.publish(t.Context(), rows[:1], now.Add(time.Second), clearDigest(), probes{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := x.SessionCache(t.Context(), p, id); err == nil {
		t.Fatal("accepted stale revision")
	}
}
