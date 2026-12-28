package stats

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// SessionID lets the reader open matching requests without storing the
// original session identifier or a path in the local index.
func SessionID(agent, id string) string {
	if id == "" {
		return ""
	}
	hash := sha256.Sum256([]byte(agent + "\x00" + id))
	return hex.EncodeToString(hash[:8])
}

func (p *Page) activity(r *Request, zone *time.Location, seen map[string]int) {
	if r.Status != "转交" {
		slots := p.Hours[r.Agent]
		slots[r.At.In(zone).Hour()]++
		p.Hours[r.Agent] = slots
	}
	if r.Session == "" {
		return
	}
	idx, exists := seen[r.Session]
	if !exists {
		idx = len(p.Sessions)
		seen[r.Session] = idx
		if idx < 24 {
			p.Sessions = append(p.Sessions, Session{ID: r.Session, Agent: r.Agent, Model: r.Model})
		}
	}
	if idx >= len(p.Sessions) {
		return
	}
	s := &p.Sessions[idx]
	if r.Status != "转交" {
		s.Calls++
		if len(s.Prompts) < InputPageSize && r.Input+r.Read+r.Write > 0 {
			s.Prompts = append(s.Prompts, Prompt{At: r.At, Model: r.Model, Input: r.Input, Read: r.Read, Write: r.Write})
		}
	}
	s.Tokens += r.Input + r.Output + r.Read + r.Write
	if r.Priced {
		s.Cost += r.Cost
	}
}

// Compare the previous calendar window, with today's comparison cut off
// at the same local time. Calendar arithmetic also covers DST changes.
func (p *Page) compare(rows []usage.Row, now time.Time) {
	days := map[usage.Period]int{usage.Today: 1, usage.Week: 7, usage.Month: 30}[p.Query.Period]
	if days == 0 {
		return
	}
	end := p.Query.Period.Since(now)
	start := end.AddDate(0, 0, -days)
	p.Previous = make([]Point, len(p.Series))
	buckets := map[string]int{}
	layout := time.DateOnly
	if days == 1 {
		layout = "15"
	}
	for i, v := range p.Series {
		at := v.At.AddDate(0, 0, -days)
		p.Previous[i].At = at
		buckets[at.Format(layout)] = i
	}
	if p.Through != nil {
		p.Through.Previous = append([]Point(nil), p.Previous...)
	}
	for _, r := range rows {
		if r.Time.Before(start) {
			break
		}
		if !r.Time.Before(end) || r.IsRejected() {
			continue
		}
		local := r.Time.In(now.Location())
		i, ok := buckets[local.Format(layout)]
		if !ok {
			continue
		}
		tokens := r.Input + r.Output + r.CacheRead + r.CacheWrite
		add := func(v *Page) {
			v.Previous[i].Tokens += tokens
			v.Previous[i].Input += r.Input
			v.Previous[i].Output += r.Output
			if days > 1 || local.Before(now.AddDate(0, 0, -1)) {
				v.Compared += tokens
				v.ComparedIO += r.Input + r.Output
			}
		}
		add(p)
		if p.Through != nil && through(usage.SourceOf(r)) {
			add(p.Through)
		}
	}
}
