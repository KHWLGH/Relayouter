package stats

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"slices"
	"time"
)

// A published page has already rounded rates and discarded the latency
// samples and older session membership. Keep the corresponding mergeable
// counters with the same transaction, using only projected identifiers.
// The publication supplies the first page, activity and comparison series.
type savedGroup struct {
	ID, Provider, Answer string
	Sum                  aggregate
	Last                 time.Time
	Own                  *aggregate `json:",omitempty"`
	Recent               []int      `json:",omitempty"`
	Times                []int64    `json:",omitempty"`
}

type savedReport struct {
	First   time.Time
	Total   aggregate
	Groups  [6][]savedGroup
	Buckets map[int64]*aggregate
}

type savedSummary struct {
	All, Through savedReport
	Seen         map[string]int
}

func (b *report) dimensions() [6]rollup {
	return [6]rollup{b.accounts, b.callers, b.modelsAt, b.agents, b.providers, b.models}
}

func (b *report) save() savedReport {
	out := savedReport{First: b.first, Total: b.total, Buckets: make(map[int64]*aggregate, len(b.buckets))}
	for i, g := range b.dimensions() {
		for k, a := range g {
			out.Groups[i] = append(out.Groups[i], savedGroup{k.id, k.provider, k.answer, *a, a.last, a.own, a.recent, a.latencies})
		}
	}
	for at, a := range b.buckets {
		out.Buckets[at.UnixNano()] = a
	}
	return out
}

func saveSummary(ctx context.Context, tx *sql.Tx, s *snapshot) error {
	raw, err := json.Marshal(savedSummary{s.all.save(), s.gateway.save(), s.seen})
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO append_summary VALUES(?,?,?)", s.all.page.Query.Period, raw, digest[:])
	return err
}

func prepend[T any](head, tail []T, limit int) []T {
	return append(head, tail[:min(len(tail), limit-len(head))]...)
}

// The new requests have already passed through report.add in descending
// order. Merge the previous aggregates behind them, never averages of
// averages. The provider groups partition all measured requests.
func (b *report) extend(c *savedReport, old *Page) {
	if !c.First.IsZero() {
		b.first = c.First
	}
	b.total.merge(&c.Total)
	for i, g := range b.dimensions() {
		for _, prev := range c.Groups[i] {
			a := g.get(dimension{prev.ID, prev.Provider, prev.Answer})
			if a.last.IsZero() {
				a.last = prev.Last
			}
			a.merge(&prev.Sum)
			if prev.Own != nil {
				if a.own == nil {
					a.own = &aggregate{}
				}
				a.own.merge(prev.Own)
			}
			a.recent = prepend(a.recent, prev.Recent, 60)
			a.latencies = append(a.latencies, prev.Times...)
		}
	}
	b.total.latencies = b.total.latencies[:0]
	for _, a := range b.providers {
		b.total.latencies = append(b.total.latencies, a.latencies...)
	}
	for ns, prev := range c.Buckets {
		at := time.Unix(0, ns).In(b.now.Location())
		if a := b.buckets[at]; a != nil {
			a.merge(prev)
		} else {
			b.buckets[at] = prev
		}
	}
	p := b.page
	p.Rows = prepend(p.Rows, old.Rows, PageSize)
	p.Total += old.Total
	p.Diagnostic = old.Diagnostic
	for _, k := range old.Purposes {
		b.purposes[k] = true
	}
	if len(old.Keys) > 0 && p.Keys == nil {
		p.Keys = map[string]KeyUse{}
	}
	for k, v := range old.Keys {
		n := p.Keys[k]
		p.Keys[k] = KeyUse{n.Calls + v.Calls, n.Tokens + v.Tokens, n.Cost + v.Cost}
	}
	p.Previous = old.Previous
	p.Compared, p.ComparedIO = old.Compared, old.ComparedIO
}

func (s *snapshot) extend(c *savedSummary, old *Page) bool {
	p := s.all.page
	if old.Through == nil || p.From != old.From || p.Until != old.Until || old.Active != len(c.Seen) {
		return false
	}
	s.all.extend(&c.All, old)
	s.gateway.extend(&c.Through, old.Through)
	for k, v := range old.Hours {
		h := p.Hours[k]
		for i, n := range v {
			h[i] += n
		}
		p.Hours[k] = h
	}
	// A session returning to the top 24 can need older prompts which
	// are absent from the page. Let a full projection recover them.
	for _, session := range p.Sessions {
		if i, found := c.Seen[session.ID]; found && i >= len(old.Sessions) {
			return false
		}
	}
	for _, prev := range old.Sessions {
		if i, found := s.seen[prev.ID]; found {
			if i < len(p.Sessions) {
				a := &p.Sessions[i]
				a.Calls += prev.Calls
				a.Tokens += prev.Tokens
				a.Cost += prev.Cost
				a.Prompts = prepend(a.Prompts, prev.Prompts, InputPageSize)
			}
		} else if len(p.Sessions) < 24 {
			s.seen[prev.ID] = len(p.Sessions)
			p.Sessions = append(p.Sessions, prev)
		}
	}
	for id := range c.Seen {
		if _, found := s.seen[id]; !found {
			s.seen[id] = 24
		}
	}
	p.SessionAgents = slices.Clone(old.SessionAgents)
	return true
}

// Only today's comparison has a moving cutoff. Read the small interval
// newly covered in yesterday's ledger, including input/output for the
// comparison mode which omits cached tokens.
func (s *snapshot) advanceComparison(ctx context.Context, tx *sql.Tx, old time.Time) error {
	zone := s.all.now.Location()
	from, to := old.In(zone).AddDate(0, 0, -1), s.all.now.AddDate(0, 0, -1)
	sign := 1
	if from.After(to) {
		from, to, sign = to, from, -1
	}
	rows, err := tx.QueryContext(ctx, "SELECT detail FROM facts WHERE ts>=? AND ts<? AND tokens IS NOT NULL", from.UnixNano(), to.UnixNano())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		var r Request
		if err := rows.Scan(&data); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		for _, b := range []*report{s.all, s.gateway} {
			if b == s.gateway && !through(r.Source) {
				continue
			}
			b.page.Compared += sign * (r.Input + r.Output + r.Read + r.Write)
			b.page.ComparedIO += sign * (r.Input + r.Output)
		}
	}
	return rows.Err()
}
