package history

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func relationFixture() *Conversations {
	t0 := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	book := &Conversations{ByID: map[string]sessions.Session{
		"origin": {Agent: "claude", ID: "thread", Title: "整理项目计划", Start: t0,
			Subagents: []sessions.Subagent{{ID: "work", Kind: "Review", Title: "汇总评审意见", Last: t0.Add(4 * time.Minute)}}},
		"branch": {Agent: "claude", ID: "fork", Title: "另一个实现", Role: "branch", ParentSession: "thread", Start: t0.Add(time.Minute),
			Subagents: []sessions.Subagent{
				{ID: "nested", Parent: "work", Kind: "Explore", Title: "核对依赖", Start: t0.Add(3 * time.Minute)},
				{ID: "work", Kind: "Builder", Title: "整理模块边界", Last: t0.Add(5 * time.Minute)},
			}},
		"worker":    {Agent: "claude", ID: "worker-thread", Title: "独立验证", Role: "subagent", ParentSession: "thread", Start: t0.Add(2 * time.Minute)},
		"unrelated": {Agent: "codex", ID: "thread", Title: "另一份计划"},
	}}
	for _, id := range []string{"worker", "unrelated", "origin", "branch"} {
		book.Items = append(book.Items, widgets.Item{ID: id, Name: widgets.SessionName(book.ByID[id])})
	}
	return book
}

func relationClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
}

func TestSessionRelationsNavigation(t *testing.T) {
	book := relationFixture()
	book.Rows(ConversationFilter{Search: "独立验证"})
	h := &sessionTestHost{t: t}
	d := &Browser{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h, SessionSub: "nested"}
	d.Books.Data = book
	var got sessionLocation
	open := func(id, sub string, dark bool) *ui.Tester {
		t.Helper()
		got = sessionLocation{}
		d.ReadingID = id
		d.SessionSub = sub
		d.showSessionRelations(book, id, func(id, sub string) {
			if h.sheet != nil {
				t.Fatal("navigation before closing")
			}
			got = sessionLocation{id, sub}
		})
		if h.sheet.Title != "会话关系" || h.sheet.FullBody == nil {
			t.Fatal("missing relations panel")
		}
		return narrowHistory(t, h.sheet.FullBody, dark)
	}
	tt := open("branch", "nested", false)
	historyPreview(t, tt, "session-relations")
	for _, label := range []string{"返回上级", "所属会话", "定位当前", "打开 核对依赖", "打开 独立验证", "打开 汇总评审意见", "当前", "共 6 项"} {
		if r, ok := tt.Find(label); !ok || r.X+r.W > 379 || r.X < 9 {
			t.Fatal(label, r, tt.Texts())
		}
	}
	if tt.HasText("另一份计划") {
		t.Fatal("another agent with the same ID joined the tree")
	}
	relationClick(t, tt, "返回上级")
	if got != (sessionLocation{"branch", "work"}) {
		t.Fatal(got)
	}
	for _, step := range []struct {
		id, sub, action string
		want            sessionLocation
	}{
		{"branch", "nested", "所属会话", sessionLocation{"branch", ""}},
		{"branch", "nested", "打开 汇总评审意见", sessionLocation{"origin", "work"}},
		{"origin", "work", "打开 整理模块边界", sessionLocation{"branch", "work"}},
		{"branch", "", "返回父会话", sessionLocation{"origin", ""}},
		{"origin", "", "打开 另一个实现", sessionLocation{"branch", ""}},
		{"branch", "", "打开 独立验证", sessionLocation{"worker", ""}},
	} {
		tt = open(step.id, step.sub, false)
		relationClick(t, tt, step.action)
		if got != step.want {
			t.Fatal(step.action, got)
		}
	}
	if len(book.filtered) != 1 || book.filtered[0].ID != "worker" {
		t.Fatal("panel mutated catalog filters")
	}
	// A context menu on a different owner must not pick its same-named subagent.
	d.ReadingID, d.SessionSub = "branch", "work"
	d.showSessionRelations(book, "origin", func(string, string) {})
	tt = narrowHistory(t, h.sheet.FullBody, false)
	if tt.HasText("所属会话") || tt.HasText("返回上级") {
		t.Fatal("context menu carried over another transcript's subagent", tt.Texts())
	}
}

func TestSessionRelationsSearchAndFolds(t *testing.T) {
	book := relationFixture()
	r := newSessionRelations(book, "branch", "nested")
	if r.owner != 1 || r.current != 3 || r.rows[r.current].depth != 3 || r.rows[r.current].last.IsZero() || r.rows[4].role != "独立子 Agent" {
		t.Fatal(r.rows)
	}
	var picked sessionLocation
	r.open = func(location sessionLocation) { picked = location }
	tt := narrowHistory(t, r.body, true)
	relationClick(t, tt, "折叠 另一个实现")
	if !slices.Equal(r.visible, []int{0, 1, 4, 5}) {
		t.Fatal(r.visible)
	}
	relationClick(t, tt, "查找会话关系")
	tt.Type("EXplore")
	tt.Frame()
	if !slices.Equal(r.visible, []int{0, 1, 2, 3}) || r.matches != 1 || !tt.HasText("1 项匹配") {
		t.Fatal("missing ancestor path", r.visible, tt.Texts())
	}
	historyPreview(t, tt, "session-relations-search")
	relationClick(t, tt, "清除关系搜索")
	if !slices.Equal(r.visible, []int{0, 1, 4, 5}) {
		t.Fatal("fold not preserved", r.visible)
	}
	relationClick(t, tt, "定位当前")
	if len(r.visible) != 6 || !tt.HasText("当前") {
		t.Fatal("failed to reopen current path", tt.Texts())
	}
	relationClick(t, tt, "查找会话关系")
	tt.Type("unlisted")
	tt.Frame()
	if !tt.HasText("没有匹配的会话或子 Agent") {
		t.Fatal(tt.Texts())
	}
	relationClick(t, tt, "清除关系搜索")
	relationClick(t, tt, "查找会话关系")
	tt.Type("worker-thread")
	tt.Frame()
	if !slices.Equal(r.visible, []int{0, 4}) || r.matches != 1 {
		t.Fatal("native ID mismatch", r.visible)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked != (sessionLocation{"worker", ""}) {
		t.Fatal(picked)
	}
}

func TestSessionRelationsStaleAndOrphans(t *testing.T) {
	book := relationFixture()
	h := &sessionTestHost{t: t}
	d := &Browser{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	d.showSessionRelations(book, "origin", func(string, string) { t.Fatal("navigated to missing transcript") })
	tt := narrowHistory(t, h.sheet.FullBody, false)
	d.Books.Data = relationFixture()
	delete(d.Books.Data.ByID, "branch")
	relationClick(t, tt, "打开 核对依赖")
	if h.sheet == nil || !tt.HasText("该会话已不可用，请重新打开会话关系。") {
		t.Fatal(tt.Texts())
	}
	orphan := relationFixture()
	delete(orphan.ByID, "origin")
	orphan.Items = slices.Delete(orphan.Items, 2, 3)
	r := newSessionRelations(orphan, "branch", "")
	if r.issue == "" || len(r.rows) != 3 || r.rows[0].role != "分支" || r.rows[0].parent != -1 {
		t.Fatal("orphan misclassified", r.rows)
	}
	r = newSessionRelations(orphan, "branch", "gone")
	if !strings.Contains(r.issue, "不可用") || r.current >= 0 || r.owner != 0 {
		t.Fatal("missing subagent treated as main")
	}
	for _, book := range []*Conversations{nil, orphan} {
		tt = narrowHistory(t, newSessionRelations(book, "gone", "").body, false)
		if !tt.HasText("会话已不可用") {
			t.Fatal(tt.Texts())
		}
	}
	tt = narrowHistory(t, newSessionRelations(orphan, "unrelated", "").body, false)
	if !tt.HasText("暂无相关会话、分支或子 Agent") {
		t.Fatal(tt.Texts())
	}
}

func TestSessionRelationsVirtualList(t *testing.T) {
	const size = 4000
	s := sessions.Session{Agent: "codex", ID: "main", Title: strings.Repeat("主会话目标", 24)}
	for i := range size {
		sub := sessions.Subagent{ID: fmt.Sprint(i), Title: fmt.Sprintf("条目 %d", i)}
		if i > 0 {
			sub.Parent = fmt.Sprint(i - 1)
		}
		s.Subagents = append(s.Subagents, sub)
	}
	book := &Conversations{Items: []widgets.Item{{ID: "main"}}, ByID: map[string]sessions.Session{"main": s}}
	r := newSessionRelations(book, "main", "3999")
	if len(r.rows) != size+1 || r.current != size || r.rows[size].parent != size-1 {
		t.Fatal("deep path truncated")
	}
	tt := narrowHistory(t, r.body, false)
	tt.Frame()
	if len(tt.Texts()) > 300 || !tt.HasText("当前") || !tt.HasText("条目 3999") {
		t.Fatal("large list did not reveal current row", len(tt.Texts()))
	}
	r.query = "条目 3999"
	r.searchChanged()
	tt.Frame()
	if r.matches != 1 || len(r.visible) != size+1 {
		t.Fatal("deep path lost ancestors", r.matches, len(r.visible))
	}
}
