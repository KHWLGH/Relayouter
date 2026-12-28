package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type activityView struct {
	activity                        dataset[sessionActivity]
	activityFilter, activityPending activityFilter
	activityChecked                 time.Time
	activityJump                    string
	focusActivitySearch             bool
	activityTopKey                  string
	activityTopList                 *activityList
	activityTop                     dataset[localConversation]
	activityWork                    dataset[sessions.Work]
	recentKey                       string
	recentSource                    *activityList
	recentWork                      dataset[sessions.Work]
	calendarStart                   time.Time
	calendarCount                   int
	calendarScroll                  ui.ScrollState
	showMoreRanks                   map[string]bool
	cachedRanks                     map[string]activityOrder
	activitySearch                  string
	activityListMode                bool
	activitySections                map[string]bool
	activityRows                    []*localConversation
	activityShown                   *sessionActivity
	activityNeedle                  string
	toolGroups                      bool
}

type activityFilter struct {
	days                       int
	agent, model, place, label string
}

type localConversation struct {
	sessions.Session
	Name   string
	Labels []string
	Via    []usage.Via
}

type activityList struct {
	tag      string
	Sessions []localConversation
	Labels   []labels.Count
}

type dailyWork struct {
	Date   string
	Usage  []sessions.Usage
	Active []activeTime
}

type activeTime struct {
	Agent, Cwd string
	Seconds    int64
	Hours      [24]int64
}

type activityRange struct {
	tag           string
	Others        []usage.RepoUse
	From, To      string
	Keys          []string
	Agents, Repos map[string]string
	Days          []dailyWork
}

type dayTotal struct {
	at time.Time
	sessions.Tokens
	cost            float64
	unpriced        bool
	seconds         int64
	count, messages int
}

type activityGroup struct {
	id, name string
	sessions.Tokens
	cost           float64
	unpriced, away bool
	perComputer    map[string]sessions.Tokens
}

type activityOrder struct {
	first *activityGroup
	rows  []activityGroup
}

// Group totals arrive in input + output order. Only the cache-inclusive
// view needs a second order; it is shared by the chart and its filter.
func (d *desktop) activityOrder(title string, groups []activityGroup) []activityGroup {
	if !d.options.WithCache || len(groups) < 2 {
		return groups
	}
	if cached := d.cachedRanks[title]; cached.first == &groups[0] && len(cached.rows) == len(groups) {
		return cached.rows
	}
	rows := slices.Clone(groups)
	slices.SortStableFunc(rows, func(a, b activityGroup) int {
		return cmp.Compare(allSessionTokens(b.Tokens), allSessionTokens(a.Tokens))
	})
	if d.cachedRanks == nil {
		d.cachedRanks = make(map[string]activityOrder)
	}
	d.cachedRanks[title] = activityOrder{&groups[0], rows}
	return rows
}

type sessionActivity struct {
	filter                            activityFilter
	list                              *activityList
	span                              *activityRange
	overview                          sessions.Overview
	agents, models, places, allPlaces []activityGroup
	lead                              activityGroup
	leadCached                        activityGroup
	daily                             []dayTotal
	total                             dayTotal
	hours                             [7][24]int64
	agentHours                        map[string][24]int64
	projectTokens                     sessions.Tokens
	unpriced                          []string
	daysUsed, projects                int
	matching                          []*localConversation
}

func (d *desktop) sessionDays() int {
	switch d.options.SessionRange {
	case "1":
		return 1
	case "7":
		return 7
	case "90":
		return 90
	case "0":
		return 0
	}
	return 30
}

func (d *desktop) clearActivity() {
	if d.activity.stop != nil {
		d.activity.stop()
	}
	discardData(&d.activityTop)
	discardData(&d.activityWork)
	discardData(&d.recentWork)
	d.activityView = activityView{activityListMode: d.options.SessionList}
}

func (s *localConversation) key() string  { return s.Agent + ":" + s.ID }
func (s *localConversation) hash() string { return stats.SessionID(s.Agent, s.ID) }

func (st *activityRange) place(cwd string) string {
	return fallback(st.Repos[cwd], cwd)
}
func placeName(dir string) string {
	if dir == "" {
		return "未记录目录"
	}
	return filepath.Base(filepath.Clean(strings.ReplaceAll(dir, "\\", "/")))
}

func addTokens(dst *sessions.Tokens, t sessions.Tokens) {
	dst.Input += t.Input
	dst.Output += t.Output
	dst.CacheRead += t.CacheRead
	dst.CacheWrite += t.CacheWrite
	dst.CacheWrite1h += t.CacheWrite1h
}

func allSessionTokens(t sessions.Tokens) int { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

type spentBy map[string]activityGroup

func (g spentBy) add(key string, v sessions.Tokens, cost float64, priced bool) {
	if key == "" {
		return
	}
	t := g[key]
	addTokens(&t.Tokens, v)
	t.cost += cost
	t.unpriced = t.unpriced || !priced
	g[key] = t
}

func (g spentBy) mergeComputer(u usage.RepoUse) {
	if u.Repo == "" {
		return
	}
	t, here := g[u.Repo]
	if t.perComputer == nil {
		t.away = !here
		t.perComputer = map[string]sessions.Tokens{}
		if here {
			t.perComputer[""] = t.Tokens
		}
	}
	v := t.perComputer[u.Computer]
	addTokens(&v, u.Tokens)
	t.perComputer[u.Computer] = v
	g[u.Repo] = t
	g.add(u.Repo, u.Tokens, u.Cost, u.Priced)
}

func (g spentBy) groups(name func(string) string) []activityGroup {
	counts := map[string]int{}
	for id := range g {
		counts[name(id)]++
	}
	items := make([]activityGroup, 0, len(g))
	for id, item := range g {
		label := name(id)
		if counts[label] > 1 {
			label += "  ·  " + id
		}
		item.id, item.name = id, label
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b activityGroup) int {
		return cmp.Or(cmp.Compare(b.Input+b.Output, a.Input+a.Output), strings.Compare(a.id, b.id))
	})
	return items
}

func (x *sessionActivity) summarize() {
	st, f, ov := x.span, x.filter, x.overview
	x.agentHours = map[string][24]int64{}
	agents, models, places := spentBy{}, spentBy{}, spentBy{}
	used, unknown := spentBy{}, map[string]bool{}
	start, err := time.Parse(time.DateOnly, st.From)
	end, err2 := time.Parse(time.DateOnly, st.To)
	index := map[string]int{}
	if err == nil && err2 == nil && !end.Before(start) {
		n := int(end.Sub(start).Hours()/24) + 1
		x.daily = make([]dayTotal, n)
		for i := range x.daily {
			at := start.AddDate(0, 0, i)
			index[at.Format(time.DateOnly)] = i
			x.daily[i].at = at
			if len(ov.Days) == n {
				x.daily[i].count = ov.Days[i]
			}
			if len(ov.Messages) == n {
				x.daily[i].messages = ov.Messages[i]
			}
		}
	}
	for _, day := range st.Days {
		i, ok := index[day.Date]
		if !ok {
			continue
		}
		daily := &x.daily[i]
		active := false
		for _, u := range day.Usage {
			dir := st.place(u.Cwd)
			agentOK := f.agent == "" || f.agent == u.Agent
			modelOK := f.model == "" || f.model == u.Model
			placeOK := f.place == "" || f.place == dir
			if placeOK && modelOK {
				agents.add(u.Agent, u.Tokens, u.Cost, u.Priced)
			}
			if agentOK && placeOK {
				models.add(u.Model, u.Tokens, u.Cost, u.Priced)
			}
			if agentOK && modelOK {
				places.add(dir, u.Tokens, u.Cost, u.Priced)
			}
			if !agentOK || !modelOK || !placeOK {
				continue
			}
			active = true
			if dir != "" {
				used.add(dir, u.Tokens, u.Cost, u.Priced)
				addTokens(&x.projectTokens, u.Tokens)
			}
			if !u.Priced {
				unknown[u.Model] = true
				daily.unpriced = true
			}
			addTokens(&daily.Tokens, u.Tokens)
			daily.cost += u.Cost
		}
		if active {
			x.daysUsed++
		}
		if f.model == "" {
			wd := (int(daily.at.Weekday()) + 6) % 7
			for _, a := range day.Active {
				if f.agent != "" && a.Agent != f.agent || f.place != "" && st.place(a.Cwd) != f.place {
					continue
				}
				daily.seconds += a.Seconds
				slot := x.agentHours[a.Agent]
				for hour, seconds := range a.Hours {
					x.hours[wd][hour] += seconds
					slot[hour] += seconds
				}
				x.agentHours[a.Agent] = slot
			}
		}
		addTokens(&x.total.Tokens, daily.Tokens)
		x.total.cost += daily.cost
		x.total.seconds += daily.seconds
		x.total.messages += daily.messages
	}
	x.projects = len(used)
	for _, g := range used.groups(placeName) {
		if x.lead.name == "" {
			x.lead = g
		}
		if allSessionTokens(g.Tokens) > allSessionTokens(x.leadCached.Tokens) || x.leadCached.name == "" {
			x.leadCached = g
		}
	}
	for m := range unknown {
		x.unpriced = append(x.unpriced, m)
	}
	slices.Sort(x.unpriced)
	names := map[string]string{}
	for i := range x.list.Sessions {
		s := &x.list.Sessions[i]
		id := fallback(s.App, s.Agent)
		names[id] = s.Name
	}
	for id, name := range st.Agents {
		names[id] = name
	}
	for id := range names {
		if _, ok := agents[id]; !ok {
			agents[id] = activityGroup{}
		}
	}
	x.agents = agents.groups(func(id string) string { return fallback(names[id], id) })
	x.models = models.groups(func(id string) string { return id })
	x.places = places.groups(placeName)
	shared := false
	if f.label == "" {
		for _, u := range st.Others {
			if f.agent != "" && f.agent != u.Agent || f.model != "" && !strings.EqualFold(u.Model, f.model) {
				continue
			}
			places.mergeComputer(u)
			shared = true
		}
	}
	if shared {
		x.allPlaces = places.groups(placeName)
	}
	keys := map[string]bool{}
	for _, k := range st.Keys {
		keys[k] = true
	}
	for i := range x.list.Sessions {
		s := &x.list.Sessions[i]
		if st.Keys != nil && !keys[s.key()] {
			continue
		}
		if st.Keys == nil && f.days > 0 && s.Last.Local().Format(time.DateOnly) < st.From {
			continue
		}
		if f.agent != "" && fallback(s.App, s.Agent) != f.agent || f.place != "" && st.place(s.Cwd) != f.place {
			continue
		}
		if f.label != "" && !slices.Contains(s.Labels, f.label) {
			continue
		}
		if f.model != "" && !slices.ContainsFunc(s.Models, func(m sessions.Model) bool { return m.Model == f.model }) {
			continue
		}
		x.matching = append(x.matching, s)
	}
}

// Collapse a subagent into its parent only if the parent survived every
// filter, including text search. Broken and cyclic links stay accessible.
func (x *sessionActivity) conversations(search string) []*localConversation {
	search = strings.TrimSpace(search)
	rows := make([]*localConversation, 0, len(x.matching))
	byKey := make(map[string]*localConversation, len(x.matching))
	for _, s := range x.matching {
		if search != "" && !matches(search, s.Title, s.Nickname, s.Agent, s.Name, s.Cwd, s.ID, strings.Join(s.Labels, " ")) &&
			!slices.ContainsFunc(s.Models, func(m sessions.Model) bool { return matches(search, m.Model) }) {
			continue
		}
		byKey[s.key()] = s
		rows = append(rows, s)
	}
	return slices.DeleteFunc(rows, func(s *localConversation) bool {
		if s.Role != "subagent" {
			return false
		}
		p := s
		seen := map[*localConversation]bool{s: true}
		for p.Role == "subagent" && p.ParentSession != "" {
			up := byKey[p.Agent+":"+p.ParentSession]
			if up == nil {
				return p != s
			}
			if seen[up] || len(seen) > 64 {
				return false
			}
			seen[up] = true
			p = up
		}
		return p != s
	})
}
