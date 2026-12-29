package sessionstats

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func WeeklyActivity(days []DayTotal) []DayTotal {
	weeks := make([]DayTotal, (len(days)+6)/7)
	for i, d := range days {
		w := &weeks[i/7]
		if i%7 == 0 {
			w.At = d.At
		}
		addTokens(&w.Tokens, d.Tokens)
		w.Cost += d.Cost
		w.Unpriced = w.Unpriced || d.Unpriced
		w.Count += d.Count
		w.Messages += d.Messages
		w.Seconds += d.Seconds
	}
	return weeks
}

type ActivityFilter struct {
	Days                       int
	Agent, Model, Place, Label string
}

type LocalConversation struct {
	sessions.Session
	Name   string
	Labels []string
	Via    []usage.Via
}

type ActivityList struct {
	tag      string
	byHash   map[string]int
	Sessions []LocalConversation
	Labels   []labels.Count
}

type DailyWork struct {
	Date   string
	Usage  []sessions.Usage
	Active []ActiveTime
}

type ActiveTime struct {
	Agent, Cwd string
	Seconds    int64
	Hours      [24]int64
}

type ActivityRange struct {
	tag           string
	Others        []usage.RepoUse
	From, To      string
	Keys          []string
	Agents, Repos map[string]string
	Days          []DailyWork
}

type DayTotal struct {
	At time.Time
	sessions.Tokens
	Cost            float64
	Unpriced        bool
	Seconds         int64
	Count, Messages int
}

type ActivityGroup struct {
	ID, Name string
	sessions.Tokens
	Cost           float64
	Unpriced, Away bool
	PerComputer    map[string]sessions.Tokens
}

type SessionActivity struct {
	Filter                            ActivityFilter
	List                              *ActivityList
	Span                              *ActivityRange
	Overview                          sessions.Overview
	Agents, Models, Places, AllPlaces []ActivityGroup
	Lead                              ActivityGroup
	LeadCached                        ActivityGroup
	Daily                             []DayTotal
	Total                             DayTotal
	Hours                             [7][24]int64
	AgentHours                        map[string][24]int64
	ProjectTokens                     sessions.Tokens
	Unpriced                          []string
	DaysUsed, Projects                int
	Matching                          []*LocalConversation
}

func (s *LocalConversation) Key() string { return s.Agent + ":" + s.ID }

func (s *LocalConversation) Hash() string { return stats.SessionID(s.Agent, s.ID) }

func (st *ActivityRange) place(cwd string) string {
	return cmp.Or(st.Repos[cwd], cwd)
}

func PlaceName(dir string) string {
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

func AllSessionTokens(t sessions.Tokens) int { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

type spentBy map[string]ActivityGroup

func (g spentBy) add(key string, v sessions.Tokens, cost float64, priced bool) {
	if key == "" {
		return
	}
	t := g[key]
	addTokens(&t.Tokens, v)
	t.Cost += cost
	t.Unpriced = t.Unpriced || !priced
	g[key] = t
}

func (g spentBy) mergeComputer(u usage.RepoUse) {
	if u.Repo == "" {
		return
	}
	t, here := g[u.Repo]
	if t.PerComputer == nil {
		t.Away = !here
		t.PerComputer = map[string]sessions.Tokens{}
		if here {
			t.PerComputer[""] = t.Tokens
		}
	}
	v := t.PerComputer[u.Computer]
	addTokens(&v, u.Tokens)
	t.PerComputer[u.Computer] = v
	g[u.Repo] = t
	g.add(u.Repo, u.Tokens, u.Cost, u.Priced)
}

func (g spentBy) groups(name func(string) string) []ActivityGroup {
	counts := map[string]int{}
	for id := range g {
		counts[name(id)]++
	}
	items := make([]ActivityGroup, 0, len(g))
	for id, item := range g {
		label := name(id)
		if counts[label] > 1 {
			label += "  ·  " + id
		}
		item.ID, item.Name = id, label
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b ActivityGroup) int {
		return cmp.Or(cmp.Compare(b.Input+b.Output, a.Input+a.Output), strings.Compare(a.ID, b.ID))
	})
	return items
}

func (x *SessionActivity) Summarize() {
	st, f, ov := x.Span, x.Filter, x.Overview
	x.AgentHours = map[string][24]int64{}
	agents, models, places := spentBy{}, spentBy{}, spentBy{}
	used, unknown := spentBy{}, map[string]bool{}
	start, err := time.Parse(time.DateOnly, st.From)
	end, err2 := time.Parse(time.DateOnly, st.To)
	index := map[string]int{}
	if err == nil && err2 == nil && !end.Before(start) {
		n := int(end.Sub(start).Hours()/24) + 1
		x.Daily = make([]DayTotal, n)
		for i := range x.Daily {
			at := start.AddDate(0, 0, i)
			index[at.Format(time.DateOnly)] = i
			x.Daily[i].At = at
			if len(ov.Days) == n {
				x.Daily[i].Count = ov.Days[i]
			}
			if len(ov.Messages) == n {
				x.Daily[i].Messages = ov.Messages[i]
			}
		}
	}
	for _, day := range st.Days {
		i, ok := index[day.Date]
		if !ok {
			continue
		}
		daily := &x.Daily[i]
		active := false
		for _, u := range day.Usage {
			dir := st.place(u.Cwd)
			agentOK := f.Agent == "" || f.Agent == u.Agent
			modelOK := f.Model == "" || f.Model == u.Model
			placeOK := f.Place == "" || f.Place == dir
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
				addTokens(&x.ProjectTokens, u.Tokens)
			}
			if !u.Priced {
				unknown[u.Model] = true
				daily.Unpriced = true
			}
			addTokens(&daily.Tokens, u.Tokens)
			daily.Cost += u.Cost
		}
		if active {
			x.DaysUsed++
		}
		if f.Model == "" {
			wd := (int(daily.At.Weekday()) + 6) % 7
			for _, a := range day.Active {
				if f.Agent != "" && a.Agent != f.Agent || f.Place != "" && st.place(a.Cwd) != f.Place {
					continue
				}
				daily.Seconds += a.Seconds
				slot := x.AgentHours[a.Agent]
				for hour, seconds := range a.Hours {
					x.Hours[wd][hour] += seconds
					slot[hour] += seconds
				}
				x.AgentHours[a.Agent] = slot
			}
		}
		addTokens(&x.Total.Tokens, daily.Tokens)
		x.Total.Cost += daily.Cost
		x.Total.Seconds += daily.Seconds
		x.Total.Messages += daily.Messages
	}
	x.Projects = len(used)
	for _, g := range used.groups(PlaceName) {
		if x.Lead.Name == "" {
			x.Lead = g
		}
		if AllSessionTokens(g.Tokens) > AllSessionTokens(x.LeadCached.Tokens) || x.LeadCached.Name == "" {
			x.LeadCached = g
		}
	}
	for m := range unknown {
		x.Unpriced = append(x.Unpriced, m)
	}
	slices.Sort(x.Unpriced)
	names := map[string]string{}
	for i := range x.List.Sessions {
		s := &x.List.Sessions[i]
		id := cmp.Or(s.App, s.Agent)
		names[id] = s.Name
	}
	for id, name := range st.Agents {
		names[id] = name
	}
	for id := range names {
		if _, ok := agents[id]; !ok {
			agents[id] = ActivityGroup{}
		}
	}
	x.Agents = agents.groups(func(id string) string { return cmp.Or(names[id], id) })
	x.Models = models.groups(func(id string) string { return id })
	x.Places = places.groups(PlaceName)
	shared := false
	if f.Label == "" {
		for _, u := range st.Others {
			if f.Agent != "" && f.Agent != u.Agent || f.Model != "" && !strings.EqualFold(u.Model, f.Model) {
				continue
			}
			places.mergeComputer(u)
			shared = true
		}
	}
	if shared {
		x.AllPlaces = places.groups(PlaceName)
	}
	keys := map[string]bool{}
	for _, k := range st.Keys {
		keys[k] = true
	}
	for i := range x.List.Sessions {
		s := &x.List.Sessions[i]
		if st.Keys != nil && !keys[s.Key()] {
			continue
		}
		if st.Keys == nil && f.Days > 0 && s.Last.Local().Format(time.DateOnly) < st.From {
			continue
		}
		if f.Agent != "" && cmp.Or(s.App, s.Agent) != f.Agent || f.Place != "" && st.place(s.Cwd) != f.Place {
			continue
		}
		if f.Label != "" && !slices.Contains(s.Labels, f.Label) {
			continue
		}
		if f.Model != "" && !slices.ContainsFunc(s.Models, func(m sessions.Model) bool { return m.Model == f.Model }) {
			continue
		}
		x.Matching = append(x.Matching, s)
	}
}
