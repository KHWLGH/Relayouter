package sessionstats

import (
	"strings"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// SessionHashes is the request filter for a conversation. The first key is
// its own file identity, followed by the other names the gateway can see.
func SessionHashes(s *sessions.Session) string {
	if s == nil || s.Agent == "" || s.ID == "" {
		return ""
	}
	var hashes []string
	seen := make(map[string]bool)
	sessions.EachGatewayKey(s, func(agent, id string) bool {
		if hash := stats.SessionID(agent, id); hash != "" && !seen[hash] {
			seen[hash] = true
			hashes = append(hashes, hash)
		}
		return true
	})
	return strings.Join(hashes, usage.PickSep)
}

// Build the reverse index on the new snapshot, never on a previous list
// which may still be on screen while the delta is being read.
func (l *ActivityList) hashIndex() map[string]int {
	index := make(map[string]int, len(l.Sessions))
	for i := range l.Sessions {
		s := &l.Sessions[i]
		sessions.EachGatewayKey(&s.Session, func(agent, id string) bool {
			hash := stats.SessionID(agent, id)
			old, exists := index[hash]
			primary := agent == s.Agent && id == s.ID
			if hash != "" && (!exists || !s.Gateway && (primary || l.Sessions[old].Gateway)) {
				index[hash] = i
			}
			return true
		})
	}
	return index
}

// SessionByHash accepts the hash of either the file or any gateway key
// available in this activity snapshot.
func (l *ActivityList) SessionByHash(hash string) (sessions.Session, bool) {
	if l == nil || hash == "" {
		return sessions.Session{}, false
	}
	index := l.byHash
	if index == nil {
		index = l.hashIndex()
	}
	if i, ok := index[hash]; ok {
		return l.Sessions[i].Session, true
	}
	return sessions.Session{}, false
}
