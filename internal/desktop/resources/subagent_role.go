package resources

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"net/netip"
	"os"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// Magpie's CodexIdentity confirms the child thread and its ancestry, but
// Role there is "subagent", not the role that Codex gave this particular
// child. Read just the rollout header, never a prompt, nickname or task.
func codexThreadRole(s *sessions.Session) string {
	if s.Agent != "codex" || s.Role != "subagent" || s.ID == "" || s.ParentSession == "" ||
		s.ParentSession == s.ID || s.RootSession == "" || s.RootSession == s.ID ||
		s.WSL != "" || s.Gateway || !sessions.Reads("codex") {
		return ""
	}
	info, err := os.Lstat(s.Path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 1<<20)
	if !scanner.Scan() {
		return ""
	}
	// Codex also accepts agent_type as the older spelling of agent_role.
	type roleFields struct {
		Role   string `json:"agent_role"`
		Type   string `json:"agent_type"`
		Parent string `json:"parent_thread_id"`
	}
	var line struct {
		Type    string `json:"type"`
		Payload struct {
			ID string `json:"id"`
			roleFields
			Source struct {
				Subagent struct {
					Spawn roleFields `json:"thread_spawn"`
				} `json:"subagent"`
			} `json:"source"`
		} `json:"payload"`
	}
	if json.Unmarshal(scanner.Bytes(), &line) != nil || line.Type != "session_meta" || line.Payload.ID != s.ID {
		return ""
	}
	p := line.Payload
	spawn := p.Source.Subagent.Spawn
	if p.Parent != "" && p.Parent != s.ParentSession || spawn.Parent != "" && spawn.Parent != s.ParentSession {
		return ""
	}
	name := cmp.Or(p.Role, p.Type, spawn.Role, spawn.Type)
	for _, v := range []string{p.Role, p.Type, spawn.Role, spawn.Type} {
		if v != "" && v != name {
			return ""
		}
	}
	return name
}

// Claude's agent ID only has meaning inside its parent session. Codex's
// ledger pairs a response with its own thread and resolves the root session.
// OpenCode can send the child session ID as the request's session instead.
type subagentActor struct {
	client, session, child string
}

func subagentActorOf(row *usage.Row) subagentActor {
	client := cmp.Or(row.Client, row.Agent)
	session := row.Session
	if client != "codex" && row.NativeSession != "" {
		session = row.NativeSession
	}
	return subagentActor{client, session, row.Subagent}
}

type subagentIdentity struct {
	role, parent string
	// OpenCode calls in a child file are charged to the root session.
	root, file string
	project    subagentProject
}

type subagentActors map[subagentActor]subagentIdentity

func (a subagentActors) add(key subagentActor, identity subagentIdentity) {
	if old, exists := a[key]; exists {
		switch {
		case old.role != identity.role || old.parent != identity.parent || old.root != identity.root || old.file != identity.file:
			identity = subagentIdentity{} // conflicting identities stay ambiguous
		case old.project.id != identity.project.id:
			// A confirmed role can still have an ambiguous working directory.
			identity.project = subagentProject{}
		}
	}
	a[key] = identity
}

func indexSubagentRoles(ctx context.Context, list []sessions.Session) (subagentActors, error) {
	actors := make(subagentActors)
	for i := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s := &list[i]
		if s.ID == "" || s.Gateway || s.WSL != "" {
			continue
		}
		switch s.Agent {
		case "codex":
			if s.Role == "subagent" && s.RootSession != "" {
				actors.add(subagentActor{"codex", s.RootSession, s.ID}, subagentIdentity{
					role: codexThreadRole(s), parent: s.ParentSession, project: subagentProjectAt(s.Cwd),
				})
			}
		case "claude", "opencode":
			if s.Agent == "opencode" {
				// A child ID which also names a top-level session is ambiguous.
				actors.add(subagentActor{"opencode", s.ID, ""}, subagentIdentity{})
			}
			project := subagentProjectAt(s.Cwd)
			for _, sub := range s.Subagents {
				if sub.ID == "" || sub.ID == s.ID || sub.ID == sub.Parent {
					continue
				}
				identity := subagentIdentity{role: sub.Kind, parent: sub.Parent, project: project}
				if s.Agent == "opencode" {
					identity.root, identity.file = s.ID, sub.Path
					actors.add(subagentActor{"opencode", sub.ID, ""}, identity)
					continue
				}
				actors.add(subagentActor{"claude", s.ID, sub.ID}, identity)
				if s.App == "claude-desktop" {
					actors.add(subagentActor{s.App, s.ID, sub.ID}, identity)
				}
			}
		}
	}
	return actors, nil
}

func (a subagentActors) matches(row *usage.Row, role string) bool {
	if role == "" || row.Time.IsZero() || row.Computer != "" || row.Via != "" || row.ClientFwd != "" ||
		row.Rejected || row.HandedOn || row.Record.Source != "" || !row.Answered() ||
		row.ErrType != "" || row.Compaction != nil && *row.Compaction {
		return false
	}
	if row.Kind != "" && usage.PurposeOf(row.Kind) != usage.PurposeOf("collab_spawn") {
		return false
	}
	// Native session calls have no HTTP status. All other sources besides
	// the gateway and native logs (reports, probes, tools) are ineligible.
	if row.Source == "log" {
		if row.Status != 0 || row.Requested == "" && row.Served == "" && row.Model == "" {
			return false
		}
	} else if row.Source != "" || row.Status < 200 || row.Status >= 300 {
		return false
	}
	if row.ClientIP != "" {
		addr, err := netip.ParseAddr(row.ClientIP)
		if err != nil || !addr.IsLoopback() {
			return false
		}
	}
	actor := subagentActorOf(row)
	if actor.client == "codex" {
		// Never resolve an unpaired gateway request by a shared session
		// header, a purpose such as collab_spawn, or ParentAgent.
		if row.SessionRole != "subagent" || row.Subagent == "" {
			return false
		}
	}
	identity := a[actor]
	return identity.role == role && (row.ParentAgent == "" || row.ParentAgent == identity.parent)
}
