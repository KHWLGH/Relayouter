package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
)

func TestSessionSpeeds(t *testing.T) {
	loadDesign()
	d := fixture()
	d.section, d.foreground = "Sessions", true
	d.running = &localGateway{server: &gateway.Server{}}
	d.sessionRates.server = d.running.server
	d.sessionRates.next = time.Now().Add(time.Minute)
	s := d.books.data.byID["0"]
	s.Copies = []string{"copy", "active"}
	d.books.data.byID["0"] = s
	n := 30.0
	rows := []gateway.Speed{
		{Agent: s.Agent, Session: s.ID, Rated: true, Avg: 17, Idle: 5},
		{Agent: s.Agent, Session: "copy", Rated: true, Avg: 23, Idle: 1},
		{Agent: s.Agent, Session: "active", Rated: true, Live: true, Now: n, Avg: 24, Peak: 34, Output: 240, Curve: []*float64{&n, nil, &n}},
	}
	d.sessionRates.update(rows)
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if !tt.HasText("30 tok/s") {
		t.Fatal("in-flight copy must take priority")
	}
	clickOn(t, tt, "会话输出速度 0")
	if !tt.HasText("24 tok/s") || !tt.HasText("34 tok/s") || !tt.HasText("240") {
		t.Fatal("missing round statistics")
	}
	tt.Key(0, ui.KeyEscape)
	d.sessionRates.update(rows[:2])
	tt.Frame()
	if !tt.HasText("平均 23 tok/s") || tt.HasText("本轮平均") {
		t.Fatal("most recent idle session or popover close failed")
	}
	d.running = nil
	tt.Frame()
	if tt.HasText("平均 23 tok/s") || len(d.sessionRates.values) != 0 {
		t.Fatal("stale readings after gateway stopped")
	}
}

func TestSessionReaderNavigation(t *testing.T) {
	loadDesign()
	d := fixture()
	d.section = "Sessions"
	tr := d.reader.data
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
	first, last := d.readerList.list.Visible()
	if first != 0 || last > 16 || len(d.readerList.turns) != 1000 || tt.HasText("工具参数") {
		t.Fatalf("unexpected initial rows %d..%d", first, last)
	}
	clickOn(t, tt, "展开消息 2")
	if !tt.HasText("工具参数") {
		t.Fatal("tool call did not open in place")
	}
	clickOn(t, tt, "下一轮")
	tt.Frame()
	if first, _ := d.readerList.list.Visible(); first != 4 {
		t.Fatalf("turn 2 starts at %d", first)
	}
	clickOn(t, tt, "会话轮次")
	tt.Type("问题 0800")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if first, _ := d.readerList.list.Visible(); first != 799*4 {
		t.Fatalf("turn picker jumped to %d", first)
	}
	clickOn(t, tt, fmt.Sprintf("展开消息 %d", 799*4+2))
	next := *tr
	next.Parts = append(next.Parts, sessions.Part{Role: "assistant", Text: "新消息"})
	d.reader.data = &next
	tt.Frame()
	tt.Frame()
	if first, _ := d.readerList.list.Visible(); first != 799*4 || !tt.HasText("工具参数") || len(d.readerList.rows) != 4001 {
		t.Fatalf("live refresh moved the reader or collapsed an open tool at %d", first)
	}
	clickOn(t, tt, "阅读仅对话")
	tt.Frame()
	if first, _ := d.readerList.list.Visible(); first != 799*2 || len(d.readerList.rows) != 2001 || !tt.HasText("问题 0800") {
		t.Fatalf("filter lost the current prompt: row %d, total %d", first, len(d.readerList.rows))
	}
	clickOn(t, tt, "上一轮")
	tt.Frame()
	if !tt.HasText("问题 0799") {
		t.Fatal("did not move to previous user turn")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("查询")
	if d.phrase != "查询" {
		t.Fatal("full text search did not receive focus")
	}
	tt.Key(0, ui.KeyEscape)
	if d.phrase != "" {
		t.Fatal("search did not clear")
	}
}

func TestSessionSwitchFromBodyToTitleSearch(t *testing.T) {
	d := fixture()
	catalog := d.books.data
	d.phrase = "正文"
	d.editBookSearch()
	if d.searchDue.IsZero() {
		t.Fatal("typing did not schedule a body search")
	}
	d.bookHits.data = &sessionHits{phrase: "正文", matches: map[string]sessions.Hit{"0": {Match: "正文"}}}
	rows := catalog.rows(conversationFilter{search: "正文", hits: d.bookHits.data})
	if len(rows) != 1 || rows[0].note != "正文" || catalog.items[0].note == "正文" {
		t.Fatal("body hit did not overlay its original row")
	}
	d.phrase = "图表"
	d.editBookSearch()
	if d.books.data != catalog || d.bookHits.data != nil {
		t.Fatal("editing after a body search kept stale results")
	}
	rows = catalog.rows(conversationFilter{search: d.phrase})
	if len(rows) != 1 || rows[0].id != "1" {
		t.Fatal("incremental search did not use the full catalog")
	}
	rows = catalog.rows(conversationFilter{agent: "Codex", folder: "Relayouter", search: "首次"})
	if len(rows) != 1 || rows[0].id != "0" {
		t.Fatal("combined filters did not resolve a linked session")
	}
	filter := conversationFilter{folder: "other"}
	if len(catalog.rows(filter)) != 0 {
		t.Fatal("incorrect folder")
	}
	extra := &localConversation{Session: sessions.Session{Agent: "Codex", ID: "extra", Cwd: "other"}}
	catalog.includeLinked(&extra.Session, extra.hash())
	if len(catalog.rows(filter)) != 1 {
		t.Fatal("linked row missed by cached filter")
	}
}

func TestSessionBranchesAndActions(t *testing.T) {
	loadDesign()
	d := fixture()
	d.section = "Sessions"
	s := d.books.data.byID["0"]
	s.Agent = "codex"
	s.Carry = []sessions.Carry{{Agent: "claude", Convert: true}}
	s.Subagents = []sessions.Subagent{{ID: "a", Title: "单测助手"}, {ID: "b", Title: "调查助手"}}
	d.books.data.byID["0"] = s
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "会话更多操作")
	if !tt.HasText("复制续聊命令") || !tt.HasText("仅导出对话消息…") || !tt.HasText("导出完整 Markdown…") {
		t.Fatal("reader menu lacks resume or export")
	}
	clickOn(t, tt, "转换后在 Claude Code 中继续…")
	if d.dialog == nil || d.dialog.submit != "创建并续聊" {
		t.Fatal("conversion confirmation missing")
	}
	clickOn(t, tt, "取消")
	if d.dialog != nil || d.books.stale || d.sessionWorking {
		t.Fatal("cancel created a conversation")
	}
	clickOn(t, tt, "会话分支")
	clickOn(t, tt, "调查助手")
	if d.sessionSub != "b" || d.reader.data != nil || d.readerList.entry != nil {
		t.Fatal("main session transcript remained visible for subagent")
	}
	clickOn(t, tt, "会话分支")
	clickOn(t, tt, "主会话")
	if d.sessionSub != "" {
		t.Fatal("did not return to main session")
	}
}

func TestTranscriptBoundary(t *testing.T) {
	loadDesign()
	for _, test := range []struct {
		source          string
		cut, tail, more bool
	}{
		{"", true, false, true}, {"gateway", true, false, false}, {"gateway", false, true, true},
	} {
		d := fixture()
		d.section = "Sessions"
		tr := d.reader.data
		tr.Source, tr.Cut, tr.Tail = test.source, test.cut, test.tail
		tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
		if tt.HasText("加载更多消息") != test.more {
			t.Fatalf("continuation %+v", test)
		}
		if !test.more {
			continue
		}
		clickOn(t, tt, "加载更多消息")
		if d.reader.data != tr {
			t.Fatal("loading hid the existing transcript")
		}
		tail := &transcript{id: "0", Transcript: sessions.Transcript{Source: test.source, From: tr.Next(), Parts: []sessions.Part{{Role: "assistant", Text: "结束"}}}}
		joined, err := joinTranscript(tr, tail)
		if err != nil || joined.Next() != 0 || len(joined.Parts) != len(tr.Parts)+1 || joined.lastFrom != tr.Next() {
			t.Fatal("append lost earlier messages or left a stale continuation", err)
		}
		d.reader.data = joined
		tt.Frame()
		if tt.HasText("加载更多消息") || len(d.readerList.rows) != len(joined.Parts) {
			t.Fatal("reader did not update after append")
		}
		tail.Parts = append(tail.Parts, sessions.Part{Role: "user", Text: "新消息"})
		refresh, err := joinTranscript(joined, tail)
		if err != nil || len(refresh.Parts) != len(joined.Parts)+1 {
			t.Fatal("refresh duplicated or dropped the appended chunk")
		}
		tail.From = 999999
		if _, err := joinTranscript(refresh, tail); err == nil {
			t.Fatal("accepted a gap in the transcript")
		}
	}
}

func TestSessionCatalogActions(t *testing.T) {
	loadDesign()
	d := fixture()
	d.section = "Sessions"
	book := d.books.data
	book.byID["1"] = sessions.Session{Agent: "claude", ID: "1", Cwd: "C:/work/test", Models: []sessions.Model{{Model: "m-test"}}}
	book.tags = map[string][]string{"1": {"目录"}}
	if len(book.rows(conversationFilter{search: "m-test"})) != 1 || len(book.rows(conversationFilter{search: "目录"})) != 1 {
		t.Fatal("model and label search")
	}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if !tt.HasText("复制续聊命令") {
		t.Fatal("copy must be visible without a menu")
	}
	clickOn(t, tt, "会话用量详情")
	if d.dialog == nil || !tt.HasText("整段会话") {
		t.Fatal("reader details")
	}
	clickOn(t, tt, "关闭面板")
	clickOn(t, tt, "按项目分组")
	if !d.options.GroupByFolder || len(book.grouped) != 4 {
		t.Fatal("project grouping")
	}
	clickOn(t, tt, "折叠项目 Relayouter")
	if len(book.grouped) != 3 || d.sessionMenu.selected != "0" {
		t.Fatal("collapsing project lost reader")
	}
	clickOn(t, tt, "多选会话")
	clickOn(t, tt, "全选会话")
	if len(d.bookSelection) != 2 {
		t.Fatal("project contents not selected")
	}
	clickOn(t, tt, "批量标签")
	if d.dialog == nil || d.dialog.title != "批量编辑标签" {
		t.Fatal("bulk actions")
	}
	clickOn(t, tt, "取消")
	tt.Key(0, ui.KeyEscape)
	if d.bookSelection != nil {
		t.Fatal("escape did not end selection")
	}
}

func TestTranscriptSearchPosition(t *testing.T) {
	tr := &transcript{id: "search", find: "过滤", hit: sessions.Hit{Role: "user", Kind: "text", Match: "过滤"}}
	tr.Parts = []sessions.Part{{Role: "assistant", Kind: "text", Text: "过滤"}, {Role: "tool", Kind: "tool_result", Text: "过滤"}, {Role: "user", Kind: "text", Text: "需要过滤"}}
	var r transcriptList
	r.index(tr, true, tr.find)
	if r.match != 2 || len(r.rows) != 2 {
		t.Fatal("typed hit resolved to a reply or tool")
	}
	tr.hit = sessions.Hit{Role: "tool", Kind: "tool_result", Match: "过滤"}
	r = transcriptList{}
	r.index(tr, true, tr.find)
	if r.match != 1 || len(r.rows) != 3 || !r.expanded[1] {
		t.Fatal("tool hit not disclosed")
	}
	tr.hit = sessions.Hit{Match: "搜索"}
	tr.Parts = []sessions.Part{{Role: "user", Text: "搜索"}, {Role: "user", Text: "搜索%2Fa%20b%2F"}}
	_, phrase := tr.searchMessages(`搜索 "a b"`)
	_, missing := tr.searchMessages(`"搜索 b"`)
	if phrase != 1 || missing != -1 {
		t.Fatal("multi-term search ignored quoted phrases or percent escapes")
	}
	tr.typedOnly = true
	tr.Parts = []sessions.Part{
		{Role: "user", Kind: "text", Text: "<system-reminder>缓存</system-reminder>继续"},
		{Role: "user", Kind: "text", Text: "This session is being continued from a previous conversation 缓存"},
		{Role: "user", Kind: "text", Text: "<local-command-stdout>缓存</local-command-stdout>"},
		{Role: "user", Kind: "context", Text: "<command-name>/缓存</command-name>"},
	}
	found, first := tr.searchMessages("缓存")
	if len(found) != 1 || first != 3 || typedWords(tr.Parts[3]) != "/缓存" {
		t.Fatalf("matched agent-injected text or missed a command: %v", found)
	}
}

func TestCatalogSearchAndSelection(t *testing.T) {
	loadDesign()
	d := fixture()
	d.section = "Sessions"
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "多选会话")
	clickOn(t, tt, "全选会话")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("首次")
	if len(d.bookSelection) != 1 || !d.bookSelection["0"] {
		t.Fatal("multi-selection includes filtered-out sessions")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("保留")
	d.bookHits.data = &sessionHits{phrase: d.phrase, matches: map[string]sessions.Hit{"0": {Role: "user", Match: "保留"}}}
	tt.Frame()
	if d.readerList.match != 2 || d.locatedID != "0" {
		t.Fatal("search did not locate a body hit in the open reader")
	}
	tt.Key(0, ui.KeyEscape)
	if d.readerList.match >= 0 || d.locatedID != "" {
		t.Fatal("clearing search retained a stale marker")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Key(0, ui.KeyDown)
	if d.sessionMenu.selected != "1" {
		t.Fatal("arrow key did not open the next result")
	}
	d.options.GroupByFolder = true
	d.closedProjects = map[string]bool{"Relayouter": true, "": true}
	tt.Frame()
	if d.sessionMenu.selected != "1" || !tt.HasText("未命名会话") {
		t.Fatal("collapsed group changed the reader when group and session counts matched")
	}
}

func TestSessionNextMatch(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.section = "Sessions"
		d.options.SaidOnly = true
		d.phrase = "缓存"
		d.bookHits.data = &sessionHits{phrase: d.phrase, matches: map[string]sessions.Hit{"0": {Role: "user", Kind: "text", Match: d.phrase}}}
		d.reader.data.Parts = []sessions.Part{
			{Role: "user", Kind: "text", Text: "检查缓存"},
			{Role: "tool", Kind: "tool_result", Text: "缓存命中 98%"},
			{Role: "assistant", Kind: "text", Text: "已经更新"},
			{Role: "user", Kind: "text", Text: "缓存大小"},
			{Role: "assistant", Kind: "text", Text: "缓存了 50 条"},
		}
		tt := ui.NewTester(d.view, size[0], size[1])
		r := &d.readerList
		if len(r.matches) != 4 || r.match != 0 || len(r.rows) != 4 {
			t.Fatal("search did not select the first user message")
		}
		clickOn(t, tt, "下一处命中")
		if r.match != 1 || len(r.rows) != 5 || !tt.HasText("缓存命中 98%") {
			t.Fatal("next match failed to reveal tool output")
		}
		tt.Key(0, ui.KeyF3)
		if r.match != 3 || len(r.rows) != 4 {
			t.Fatal("keyboard navigation failed to return to a user message")
		}
		tt.Key(ui.Shift, ui.KeyF3)
		clickOn(t, tt, "上一处命中")
		clickOn(t, tt, "上一处命中")
		if r.match != 4 {
			t.Fatal("reverse navigation did not wrap")
		}
		tr := *d.reader.data
		tr.Parts = append(tr.Parts, sessions.Part{Role: "assistant", Text: "缓存新增"})
		d.reader.data = &tr
		tt.Frame()
		if r.match != 4 || len(r.matches) != 5 {
			t.Fatal("refresh discarded the current match")
		}
		tr.typedOnly = true
		found, first := tr.searchMessages(d.phrase)
		if len(found) != 2 || first != 0 || found[1] != 3 {
			t.Fatal("typed navigation included a tool or reply")
		}
		tt.Key(0, ui.KeyEscape)
		if r.match >= 0 || len(r.matches) != 0 {
			t.Fatal("clearing search left the match controls active")
		}
	}
}

func TestOpenRankedConversation(t *testing.T) {
	loadDesign()
	d := fixture()
	d.tab = "会话"
	d.books.data = nil
	s := &d.activity.data.list.Sessions[0]
	d.phrase = "unrelated"
	d.bookHits.data = &sessionHits{}
	d.openActivityConversation(s)
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	tt.Frame()
	if d.phrase != "" || d.bookHits.data != nil || d.section != "Sessions" || d.requestedSession != "" || d.sessionMenu.selected != s.hash() || len(d.books.data.items) != 1 || !tt.HasText("返回用量") {
		t.Fatal("ranking entry missing from newly opened reader")
	}
	tt.Key(0, ui.KeyEscape)
	if d.section != "01-Usage" || d.tab != "会话" {
		t.Fatal("reader did not return to usage")
	}
	x := d.activity.data
	d.toggleTopSession(x, s.key())
	d.activityWork.data = &sessions.Work{Requests: 17}
	changed := *x.list
	x.list = &changed
	tt.Frame()
	if d.activityWork.data != nil || d.activityTopList != x.list {
		t.Fatal("kept old tool details after session refresh")
	}
}
