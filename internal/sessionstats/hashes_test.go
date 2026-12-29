package sessionstats

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestSessionHashes(t *testing.T) {
	hash := stats.SessionID
	s := LocalConversation{Session: sessions.Session{
		Agent: "raft", App: "cindy", ID: "main",
		Copies: []string{"copy", "main", ""}, Subs: []string{"copy", "child"},
	}}
	want := strings.Join([]string{
		hash("raft", "main"), hash("pi", "main"), hash("cindy", "main"),
		hash("raft", "copy"), hash("raft", "child"),
	}, usage.PickSep)
	if s.Hash() != hash("raft", "main") || SessionHashes(&s.Session) != want {
		t.Fatal("missing, reordered or duplicate session keys", SessionHashes(&s.Session))
	}
	if SessionHashes(nil) != "" || SessionHashes(&sessions.Session{Agent: "codex"}) != "" {
		t.Fatal("invalid session generated a filter")
	}
	z := sessions.Session{Agent: "zcode", ID: "sess_main", Subs: []string{"sess_subagent_agent_child"}}
	want = strings.Join([]string{
		hash("zcode", "sess_main"), hash("zcode", "sess_subagent_agent_child"),
		hash("zcode", "child"), hash("zcode", "main"),
	}, usage.PickSep)
	if SessionHashes(&z) != want {
		t.Fatal("missing bare request IDs")
	}
}

func TestActivityHashIndexFollowsDelta(t *testing.T) {
	old := &ActivityList{Sessions: []LocalConversation{
		{Session: sessions.Session{Agent: "claude", App: "claude-desktop", ID: "a", Copies: []string{"copy"}}},
		{Session: sessions.Session{Agent: "raft", ID: "b"}},
	}}
	old.byHash = old.hashIndex()
	var next ActivityList
	if err := next.applyDelta([]byte(`{"sessions":[{"agent":"codex","id":"c","app":"cindy"},[0,1]]}`), old); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		list            *ActivityList
		agent, id, want string
	}{
		{old, "pi", "b", "b"}, {old, "cindy", "c", ""},
		{&next, "pi", "b", ""}, {&next, "cindy", "c", "c"},
		{&next, "claude", "copy", "a"}, {&next, "claude-desktop", "a", "a"},
	} {
		s, ok := tc.list.SessionByHash(stats.SessionID(tc.agent, tc.id))
		if ok != (tc.want != "") || s.ID != tc.want {
			t.Fatalf("%s/%s resolved to %q", tc.agent, tc.id, s.ID)
		}
	}
}
