package history

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func stepsFixture() *Transcript {
	t := &Transcript{ID: "main"}
	t.Parts = []sessions.Part{
		{Role: "user", Text: "查看最近的请求，解释页面打开慢的原因。"},
		{Role: "assistant", Text: "我先对比两次请求的耗时。"},
		{Role: "assistant", Kind: "thinking", Text: "检查读取顺序"},
		{Role: "assistant", Kind: "tool_use", Name: "Read", Text: "最近的请求"},
		{Role: "tool", Kind: "tool_result", Text: "查询缓存命中 98%"},
		{Role: "assistant", Model: "Sonnet", Text: "首轮等待主要发生在索引创建阶段。"},
		{Role: "user", Text: "已有索引后如何验证？"},
		{Role: "assistant", Text: "我先查看缓存记录。"},
		{Role: "assistant", Model: "Sonnet", Text: "在相同目录重新打开两次，对比首屏出现的时间。"},
	}
	return t
}

func TestTranscriptTurnVisibility(t *testing.T) {
	tr := stepsFixture()
	var r transcriptList
	r.index(tr, true, "")
	if !slices.Equal(r.Rows, []int{0, 5, 6, 8}) || !slices.Equal(r.Turns, []int{0, 2}) || len(r.groups) != 2 || r.groups[0].count() != 4 {
		t.Fatal(r.Rows, r.Turns, r.groups)
	}
	r.index(tr, true, "缓存")
	if r.Match != 4 || !r.expanded[4] || !slices.Equal(r.Rows, []int{0, 1, 2, 3, 4, 5, 6, 8}) {
		t.Fatal("tool result was not revealed", r.Rows)
	}
	r.StepMatch(1)
	if r.Match != 7 || !slices.Equal(r.Rows, []int{0, 5, 6, 7, 8}) {
		t.Fatal("progress hit was not revealed", r.Rows)
	}
	r.toggleSteps(&r.groups[1])
	if r.groups[1].open {
		t.Fatal("manual collapse ignored")
	}
	r.StepMatch(0)
	if !r.groups[1].open {
		t.Fatal("locating did not reopen match")
	}
	r.index(tr, true, "")
	if r.groups[0].open || r.groups[1].open {
		t.Fatal("clearing search did not restore folded turns")
	}
	r.toggleSteps(&r.groups[0])
	r.index(tr, true, "缓存")
	r.StepMatch(1)
	r.index(tr, true, "")
	if !r.groups[0].open || r.groups[1].open {
		t.Fatal("lost manual fold across search")
	}
	r.index(tr, false, "")
	if len(r.Rows) != len(tr.Parts) {
		t.Fatal("full transcript omitted messages")
	}
	r.toggleSteps(&r.groups[1])
	r.index(tr, true, "")
	r.toggleSteps(&r.groups[1])
	r.index(tr, false, "")
	if !r.groups[0].open || r.groups[1].open {
		t.Fatal("mode-specific folds leaked")
	}
}

func TestTranscriptTurnBoundaries(t *testing.T) {
	tr := &Transcript{ID: "partial"}
	tr.From = 14
	tr.Parts = []sessions.Part{
		{Role: "tool", Kind: "tool_result", Text: "上段工具"},
		{Role: "user", Kind: "image", Text: "附件"},
		{Role: "user", Text: "先看这里"},
		{Role: "user", Text: "还有下面的图片"},
		{Role: "user", Kind: "image", Text: "截图"},
		{Role: "assistant", Kind: "thinking", Text: "处理中"},
	}
	tr.Cut = true
	var r transcriptList
	r.index(tr, true, "")
	if !slices.Equal(r.Turns, []int{2, 3}) || !slices.Equal(r.Rows, []int{0, 1, 2, 3, 4, 5}) || len(r.groups) != 2 || r.groups[0].answer >= 0 || r.groups[1].answer >= 0 {
		t.Fatal("partial turn or attachment lost", r.groups, r.Rows, r.Turns)
	}
	r.toggleSteps(&r.groups[1])
	tail := &Transcript{ID: tr.ID}
	tail.From = tr.Next()
	tail.Parts = []sessions.Part{
		{Role: "assistant", Text: "初步发现"},
		{Role: "tool", Kind: "tool_result", Text: "检查结果"},
		{Role: "assistant", Text: "最终回复"},
		{Role: "assistant", Kind: "context", Text: "补充上下文"},
	}
	joined, err := JoinTranscript(tr, tail)
	if err != nil {
		t.Fatal(err)
	}
	r.index(joined, true, "")
	g := &r.groups[1]
	if !g.open || g.answer != 8 || g.count() != 4 || len(r.Rows) != 10 {
		t.Fatal("append changed manual fold or dropped tail", g, r.Rows)
	}
	r.toggleSteps(g)
	if !slices.Equal(r.Rows, []int{0, 1, 2, 3, 4, 8}) || r.rowOf(9) != 5 {
		t.Fatal("trailing context hid the final answer", r.Rows)
	}
	r.index(joined, true, "补充")
	if !r.groups[1].open || !r.expanded[9] || r.Match != 9 {
		t.Fatal("trailing context was not reachable")
	}
}

type stepsHost struct{ Host }

func (*stepsHost) SavePreferences() {}

func stepsBrowser(t *testing.T) *Browser {
	t.Helper()
	d := &Browser{Host: &stepsHost{}, Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 390}}
	d.Options.SaidOnly = true
	d.Reader.Data = stepsFixture()
	return d
}

func TestTranscriptTurnControls(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d := stepsBrowser(t)
		tt := narrowHistory(t, func(c *ui.Context) { d.parts(c, sessions.Session{Agent: "claude"}, d.Reader.Data) }, dark)
		if !tt.HasText("4 个步骤") || tt.HasText("我先对比两次请求的耗时。") || !tt.HasText("首轮等待主要发生在索引创建阶段。") {
			t.Fatal("incorrect compact view", tt.Texts())
		}
		if !dark {
			historyPreview(t, tt, "reader-compact")
		}
		relationClick(t, tt, "展开步骤 2")
		if !tt.HasText("我先对比两次请求的耗时。") || tt.HasText("查询缓存命中 98%") {
			t.Fatal("tool text should be collapsed inside an expanded turn", tt.Texts())
		}
		relationClick(t, tt, "展开消息 5")
		if !tt.HasText("查询缓存命中 98%") {
			t.Fatal(tt.Texts())
		}
		if dark {
			historyPreview(t, tt, "reader-expanded-dark")
		}
		relationClick(t, tt, "收起步骤 2")
		if tt.HasText("查询缓存命中 98%") {
			t.Fatal("collapsed turn retained tool text")
		}
		d.OpenReaderSearch()
		tt.Frame()
		tt.Type("缓存")
		tt.Frame()
		if d.ReaderList.Match != 4 || !tt.HasText("查询缓存命中 98%") || !tt.HasText("搜索命中") {
			t.Fatal(tt.Texts())
		}
		if !dark {
			historyPreview(t, tt, "reader-search")
		}
		relationClick(t, tt, "下一处命中")
		if d.ReaderList.Match != 7 || !tt.HasText("我先查看缓存记录。") {
			t.Fatal(tt.Texts())
		}
		relationClick(t, tt, "关闭会话内查找")
		if tt.HasText("我先查看缓存记录。") {
			t.Fatal("search left temporary step open")
		}
		relationClick(t, tt, "阅读完整")
		if len(d.ReaderList.Rows) != 9 {
			t.Fatal("full mode is incomplete")
		}
	}
}

func TestTranscriptTurnPosition(t *testing.T) {
	d := stepsBrowser(t)
	for i := 0; i < 40; i++ {
		d.Reader.Data.Parts = append(d.Reader.Data.Parts,
			sessions.Part{Role: "user", Text: fmt.Sprintf("问题 %d", i)},
			sessions.Part{Role: "assistant", Text: "进度"},
			sessions.Part{Role: "assistant", Text: "回答"},
		)
	}
	tt := narrowHistory(t, func(c *ui.Context) { d.parts(c, sessions.Session{Agent: "claude"}, d.Reader.Data) }, false)
	r := &d.ReaderList
	r.toggleSteps(&r.groups[0])
	r.List.ScrollTo(r.Turns[19], ui.Start)
	tt.Frame()
	tt.Frame()
	check := func(turn int, open bool) {
		t.Helper()
		start, _ := r.List.Visible()
		if start != r.Turns[turn] || r.groups[0].open != open {
			t.Fatal("wrong position or fold", r.sub, start, r.Turns[turn], r.groups[0])
		}
	}
	check(19, true)
	switchTo := func(id, sub string) {
		t.Helper()
		d.SessionSub = sub
		d.rememberReader()
		*r = transcriptList{}
		doc := *d.Reader.Data
		doc.ID = id
		d.Reader.Data = &doc
		tt.Frame()
		tt.Frame()
	}
	switchTo("main", "child")
	check(0, false)
	r.List.ScrollTo(r.Turns[13], ui.Start)
	tt.Frame()
	tt.Frame()
	switchTo("other", "child")
	check(0, false)
	switchTo("main", "")
	check(19, true)
	switchTo("main", "child")
	check(13, false)
	for i := range maxReaderPositions + 3 {
		r.toggleSteps(&r.groups[0])
		switchTo(fmt.Sprint(i), "")
	}
	if len(d.readerPositions) != maxReaderPositions {
		t.Fatal("unbounded reader state", len(d.readerPositions))
	}
	d.ClearReader()
	if len(d.readerPositions) != 0 {
		t.Fatal("cleared reader retained history")
	}
}
