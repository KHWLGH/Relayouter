package history

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func narrowHistory(t *testing.T, body func(*ui.Context), dark bool) *ui.Tester {
	t.Helper()
	widgets.LoadDesign()
	widgets.Theme(dark)
	t.Cleanup(func() { widgets.Theme(false) })
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).Background(widgets.Paper).Font(widgets.Tokens.Font.En).TextColor(widgets.Ink).FontSize(14).Children(func() { body(c) })
	}, 390, 570)
	tt.SetDark(dark)
	tt.SetScale(1.5)
	tt.Frame()
	return tt
}

func historyPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("RELAYOUTER_PREVIEWS"); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionLabelPlan(t *testing.T) {
	isolatedHistory(t)
	d := Browser{Runtime: &core.Runtime{Ctx: t.Context()}}
	list := []sessions.Session{{Agent: "claude", App: "claude-desktop", ID: "test-one"}, {Agent: "codex", ID: "test-two"}}
	set := func(tag string, refs ...labels.Ref) {
		t.Helper()
		var targets [][]labels.Ref
		for _, r := range refs {
			targets = append(targets, []labels.Ref{r})
		}
		if _, err := labels.Set(targets, tag, true); err != nil {
			t.Fatal(err)
		}
	}
	first := labels.Ref{Agent: "claude", ID: "test-one"}
	second := labels.Ref{Agent: "codex", ID: "test-two"}
	set("项目", first, second)
	set("QA", labels.Ref{Agent: "claude-desktop", ID: "test-one"})
	set("待整理", labels.Ref{Agent: "codex", ID: "else"})
	edit := sessionLabelEditor{list: list}
	p, err := readLabelPlan(t.Context(), list)
	if err != nil {
		t.Fatal(err)
	}
	edit.plan.Data = p
	if p.issue("  ", true) == "" || p.issue("项目", true) == "" || p.issue("待整理", false) == "" ||
		p.issue(strings.Repeat("字", labels.MaxName+1), true) == "" || p.name(" qa ") != "QA" || p.count["QA"] != 1 {
		t.Fatal("normalization, alias handling or no-op checks failed", p.count)
	}
	s := edit.sheet(&d, "")
	tt := narrowHistory(t, s.Body, false)
	if err := tt.Click("选择标签 QA"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	historyPreview(t, tt, "history-labels")
	for _, label := range []string{"全部已有", "1 / 2 已有", "未添加", "将为 1 个会话添加「QA」"} {
		if r, ok := tt.Find(label); !ok || r.X+r.W > 378 {
			t.Fatal("missing label preview", label, r, tt.Texts())
		}
	}
	if s.Problem() != "" {
		t.Fatal(s.Problem())
	}
	set("不相关", second)
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	v, err := labels.Read()
	if err != nil || !v.Has("codex", "test-two", "QA") || !v.Has("codex", "test-two", "不相关") {
		t.Fatal("selected change lost unrelated label", err)
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a stale preview", err)
	}
	edit.plan.Data, err = readLabelPlan(t.Context(), list)
	if err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("批量移除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	v, _ = labels.Read()
	if v.Has("codex", "test-two", "QA") || v.Has("claude-desktop", "test-one", "QA") || !v.Has("codex", "test-two", "项目") {
		t.Fatal("removal did not respect aliases")
	}
}

func TestSessionLabelEmptyAndFailure(t *testing.T) {
	isolatedHistory(t)
	d := Browser{Runtime: &core.Runtime{Ctx: t.Context()}}
	var saved []string
	edit := sessionLabelEditor{list: []sessions.Session{{Agent: "claude", ID: "test", Title: "会话标签"}}, changed: func(names []string) { saved = names }}
	plan, err := readLabelPlan(t.Context(), edit.list)
	if err != nil {
		t.Fatal(err)
	}
	edit.plan.Data = plan
	s := edit.sheet(&d, "")
	tt := narrowHistory(t, s.Body, true)
	if !tt.HasText("还没有标签") || s.Problem() == "" || !s.Back || !s.Resume {
		t.Fatal("empty editor not clear", tt.Texts())
	}
	if err := tt.Click("输入会话标签"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" 新  标签 ")
	tt.Frame()
	result, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Dismiss()
	s.Success(result)
	if !slices.Equal(saved, []string{"新 标签"}) {
		t.Fatal("parent lost applied name", saved)
	}
	edit.plan.Issue = "标签文件暂不可读"
	tt.Frame()
	if !tt.HasText("重试") || s.Problem() == "" {
		t.Fatal("missing retry or validation", tt.Texts())
	}
}

func TestSessionDetailNarrow(t *testing.T) {
	isolatedHistory(t)
	h := &sessionTestHost{t: t}
	d := Browser{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 730}, Host: h}
	long := "C:/work/" + strings.Repeat("development/", 5) + "relayouter"
	model := "example/" + strings.Repeat("large-instruct-", 4)
	s := sessions.Session{Agent: "claude", ID: "demo", Title: "演示会话与测试数据", Cwd: long, Path: long + "/sample.jsonl", Resume: "claude --resume demo",
		Tokens: sessions.Tokens{Input: 360, Output: 170}, Models: []sessions.Model{{Model: model, Tokens: sessions.Tokens{Input: 360, Output: 170}}}}
	d.sessionDetails(s, []string{"项目", "QA"})
	tt := narrowHistory(t, func(c *ui.Context) { widgets.ScrollPage(c, "detail", func() { h.sheet.Body(c) }) }, true)
	historyPreview(t, tt, "history-detail")
	for _, label := range []string{"复制续聊命令", "导出 Markdown", "会话标签", long, model, "整段会话"} {
		if r, ok := tt.Find(label); !ok || r.X < 12 || r.X+r.W > 378 || (label == model || label == long) && r.H < 25 {
			t.Fatal("missing or clipped", label, r, tt.Texts())
		}
	}
	if err := tt.Click("导出 Markdown"); err != nil || !h.sheet.Resume {
		t.Fatal("missing nested export", err)
	}
	tt.Frame()
	if !tt.HasText("只保存用户消息和助手答复。") {
		t.Fatal("default should omit tools", tt.Texts())
	}
	if err := tt.Click("仅导出对话消息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), ""), "密钥") {
		t.Fatal("full export lacks warning")
	}
	list := make([]sessions.Session, 9)
	for i := range list {
		list[i] = s
	}
	d.exportSessions(list)
	tt.Frame()
	historyPreview(t, tt, "history-export")
	if !tt.HasText(markdownName(0, s)) || tt.HasText(markdownName(8, s)) {
		t.Fatal("unexpected archive preview", tt.Texts())
	}
	if err := tt.Click("下一页清单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(markdownName(8, s)) {
		t.Fatal("last export missing")
	}
	d.exportSessions(nil)
	tt.Frame()
	if h.sheet.Problem() == "" || !tt.HasText("没有可导出的会话") {
		t.Fatal("missing empty state")
	}
}

func TestSessionTrashNarrow(t *testing.T) {
	isolatedHistory(t)
	d := Browser{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 366}}
	deleted := time.Date(2026, 1, 1, 15, 4, 0, 0, time.Local)
	rows := []sessions.Trashed{{Agent: "codex", Key: "a", Title: "请求统计与重试", Deleted: deleted}, {Agent: "claude", Key: "b", Title: "模型用量", Deleted: deleted}}
	tt := narrowHistory(t, func(c *ui.Context) { d.TrashView(c, &rows) }, false)
	if r, ok := tt.Find("搜索已删除会话"); !ok || r.W < 285 {
		t.Fatal("narrow search", r)
	}
	if err := tt.Click("全选回收记录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	historyPreview(t, tt, "history-trash")
	for _, label := range []string{"恢复所选", "永久删除所选", "取消选择"} {
		if r, ok := tt.Find(label); !ok || r.X+r.W > 378 {
			t.Fatal("clipped trash controls", label, r)
		}
	}
	d.removed.query = "missing"
	tt.Frame()
	if !tt.HasText("清除筛选") || d.removed.sel.Count() != 0 {
		t.Fatal("invisible items remained selected")
	}
}
