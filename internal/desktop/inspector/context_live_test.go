package inspector

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func isolateContext(t *testing.T) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_TEST_SANDBOX", "1")
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:0")
	if filepath.Dir(gateway.HistoryDir()) != settings.Dir() {
		t.Fatal("routing history is outside the test profile")
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{}}
	}); err != nil {
		t.Fatal(err)
	}
}

func appendContextHistory(t *testing.T, routes ...gateway.Route) {
	t.Helper()
	dir := gateway.HistoryDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		name := route.Time.In(gateway.HistoryZone()).Format(time.DateOnly) + ".jsonl"
		file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewEncoder(file).Encode(route)
		if closeErr := file.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
}

func sampleContextRoute(id int64, at time.Time, tokens int) gateway.Route {
	return gateway.Route{
		ID: id, Time: at, Done: true, Status: 200, Agent: "claude", Model: "demo", Session: "shared",
		Usage: []gateway.RouteUsage{{Input: tokens - 500, CacheRead: 500}},
		Prompt: &gateway.Prompt{Tokens: tokens, Window: 100000, Counted: true, Parts: []gateway.PromptPart{
			{Kind: gateway.PartTools, Tokens: 6000, Items: []gateway.PromptItem{{Tag: "mcp", Name: "synthetic-tool", Tokens: 6000}}},
			{Kind: gateway.PartChat, Tokens: tokens - 6000},
		}},
	}
}

func TestContextLiveEmbedded(t *testing.T) {
	isolateContext(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Error("unexpected upstream route")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"reply","model":"demo","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"synthetic-reply-only"},"finish_reason":"stop"}],"usage":{"prompt_tokens":37,"completion_tokens":2,"total_tokens":39}}`))
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "ctdemo", Name: "Test", Chat: up.URL + "/v1", Models: []string{"demo"}, Key: "synthetic-context", NoBalanceProbe: true}); err != nil {
		t.Fatal("isolated provider setup failed")
	}

	// In-process handler only. MAGPIE_TEST_SANDBOX disables route writes.
	server := gateway.New()
	run := &core.LocalGateway{Server: server}
	before := gui.ServedGateway()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"ctdemo/demo","messages":[{"role":"user","content":"synthetic-input-only"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "relayouter-test/1.0")
	req.Header.Set(gateway.SessionHeader, "live-session")
	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("in-memory request returned %d", w.Code)
	}
	ctx := t.Context()
	report, err := readContextReport(ctx, 7, nil, contextTrace(ctx, run))
	if err != nil || len(report.Agents) != 1 || len(report.Sessions) != 1 || report.Sessions[0].Key != "live-session" {
		t.Fatal("missing embedded request in the overview", err)
	}
	f := report.Sessions[0].Target()
	detail, err := ReadContextDetail(ctx, f, run, nil)
	if err != nil || detail.Prompt == nil || detail.Prompt.Tokens != 37 || detail.Series == nil || detail.Point.ID != report.Sessions[0].LatestID {
		t.Fatal("missing embedded request in session detail", err)
	}
	data, err := json.Marshal([]any{report, detail})
	if err != nil || strings.Contains(string(data), "synthetic-") {
		t.Fatal("request, reply or credential escaped into a context snapshot")
	}
	var history ContextReport
	if err := magpieapi.Local.Call(ctx, "context", url.Values{"days": {"7"}}, nil, &history); err != nil || len(history.Sessions) != 0 || gui.ServedGateway() != before {
		t.Fatal("the isolated live read modified the shared GUI handler or route history", err)
	}
}

func TestContextLiveMatchesPublishedHistory(t *testing.T) {
	isolateContext(t)
	ctx := t.Context()
	// JSON decodes Z as time.UTC, even when the local zone has zero offset.
	// Use the same location for the in-memory fixtures and the history.
	at := contextDay(time.Now()).Add(time.Hour).UTC()
	first := sampleContextRoute(1, at.AddDate(0, 0, -1), 35000)
	second := sampleContextRoute(2, at, 93000)
	other := sampleContextRoute(3, at, 13000)
	other.Agent = "another"
	appendContextHistory(t, first, second, other)
	pending := []gateway.Route{
		sampleContextRoute(4, at.Add(time.Second), 24000),
		sampleContextRoute(5, at.Add(2*time.Second), 32000),
		sampleContextRoute(6, at.Add(3*time.Second), 45000),
		sampleContextRoute(7, at.Add(4*time.Second), 15000),
		sampleContextRoute(8, at.Add(5*time.Second), 16000),
		sampleContextRoute(9, at.Add(6*time.Second), 75000),
		sampleContextRoute(10, at.Add(7*time.Second), 18000),
	}
	pending[1].Usage[0].CacheUnknown = true
	pending[2].Kind = "title"
	pending[3].Prompt.Parts = []gateway.PromptPart{{Kind: gateway.PartChat, Tokens: 15000}}
	pending[4].Sub = "helper"
	pending[5].Status, pending[5].Error = usage.StatusCanceled, usage.AgentCanceled
	pending[6].Status, pending[6].Error = 503, "synthetic-upstream-error"
	running := sampleContextRoute(11, at.Add(8*time.Second), 80000)
	running.Done = false
	old := sampleContextRoute(12, at.AddDate(0, 0, -7), 95000)
	overlap := second
	overlap.Time = overlap.Time.In(time.FixedZone("another-zone", 5*3600))
	routes := append([]gateway.Route{overlap, running, old, pending[0]}, pending...)
	live := func() []gateway.Route { return routes }
	report, err := readContextReport(ctx, 7, nil, live)
	if err != nil || len(report.Agents) != 2 || len(report.Sessions) != 2 {
		t.Fatal("merged overview missing sessions", err)
	}
	s := report.Sessions[0]
	if s.LatestID != 5 || s.Compacts != 1 || s.Requests != 4 || s.Peak != 93000 || !s.Points[3].CacheUnknown || report.Agents[0].Errors != 1 {
		t.Fatal("wrong deduplication, filters, peak, compaction or errors")
	}
	same, err := readContextReport(ctx, 7, report, live)
	if err != nil || same != report {
		t.Fatal("unchanged trace discarded a filtered snapshot")
	}
	detail, err := readContextDetail(ctx, s.Target(), nil, live)
	if err != nil || detail.Series == nil || !reflect.DeepEqual(detail.Series.Points, s.Points) {
		t.Fatal("session and overview disagree", err)
	}
	appendContextHistory(t, pending...)
	published, err := readContextReport(ctx, 7, report, live)
	if err != nil {
		t.Fatal(err)
	}
	var native ContextReport
	if err := magpieapi.Local.Call(ctx, "context", url.Values{"days": {"7"}}, nil, &native); err != nil {
		t.Fatal(err)
	}
	for _, got := range []*ContextReport{report, published} {
		if !reflect.DeepEqual(got.Agents, native.Agents) || !reflect.DeepEqual(got.Sessions, native.Sessions) {
			t.Fatalf("live and persisted aggregates differ: agents %v sessions %v", !reflect.DeepEqual(got.Agents, native.Agents), !reflect.DeepEqual(got.Sessions, native.Sessions))
		}
	}
}

func TestContextLiveSessionIdentityAndInstant(t *testing.T) {
	isolateContext(t)
	ctx := t.Context()
	at := contextDay(time.Now()).Add(time.Hour)
	file := sessions.Session{ID: "shared", Agent: "claude", App: "claude-desktop"}
	f := core.ContextTarget{Key: file.ID, Agent: file.App, Hash: sessionstats.SessionHashes(&file), First: at, Last: at.Add(time.Minute)}
	onDisk := sampleContextRoute(55, at, 10000)
	onDisk.Agent = file.App
	appendContextHistory(t, onDisk)
	byAgent := sampleContextRoute(56, at.Add(time.Second), 22000)
	impostor := sampleContextRoute(57, at.Add(2*time.Second), 44000)
	impostor.Agent = "unrelated"
	recent := func() []gateway.Route { return []gateway.Route{byAgent, impostor} }
	d, err := readContextDetail(ctx, f, nil, recent)
	if err != nil || d.Series == nil || d.Series.Requests != 2 || d.Series.Agent != file.App || d.Point.ID != 56 || d.Series.Target().Hash != f.Hash {
		t.Fatal("App and Agent aliases were lost or an unrelated session was included", err)
	}
	f.Route, f.At = byAgent.ID, byAgent.Time.Add(time.Nanosecond)
	cached := &ContextReport{Sessions: []ContextSession{*d.Series}}
	wrong, err := readContextDetail(ctx, f, cached, recent)
	if err != nil || wrong.Prompt != nil || !wrong.Point.Time.Equal(f.At) {
		t.Fatal("a different instant with the same ID supplied the selected prompt", err)
	}
	otherTime := sampleContextRoute(onDisk.ID, at.Add(50*time.Second), 42000)
	f.Route, f.At = otherTime.ID, otherTime.Time
	picked, err := readContextDetail(ctx, f, cached, func() []gateway.Route { return []gateway.Route{otherTime} })
	if err != nil || picked.Prompt == nil || picked.Prompt.Tokens != 42000 || !picked.Point.Time.Equal(f.At) {
		t.Fatal("a reused ID hid the correct recent request", err)
	}
	f.Route, f.At, f.Hash = 0, time.Time{}, ""
	single, err := readContextDetail(ctx, f, nil, recent)
	if err != nil || single.Series == nil || single.Series.Requests != 1 || single.Point.ID != onDisk.ID {
		t.Fatal("mixed session identities without an explicit alias", err)
	}
	f.Route, f.At = impostor.ID, impostor.Time
	selected, err := readContextDetail(ctx, f, nil, recent)
	if err != nil || selected.Prompt != nil {
		t.Fatal("a named session accepted a route from an unrelated agent", err)
	}
}

func TestContextLivePublicationAndDayBoundaries(t *testing.T) {
	isolateContext(t)
	ctx := t.Context()
	today := contextDay(time.Now())
	before := sampleContextRoute(101, today.Add(-time.Second), 24000)
	after := sampleContextRoute(102, today.Add(time.Nanosecond), 32000)
	appendContextHistory(t, before)
	f := core.ContextTarget{Key: before.Session, Agent: before.Agent, First: before.Time, Last: before.Time}
	s, err := readContextSession(ctx, f, []gateway.Route{after})
	if err != nil || s == nil || s.Requests != 2 || s.LatestID != after.ID {
		t.Fatal("a session resumed after midnight lost its recent request", err)
	}
	// A write completed between the handler's empty response and the
	// history overlap check. Today's range must contain the request once.
	appendContextHistory(t, after)
	span := contextSpan{today, today.AddDate(0, 0, 1)}
	rows, err := span.changedRows(ctx, []gateway.Route{before, after}, nil, nil)
	if err != nil || len(rows) != 1 || rows[0].point.ID != after.ID {
		t.Fatal("lost or duplicated a request during publication", err)
	}
}

func TestContextLiveLimitsAndRetention(t *testing.T) {
	isolateContext(t)
	today := contextDay(time.Now())
	span := contextSpan{today, today.AddDate(0, 0, 1)}
	routes := make([]gateway.Route, 0, 1100)
	for i := range 85 {
		r := sampleContextRoute(int64(1+i), today.Add(time.Duration(i)*time.Second), 12000)
		r.Session = "older-" + strconv.Itoa(i)
		routes = append(routes, r)
	}
	for i := range 1002 {
		r := sampleContextRoute(int64(100+i), today.Add(time.Duration(100+i)*time.Second), 13000+i)
		routes = append(routes, r)
	}
	rows, err := span.changedRows(t.Context(), routes, nil, nil)
	if err != nil || len(rows) != len(routes) {
		t.Fatal("long timeline lost requests", err)
	}
	if len(rows[85].prompt.Parts[0].Items) != 0 || len(routes[85].Prompt.Parts[0].Items) != 1 {
		t.Fatal("older items were retained or the trace was modified")
	}
	report := &ContextReport{}
	mergeContextReport(report, rows)
	if len(report.Sessions) != 80 || report.Agents[0].Sessions != 86 || len(report.Sessions[0].Points) != 160 || report.Sessions[0].Requests != 1002 {
		t.Fatal("overview caps changed the aggregate counts")
	}
	if len(report.Sessions[0].Latest.Parts[0].Items) != 1 {
		t.Fatal("latest tools were discarded")
	}
	detail, err := readContextSession(t.Context(), report.Sessions[0].Target(), routes)
	if err != nil || detail == nil || len(detail.Points) != 1000 || detail.Points[0].ID != 102 || detail.LatestID != 1101 {
		t.Fatal("detail did not keep the latest 1000 points", err)
	}
}

func TestContextLiveForkIdentity(t *testing.T) {
	isolateContext(t)
	var owners contextOwners
	owners.index([]sessions.Session{
		{Agent: "dsh", ID: "origin", Convs: []string{"opening"}},
		{Agent: "dsh", ID: "fork", ForkOf: "origin", SeedConvs: []string{"opening"}, ResponseIDs: []string{"fork-reply"}},
		{Agent: "dsh", ID: "other", ResponseIDs: []string{"reused"}},
	})
	r := gateway.Route{Agent: "dsh", Conv: "opening", ResponseID: "fork-reply", Time: time.Now()}
	if owners.session(&r) != "fork" {
		t.Fatal("fork was attributed to its source")
	}
	r.ResponseID = "pending"
	if owners.session(&r) != "" {
		t.Fatal("assigned a shared opening before its reply was known")
	}
	r.ResponseID = "reused"
	if owners.session(&r) != "origin" {
		t.Fatal("an unrelated session reused a reply ID")
	}
}

func TestContextLiveOwnerScope(t *testing.T) {
	isolateContext(t)
	ctx := t.Context()
	var calls atomic.Int32
	r := sampleContextRoute(83, contextDay(time.Now()).Add(time.Hour), 8000)
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/v1/magpie/trace" || req.URL.RawQuery != "" {
			t.Error("unexpected owner read")
			http.NotFound(w, req)
			return
		}
		if calls.Add(1) > 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "trace", "seq": 1, "routes": []gateway.Route{r}})
	}))
	defer owner.Close()
	t.Setenv("MAGPIE_ADDR", owner.Listener.Addr().String())
	f := core.ContextTarget{Route: r.ID, At: r.Time}
	detail, err := ReadContextDetail(ctx, f, nil, nil)
	if err != nil || detail.Series == nil || detail.Point.ID != r.ID || calls.Load() != 1 {
		t.Fatal("request and session did not share a single owner snapshot", err)
	}
	appendContextHistory(t, r)
	report, err := readContextReport(ctx, 1, nil, contextTrace(ctx, nil))
	if err != nil || len(report.Sessions) != 1 || calls.Load() != 2 {
		t.Fatal("owner refusal did not fall back to history", err)
	}
	local := &core.LocalGateway{Server: &gateway.Server{}}
	if got := contextTrace(ctx, local)(); len(got) != 0 || calls.Load() != 2 {
		t.Fatal("a local server fell through to the external owner")
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	_, err = readContextReport(canceled, 1, report, contextTrace(canceled, nil))
	if !errors.Is(err, context.Canceled) || calls.Load() != 2 {
		t.Fatal("canceled context lookup made another request")
	}
}
