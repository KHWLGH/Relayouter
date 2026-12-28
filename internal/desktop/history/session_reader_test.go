package history

import (
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

func TestTranscriptSearchPosition(t *testing.T) {
	tr := &Transcript{ID: "search", find: "过滤", hit: sessions.Hit{Role: "user", Kind: "text", Match: "过滤"}}
	tr.Parts = []sessions.Part{{Role: "assistant", Kind: "text", Text: "过滤"}, {Role: "tool", Kind: "tool_result", Text: "过滤"}, {Role: "user", Kind: "text", Text: "需要过滤"}}
	var r transcriptList
	r.index(tr, true, tr.find)
	if r.Match != 2 || len(r.Rows) != 2 {
		t.Fatal("typed hit resolved to a reply or tool")
	}
	tr.hit = sessions.Hit{Role: "tool", Kind: "tool_result", Match: "过滤"}
	r = transcriptList{}
	r.index(tr, true, tr.find)
	if r.Match != 1 || len(r.Rows) != 3 || !r.expanded[1] {
		t.Fatal("tool hit not disclosed")
	}
	tr.hit = sessions.Hit{Match: "搜索"}
	tr.Parts = []sessions.Part{{Role: "user", Text: "搜索"}, {Role: "user", Text: "搜索%2Fa%20b%2F"}}
	_, phrase := tr.SearchMessages(`搜索 "a b"`)
	_, missing := tr.SearchMessages(`"搜索 b"`)
	if phrase != 1 || missing != -1 {
		t.Fatal("multi-term search ignored quoted phrases or percent escapes")
	}
	tr.TypedOnly = true
	tr.Parts = []sessions.Part{
		{Role: "user", Kind: "text", Text: "<system-reminder>缓存</system-reminder>继续"},
		{Role: "user", Kind: "text", Text: "This session is being continued from a previous conversation 缓存"},
		{Role: "user", Kind: "text", Text: "<local-command-stdout>缓存</local-command-stdout>"},
		{Role: "user", Kind: "context", Text: "<command-name>/缓存</command-name>"},
	}
	found, first := tr.SearchMessages("缓存")
	if len(found) != 1 || first != 3 || typedWords(tr.Parts[3]) != "/缓存" {
		t.Fatalf("matched agent-injected text or missed a command: %v", found)
	}
}
