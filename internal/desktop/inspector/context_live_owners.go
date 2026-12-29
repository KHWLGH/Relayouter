package inspector

import (
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
)

// dsh and Dim may supply only the hash of the opening. A reply can name a
// fork more precisely. Keep only identity fields for the duration of a read.
type contextOwners struct {
	openings, replies, parents map[contextSessionID]string
	copied                     map[contextSessionID]bool
	seeds                      map[contextSessionID][]string
}

func (o *contextOwners) index(list []sessions.Session) {
	o.openings = map[contextSessionID]string{}
	o.replies = map[contextSessionID]string{}
	o.parents = map[contextSessionID]string{}
	o.copied = map[contextSessionID]bool{}
	o.seeds = map[contextSessionID][]string{}
	put := func(m map[contextSessionID]string, key contextSessionID, id string) {
		if old, ok := m[key]; ok && old != id {
			id = ""
		}
		m[key] = id
	}
	for i := range list {
		s := &list[i]
		if s.Agent != "dsh" && s.Agent != "dim" {
			continue
		}
		for _, id := range s.Convs {
			put(o.openings, contextSessionID{s.Agent, id}, s.ID)
		}
		for _, id := range s.ResponseIDs {
			put(o.replies, contextSessionID{s.Agent, id}, s.ID)
		}
		key := contextSessionID{s.Agent, s.ID}
		o.parents[key], o.seeds[key] = s.ForkOf, s.SeedConvs
		for _, id := range s.SeedConvs {
			o.copied[contextSessionID{s.Agent, id}] = true
		}
	}
}

func (o *contextOwners) session(r *gateway.Route) string {
	if r.Agent != "dsh" && r.Agent != "dim" || r.Conv == "" && r.ResponseID == "" {
		return r.Conv
	}
	if o.openings == nil {
		o.index(sessions.List(0))
	}
	key := contextSessionID{r.Agent, r.Conv}
	opened := o.openings[key]
	if reply := o.replies[contextSessionID{r.Agent, r.ResponseID}]; reply != "" {
		// Some vendors reuse response IDs across unrelated conversations.
		for id, depth := reply, 0; id != "" && depth < 64; depth++ {
			if opened == "" || id == opened {
				return reply
			}
			k := contextSessionID{r.Agent, id}
			for _, seed := range o.seeds[k] {
				if seed == r.Conv {
					return reply
				}
			}
			id = o.parents[k]
		}
	} else if r.ResponseID != "" && o.copied[key] && time.Since(r.Time.Add(time.Duration(r.Millis)*time.Millisecond)) < time.Minute {
		// Until the session file records the reply neither fork owns it.
		return ""
	}
	if opened != "" {
		return opened
	}
	return r.Conv
}
