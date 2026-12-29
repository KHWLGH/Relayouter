package history

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

type activityView struct {
	Activity                        core.Dataset[sessionstats.SessionActivity]
	ActivityFilter, activityPending sessionstats.ActivityFilter
	ActivityChecked                 time.Time
	ActivityJump                    string
	focusActivitySearch             bool
	ActivityTopKey                  string
	ActivityTopList                 *sessionstats.ActivityList
	activityTop                     core.Dataset[sessionstats.LocalConversation]
	ActivityWork                    core.Dataset[sessions.Work]
	RecentKey                       string
	RecentSource                    *sessionstats.ActivityList
	RecentWork                      core.Dataset[sessions.Work]
	calendarStart                   time.Time
	calendarCount                   int
	calendarScroll                  ui.ScrollState
	showMoreRanks                   map[string]bool
	cachedRanks                     map[string]activityOrder
	ActivitySearch                  string
	ActivityListMode                bool
	showActivityHours               bool
	activitySections                map[string]bool
	ActivityRows                    []*sessionstats.LocalConversation
	activityShown                   *sessionstats.SessionActivity
	activityNeedle                  string
	toolGroups                      bool
}

type activityOrder struct {
	first *sessionstats.ActivityGroup
	rows  []sessionstats.ActivityGroup
}

// Group totals arrive in input + output order. Only the cache-inclusive
// view needs a second order; it is shared by the chart and its filter.
func (d *Browser) activityOrder(title string, groups []sessionstats.ActivityGroup) []sessionstats.ActivityGroup {
	if !d.Options.WithCache || len(groups) < 2 {
		return groups
	}
	if cached := d.cachedRanks[title]; cached.first == &groups[0] && len(cached.rows) == len(groups) {
		return cached.rows
	}
	rows := slices.Clone(groups)
	slices.SortStableFunc(rows, func(a, b sessionstats.ActivityGroup) int {
		return cmp.Compare(sessionstats.AllSessionTokens(b.Tokens), sessionstats.AllSessionTokens(a.Tokens))
	})
	if d.cachedRanks == nil {
		d.cachedRanks = make(map[string]activityOrder)
	}
	d.cachedRanks[title] = activityOrder{&groups[0], rows}
	return rows
}

func (d *Browser) SessionDays() int {
	switch d.Options.SessionRange {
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

func (d *Browser) ClearActivity() {
	if d.Activity.Stop != nil {
		d.Activity.Stop()
	}
	core.DiscardData(&d.activityTop)
	core.DiscardData(&d.ActivityWork)
	core.DiscardData(&d.RecentWork)
	d.activityView = activityView{ActivityListMode: d.Options.SessionList}
}

// Collapse a subagent into its parent only if the parent survived every
// filter, including text search. Broken and cyclic links stay accessible.
func visibleConversations(x *sessionstats.SessionActivity, search string) []*sessionstats.LocalConversation {
	search = strings.TrimSpace(search)
	rows := make([]*sessionstats.LocalConversation, 0, len(x.Matching))
	byKey := make(map[string]*sessionstats.LocalConversation, len(x.Matching))
	for _, s := range x.Matching {
		if search != "" && !widgets.Matches(search, s.Title, s.Nickname, s.Agent, s.App, s.Name, s.Cwd, s.ID, strings.Join(s.Labels, " ")) &&
			!slices.ContainsFunc(s.Models, func(m sessions.Model) bool { return widgets.Matches(search, m.Model) }) {
			continue
		}
		byKey[s.Key()] = s
		rows = append(rows, s)
	}
	return slices.DeleteFunc(rows, func(s *sessionstats.LocalConversation) bool {
		if s.Role != "subagent" {
			return false
		}
		p := s
		seen := map[*sessionstats.LocalConversation]bool{s: true}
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

func (d *Browser) InvalidateActivity() { d.Activity.Stale = true }
