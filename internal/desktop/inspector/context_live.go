package inspector

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// gui.Handler(nil, server) changes the gateway for the entire process.
// Take one snapshot per background read instead. A history hit on a pinned
// request needs no live lookup, and a miss and its timeline share one read.
func contextTrace(ctx context.Context, run *core.LocalGateway) func() []gateway.Route {
	return sync.OnceValue(func() []gateway.Route {
		if ctx.Err() != nil {
			return nil
		}
		if run != nil && run.Server != nil {
			return run.Server.Trace(ctx, 0, 0).Routes
		}
		if datadir.Independent() {
			return nil
		}
		// OwnerTrace enforces Magpie's loopback and owner response checks.
		// An unavailable owner must not hold up local history for a full poll.
		lookup, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		state, ok := gateway.OwnerTrace(lookup, 0, 0)
		if !ok {
			return nil
		}
		return state.Routes
	})
}

func contextAgentName(agent string) string {
	if agent == "other" || strings.EqualFold(agent, "Mozilla") || usage.IsLibrary(agent) {
		return "scripts"
	}
	return agent
}

func hasContextHash(hashes, agent, key string) bool {
	if hashes == "" || agent == "" || key == "" {
		return false
	}
	hash := stats.SessionID(agent, key)
	for h := range strings.SplitSeq(hashes, usage.PickSep) {
		if strings.TrimPrefix(h, "gateway-") == hash {
			return true
		}
	}
	return false
}

// SessionHashes includes the native Agent and the App that ran it. An
// identical raw session ID under another agent alone is never a match.
func matchesContextSession(f core.ContextTarget, agent, key string) bool {
	return f.Key == key && matchesContextAgent(f, agent)
}

func matchesContextAgent(f core.ContextTarget, agent string) bool {
	return agent == f.Agent || strings.Contains(f.Hash, usage.PickSep) && hasContextHash(f.Hash, f.Agent, f.Key) && hasContextHash(f.Hash, agent, f.Key)
}

func contextTargetByHash(f core.ContextTarget, routes []gateway.Route) core.ContextTarget {
	for i := range routes {
		r := &routes[i]
		if !r.Done || r.Sub != "" || r.Kind != "" || r.Agent == "" {
			continue
		}
		key := contextRouteSession(r)
		if hasContextHash(f.Hash, r.Agent, key) {
			f.Key, f.Agent = key, contextAgentName(r.Agent)
			break
		}
	}
	return f
}

type contextSpan struct {
	start, end time.Time // history day boundaries, end exclusive
}

func contextDay(t time.Time) time.Time {
	t = t.In(gateway.HistoryZone())
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func (span contextSpan) includes(t time.Time) bool {
	return !t.Before(span.start) && t.Before(span.end)
}

// Only completed route identities survive a refresh. In particular a
// TraceState can retain account details and must not be part of the view.
type contextVersion struct {
	ID, Seq int64
	Time    time.Time
}

func readContextReport(ctx context.Context, days int, prev *ContextReport, recent func() []gateway.Route) (*ContextReport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	today := contextDay(time.Now())
	span := contextSpan{today.AddDate(0, 0, 1-days), today.AddDate(0, 0, 1)}
	routes := recent()
	var versions []contextVersion
	for i := range routes {
		r := &routes[i]
		if r.Done && r.ID > 0 && r.Agent != "" && span.includes(r.Time) {
			// A reply may have reached the session file since the previous
			// read even though the in-memory route has not changed.
			if r.Agent == "dsh" && r.Session == "" && r.ResponseID != "" {
				prev = nil
			}
			versions = append(versions, contextVersion{r.ID, r.Seq, r.Time.UTC()})
		}
	}
	if prev != nil && !slices.Equal(prev.recent, versions) {
		prev = nil
	}
	q := url.Values{"days": {strconv.Itoa(days)}}
	response, err := magpieapi.Local.Get(ctx, "context", q, "")
	if err != nil {
		return nil, err
	}
	report, err := decodeContextReport(response.Body, prev)
	if err != nil || report == prev || len(versions) == 0 {
		return report, err
	}
	report.recent = versions
	rows, err := span.changedRows(ctx, routes, report.Sessions, nil)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		mergeContextReport(report, rows)
	}
	return report, ctx.Err()
}

func readContextSession(ctx context.Context, f core.ContextTarget, routes []gateway.Route) (*ContextSession, error) {
	q := url.Values{"agent": {f.Agent}, "id": {f.Key}}
	span := contextSpan{contextOldestDay(), contextDay(time.Now()).AddDate(0, 0, 1)}
	// The file's last timestamp can still be yesterday when a session
	// resumes after midnight. Extend only for this session's own turns.
	for i := range routes {
		r := &routes[i]
		if f.Last.IsZero() || !r.Time.After(f.Last) || !span.includes(r.Time) {
			continue
		}
		if r.Done && r.Kind == "" && r.Sub == "" && matchesContextSession(f, contextAgentName(r.Agent), contextRouteSession(r)) {
			f.Last = r.Time
		}
	}
	if !f.First.IsZero() {
		q.Set("from", f.First.Format(time.RFC3339Nano))
		if f.First.After(span.start) {
			span.start = contextDay(f.First)
		}
	}
	if !f.Last.IsZero() {
		q.Set("to", f.Last.Format(time.RFC3339Nano))
		if f.Last.Before(span.end) {
			span.end = contextDay(f.Last).AddDate(0, 0, 1)
		}
	}
	var reply struct{ Session *ContextSession }
	if err := magpieapi.Local.Call(ctx, "context/session", q, nil, &reply); err != nil {
		return nil, err
	}
	var base []ContextSession
	if s := reply.Session; s != nil && s.Agent == f.Agent && s.Key == f.Key {
		base = []ContextSession{*s}
	} else {
		reply.Session = nil
	}
	rows, err := span.changedRows(ctx, routes, base, &f)
	if err != nil || len(rows) == 0 {
		return reply.Session, err
	}
	_, series := contextSeries(rows, 1000)
	if len(series) == 0 {
		return nil, nil
	}
	s := &series[0]
	if reply.Session != nil {
		s.Title = reply.Session.Title
	}
	if s.Title == "" {
		s.Title = f.Title
	}
	return s, ctx.Err()
}
