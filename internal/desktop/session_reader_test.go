package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

func TestSessionSpeeds(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Section, d.Foreground = "Sessions", true
	d.Running = &core.LocalGateway{Server: &gateway.Server{}}
	d.SessionRates.Server = d.Running.Server
	d.SessionRates.Next = time.Now().Add(time.Minute)
	s := d.Books.Data.ByID["0"]
	s.Copies = []string{"copy", "active"}
	d.Books.Data.ByID["0"] = s
	n := 30.0
	rows := []gateway.Speed{
		{Agent: s.Agent, Session: s.ID, Rated: true, Avg: 17, Idle: 5},
		{Agent: s.Agent, Session: "copy", Rated: true, Avg: 23, Idle: 1},
		{Agent: s.Agent, Session: "active", Rated: true, Live: true, Now: n, Avg: 24, Peak: 34, Output: 240, Curve: []*float64{&n, nil, &n}},
	}
	d.SessionRates.Update(rows)
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if !tt.HasText("30 tok/s") {
		t.Fatal("in-flight copy must take priority")
	}
	clickOn(t, tt, "会话输出速度 0")
	if !tt.HasText("24 tok/s") || !tt.HasText("34 tok/s") || !tt.HasText("240") {
		t.Fatal("missing round statistics")
	}
	tt.Key(0, ui.KeyEscape)
	d.SessionRates.Update(rows[:2])
	tt.Frame()
	if !tt.HasText("平均 23 tok/s") || tt.HasText("本轮平均") {
		t.Fatal("most recent idle session or popover close failed")
	}
	d.Running = nil
	tt.Frame()
	if tt.HasText("平均 23 tok/s") || len(d.SessionRates.Values) != 0 {
		t.Fatal("stale readings after gateway stopped")
	}
}

func TestSessionReaderNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Section = "Sessions"
	tr := d.Reader.Data
	tr.Parts = nil
	for i := 1; i <= 1000; i++ {
		tr.Parts = append(tr.Parts,
			sessions.Part{Role: "user", Kind: "text", Text: fmt.Sprintf("问题 %04d", i)},
			sessions.Part{Role: "assistant", Kind: "tool_use", Name: "read", Text: "工具参数"},
			sessions.Part{Role: "tool", Kind: "tool_result", Text: "工具正文"},
			sessions.Part{Role: "assistant", Kind: "text", Text: "消息内容"},
		)
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	tt.Frame()
	first, last := d.ReaderList.List.Visible()
	if first != 0 || last > 16 || len(d.ReaderList.Turns) != 1000 || tt.HasText("工具参数") {
		t.Fatalf("unexpected initial rows %d..%d", first, last)
	}
	clickOn(t, tt, "展开消息 2")
	if !tt.HasText("工具参数") {
		t.Fatal("tool call did not open in place")
	}
	clickOn(t, tt, "下一轮")
	tt.Frame()
	if first, _ := d.ReaderList.List.Visible(); first != 4 {
		t.Fatalf("turn 2 starts at %d", first)
	}
	clickOn(t, tt, "会话轮次")
	tt.Type("问题 0800")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if first, _ := d.ReaderList.List.Visible(); first != 799*4 {
		t.Fatalf("turn picker jumped to %d", first)
	}
	clickOn(t, tt, fmt.Sprintf("展开消息 %d", 799*4+2))
	next := *tr
	next.Parts = append(next.Parts, sessions.Part{Role: "assistant", Text: "新消息"})
	d.Reader.Data = &next
	tt.Frame()
	tt.Frame()
	if first, _ := d.ReaderList.List.Visible(); first != 799*4 || !tt.HasText("工具参数") || len(d.ReaderList.Rows) != 4001 {
		t.Fatalf("live refresh moved the reader or collapsed an open tool at %d", first)
	}
	clickOn(t, tt, "阅读仅对话")
	tt.Frame()
	// The previous last answer is now an intermediate step of turn 1000.
	if first, _ := d.ReaderList.List.Visible(); first != 799*2 || len(d.ReaderList.Rows) != 2000 || d.ReaderList.Rows[1999] != 4000 || !tt.HasText("问题 0800") {
		t.Fatalf("filter lost the current prompt: row %d, total %d", first, len(d.ReaderList.Rows))
	}
	clickOn(t, tt, "上一轮")
	tt.Frame()
	if !tt.HasText("问题 0799") {
		t.Fatal("did not move to previous user turn")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("查询")
	if d.Phrase != "查询" {
		t.Fatal("full text search did not receive focus")
	}
	tt.Key(0, ui.KeyEscape)
	if d.Phrase != "" {
		t.Fatal("search did not clear")
	}
}

func TestSessionReaderStepsAndBranches(t *testing.T) {
	widgets.LoadDesign()
	d := sessionTreeDesktop()
	d.Options.SaidOnly = true
	tr := d.Reader.Data
	tr.Parts = []sessions.Part{
		{Role: "user", Text: "分析用量页首次打开时的等待。"},
		{Role: "assistant", Text: "我先检查读取和绘制的顺序。"},
		{Role: "assistant", Kind: "thinking", Text: "比较两个阶段"},
		{Role: "assistant", Kind: "tool_use", Name: "Read", Text: "读取记录"},
		{Role: "tool", Kind: "tool_result", Text: "第一次使用时创建索引"},
		{Role: "assistant", Model: "Sonnet", Text: "首轮等待主要发生在索引创建阶段。"},
		{Role: "user", Text: "已有索引后如何验证？"},
		{Role: "assistant", Text: "我会先查看两次打开时的日志。"},
		{Role: "assistant", Model: "Sonnet", Text: "在相同目录重新打开两次，对比首屏出现的时间。"},
	}
	tt := ui.NewTester(d.view, 1100, 820)
	clickOn(t, tt, "展开关联会话 0")
	saveUIPreview(t, tt, "reader-desktop")
	clickOn(t, tt, "展开步骤 2")
	if !tt.HasText("我先检查读取和绘制的顺序。") {
		t.Fatal("parent progress missing", tt.Texts())
	}
	clickOn(t, tt, "打开子 Agent embedded/0/author")
	// Supply a fresh read for the child at the very same part offsets.
	child := *tr
	child.Parts = append([]sessions.Part(nil), tr.Parts...)
	child.Parts[1].Text = "我先核对依赖。"
	d.Reader.Data = &child
	tt.Frame()
	if tt.HasText("我先核对依赖。") || d.SessionSub != "author" {
		t.Fatal("child inherited parent steps", tt.Texts())
	}
	clickOn(t, tt, "返回上级会话")
	d.Reader.Data = tr
	tt.Frame()
	if !tt.HasText("我先检查读取和绘制的顺序。") || d.SessionSub != "" {
		t.Fatal("parent fold lost", tt.Texts())
	}
}

func TestSessionSwitchFromBodyToTitleSearch(t *testing.T) {
	d := fixture()
	catalog := d.Books.Data
	d.Phrase = "正文"
	d.EditBookSearch()
	if d.SearchDue.IsZero() {
		t.Fatal("typing did not schedule a body search")
	}
	d.BookHits.Data = &history.SessionHits{Phrase: "正文", Matches: map[string]sessions.Hit{"0": {Match: "正文"}}}
	rows := catalog.Rows(history.ConversationFilter{Search: "正文", Hits: d.BookHits.Data})
	if len(rows) != 1 || rows[0].Note != "正文" || catalog.Items[0].Note == "正文" {
		t.Fatal("body hit did not overlay its original row")
	}
	d.Phrase = "图表"
	d.EditBookSearch()
	if d.Books.Data != catalog || d.BookHits.Data != nil {
		t.Fatal("editing after a body search kept stale results")
	}
	rows = catalog.Rows(history.ConversationFilter{Search: d.Phrase})
	if len(rows) != 1 || rows[0].ID != "1" {
		t.Fatal("incremental search did not use the full catalog")
	}
	rows = catalog.Rows(history.ConversationFilter{Agent: "Codex", Folder: "Relayouter", Search: "首次"})
	if len(rows) != 1 || rows[0].ID != "0" {
		t.Fatal("combined filters did not resolve a linked session")
	}
	filter := history.ConversationFilter{Folder: "other"}
	if len(catalog.Rows(filter)) != 0 {
		t.Fatal("incorrect folder")
	}
	extra := &sessionstats.LocalConversation{Session: sessions.Session{Agent: "Codex", ID: "extra", Cwd: "other"}}
	catalog.IncludeLinked(&extra.Session, extra.Hash())
	if len(catalog.Rows(filter)) != 1 {
		t.Fatal("linked row missed by cached filter")
	}
}

func TestSessionBranchesAndActions(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Section = "Sessions"
	s := d.Books.Data.ByID["0"]
	s.Agent = "codex"
	s.Carry = []sessions.Carry{{Agent: "claude", Convert: true}}
	s.Subagents = []sessions.Subagent{{ID: "a", Title: "单测助手"}, {ID: "b", Title: "调查助手"}}
	d.Books.Data.ByID["0"] = s
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "会话更多操作")
	if !tt.HasText("复制续聊命令") || !tt.HasText("仅导出对话消息…") || !tt.HasText("导出完整 Markdown…") {
		t.Fatal("reader menu lacks resume or export")
	}
	clickOn(t, tt, "转换后在 Claude Code 中继续…")
	if d.Dialog == nil || d.Dialog.Submit != "创建并续聊" {
		t.Fatal("conversion confirmation missing")
	}
	clickOn(t, tt, "取消")
	if d.Dialog != nil || d.Books.Stale || d.SessionWorking {
		t.Fatal("cancel created a conversation")
	}
	clickOn(t, tt, "会话分支")
	clickOn(t, tt, "调查助手")
	if d.SessionSub != "b" || d.Reader.Data != nil || d.ReaderList.Entry != nil {
		t.Fatal("main session transcript remained visible for subagent")
	}
	clickOn(t, tt, "会话分支")
	clickOn(t, tt, "主会话")
	if d.SessionSub != "" {
		t.Fatal("did not return to main session")
	}
}

func TestTranscriptBoundary(t *testing.T) {
	widgets.LoadDesign()
	for _, test := range []struct {
		source          string
		cut, tail, more bool
	}{
		{"", true, false, true}, {"gateway", true, false, false}, {"gateway", false, true, true},
	} {
		d := fixture()
		d.Section = "Sessions"
		tr := d.Reader.Data
		tr.Source, tr.Cut, tr.Tail = test.source, test.cut, test.tail
		tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
		if tt.HasText("加载更多消息") != test.more {
			t.Fatalf("continuation %+v", test)
		}
		if !test.more {
			continue
		}
		clickOn(t, tt, "加载更多消息")
		if d.Reader.Data != tr {
			t.Fatal("loading hid the existing transcript")
		}
		tail := &history.Transcript{ID: "0", Transcript: sessions.Transcript{Source: test.source, From: tr.Next(), Parts: []sessions.Part{{Role: "assistant", Text: "结束"}}}}
		joined, err := history.JoinTranscript(tr, tail)
		if err != nil || joined.Next() != 0 || len(joined.Parts) != len(tr.Parts)+1 || joined.LastFrom != tr.Next() {
			t.Fatal("append lost earlier messages or left a stale continuation", err)
		}
		d.Reader.Data = joined
		tt.Frame()
		if tt.HasText("加载更多消息") || len(d.ReaderList.Rows) != len(joined.Parts) {
			t.Fatal("reader did not update after append")
		}
		tail.Parts = append(tail.Parts, sessions.Part{Role: "user", Text: "新消息"})
		refresh, err := history.JoinTranscript(joined, tail)
		if err != nil || len(refresh.Parts) != len(joined.Parts)+1 {
			t.Fatal("refresh duplicated or dropped the appended chunk")
		}
		tail.From = 999999
		if _, err := history.JoinTranscript(refresh, tail); err == nil {
			t.Fatal("accepted a gap in the transcript")
		}
	}
}

func TestSessionCatalogActions(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Section = "Sessions"
	book := d.Books.Data
	book.ByID["1"] = sessions.Session{Agent: "claude", ID: "1", Cwd: "C:/work/test", Models: []sessions.Model{{Model: "m-test"}}}
	book.Tags = map[string][]string{"1": {"目录"}}
	if len(book.Rows(history.ConversationFilter{Search: "m-test"})) != 1 || len(book.Rows(history.ConversationFilter{Search: "目录"})) != 1 {
		t.Fatal("model and label search")
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if !tt.HasText("复制续聊命令") {
		t.Fatal("copy must be visible without a menu")
	}
	clickOn(t, tt, "会话用量详情")
	if d.Dialog == nil || !tt.HasText("整段会话") {
		t.Fatal("reader details")
	}
	clickOn(t, tt, "关闭面板")
	clickOn(t, tt, "按项目分组")
	if !d.Options.GroupByFolder || len(book.Grouped) != 4 {
		t.Fatal("project grouping")
	}
	clickOn(t, tt, "折叠项目 Relayouter")
	if len(book.Grouped) != 3 || d.SessionMenu.Selected != "0" {
		t.Fatal("collapsing project lost reader")
	}
	clickOn(t, tt, "多选会话")
	clickOn(t, tt, "全选会话")
	if len(d.BookSelection) != 2 {
		t.Fatal("project contents not selected")
	}
	clickOn(t, tt, "批量标签")
	if d.Dialog == nil || d.Dialog.Title != "批量编辑标签" {
		t.Fatal("bulk actions")
	}
	clickOn(t, tt, "取消")
	tt.Key(0, ui.KeyEscape)
	if d.BookSelection != nil {
		t.Fatal("escape did not end selection")
	}
}

func TestCatalogSearchAndSelection(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Section = "Sessions"
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "多选会话")
	clickOn(t, tt, "全选会话")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("首次")
	if len(d.BookSelection) != 1 || !d.BookSelection["0"] {
		t.Fatal("multi-selection includes filtered-out sessions")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("保留")
	d.BookHits.Data = &history.SessionHits{Phrase: d.Phrase, Matches: map[string]sessions.Hit{"0": {Role: "user", Match: "保留"}}}
	tt.Frame()
	if d.ReaderList.Match != 2 || d.LocatedID != "0" {
		t.Fatal("search did not locate a body hit in the open reader")
	}
	tt.Key(0, ui.KeyEscape)
	if d.ReaderList.Match >= 0 || d.LocatedID != "" {
		t.Fatal("clearing search retained a stale marker")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Key(0, ui.KeyDown)
	if d.SessionMenu.Selected != "1" {
		t.Fatal("arrow key did not open the next result")
	}
	d.Options.GroupByFolder = true
	d.ClosedProjects = map[string]bool{"Relayouter": true, "": true}
	tt.Frame()
	if d.SessionMenu.Selected != "1" || !tt.HasText("未命名会话") {
		t.Fatal("collapsed group changed the reader when group and session counts matched")
	}
}

func TestSessionNextMatch(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.Section = "Sessions"
		d.Options.SaidOnly = true
		d.Phrase = "缓存"
		d.BookHits.Data = &history.SessionHits{Phrase: d.Phrase, Matches: map[string]sessions.Hit{"0": {Role: "user", Kind: "text", Match: d.Phrase}}}
		d.Reader.Data.Parts = []sessions.Part{
			{Role: "user", Kind: "text", Text: "检查缓存"},
			{Role: "tool", Kind: "tool_result", Text: "缓存命中 98%"},
			{Role: "assistant", Kind: "text", Text: "已经更新"},
			{Role: "user", Kind: "text", Text: "缓存大小"},
			{Role: "assistant", Kind: "text", Text: "缓存了 50 条"},
		}
		tt := ui.NewTester(d.view, size[0], size[1])
		r := &d.ReaderList
		if len(r.Matches) != 4 || r.Match != 0 || len(r.Rows) != 4 {
			t.Fatal("search did not select the first user message")
		}
		clickOn(t, tt, "下一处命中")
		if r.Match != 1 || len(r.Rows) != 5 || !tt.HasText("缓存命中 98%") {
			t.Fatal("next match failed to reveal tool output")
		}
		tt.Key(0, ui.KeyF3)
		if r.Match != 3 || len(r.Rows) != 4 {
			t.Fatal("keyboard navigation failed to return to a user message")
		}
		tt.Key(ui.Shift, ui.KeyF3)
		clickOn(t, tt, "上一处命中")
		clickOn(t, tt, "上一处命中")
		if r.Match != 4 {
			t.Fatal("reverse navigation did not wrap")
		}
		tr := *d.Reader.Data
		tr.Parts = append(tr.Parts, sessions.Part{Role: "assistant", Text: "缓存新增"})
		d.Reader.Data = &tr
		tt.Frame()
		if r.Match != 4 || len(r.Matches) != 5 {
			t.Fatal("refresh discarded the current match")
		}
		tr.TypedOnly = true
		found, first := tr.SearchMessages(d.Phrase)
		if len(found) != 2 || first != 0 || found[1] != 3 {
			t.Fatal("typed navigation included a tool or reply")
		}
		tt.Key(0, ui.KeyEscape)
		if r.Match >= 0 || len(r.Matches) != 0 {
			t.Fatal("clearing search left the match controls active")
		}
	}
}

func TestSessionFindAndExportControls(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.Section = "Sessions"
		d.Books.Data.ByID["1"] = sessions.Session{ID: "1", Agent: "claude", Title: "调整图表刻度"}
		d.Phrase = "用量"
		d.BookHits.Data = &history.SessionHits{Phrase: d.Phrase, Status: "正文匹配 2 个会话", Matches: map[string]sessions.Hit{"0": {Role: "user", Match: "用量"}, "1": {Role: "assistant", Match: "用量"}}}
		tt := ui.NewTester(d.view, size[0], size[1])
		tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
		tt.Type("历史")
		tt.Frame()
		if d.ReaderList.Match != 1 || d.Phrase != "用量" || len(d.BookRows(d.Books.Data)) != 2 {
			t.Fatalf("local search selected %d in catalog %q (%d rows)", d.ReaderList.Match, d.Phrase, len(d.BookRows(d.Books.Data)))
		}
		tt.Key(0, ui.KeyF3)
		if d.ReaderList.Match != 2 {
			t.Fatal("local search did not advance to the next user turn")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if d.Phrase != "用量" || d.ReaderList.Match != 0 {
			t.Fatal("failed to restore catalog search")
		}
		clickOn(t, tt, "会话内查找")
		clickOn(t, tt, "关闭会话内查找")
		tt.Key(ui.Cmd, ui.KeyF3)
		if d.SessionMenu.Selected != "1" {
			t.Fatal("next matching session", d.SessionMenu.Selected)
		}
		tt.Key(ui.Cmd|ui.Shift, ui.KeyF3)
		if d.SessionMenu.Selected != "0" {
			t.Fatal("previous matching session")
		}
		clickOn(t, tt, "上个匹配会话")
		if d.SessionMenu.Selected != "1" {
			t.Fatal("did not loop through matching sessions")
		}
		d.BookSelection = map[string]bool{"0": true, "1": true}
		tt.Frame()
		clickOn(t, tt, "导出所选会话")
		if d.Dialog == nil || d.Dialog.Title != "批量导出会话" || !tt.HasText("仅导出对话消息") {
			t.Fatal("missing archive choices")
		}
	}
}

func TestOpenRankedConversation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "会话"
	d.Books.Data = nil
	s := &d.Activity.Data.List.Sessions[0]
	d.Phrase = "unrelated"
	d.BookHits.Data = &history.SessionHits{}
	d.OpenActivityConversation(s)
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	tt.Frame()
	if d.Phrase != "" || d.BookHits.Data != nil || d.Section != "Sessions" || d.RequestedSession != "" || d.SessionMenu.Selected != s.Hash() || len(d.Books.Data.Items) != 1 || !tt.HasText("返回用量") {
		t.Fatal("ranking entry missing from newly opened reader")
	}
	tt.Key(0, ui.KeyEscape)
	if d.Section != "01-Usage" || d.Tab != "会话" {
		t.Fatal("reader did not return to usage")
	}
	x := d.Activity.Data
	d.ToggleTopSession(x, s.Key())
	d.ActivityWork.Data = &sessions.Work{Requests: 17}
	changed := *x.List
	x.List = &changed
	tt.Frame()
	if d.ActivityWork.Data != nil || d.ActivityTopList != x.List {
		t.Fatal("kept old tool details after session refresh")
	}
}
