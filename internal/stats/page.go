package stats

import (
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

const PageSize = 100

// The page format may change without invalidating the expensive daily
// projections. When a persisted fact or hour changes, bump both versions.
// Binary hourly sums need distinct versions even though we still read
// JSON. On downgrade the JSON-only reader must reject the publication
// and rebuild its days from the ledger instead of reusing binary sums.
const projectionVersion = 19
const dailyVersion = 16

type Query struct {
	Period                         usage.Period
	Model, Provider, Agent, Source string
	Answer                         string
	Outcome, Search, Session       string
	Measure                        string
	MinTTFT                        int64   `json:",omitempty"`
	MaxTPS                         float64 `json:",omitempty"`
	Caller, UpstreamKey, Account   string
	Through                        bool
	Computer                       string
	Label                          string `json:"-"`
	labelMembers                   string
	Purpose                        string
	MCPServer, MCPTool             string `json:",omitempty"`
	Route                          int64
	Masked                         bool
	Since, Before                  int64
	Pick                           Span
	Rank                           RankPick
	Offset                         int
}

func (q Query) Overview() bool { return q == (Query{Period: q.Period}) }

// TimeRange keeps the date selector, filter form and chart selection in
// sync when drilling into another dimension of a request.
func (q Query) TimeRange() Query {
	return Query{Period: q.Period, Since: q.Since, Before: q.Before, Pick: q.Pick}
}

// Page is also the on-disk projection. Keep account, key, prompt and error
// strings out of it even when upstream adds new fields to usage.Row.
type Page struct {
	Revision                    int64 `json:"-"`
	Version                     int
	Clears                      [32]byte
	Query                       Query
	Updated                     time.Time
	Total, Diagnostic           int
	From, Until                 int64
	Previous                    []Point
	Compared, ComparedIO        int
	Through                     *Page   `json:",omitempty"`
	Accounts, Callers, ModelsAt []Group `json:",omitempty"`
	Sessions                    []Session
	SessionAgents               []string `json:",omitempty"`
	Active                      int
	Hours                       map[string][24]int
	Sum                         Metrics
	Selection                   KeyUse
	Bucket                      string
	Series                      []Point
	Models, Providers, Agents   []Group
	Keys                        map[string]KeyUse
	Purposes                    []string
	Rows                        []Request
	Tools                       []usage.ToolCalls `json:"-"`
	ToolFailures                int               `json:"-"`
	toolsAt                     time.Time
}

type KeyUse struct {
	Calls, Tokens int
	Cost          float64
}
type Metrics struct {
	P95                                int64
	Calls, Errors, Canceled, Unpriced  int
	Reasoning, Retried, WriteHour      int
	Loops, Timed, Measured, Estimated  int
	UpBytes, DownBytes                 int64
	Credits                            float64
	Credited                           int
	Tokens, Input, Output, Read, Write int
	Cost, TPS, FloorTPS                float64
	TTFT                               int64
	HitRate                            float64
	HasCache                           bool
}

type Point struct {
	At                                                   time.Time
	HasCache                                             bool
	Unpriced                                             int
	Calls, Tokens, Input, Output, Read, Write, Reasoning int
	Cost                                                 float64
	HitRate                                              float64
	TTFT                                                 int64
	TPS                                                  float64
	UpBytes, DownBytes                                   int64
	Timed, Measured                                      int
}

type Session struct {
	ID, Agent, Model string
	Calls, Tokens    int
	Cost             float64
	Prompts          []Prompt
}

type Prompt struct {
	At                 time.Time
	Model              string
	Input, Read, Write int
}

type Group struct {
	ID       string
	Provider string         `json:",omitempty"`
	Answer   string         `json:",omitempty"`
	Own      usage.OwnShare `json:",omitzero"`
	LowHit   bool           `json:",omitempty"`
	Last     time.Time      `json:",omitzero"`
	Recent   []int          `json:",omitempty"`
	Metrics
}

type Request struct {
	LogAhead                               int `json:",omitempty"`
	At                                     time.Time
	Model, Provider, Agent, Source, Status string
	Session                                string
	Account                                string   `json:",omitempty"`
	CacheUnknown                           bool     `json:",omitempty"`
	FailedTry                              bool     `json:",omitempty"`
	Remote                                 bool     `json:",omitempty"`
	Computer                               string   `json:",omitempty"`
	LabelSession                           string   `json:",omitempty"`
	WriteHour                              int      `json:",omitempty"`
	Credits                                *float64 `json:",omitempty"`
	Billable                               bool     `json:",omitempty"`
	Caller, UpstreamKey                    string
	Effort, Wire, Target, Reason, Kind     string
	Requested, Served, Endpoint            string
	MCPServer                              string `json:",omitempty"`
	Retried                                int64
	Swapped                                bool
	Attempt, Reasoning                     int
	Queued, Masking, FirstText, Own        int64
	Code                                   int
	Route                                  int64
	Input, Output, Read, Write             int
	TTFT, Duration                         int64
	TPS                                    float64 `json:",omitempty"`
	FloorTPS                               float64 `json:",omitempty"`
	UpBytes                                int     `json:",omitempty"`
	DownBytes                              int     `json:",omitempty"`
	Cost                                   float64
	Priced                                 bool
}

func metrics(t usage.Totals) Metrics {
	rate, ok := t.HitRate()
	return Metrics{
		Loops: t.Loops, Timed: t.Timed, Measured: t.DecodeN, Estimated: t.FloorN, FloorTPS: t.Floor(),
		UpBytes: t.UpBytes, DownBytes: t.DownBytes,
		Reasoning: t.Reasoning, Retried: t.Retried, WriteHour: t.CacheWrite1h, Credits: t.Credits, Credited: t.Credited,
		Calls: t.Calls, Errors: t.Errors, Canceled: t.Canceled, Unpriced: t.Unpriced,
		Tokens: t.AllTokens(), Input: t.Input, Output: t.Output, Read: t.CacheRead, Write: t.CacheWrite,
		Cost: t.Cost, TPS: t.Speed(), TTFT: t.MeanTTFT(), HitRate: rate, HasCache: ok,
	}
}

func status(r usage.Row) string {
	switch {
	case r.Status == 429 && !r.HandedOn:
		return "限流"
	case r.IsRejected():
		return "拒绝"
	case r.HandedOn:
		return "转交"
	case r.Canceled():
		return "取消"
	case r.Failed():
		return "失败"
	case r.RetriedRequest():
		return "重试成功"
	case r.Source == "log":
		return "本地"
	default:
		return "成功"
	}
}

// Search only projected fields. MCP names have already passed through
// mcpName, and provider credentials, raw sessions and request bodies stay out.
func (r *Request) searchText() string {
	return strings.ToLower(strings.Join([]string{
		r.Model, r.Requested, r.Served, r.Wire, r.Provider, r.Agent, r.Target, r.Effort, r.MCPServer,
	}, "\n"))
}

// Reuse public model names and opaque ids only within one publication.
// No raw account or session identifier is written to a snapshot or SQLite.
type rowProjector struct {
	public   func(string) string
	models   map[string]string
	ids      map[[2]string]string
	accounts map[[2]string]string
}

func newProjector() *rowProjector {
	return &rowProjector{
		public:   provider.PublicRefs(),
		models:   map[string]string{},
		ids:      map[[2]string]string{},
		accounts: map[[2]string]string{},
	}
}

func (p *rowProjector) model(model string) string {
	if model == "" || p.public == nil {
		return model
	}
	if value, ok := p.models[model]; ok {
		return value
	}
	value := p.public(model)
	p.models[model] = value
	return value
}

func (p *rowProjector) opaque(scope, id string) string {
	if id == "" {
		return ""
	}
	key := [2]string{scope, id}
	if v, ok := p.ids[key]; ok {
		return v
	}
	value := SessionID(scope, id)
	p.ids[key] = value
	return value
}

func (p *rowProjector) account(provider, user string) string {
	if user == "" {
		return ""
	}
	key := [2]string{provider, user}
	if v, ok := p.accounts[key]; ok {
		return v
	}
	value := AccountID(provider, user)
	p.accounts[key] = value
	return value
}

func (p *rowProjector) request(r usage.Row) Request {
	r.Model = p.model(r.Model)
	session := r.NativeSession
	if session == "" {
		session = r.Session
	}
	scope, labelID := labelIdentity(r.Agent, session)
	labelSession := p.opaque(scope, labelID)
	sessionID := p.opaque(r.Agent, session)
	if labelSession == sessionID {
		labelSession = ""
	}
	source := usage.SourceOf(r)
	if r.IsRejected() {
		source = "rejected"
	}
	if r.IsProbe() {
		source = r.Source
		if source == "" {
			source = r.Record.Source
		}
	}
	if source == usage.SourceMCP {
		return p.mcpRequest(&r, sessionID, labelSession)
	}
	r.Requested = p.model(r.Requested)
	r.Served = p.model(r.Served)
	r.Wire = p.model(r.Wire)
	endpoint, _, _ := strings.Cut(r.Endpoint, "?")
	var speed, floor float64
	if r.Answered() && r.TTFT > 0 {
		if n, ms := r.Decode(); ms > 0 {
			speed = float64(n) / (float64(ms) / 1000)
		}
	}
	if speed == 0 {
		if n, ms := r.Floor(); ms > 0 {
			floor = float64(n) / (float64(ms) / 1000)
		}
	}
	return Request{Account: p.account(r.Provider, r.Account()), CacheUnknown: r.CacheUnknown, WriteHour: r.CacheWrite1h, Credits: r.Credits,
		TPS: speed, FloorTPS: floor, UpBytes: r.UpBytes, DownBytes: r.DownBytes,
		FailedTry: r.FailedTry(), Remote: r.Computer != "",
		Computer: p.opaque("computer", r.Computer), LabelSession: labelSession,
		Billable:  r.OwnCost != nil || (r.Operation != "" && r.Status > 0 && r.Status < 400 && (r.Operation == "generate_content" || r.Operation == "transcriptions" || r.Operation == "translations" || r.Operation == "speech")),
		Requested: r.Requested, Served: r.Served, Swapped: r.Swapped, Retried: r.Retried, Endpoint: endpoint, Kind: r.Kind, At: r.Time.Local(), Model: r.Model, Agent: r.Agent, Provider: r.Provider, Code: r.Status, Route: r.RouteID, Session: sessionID,
		Caller: p.opaque("caller", r.CallerKeyID), UpstreamKey: p.opaque("provider", r.ProviderKeyID),
		Effort: r.Effort, Wire: r.Wire, Target: r.Upstream, Reason: r.ErrType, Attempt: r.Tries, Reasoning: r.Reasoning,
		Queued: r.Queued, Masking: r.Masking, FirstText: r.FirstText, Own: r.Own,
		Source: source, Status: status(r), TTFT: r.TTFT, Duration: r.Millis,
		Input: r.Input, Output: r.Output, Read: r.CacheRead, Write: r.CacheWrite, Cost: r.Cost, Priced: r.Priced}
}

// The four presets share one projection pass. Finish a preset as soon as
// its oldest row has been read so today's preview can draw immediately.
type snapshot struct {
	all, gateway *report
	start, end   time.Time
	seen         map[string]int
}

func newSnapshot(period usage.Period, now time.Time) *snapshot {
	start, end := period.Since(now), period.Until(now)
	page := Page{Version: projectionVersion, Query: Query{Period: period}, Updated: now.Local()}
	if !start.IsZero() {
		page.From, page.Until = start.UnixNano(), end.UnixNano()
	}
	gateway := page
	page.Hours = map[string][24]int{}
	return &snapshot{all: newReport(&page, now), gateway: newReport(&gateway, now), start: start, end: end, seen: map[string]int{}}
}

func (s *snapshot) add(r *Request, k groupKey) {
	s.all.add(r, k)
	if through(k.Source) {
		s.gateway.add(r, k)
	}
	if k.Source != "rejected" {
		s.all.page.activity(r, s.all.now.Location(), s.seen)
	}
}

func (s *snapshot) finish() *Page {
	s.all.finish()
	s.gateway.finish()
	p := s.all.page
	p.Through = s.gateway.page
	p.Active = len(s.seen)
	markLowHit(p)
	return p
}
