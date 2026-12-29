package stats

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/labels"
)

// Match labels.View.Of. Long session IDs survive an App or Agent change.
// ZCode omits the database prefix on the wire. Short IDs are agent-local.
func labelIdentity(agent, id string) (string, string) {
	bare, sub := strings.CutPrefix(id, "sess_subagent_agent_")
	if !sub {
		bare = strings.TrimPrefix(id, "sess_")
	}
	if len(bare) >= 16 {
		return "label-session", bare
	}
	return agent, id
}

// RequestLabels groups the active labels of a session by the same opaque
// identifier as the request list. Only the names reach the UI.
func RequestLabels() (map[string][]string, error) {
	data, err := labels.Data()
	if err != nil || len(data) == 0 {
		return nil, err
	}
	var saved struct {
		Sessions map[string]map[string]struct{ Gone bool }
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, err
	}
	out := make(map[string][]string)
	for ref, changes := range saved.Sessions {
		agent, id, ok := strings.Cut(ref, ":")
		if !ok || agent == "" || id == "" {
			continue
		}
		key := SessionID(labelIdentity(agent, id))
		for name, change := range changes {
			if !change.Gone {
				out[key] = append(out[key], name)
			}
		}
	}
	for key, names := range out {
		slices.Sort(names)
		out[key] = slices.Compact(names)
	}
	return out, nil
}

// Resolve at read time so changing a label never requires a ledger rebuild.
// Only opaque keys are shared with SQLite. Plots and exports use the same
// selection as the displayed page even if the original labels change.
func (q *Query) resolveLabel() error {
	q.labelMembers = ""
	if q.Label == "" {
		return nil
	}
	tagged, err := RequestLabels()
	if err != nil {
		return err
	}
	keys := make([]string, 0)
	for id, names := range tagged {
		if slices.Contains(names, q.Label) {
			keys = append(keys, id)
		}
	}
	slices.Sort(keys)
	raw, err := json.Marshal(keys)
	q.labelMembers = string(raw)
	return err
}
