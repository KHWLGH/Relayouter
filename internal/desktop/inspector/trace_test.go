package inspector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
)

func TestTraceFailuresAndHandoffs(t *testing.T) {
	now := time.Now()
	state := gateway.TraceState{Routes: []gateway.Route{
		{ID: 1, Agent: "codex", Model: "fast", Done: true, Status: 429, Error: "private vendor response", Tries: []gateway.Try{{ID: "a", Done: true, Status: 429, Fail: "quota", Passed: true}}},
		{ID: 2, Agent: "codex", Model: "group", Done: true, Status: 200, Order: []gateway.Weighed{
			{ID: "a", Provider: "first", User: "private account"}, {ID: "b", Provider: "second"},
		}, Tries: []gateway.Try{
			{ID: "a", Model: "fallback-1", Done: true, Status: 429, Fail: "rate", Rest: &gateway.Rest{Until: now.Add(time.Minute)}},
			{ID: "b", Model: "fallback-2", Done: true, Status: 200},
		}},
		{ID: 3, Done: true, Status: usage.StatusCanceled, Error: usage.AgentCanceled},
		{ID: 4, Done: true, Status: 200, Error: "upstream error message", Fail: "cut"},
		{ID: 10, Bytes: 100, Masked: &gateway.Masked{N: 1}},
	}}
	v := MergeTrace(nil, state)
	for _, tc := range []struct{ filter, query, want string }{
		{"active", "", "10"}, {"success", "", "2"}, {"limited", "", "2,1"}, {"retry", "", "2"}, {"rerouted", "", "2"},
		{"error", "", "4,1"}, {"canceled", "", "3"}, {"masked", "", "10"}, {"", "#1", "1"}, {"", "首字超时", ""},
		{"", "FALLBACK-1", "2"}, {"", "FIRST", "2"}, {"error", "Codex", "1"}, {"", "上游流中断", "4"},
		{"", "private", ""}, {"", "upstream error message", ""},
	} {
		var got []string
		for _, item := range v.filtered(tc.filter, tc.query) {
			got = append(got, item.ID)
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("filter %s, query %q: %v want %q", tc.filter, tc.query, got, tc.want)
		}
	}
	if s := v.Rows["1"]; s.rerouted || s.reason != "额度已用尽" || !strings.Contains(s.tries[0].status, "直返") {
		t.Errorf("direct upstream failure %+v", s)
	}
	if s := v.Rows["2"]; s.tries[0].reason != "上游限流" || !s.tries[0].until.Equal(now.Add(time.Minute)) || !strings.Contains(s.tries[0].status, "转交") {
		t.Errorf("handoff %+v", s)
	}
	if v.Rows["4"].Status != "失败" || v.Rows["10"].Status != "传输中" {
		t.Fatal("stream failure or progress was dropped")
	}
	next := MergeTrace(v, gateway.TraceState{IDs: []int64{1, 10}, Routes: []gateway.Route{{ID: 10, Done: true, Status: 200}}})
	if len(next.Rows) != 2 || next.Rows["1"] != v.Rows["1"] || next.Rows["10"].active || !v.Rows["10"].active || next.items[0].ID != "10" {
		t.Fatal("invalid incremental trace merge")
	}
}

func TestTraceModelSelection(t *testing.T) {
	v := MergeTrace(nil, gateway.TraceState{Routes: []gateway.Route{
		{ID: 1, Model: "codex-auto-review", Moved: &gateway.ModelMove{To: "relay/check", Why: "stand-in"}},
		{ID: 2, Model: "claude-haiku-4-5", Moved: &gateway.ModelMove{To: "group/fast", Why: "claude-tier"}},
		{ID: 3, Model: "lead", Subagent: &gateway.SubagentPick{To: "relay/child", Kept: "the gateway key may not use it"}},
		{ID: 4, Model: "small", Subagent: &gateway.SubagentPick{To: "relay/main", Lead: true}},
		{ID: 5, Model: "small", Moved: &gateway.ModelMove{To: "relay/base", Why: "private label"},
			Subagent: &gateway.SubagentPick{To: "relay/sub", Kept: "private account"}},
		{ID: 6, Model: "fast", Served: "vendor/fast-v2", Swapped: true, Counted: "vendor/billed"},
	}})
	if len(v.filtered("model", "")) != 5 || len(v.filtered("rerouted", "")) != 0 {
		t.Fatal("a model substitution was confused with a handoff or skipped suggestion")
	}
	for query, id := range map[string]string{
		"codex-auto-review": "1", "RELAY/check": "1", "分级": "2", "无权使用": "3", "跟随主 Agent": "4", "relay/base": "5",
		"fast-v2": "6", "billed": "6",
	} {
		if got := v.filtered("", query); len(got) != 1 || got[0].ID != id {
			t.Errorf("query %q: got %v, want %s", query, got, id)
		}
	}
	if len(v.filtered("", "private")) != 0 || v.Rows["5"].target != "relay/base" || v.Rows["3"].target != "" {
		t.Fatal("displayed an unknown upstream reason or applied an unavailable model")
	}
}

func TestTraceReconnectAndHandover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		steps := []struct {
			seq int64
			pid int
			ok  bool
			id  int64
		}{
			{6, 101, true, 1}, {7, 101, true, 2}, {0, 0, false, 0}, {0, 0, false, 0},
			{1, 202, true, 3}, {50, 203, true, 4}, {51, 203, true, 5},
		}
		var calls int
		var views []*TraceView
		var interruptions int
		start := time.Now()
		read := func(ctx context.Context, seq int64, wait time.Duration) (gateway.TraceState, bool) {
			if calls >= len(steps) {
				t.Fatal("unexpected poll")
			}
			if seq != []int64{0, 6, 7, 0, 0, 1, 0}[calls] || (wait == 0) != (seq == 0) {
				t.Fatalf("step %d, bad cursor %d wait %s", calls, seq, wait)
			}
			s := steps[calls]
			calls++
			ids := []int64{s.id}
			if s.id == 2 {
				ids = []int64{1, 2}
			}
			return gateway.TraceState{Seq: s.seq, By: &gateway.TraceBy{Pid: s.pid}, IDs: ids, Routes: []gateway.Route{{ID: s.id}}}, s.ok
		}
		watchTrace(ctx, read, func(v *TraceView, issue string) {
			if issue != "" {
				interruptions++
				return
			}
			views = append(views, v)
			if calls == len(steps) {
				cancel()
			}
		})
		if time.Since(start) != 6*time.Second || interruptions != 1 || len(views) != 4 {
			t.Fatalf("reconnect sequence %d updates, %d issues, %s", len(views), interruptions, time.Since(start))
		}
		if len(views[1].Rows) != 2 || len(views[2].Rows) != 1 || views[2].Rows["3"] == nil || len(views[3].Rows) != 1 || views[3].Rows["5"] == nil {
			t.Fatal("gateway ownership mixed traces")
		}
	})
}

func TestTraceCancelDuringRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var calls int
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchTrace(ctx, func(context.Context, int64, time.Duration) (gateway.TraceState, bool) {
				calls++
				return gateway.TraceState{}, false
			}, func(*TraceView, string) {})
		}()
		synctest.Wait()
		cancel()
		<-done
		if calls != 1 {
			t.Fatalf("%d retries after cancellation", calls)
		}
	})
}

func TestTraceExternalGateway(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/magpie/trace" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("after") {
		case "":
			w.Write([]byte(`{"object":"trace","seq":9,"pid":42,"ids":[11,12],"routes":[{"id":11,"done":true,"status":200},{"id":12,"bytes":188}]}`))
		case "9":
			if r.URL.Query().Get("wait") != "1" {
				t.Error("missing long-poll option")
			}
			w.Write([]byte(`{"object":"trace","seq":12,"pid":42,"ids":[11,12],"routes":[{"id":12,"done":true,"status":429,"fail":"quota"}]}`))
		default:
			t.Error("unexpected cursor")
		}
	}))
	defer server.Close()
	t.Setenv("MAGPIE_ADDR", server.Listener.Addr().String())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var views []*TraceView
	watchTrace(ctx, gateway.OwnerTrace, func(v *TraceView, issue string) {
		if issue != "" {
			t.Fatal(issue)
		}
		views = append(views, v)
		if len(views) == 2 {
			cancel()
		}
	})
	if len(views) != 2 || views[0].active != 1 || views[1].active != 0 || views[1].failed != 1 || views[1].Rows["11"] != views[0].Rows["11"] || views[1].Rows["12"].reason != "额度已用尽" {
		t.Fatal("external trace delta did not update counts and retain unmodified rows")
	}
}
