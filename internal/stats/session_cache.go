package stats

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// CacheReading describes a single prompt, excluding handoffs, probes and
// requests without input. The same cache_known bit drives request filters.
type CacheReading struct {
	At                 time.Time
	Model, Provider    string
	Route              int64
	Input, Read, Write int
	Unknown            bool
}

func (r CacheReading) Total() int { return r.Input + r.Read + r.Write }

func (r CacheReading) HitRate() float64 {
	if r.Unknown || r.Total() <= 0 {
		return 0
	}
	return float64(r.Read) / float64(r.Total())
}

func cacheReading(r *Request, known bool) CacheReading {
	return CacheReading{At: r.At, Model: r.Model, Provider: r.Provider, Route: r.Route, Input: r.Input, Read: r.Read, Write: r.Write, Unknown: !known}
}

type SessionCache struct {
	Known, Unknown, Misses int
	Input, Read, Write     int
	Peak, Before, After    CacheReading
}

func (s *SessionCache) HitRate() (float64, bool) {
	return (usage.Totals{Input: s.Input, CacheRead: s.Read, CacheWrite: s.Write}).HitRate()
}

// Compare adjacent requests only within one model and upstream identity.
// Keep unknown samples in the chronology: they break a comparison instead
// of counting as misses or being silently bridged.
func comparableCacheRequests(a, b *Request) bool {
	return a.At.Before(b.At) && a.Model == b.Model && a.Served == b.Served &&
		a.Provider == b.Provider && a.Account == b.Account && a.UpstreamKey == b.UpstreamKey &&
		a.Source == b.Source && a.Remote == b.Remote
}

func (x *Index) SessionCache(ctx context.Context, p *Page, session string) (*SessionCache, error) {
	if session == "" {
		return nil, errors.New("会话参数无效")
	}
	tx, err := x.sessionRead(ctx, p)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	where, args := (Query{Session: session}).condition(p)
	rows, err := tx.QueryContext(ctx, "SELECT detail,cache_known FROM facts"+where+" AND has_input=1 ORDER BY ts DESC,id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result SessionCache
	var later Request
	var next CacheReading
	var largest float64
	for rows.Next() {
		var detail []byte
		var known bool
		if err := rows.Scan(&detail, &known); err != nil {
			return nil, err
		}
		var req Request
		if err := json.Unmarshal(detail, &req); err != nil {
			return nil, err
		}
		point := cacheReading(&req, known)
		if point.Total() > result.Peak.Total() {
			result.Peak = point
		}
		if known {
			result.Known++
			result.Input += point.Input
			result.Read += point.Read
			result.Write += point.Write
			if point.Read == 0 {
				result.Misses++
			}
			if !next.Unknown && comparableCacheRequests(&req, &later) {
				if drop := point.HitRate() - next.HitRate(); drop > largest {
					largest = drop
					result.Before, result.After = point, next
				}
			}
		} else {
			result.Unknown++
		}
		next, later = point, req
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !p.Current() {
		return nil, sql.ErrNoRows
	}
	return &result, nil
}
