package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Only route metadata is kept in navigation history. A prompt body is
// requested separately, on opening one of its parts.
type contextTarget struct {
	agent, key, hash, title, model string
	first, last, at                time.Time
	route                          int64
	input, read, write             int
}

func (f contextTarget) active() bool { return f.route > 0 || f.key != "" || f.hash != "" }

type contextPoint struct {
	ID                    int64
	Time                  time.Time
	Tokens, Window, Cache int
	CacheUnknown          bool `json:"cache_unknown"`
	cacheTotal            int
}
type contextSession struct {
	Agent, Key, Title, Model         string
	First, Last                      time.Time
	Requests, Peak, Window, Compacts int
	Latest                           *gateway.Prompt
	LatestID                         int64
	Points                           []contextPoint
	detailed                         bool
}
type contextScore struct {
	Key          string
	Points, Most float64
}
type contextTag struct {
	Key, Tone string
	Value     float64
}
type contextAgent struct {
	Agent                             string
	Requests, Sessions, Errors, Calls int
	Median, P90, Baseline, Window     int
	Cache                             float64
	Growth                            int
	PeakFill                          float64
	Compacts                          int
	Shares                            map[string]float64
	MCP, Score                        int
	Scores                            []contextScore
	Tags                              []contextTag
	Models                            []string
	LatestID                          int64
	LatestTime                        time.Time
	Clients                           []string
}
type contextReport struct {
	Days     int
	Agents   []contextAgent
	Sessions []contextSession
	digest   [sha256.Size]byte
}
type requestPrompt struct {
	point        contextPoint
	prompt       *gateway.Prompt
	model, agent string
}
type contextDetail struct {
	series *contextSession
	requestPrompt
}
type contextAnalysis struct {
	contextReport                                                               dataset[contextReport]
	tuning                                                                      dataset[tuneState]
	contextPeriod                                                               int
	contextAgent, contextExpanded, expandedProfile, expandedAdvice, contextJump string
	contextLimit                                                                int
	contextQuery, contextModel                                                  string
	contextSort                                                                 string
	focusContextSearch                                                          bool
	contextChecked, tuningChecked                                               time.Time
	contextList                                                                 contextResults
	promptLayout                                                                promptLayout
	menuPoint                                                                   contextPoint
	menuPointKey                                                                string
	contentsKind                                                                string
	contentsLimit                                                               int
	contentsRoute                                                               int64
	detailRestoreY                                                              float32
	lastSeries                                                                  *contextSession
	focus                                                                       contextTarget
	contextDetail                                                               dataset[contextDetail]
	contextInputs                                                               dataset[stats.InputPage]
	contextInputOffset                                                          int
	detailScroll                                                                ui.ScrollState
}

func (d *desktop) contextDays() int {
	switch d.options.ContextRange {
	case "1":
		return 1
	case "30":
		return 30
	}
	return 7
}

func discardData[T any](s *dataset[T]) {
	if s.stop != nil {
		s.stop()
	}
	*s = dataset[T]{}
}
func (d *desktop) resetContextFocus() {
	discardData(&d.contextDetail)
	discardData(&d.contextInputs)
	d.detailScroll = ui.ScrollState{}
	d.detailRestoreY = 0
	d.contextInputOffset = 0
	d.focus = contextTarget{}
}
func (d *desktop) clearContext() {
	d.resetContextFocus()
	discardData(&d.contextReport)
	discardData(&d.tuning)
	d.contextAnalysis = contextAnalysis{}
}

func (d *desktop) loadContext(force bool) {
	if d.focus.active() {
		d.loadContextDetail(force)
		return
	}
	days := d.contextDays()
	if d.contextPeriod != days {
		d.contextPeriod = days
		d.contextAgent, d.contextExpanded, d.expandedProfile, d.expandedAdvice = "", "", "", ""
		d.contextLimit = 0
		d.contextModel = ""
		d.contextList = contextResults{}
		d.lastSeries = nil
		d.promptLayout = promptLayout{}
		discardData(&d.contextReport)
		discardData(&d.tuning)
	}
	if d.win == nil {
		return
	}
	now := time.Now()
	interval := d.refreshInterval()
	if interval > 0 && !d.contextReport.busy && now.Sub(d.contextChecked) >= interval {
		d.contextReport.stale = true
	}
	// Replaying local conversations is independent of the gateway's live
	// route history. Refresh it on a ledger change, F5 or once per minute.
	if interval > 0 && !d.tuning.busy && now.Sub(d.tuningChecked) >= max(interval, time.Minute) {
		d.tuning.stale = true
	}
	q := url.Values{"days": {strconv.Itoa(days)}}
	prev := d.contextReport.data
	if force || !d.contextReport.busy && (prev == nil || d.contextReport.stale) {
		d.contextChecked = now
	}
	loadData(d, &d.contextReport, force, func(ctx context.Context) (*contextReport, error) {
		response, err := management.Get(ctx, "context", q, "")
		if err != nil {
			return nil, err
		}
		return decodeContextReport(response.Body, prev)
	})
	if force || !d.tuning.busy && (d.tuning.data == nil || d.tuning.stale) {
		d.tuningChecked = now
	}
	loadData(d, &d.tuning, force, func(ctx context.Context) (*tuneState, error) {
		var advice tuneState
		err := management.Call(ctx, "tune", q, nil, &advice)
		return &advice, err
	})
}

// The context endpoint caches its answer but has no session-style delta
// header. Keep the filtered and sorted views when it returns the same data.
func decodeContextReport(data []byte, prev *contextReport) (*contextReport, error) {
	digest := sha256.Sum256(data)
	if prev != nil && prev.digest == digest {
		return prev, nil
	}
	report := &contextReport{digest: digest}
	err := json.Unmarshal(data, report)
	return report, err
}

func (d *desktop) closeContextDetail() {
	if !d.focus.active() {
		return
	}
	if len(d.previous) > 0 {
		d.back(false)
		return
	}
	d.resetContextFocus()
	d.loadContext(false)
}

func (d *desktop) showContext(f contextTarget) {
	d.navigate(location{section: "01-Usage", tab: "上下文", query: d.base(), focus: f})
}
func (d *desktop) openRequestContext(r stats.Request) {
	d.showContext(contextTarget{route: r.Route, at: r.At, agent: r.Agent, hash: r.Session, model: r.Model, input: r.Input, read: r.Read, write: r.Write})
}
func (d *desktop) openSessionContext(s *localConversation) {
	d.showContext(contextTarget{agent: s.Agent, key: s.ID, hash: s.hash(), first: s.Start, last: s.Last, title: sessionName(s.Session)})
}

func (s *contextSession) target() contextTarget {
	return contextTarget{agent: s.Agent, key: s.Key, hash: stats.SessionID(s.Agent, s.Key), first: s.First, last: s.Last, title: s.Title, model: s.Model}
}
func (s *contextSession) latest() requestPrompt {
	pt := contextPoint{ID: s.LatestID, Time: s.Last, CacheUnknown: true}
	if i := slices.IndexFunc(s.Points, func(p contextPoint) bool { return p.ID == s.LatestID }); i >= 0 {
		pt = s.Points[i]
	}
	return requestPrompt{point: pt, prompt: s.Latest, agent: s.Agent, model: s.Model}
}

func (d *desktop) loadContextDetail(force bool) {
	f, run, report := d.focus, d.running, d.contextReport.data
	if force {
		report = nil
		discardData(&d.contextInputs)
	} else if s := d.lastSeries; s != nil && s.Key == f.key && s.Agent == f.agent && f.route > 0 {
		report = &contextReport{Sessions: []contextSession{*s}}
	}
	loadData(d, &d.contextDetail, force, func(ctx context.Context) (*contextDetail, error) {
		return readContextDetail(ctx, f, run, report)
	})
}

func (d *desktop) loadLedgerInputs(f contextTarget) {
	if f.hash == "" || d.index == nil || d.page == nil || d.contextInputs.issue != "" {
		return
	}
	idx, page, offset := d.index, d.page, d.contextInputOffset
	loadData(d, &d.contextInputs, false, func(ctx context.Context) (*stats.InputPage, error) {
		if !page.Query.Overview() || page.Query.Period != usage.All {
			var err error
			page, err = idx.Read(ctx, stats.Query{Period: usage.All})
			if err != nil {
				return nil, err
			}
		}
		return idx.SessionInputs(ctx, page, f.hash, offset)
	})
}

// A row of the ledger can refer to a session for which no gateway
// prompt was ever recorded. Keep the selected request exact even if the
// session has a newer prompt, or has been compacted since then.
func readContextDetail(ctx context.Context, f contextTarget, run *localGateway, report *contextReport) (*contextDetail, error) {
	out := &contextDetail{}
	if report != nil && f.route > 0 {
		for i := range report.Sessions {
			s := &report.Sessions[i]
			if !slices.ContainsFunc(s.Points, func(pt contextPoint) bool { return pt.ID == f.route }) {
				continue
			}
			out.series = s
			if s.LatestID == f.route && s.Latest != nil {
				out.requestPrompt = s.latest()
			}
			f.key, f.agent, f.first, f.last = s.Key, s.Agent, s.First, s.Last
			break
		}
	}
	if f.route > 0 && out.prompt == nil {
		out.point = contextPoint{ID: f.route, Time: f.at, CacheUnknown: true}
		r, ok := routeByID(ctx, f.route, f.at, run)
		if ok {
			out.requestPrompt = promptFromRoute(r)
			if f.key == "" && r.Sub == "" {
				f.key = fallback(r.ParentSession, fallback(r.Session, r.Conv))
				f.agent = r.Agent
				f.first, f.last = r.Time, r.Time
			}
		}
	}
	// A list row has only a short tail. Fetch the longer timeline once
	// when opening a point from it, then reuse that series when stepping.
	if ctx.Err() != nil || out.series != nil && (out.series.detailed || out.series.Requests <= len(out.series.Points)) {
		return out, ctx.Err()
	}
	if f.route == 0 && f.key == "" && f.hash != "" {
		list, err := readActivityList(ctx, nil)
		if err != nil {
			return nil, err
		}
		for i := range list.Sessions {
			s := &list.Sessions[i]
			if s.hash() == f.hash {
				f.key, f.agent, f.first, f.last = s.ID, s.Agent, s.Start, s.Last
				break
			}
		}
	}
	if f.agent != "" && f.key != "" && (f.last.IsZero() || !f.last.In(gateway.HistoryZone()).Before(contextOldestDay())) {
		q := url.Values{"agent": {f.agent}, "id": {f.key}}
		if !f.first.IsZero() {
			q.Set("from", f.first.Format(time.RFC3339))
		}
		if !f.last.IsZero() {
			q.Set("to", f.last.Format(time.RFC3339))
		}
		var reply struct{ Session *contextSession }
		if err := management.Call(ctx, "context/session", q, nil, &reply); err != nil && out.prompt == nil && out.series == nil {
			return nil, err
		}
		if s := reply.Session; s != nil {
			s.detailed = true
			out.series = s
			if f.route == 0 || f.route == s.LatestID {
				out.requestPrompt = s.latest()
			}
		}
	}
	return out, ctx.Err()
}

func promptFromRoute(r gateway.Route) requestPrompt {
	pt := contextPoint{ID: r.ID, Time: r.Time, CacheUnknown: true}
	if r.Prompt != nil {
		pt.Tokens, pt.Window = r.Prompt.Tokens, r.Prompt.Window
	}
	if len(r.Usage) > 0 {
		u := r.Usage[len(r.Usage)-1]
		pt.cacheTotal = u.Input + u.CacheRead + u.CacheWrite
		pt.Cache, pt.CacheUnknown = u.CacheRead, u.CacheUnknown || pt.cacheTotal == 0
	}
	return requestPrompt{point: pt, model: r.Model, agent: r.Agent, prompt: r.Prompt}
}

func contextOldestDay() time.Time {
	loc := gateway.HistoryZone()
	now := time.Now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day()-29, 0, 0, 0, 0, loc)
}

func routeByID(ctx context.Context, id int64, at time.Time, run *localGateway) (gateway.Route, bool) {
	if r, ok := gateway.HistoryRoute(id, at.In(gateway.HistoryZone())); ok {
		return r, true
	}
	var trace gateway.TraceState
	if run != nil {
		trace = run.server.Trace(ctx, 0, 0)
	} else if ctx.Err() == nil {
		trace, _ = gateway.OwnerTrace(ctx, 0, 0)
	}
	for _, r := range trace.Routes {
		if r.ID == id {
			return r, true
		}
	}
	return gateway.Route{}, false
}
