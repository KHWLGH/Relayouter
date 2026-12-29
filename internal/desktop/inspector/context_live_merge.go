package inspector

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// A restart can reuse a route number. Use the instant, independent of the
// offset in the JSON history, for both overlap checks and point selection.
type contextRequest struct {
	id int64
	at time.Time
}

func contextRouteSession(r *gateway.Route) string {
	return cmp.Or(r.ParentSession, r.Session, r.Conv)
}

type contextRow struct {
	point                              ContextPoint
	agent, key, model, client          string
	prompt                             *gateway.Prompt
	failed, canceled, side, sub, tools bool
	mcp                                int
}

func (r *contextRow) turn() bool {
	return !r.side && !r.failed && !r.sub && r.key != "" && r.point.Tokens > 0
}

func contextRowOf(r *gateway.Route, agent, key string) contextRow {
	row := contextRow{
		point: ContextPoint{ID: r.ID, Time: r.Time},
		agent: agent, key: key, model: r.Model, prompt: r.Prompt,
		failed: r.Status >= 400 || r.Error != "", canceled: usage.CanceledBy(r.Status, r.Error),
		side: r.Kind != "", sub: r.Sub != "",
	}
	if usage.IsLibrary(r.Agent) {
		row.client = r.Agent
	}
	if len(r.Usage) > 0 {
		u := r.Usage[len(r.Usage)-1]
		row.point.Cache = u.CacheRead
		row.point.CacheUnknown = u.CacheUnknown || u.CacheRead+u.CacheWrite == 0 && usage.CountsNoCache(u.Provider)
	}
	if p := r.Prompt; p != nil {
		row.point.Tokens, row.point.Window = p.Tokens, p.Window
		for _, part := range p.Parts {
			if part.Kind == gateway.PartTools && part.Tokens > 0 {
				row.tools = true
				for _, item := range part.Items {
					if item.Tag == "mcp" {
						row.mcp += item.Tokens
					}
				}
			}
		}
	}
	return row
}

// All scratch state belongs to one background read. Keep the whole prompt
// breakdown only for a potential latest point, as in Magpie's keepLatest.
type contextMerge struct {
	focus  *core.ContextTarget
	owners contextOwners
	listed map[contextRequest]*ContextSession
	seen   map[contextRequest]bool
	latest map[contextSessionID]int
	rows   []contextRow
}

func (m *contextMerge) row(r *gateway.Route) (contextRow, bool) {
	agent, key := contextAgentName(r.Agent), contextRouteSession(r)
	if m.focus != nil && (r.Kind != "" || r.Sub != "" || !matchesContextAgent(*m.focus, agent)) {
		return contextRow{}, false
	}
	if r.Session == "" && r.ParentSession == "" {
		if s := m.listed[contextRequest{r.ID, r.Time.UTC()}]; s != nil {
			key = s.Key
		} else {
			key = m.owners.session(r)
		}
	}
	if m.focus != nil {
		if key != m.focus.Key {
			return contextRow{}, false
		}
		agent = m.focus.Agent
	}
	return contextRowOf(r, agent, key), true
}

func (r *contextRow) sizesOnly() {
	if r.prompt == nil {
		return
	}
	p := *r.prompt
	p.Parts = make([]gateway.PromptPart, len(r.prompt.Parts))
	for i, part := range r.prompt.Parts {
		p.Parts[i] = gateway.PromptPart{Kind: part.Kind, Tokens: part.Tokens}
	}
	r.prompt = &p
}

func (m *contextMerge) add(row contextRow) bool {
	ref := contextRequest{row.point.ID, row.point.Time.UTC()}
	if m.seen[ref] {
		return false
	}
	m.seen[ref] = true
	if !row.turn() {
		row.sizesOnly()
	} else if i, ok := m.latest[row.session()]; ok {
		prev := &m.rows[i]
		// A tool-bearing turn always supersedes a tool-less side call.
		if row.tools && !prev.tools || row.tools == prev.tools && !row.point.Time.Before(prev.point.Time) {
			prev.sizesOnly()
			m.latest[row.session()] = len(m.rows)
		} else {
			row.sizesOnly()
		}
	} else {
		m.latest[row.session()] = len(m.rows)
	}
	m.rows = append(m.rows, row)
	return true
}

// A route may reach disk between the GUI's read and our overlap check.
// If it belongs on the visible line, include the disk copy immediately.
func (m *contextMerge) missingTurn(row contextRow, base []ContextSession) bool {
	if !row.turn() {
		return false
	}
	last, ok := m.latest[row.session()]
	if !ok || m.rows[last].tools && !row.tools {
		return false
	}
	for i := range base {
		s := &base[i]
		if s.Agent == row.agent && s.Key == row.key {
			return s.Requests <= len(s.Points) || len(s.Points) > 0 && !row.point.Time.Before(s.Points[0].Time)
		}
	}
	return len(base) < 80 || row.point.Time.After(base[len(base)-1].Last)
}

func (m *contextMerge) readDay(day string, agents map[string]bool) []gateway.HistoryDay {
	days, records, _ := gateway.History(day)
	for i := range records {
		r := &records[i]
		if !r.Done || r.Agent == "" || m.focus == nil && !agents[contextAgentName(r.Agent)] {
			continue
		}
		if row, ok := m.row(r); ok {
			m.add(row)
		}
	}
	return days
}

// The GUI returns just 80 sessions and 160 points per line. Missing points
// may already be on disk, including side calls, failures and subagents.
// Check trace days first. Only rebuild agents with a gap: their quantiles
// and tool filters cannot be recovered from totals alone.
func (span contextSpan) changedRows(ctx context.Context, routes []gateway.Route, base []ContextSession, focus *core.ContextTarget) ([]contextRow, error) {
	aliases := focus != nil && strings.Contains(focus.Hash, usage.PickSep)
	if len(routes) == 0 && !aliases || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	m := contextMerge{
		focus:  focus,
		listed: map[contextRequest]*ContextSession{},
		seen:   map[contextRequest]bool{},
		latest: map[contextSessionID]int{},
	}
	for i := range base {
		for _, p := range base[i].Points {
			m.listed[contextRequest{p.ID, p.Time.UTC()}] = &base[i]
		}
	}

	wanted := map[string]bool{}
	days := map[string]bool{}
	var pending []contextRow
	for i := range routes {
		r := &routes[i]
		if !r.Done || r.ID <= 0 || r.Agent == "" || !span.includes(r.Time) || m.listed[contextRequest{r.ID, r.Time.UTC()}] != nil {
			continue
		}
		if row, ok := m.row(r); ok {
			wanted[row.agent] = true
			days[r.Time.In(span.start.Location()).Format(time.DateOnly)] = true
			pending = append(pending, row)
		}
	}
	if aliases {
		// The native session endpoint only answers for one agent.
		days[span.end.AddDate(0, 0, -1).Format(time.DateOnly)] = true
	}
	var kept []gateway.HistoryDay
	for day := range days {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		kept = m.readDay(day, wanted)
	}
	clear(wanted)
	if aliases {
		wanted[focus.Agent] = true
	}
	for _, row := range pending {
		if m.add(row) || m.missingTurn(row, base) {
			wanted[row.agent] = true
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	first, end := span.start.Format(time.DateOnly), span.end.Format(time.DateOnly)
	for _, d := range kept {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !days[d.Day] && d.Day >= first && d.Day < end {
			m.readDay(d.Day, wanted)
		}
	}
	rows := slices.DeleteFunc(m.rows, func(r contextRow) bool { return !wanted[r.agent] })
	slices.SortStableFunc(rows, func(a, b contextRow) int { return a.point.Time.Compare(b.point.Time) })
	return rows, ctx.Err()
}

type contextSessionID struct{ agent, key string }

func (r *contextRow) session() contextSessionID {
	return contextSessionID{r.agent, r.key}
}

func contextSeries(rows []contextRow, limit int) ([]ContextAgent, []ContextSession) {
	tooled := map[contextSessionID]bool{}
	for i := range rows {
		r := &rows[i]
		if !r.side && !r.sub && r.tools && r.key != "" {
			tooled[r.session()] = true
		}
	}
	profiles := map[string]*contextProfile{}
	lines := map[contextSessionID]*ContextSession{}
	models := map[string]string{}
	for i := range rows {
		r := &rows[i]
		a := profiles[r.agent]
		if a == nil {
			a = newContextProfile(r.agent)
			profiles[r.agent] = a
		}
		a.Calls++
		if r.client != "" {
			a.clients[r.client]++
		}
		if r.failed {
			if !r.canceled {
				a.Errors++
			}
			continue
		}
		if r.side || r.point.Tokens <= 0 || !r.tools && tooled[r.session()] {
			continue
		}
		if _, ok := models[r.model]; !ok {
			models[r.model] = provider.PublicRef(r.model)
		}
		model := models[r.model]
		a.add(r, model)
		if r.sub || r.key == "" {
			continue
		}
		s := lines[r.session()]
		if s == nil {
			s = &ContextSession{Agent: r.agent, Key: r.key, First: r.point.Time}
			lines[r.session()] = s
			a.Sessions++
		}
		a.addPoint(s, r, model)
	}
	var agents []ContextAgent
	for _, a := range profiles {
		if a.Requests > 0 {
			agents = append(agents, a.finish())
		}
	}
	var sessions []ContextSession
	for _, s := range lines {
		if n := len(s.Points); n > limit {
			s.Points = slices.Clone(s.Points[n-limit:])
		}
		sessions = append(sessions, *s)
	}
	return agents, sessions
}

func mergeContextReport(report *ContextReport, rows []contextRow) {
	agents, series := contextSeries(rows, 160)
	replaced := make(map[string]bool, len(agents))
	for i := range rows {
		replaced[rows[i].agent] = true
	}
	titles := make(map[contextSessionID]string)
	for _, s := range report.Sessions {
		titles[contextSessionID{s.Agent, s.Key}] = s.Title
	}
	for i := range series {
		s := &series[i]
		s.Title = titles[contextSessionID{s.Agent, s.Key}]
	}
	report.Agents = append(slices.DeleteFunc(report.Agents, func(a ContextAgent) bool { return replaced[a.Agent] }), agents...)
	report.Sessions = append(slices.DeleteFunc(report.Sessions, func(s ContextSession) bool { return replaced[s.Agent] }), series...)
	slices.SortFunc(report.Agents, func(a, b ContextAgent) int {
		return cmp.Or(b.Requests-a.Requests, b.LatestTime.Compare(a.LatestTime), strings.Compare(a.Agent, b.Agent))
	})
	slices.SortFunc(report.Sessions, func(a, b ContextSession) int {
		return cmp.Or(b.Last.Compare(a.Last), cmp.Compare(b.LatestID, a.LatestID), strings.Compare(a.Agent, b.Agent), strings.Compare(a.Key, b.Key))
	})
	if len(report.Sessions) > 80 {
		report.Sessions = slices.Clone(report.Sessions[:80])
	}
}
