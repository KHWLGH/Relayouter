package history

import (
	"strings"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Only aliases need a second index. A native file with its own ID wins
// over an alias, and either wins over a gateway-only record.
func (book *Conversations) indexAliases(id string, s *sessions.Session) {
	sessions.EachGatewayKey(s, func(agent, key string) bool {
		if agent == s.Agent && key == s.ID {
			return true
		}
		hash := stats.SessionID(agent, key)
		if old := book.aliases[hash]; hash != "" && (old == "" || !s.Gateway && book.ByID[old].Gateway) {
			book.aliases[hash] = id
		}
		return true
	})
}

// ResolveID accepts a request hash, a multi-key filter or an existing row ID.
func (book *Conversations) ResolveID(hash string) string {
	if book == nil || hash == "" {
		return ""
	}
	if book.aliases == nil {
		book.aliases = make(map[string]string)
		for id, s := range book.ByID {
			// Preloaded catalogs can have their own row IDs.
			if primary := stats.SessionID(s.Agent, s.ID); primary != "" && id != primary && !s.Gateway {
				book.aliases[primary] = id
			}
			book.indexAliases(id, &s)
		}
	}
	for key := range strings.SplitSeq(hash, usage.PickSep) {
		if key == "" {
			continue
		}
		if _, ok := book.ByID[key]; ok {
			return key
		}
		if bare, ok := strings.CutPrefix(key, "gateway-"); ok {
			key = bare
			if _, exists := book.ByID[key]; exists {
				return key
			}
		}
		if id := book.aliases[key]; id != "" {
			return id
		}
		if _, ok := book.ByID["gateway-"+key]; ok {
			return "gateway-" + key
		}
	}
	return ""
}

// SessionByHash uses only loaded snapshots. The file listing retains
// Copies and Subs, which aren't part of the activity JSON.
func (d *Browser) SessionByHash(hash string) (sessions.Session, bool) {
	book := d.Books.Data
	for key := range strings.SplitSeq(hash, usage.PickSep) {
		if id := book.ResolveID(key); id != "" {
			return book.ByID[id], true
		}
		if activity := d.Activity.Data; activity != nil {
			if s, ok := activity.List.SessionByHash(strings.TrimPrefix(key, "gateway-")); ok {
				return s, true
			}
		}
	}
	return sessions.Session{}, false
}

// SessionHashesFor expands a representative agent and raw session ID.
func (d *Browser) SessionHashesFor(agent, id string) string {
	return d.SessionHashes(stats.SessionID(agent, id))
}

// SessionHashes expands each known conversation once, preserving unrelated
// filters and hashes that have no loaded session.
func (d *Browser) SessionHashes(hash string) string {
	if hash == "" {
		return ""
	}
	var keys []string
	seen := make(map[string]bool)
	for key := range strings.SplitSeq(hash, usage.PickSep) {
		if key == "" || seen[key] {
			continue
		}
		if s, ok := d.SessionByHash(key); ok {
			key = sessionstats.SessionHashes(&s)
		}
		for h := range strings.SplitSeq(key, usage.PickSep) {
			if h != "" && !seen[h] {
				keys = append(keys, h)
				seen[h] = true
			}
		}
	}
	return strings.Join(keys, usage.PickSep)
}
