package inspector

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type ContextPoint struct {
	ID                    int64
	Time                  time.Time
	Tokens, Window, Cache int
	CacheUnknown          bool `json:"cache_unknown"`
	CacheTotal            int  `json:"-"`
}

type ContextSession struct {
	Agent, Key, Title, Model         string
	First, Last                      time.Time
	Requests, Peak, Window, Compacts int
	Latest                           *gateway.Prompt
	LatestID                         int64
	Points                           []ContextPoint
	detailed                         bool
	hashes                           string
}

type ContextScore struct {
	Key          string
	Points, Most float64
}

type ContextTag struct {
	Key, Tone string
	Value     float64
}

type ContextAgent struct {
	Agent                             string
	Requests, Sessions, Errors, Calls int
	Median, P90, Baseline, Window     int
	Cache                             float64
	Growth                            int
	PeakFill                          float64
	Compacts                          int
	Shares                            map[string]float64
	MCP, Score                        int
	Scores                            []ContextScore
	Tags                              []ContextTag
	Models                            []string
	LatestID                          int64
	LatestTime                        time.Time
	Clients                           []string
}

type ContextReport struct {
	Days     int
	Agents   []ContextAgent
	Sessions []ContextSession
	digest   [sha256.Size]byte
	recent   []contextVersion
}

type RequestPrompt struct {
	Point        ContextPoint
	Prompt       *gateway.Prompt
	model, agent string
}

type ContextDetail struct {
	Series *ContextSession
	RequestPrompt
}

type ContextLedger struct {
	*stats.InputPage
	Cache    *stats.SessionCache
	Revision int64
}

type contextAnalysis struct {
	ContextReport                                                               core.Dataset[ContextReport]
	Tuning                                                                      core.Dataset[TuneState]
	ContextPeriod                                                               int
	contextAgent, ContextExpanded, ExpandedProfile, ExpandedAdvice, ContextJump string
	ContextLimit                                                                int
	ContextQuery, contextModel                                                  string
	contextSort                                                                 string
	FocusContextSearch                                                          bool
	ContextChecked, tuningChecked                                               time.Time
	contextList                                                                 contextResults
	PromptLayout                                                                promptLayout
	menuPoint                                                                   ContextPoint
	MenuPointKey                                                                string
	ContentsKind                                                                string
	contentsLimit                                                               int
	contentsRoute                                                               int64
	DetailRestoreY                                                              float32
	lastSeries                                                                  *ContextSession
	detailRevision                                                              int64
	Focus                                                                       core.ContextTarget
	ContextDetail                                                               core.Dataset[ContextDetail]
	ContextInputs                                                               core.Dataset[ContextLedger]
	ContextInputOffset                                                          int
	DetailScroll                                                                ui.ScrollState
}

func (d *Inspector) ContextDays() int {
	switch d.Options.ContextRange {
	case "1":
		return 1
	case "30":
		return 30
	}
	return 7
}

func (d *Inspector) ResetContextFocus() {
	core.DiscardData(&d.ContextDetail)
	core.DiscardData(&d.ContextInputs)
	d.DetailScroll = ui.ScrollState{}
	d.DetailRestoreY = 0
	d.ContextInputOffset = 0
	d.detailRevision = 0
	d.Focus = core.ContextTarget{}
}

func (d *Inspector) ClearContext() {
	d.ResetContextFocus()
	core.DiscardData(&d.ContextReport)
	core.DiscardData(&d.Tuning)
	d.contextAnalysis = contextAnalysis{}
}

func (d *Inspector) LoadContext(force bool) {
	if d.Focus.CacheView {
		if force {
			core.DiscardData(&d.ContextInputs)
		}
		d.loadLedgerInputs(d.Focus)
		return
	}
	if d.Focus.Active() {
		d.loadContextDetail(force)
		return
	}
	days := d.ContextDays()
	if d.ContextPeriod != days {
		d.ContextPeriod = days
		d.contextAgent, d.ContextExpanded, d.ExpandedProfile, d.ExpandedAdvice = "", "", "", ""
		d.ContextLimit = 0
		d.contextModel = ""
		d.contextList = contextResults{}
		d.lastSeries = nil
		d.PromptLayout = promptLayout{}
		core.DiscardData(&d.ContextReport)
		core.DiscardData(&d.Tuning)
	}
	if d.Win == nil {
		return
	}
	now := time.Now()
	interval := d.Host.RefreshInterval()
	if interval > 0 && !d.ContextReport.Busy && now.Sub(d.ContextChecked) >= interval {
		d.ContextReport.Stale = true
	}
	// Replaying local conversations is independent of the gateway's live
	// route history. Refresh it on a ledger change, F5 or once per minute.
	if interval > 0 && !d.Tuning.Busy && now.Sub(d.tuningChecked) >= max(interval, time.Minute) {
		d.Tuning.Stale = true
	}
	q := url.Values{"days": {strconv.Itoa(days)}}
	prev, run := d.ContextReport.Data, d.Running
	if force {
		prev = nil
	}
	if force || !d.ContextReport.Busy && (prev == nil || d.ContextReport.Stale) {
		d.ContextChecked = now
	}
	core.LoadData(d.Runtime, &d.ContextReport, force, func(ctx context.Context) (*ContextReport, error) {
		return readContextReport(ctx, days, prev, contextTrace(ctx, run))
	})
	if force || !d.Tuning.Busy && (d.Tuning.Data == nil || d.Tuning.Stale) {
		d.tuningChecked = now
	}
	core.LoadData(d.Runtime, &d.Tuning, force, func(ctx context.Context) (*TuneState, error) {
		var advice TuneState
		err := magpieapi.Local.Call(ctx, "tune", q, nil, &advice)
		return &advice, err
	})
}

// The context endpoint caches its answer but has no session-style delta
// header. Keep the filtered and sorted views when it returns the same data.
func decodeContextReport(data []byte, prev *ContextReport) (*ContextReport, error) {
	digest := sha256.Sum256(data)
	if prev != nil && prev.digest == digest {
		return prev, nil
	}
	report := &ContextReport{digest: digest}
	err := json.Unmarshal(data, report)
	return report, err
}

func (d *Inspector) CloseContextDetail() {
	if !d.Focus.Active() {
		return
	}
	if len(d.Previous) > 0 {
		d.Host.Back(false)
		return
	}
	d.ResetContextFocus()
	d.LoadContext(false)
}

func (d *Inspector) ShowContext(f core.ContextTarget) {
	f.Hash = d.Host.SessionHashes(f.Hash)
	d.Host.Navigate(core.Location{Section: "01-Usage", Tab: "上下文", Query: d.Base(), Focus: f})
}

func (d *Inspector) OpenRequestContext(r stats.Request) {
	d.ShowContext(core.ContextTarget{Route: r.Route, At: r.At, Agent: r.Agent, Hash: r.Session, Model: r.Model, Input: r.Input, Read: r.Read, Write: r.Write})
}

func (d *Inspector) OpenSessionContext(s *sessionstats.LocalConversation) {
	d.ShowContext(core.ContextTarget{Agent: widgets.Fallback(s.App, s.Agent), Key: s.ID, Hash: sessionstats.SessionHashes(&s.Session), First: s.Start, Last: s.Last, Title: widgets.SessionName(s.Session)})
}

func (d *Inspector) OpenSessionCache(hash, title string) {
	if hash != "" {
		d.ShowContext(core.ContextTarget{Hash: hash, Title: title, CacheView: true})
	}
}

func (s *ContextSession) Target() core.ContextTarget {
	hash := s.hashes
	if hash == "" {
		hash = stats.SessionID(s.Agent, s.Key)
	}
	return core.ContextTarget{Agent: s.Agent, Key: s.Key, Hash: hash, First: s.First, Last: s.Last, Title: s.Title, Model: s.Model}
}

func (s *ContextSession) LatestPrompt() RequestPrompt {
	pt := ContextPoint{ID: s.LatestID, Time: s.Last, CacheUnknown: true}
	if i := s.pointIndex(s.LatestID, s.Last); i >= 0 {
		pt = s.Points[i]
	}
	return RequestPrompt{Point: pt, Prompt: s.Latest, agent: s.Agent, model: s.Model}
}

func (s *ContextSession) pointIndex(id int64, at time.Time) int {
	return slices.IndexFunc(s.Points, func(p ContextPoint) bool {
		return p.ID == id && (at.IsZero() || p.Time.Equal(at))
	})
}

func (s *ContextSession) latestIs(f core.ContextTarget) bool {
	return s.LatestID == f.Route && (f.At.IsZero() || s.Last.Equal(f.At))
}

func (s *ContextSession) conflictsWith(f core.ContextTarget) bool {
	return f.Route > 0 && !f.At.IsZero() && s.pointIndex(f.Route, time.Time{}) >= 0 && s.pointIndex(f.Route, f.At) < 0
}

func (d *Inspector) loadContextDetail(force bool) {
	f, run, report := d.Focus, d.Running, d.ContextReport.Data
	// A session follows new ledger entries. A selected point stays pinned.
	if f.Route == 0 && d.Page != nil && d.detailRevision != d.Page.Revision {
		d.detailRevision = d.Page.Revision
		force = force || d.ContextDetail.Busy
		d.ContextDetail.Stale = true
	}
	if force {
		report = nil
		d.lastSeries = nil
		core.DiscardData(&d.ContextInputs)
	} else if s := d.lastSeries; s != nil && s.Key == f.Key && s.Agent == f.Agent && f.Route > 0 {
		report = &ContextReport{Sessions: []ContextSession{*s}}
	}
	core.LoadData(d.Runtime, &d.ContextDetail, force, func(ctx context.Context) (*ContextDetail, error) {
		return ReadContextDetail(ctx, f, run, report)
	})
}

func (d *Inspector) loadLedgerInputs(f core.ContextTarget) {
	if f.Hash == "" || d.Index == nil || d.Page == nil || d.Page.Revision == 0 || d.ContextInputs.Issue != "" {
		return
	}
	idx, page, offset := d.Index, d.Page, d.ContextInputOffset
	previous := d.ContextInputs.Data
	core.LoadData(d.Runtime, &d.ContextInputs, false, func(ctx context.Context) (*ContextLedger, error) {
		if !page.Query.Overview() || page.Query.Period != usage.All {
			var err error
			page, err = idx.Read(ctx, stats.Query{Period: usage.All})
			if err != nil {
				return nil, err
			}
		}
		// Paging a long history only reads the next 24 entries. Reuse
		// the aggregate exclusively for this session and generation.
		out := &ContextLedger{Revision: page.Revision}
		if previous != nil && previous.Revision == page.Revision && previous.ID == f.Hash {
			out.Cache = previous.Cache
		}
		var err error
		if out.Cache == nil {
			out.Cache, err = idx.SessionCache(ctx, page, f.Hash)
			if err != nil {
				return nil, err
			}
		}
		if offset >= out.Cache.Known+out.Cache.Unknown {
			offset = max(0, (out.Cache.Known+out.Cache.Unknown-1)/stats.InputPageSize*stats.InputPageSize)
		}
		out.InputPage, err = idx.SessionInputs(ctx, page, f.Hash, offset)
		return out, err
	})
}

// A row of the ledger can refer to a session for which no gateway
// prompt was ever recorded. Keep the selected request exact even if the
// session has a newer prompt, or has been compacted since then.
func ReadContextDetail(ctx context.Context, f core.ContextTarget, run *core.LocalGateway, report *ContextReport) (*ContextDetail, error) {
	return readContextDetail(ctx, f, report, contextTrace(ctx, run))
}

func readContextDetail(ctx context.Context, f core.ContextTarget, report *ContextReport, recent func() []gateway.Route) (*ContextDetail, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := &ContextDetail{}
	if report != nil && f.Route > 0 {
		for i := range report.Sessions {
			s := &report.Sessions[i]
			if s.pointIndex(f.Route, f.At) < 0 || f.Key != "" && !matchesContextSession(f, s.Agent, s.Key) {
				continue
			}
			out.Series = s
			if s.latestIs(f) && s.Latest != nil {
				out.RequestPrompt = s.LatestPrompt()
			}
			f.Key, f.Agent, f.First, f.Last = s.Key, s.Agent, s.First, s.Last
			break
		}
	}
	if f.Route > 0 && out.Prompt == nil {
		out.Point = ContextPoint{ID: f.Route, Time: f.At, CacheUnknown: true}
		r, ok := findContextRoute(ctx, f.Route, f.At, recent)
		if ok {
			key := contextRouteSession(&r)
			if r.ParentSession == "" && r.Session == "" && out.Series == nil {
				var owners contextOwners
				key = owners.session(&r)
			}
			if f.Key != "" && out.Series == nil && !matchesContextSession(f, contextAgentName(r.Agent), key) {
				return out, ctx.Err()
			}
			out.RequestPrompt = promptFromRoute(r)
			if f.Key == "" && r.Sub == "" {
				f.Key = key
				f.Agent = contextAgentName(r.Agent)
				f.First, f.Last = r.Time, r.Time
			}
		}
	}
	// A list row has only a short tail. Fetch the longer timeline once
	// when opening a point from it, then reuse that series when stepping.
	if ctx.Err() != nil || out.Series != nil && out.Series.detailed {
		return out, ctx.Err()
	}
	if f.Route == 0 && f.Key == "" && f.Hash != "" {
		list, err := sessionstats.ReadActivityList(ctx, nil)
		for key := range strings.SplitSeq(f.Hash, usage.PickSep) {
			if s, ok := list.SessionByHash(strings.TrimPrefix(key, "gateway-")); ok {
				f.Key, f.Agent, f.First, f.Last = s.ID, widgets.Fallback(s.App, s.Agent), s.Start, s.Last
				if !strings.Contains(f.Hash, usage.PickSep) {
					f.Hash = sessionstats.SessionHashes(&s)
				}
				break
			}
		}
		if f.Key == "" {
			f = contextTargetByHash(f, recent())
			if f.Key == "" && err != nil {
				return nil, err
			}
		}
	}
	if f.Agent != "" && f.Key != "" && (f.Last.IsZero() || !f.Last.In(gateway.HistoryZone()).Before(contextOldestDay())) {
		s, err := readContextSession(ctx, f, recent())
		if err != nil && out.Prompt == nil && out.Series == nil {
			return nil, err
		}
		if s != nil && !s.conflictsWith(f) {
			s.detailed = true
			if hasContextHash(f.Hash, s.Agent, s.Key) {
				s.hashes = f.Hash
			}
			out.Series = s
			if f.Route == 0 || out.Prompt == nil && s.latestIs(f) {
				out.RequestPrompt = s.LatestPrompt()
			}
		}
	}
	return out, ctx.Err()
}

func promptFromRoute(r gateway.Route) RequestPrompt {
	pt := ContextPoint{ID: r.ID, Time: r.Time, CacheUnknown: true}
	if r.Prompt != nil {
		pt.Tokens, pt.Window = r.Prompt.Tokens, r.Prompt.Window
	}
	if len(r.Usage) > 0 {
		u := r.Usage[len(r.Usage)-1]
		pt.CacheTotal = u.Input + u.CacheRead + u.CacheWrite
		pt.Cache, pt.CacheUnknown = u.CacheRead, u.CacheUnknown || pt.CacheTotal == 0
	}
	return RequestPrompt{Point: pt, model: r.Model, agent: r.Agent, Prompt: r.Prompt}
}

func contextOldestDay() time.Time {
	loc := gateway.HistoryZone()
	now := time.Now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day()-29, 0, 0, 0, 0, loc)
}

func routeByID(ctx context.Context, id int64, at time.Time, run *core.LocalGateway) (gateway.Route, bool) {
	return findContextRoute(ctx, id, at, contextTrace(ctx, run))
}

func findContextRoute(ctx context.Context, id int64, at time.Time, recent func() []gateway.Route) (gateway.Route, bool) {
	if ctx.Err() != nil {
		return gateway.Route{}, false
	}
	if r, ok := gateway.HistoryRoute(id, at.In(gateway.HistoryZone())); ok && (at.IsZero() || r.Time.Equal(at)) {
		return r, true
	}
	for _, r := range recent() {
		if r.ID == id && (at.IsZero() || r.Time.Equal(at)) {
			return r, true
		}
	}
	return gateway.Route{}, false
}
