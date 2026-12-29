package inspector

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestRequestContentWindow(t *testing.T) {
	at := time.Date(2026, 12, 3, 0, 0, 0, 80, time.UTC)
	r := stats.Request{At: at, Agent: "agy", Duration: 4910, Input: 93, Output: 17, Read: 64}
	q := contentQuery(r, stats.RequestSource{})
	if q.Get("at") != at.Add(4910*time.Millisecond).Format(time.RFC3339Nano) || q.Get("cache_read") != "64" || q.Get("out") != "17" {
		t.Fatal("gateway request lost completion time or token matching")
	}
	q = contentQuery(r, stats.RequestSource{Log: true, Session: "test-session"})
	if q.Get("session") != "test-session" || q.Get("at") != at.Format(time.RFC3339Nano) || q.Get("from") != at.Add(-time.Millisecond).Format(time.RFC3339Nano) || q.Has("in") {
		t.Fatal("log request must use the precise file timestamp")
	}
}

func TestRequestWireAndLocalArchive(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	call := gateway.Call{RequestBody: "local input", ResponseBody: "local output", ResponseTruncated: true}
	doc := liveDocument(callRef{}, call, true)
	if doc.parts[0] != nil || doc.parts[1] != nil {
		t.Fatal("hidden bodies retained")
	}
	doc = liveDocument(callRef{}, call, false)
	if len(doc.parts[1]) != 1 || !strings.Contains(doc.parts[1][0].title, "开头") {
		t.Fatal("truncated response has no warning")
	}
	if _, err := archiveQuery("../other/file"); err == nil {
		t.Fatal("malformed archive accepted")
	}
	id := "2026-12-03/local-test"
	a := gateway.Archived{ID: id, Request: gateway.ArchivePart{Body: "本机请求"}, Response: gateway.ArchivePart{Body: "本机响应"}}
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := gateway.LocalArchive().Put(t.Context(), "archive/"+id+".json", data); err != nil {
		t.Fatal(err)
	}
	d := &Inspector{Runtime: &core.Runtime{Ctx: t.Context()}}
	sheet, err := d.archivePreview(t.Context(), callRef{archive: id, at: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(sheet.FullBody, 508, 340)
	if _, ok := tt.Find("本机请求"); !ok {
		t.Fatal("archive did not display the request")
	}
	if err := tt.Click("响应"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("本机响应"); !ok {
		t.Fatal("archive did not display the response")
	}
	sheet.Dismiss()
}

func TestRequestCallIdentity(t *testing.T) {
	call := gateway.Call{ID: 7, Route: 123, Time: time.Now()}
	ref := callRef{route: call.Route, at: call.Time.UTC()}
	if !ref.matches(call) {
		t.Fatal("ledger timestamp in a different zone did not match")
	}
	ref.at = ref.at.Add(time.Minute)
	if ref.matches(call) {
		t.Fatal("a reused route id matched another request")
	}
	ref.at, ref.id = call.Time, call.ID+1
	if ref.matches(call) {
		t.Fatal("a different recent call was selected")
	}
}
