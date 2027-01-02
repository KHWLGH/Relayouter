//go:build packedassets

package stats

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestClaudeJSONWhitespace(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	x := testIndex(t)
	if sessions.ClaudeDir() != root {
		t.Fatal("unexpected Claude directory")
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true}}
	}); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	dir := filepath.Join(root, "projects", "-demo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const id = "11000001-2222-3333-4444-555555555555"
	const prompt = `原文 :  two spaces, "type": "assistant" \\ path`
	at := time.Now().Add(-time.Minute).UTC()
	path := filepath.Join(dir, id+".jsonl")
	write := func(line string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fprintln(f, line)
		if e := f.Close(); err != nil || e != nil {
			t.Fatal(err, e)
		}
	}
	write(fmt.Sprintf(`{"type" : "user", "sessionId": %q, "cwd": "/demo", "timestamp": %q, "message": {"role": "user","content": %q}}`, id, at.Format(time.RFC3339Nano), prompt))
	write(`{"type": "custom-title","customTitle": "保留  空格"}`)
	write(`{"type": "assistant", "message": }`)
	call := func(i, input int, sep string) {
		line := fmt.Sprintf(`{"sessionId":%q,"timestamp":%q,"requestId":"req-%d","message":{"role":"assistant","id":"msg-%d","model":"demo","usage":{"input_tokens":%d,"output_tokens":2},"content":"OK"},"type":"assistant"}`, id, at.Add(time.Duration(i)*time.Second).Format(time.RFC3339Nano), i, i, input)
		write(strings.ReplaceAll(line, `":`, `"`+sep))
	}
	call(1, 10, ": ")
	call(1, 10, " :\t")
	call(2, 20, ":")
	check := func(force bool, n, tokens int) {
		t.Helper()
		if err := x.Refresh(t.Context(), force, nil); err != nil {
			t.Fatal(err)
		}
		p := allRows(t, x, Query{})
		if p.Total != n || p.Sum.Tokens != tokens || !p.Rows[0].At.Equal(at.Add(time.Duration(n)*time.Second)) {
			t.Fatalf("got %d calls, %d tokens, want %d, %d", p.Total, p.Sum.Tokens, n, tokens)
		}
	}
	check(false, 2, 34)
	call(3, 30, "\t:\t")
	check(false, 3, 66)
	check(true, 3, 66)
	list := sessions.List(0)
	if len(list) != 1 || list[0].Input != 60 || list[0].Title != "保留 空格" {
		t.Fatalf("unexpected session summary: %+v", list)
	}
	tr, err := sessions.ReadTranscript(list[0], sessions.ReadAsk{})
	if err != nil || len(tr.Parts) < 2 || tr.Parts[0].Text != prompt {
		t.Fatalf("transcript: %+v %v", tr.Parts, err)
	}
	// An unrelated call may be appended. A gateway request arriving
	// after a matching native call must hide that copy, even when the
	// two sources have different timestamps.
	base := time.Now().In(usage.Zone(""))
	appendRecords(t, gatewaySample(base, 0))
	checkRefresh(t, x, true, 4)
	appendRecords(t, gatewaySample(base, 1))
	checkRefresh(t, x, false, 1)
	matched := gatewaySample(base, 2)
	matched.Agent = "claude"
	matched.RequestID = "req-2"
	appendRecords(t, matched)
	checkRefresh(t, x, false, 5)
	checkFull(t, x, 5)
	if !strings.Contains(sessions.CallCacheVersion(), ",claude=") {
		t.Fatal("old incomplete cache could be reused")
	}
}
