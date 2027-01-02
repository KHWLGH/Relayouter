package resources

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type resourceDialog struct {
	recycleDialog
	t *testing.T
}

func (h *resourceDialog) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	h.t.Helper()
	s, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.PromptSheet(s)
	if s != nil && s.Opened != nil {
		s.Opened()
	}
}

func (h *resourceDialog) PrepareWithProgress(title string, _ func(*ui.Context), read func(context.Context) (*core.Sheet, error)) {
	h.Prepare(title, read)
}

func (h *resourceDialog) submit(verb string) {
	h.t.Helper()
	s := h.sheet
	if s != nil && s.Submit == verb && s.SubmitLocal != nil {
		s.SubmitLocal()
		return
	}
	if s == nil || s.Submit != verb || s.Apply == nil {
		h.t.Fatal("missing action", verb)
	}
	msg, err := s.Apply(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	if s.Next != nil {
		h.PromptSheet(s.Next())
		return
	}
	if s.Resume && len(h.stack) > 0 {
		h.back(h.t)
	} else {
		h.PromptSheet(nil)
	}
	if s.Success != nil {
		s.Success(msg)
	}
}

func readBook(t *testing.T, lib *ResourceLibrary) *memoryBook {
	t.Helper()
	b, err := lib.readMemories(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMemoryDigestOptionsAndProcedure(t *testing.T) {
	d, h := agentEditorFixture(t, &library.Library{})
	b := readBook(t, readCatalog(t))
	if _, err := b.save(t.Context(), nil, memoryDraft{text: "Check local fixtures", kind: memory.Procedure, scope: memory.Global, why: "Keep the sandbox offline"}); err != nil {
		t.Fatal(err)
	}
	book := func() *memoryBook { return readBook(t, readCatalog(t)) }
	b = book()
	d.memoryDigest(b)
	clickAccount(t, h, "在摘要中包含原因")
	original := h.sheet
	h.submit("确认更改")
	if _, err := original.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale confirmation accepted", err)
	}
	if digest, err := memory.Digest("codex"); err != nil || strings.Contains(digest, "offline") {
		t.Fatal("digest still includes the reason", err)
	}
	b = book()
	if !b.omitWhy || b.rows[memory.Active][0].item.Why == "" {
		t.Fatal("removing the reason from instructions must keep it in memory")
	}
	d.memoryDigest(b)
	clickAccount(t, h, "写入 Agent 指令")
	h.submit("确认更改")
	b = book()
	if !b.digestOff {
		t.Fatal("still publishing")
	}
	m := b.rows[memory.Active][0].item
	d.memoryDetail(b, m)
	clickAccount(t, h, "转为技能")
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "全局分配") || !strings.Contains(text, "offline") || !strings.Contains(text, "codex") {
		t.Fatal("missing assignment or content warning", text)
	}
	h.submit("创建技能并归档")
	archived, err := memory.Get(m.ID)
	if err != nil || archived.Status != memory.Archived || archived.Skill == "" {
		t.Fatal("memory not linked to the new skill", err)
	}
	if r := onlyRow(t, readCatalog(t), "技能"); r.Name != archived.Skill || !slices.Contains(r.Agents, "codex") {
		t.Fatal("unexpected skill or recipients", r.Name, r.Agents)
	}
}

func TestMemoryLifecycle(t *testing.T) {
	isolateResources(t)
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	lib := readCatalog(t)
	b := readBook(t, lib)
	draft := memoryDraft{text: "Use the fixture runner", kind: memory.Preference, scope: memory.Global, tags: "#CLI, cli，Local", why: "Offline"}
	if _, err := b.save(t.Context(), nil, draft); err != nil {
		t.Fatal(err)
	}
	if msg, err := b.save(t.Context(), nil, draft); err != nil || !strings.Contains(msg, "合并") {
		t.Fatal("duplicate", msg, err)
	}
	b = readBook(t, lib)
	rows := b.filter(memory.Active, memory.Global, "#cli OFFLINE 偏好 runner")
	if len(rows) != 1 || !slices.Equal(rows[0].item.Tags, []string{"cli", "local"}) {
		t.Fatal("tags or full-text filter")
	}
	first := rows[0].item
	saved := func() *memory.Memory {
		m, err := memory.Get(first.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	if saved().Uses != 0 {
		t.Fatal("search recorded an Agent recall")
	}
	draft.text = "Prefer local test fixtures"
	if _, err := b.save(t.Context(), first, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := b.save(t.Context(), first, draft); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale edit", err)
	}
	if got, err := memory.Digest("test"); err != nil || !strings.Contains(got, draft.text) {
		t.Fatal("missing published edit", err)
	}
	d.setMemoryStatus(b, saved(), memory.Archived, "归档")
	h.submit("归档")
	if saved().Status != memory.Archived || len(readBook(t, lib).filter(memory.Archived, "", "")) != 1 {
		t.Fatal("archive failed")
	}
	if got, err := memory.Digest("test"); err != nil || strings.Contains(got, draft.text) {
		t.Fatal("archived entry still published", err)
	}
	d.setMemoryStatus(b, saved(), memory.Active, "恢复")
	h.submit("恢复")
	if saved().Status != memory.Active {
		t.Fatal("restore failed")
	}
	if _, err := b.save(t.Context(), nil, memoryDraft{text: strings.Repeat("中", memory.MaxText+1)}); err == nil {
		t.Fatal("accepted oversized memory")
	}
	widgets.LoadDesign()
	d.memoryDetail(b, saved())
	tt := ui.NewTester(h.sheet.Body, 490, 520)
	if err := tt.Click("置顶"); err != nil {
		t.Fatal(err)
	}
	h.submit("置顶")
	if !saved().Pinned {
		t.Fatal("pin failed")
	}
	d.memoryDetail(b, saved())
	tt = ui.NewTester(h.sheet.Body, 490, 520)
	if err := tt.Click("彻底删除"); err != nil {
		t.Fatal(err)
	}
	if saved().Status != memory.Active {
		t.Fatal("deleted without confirmation")
	}
	h.submit("彻底删除")
	if _, err := memory.Get(first.ID); !errors.Is(err, memory.ErrNotFound) {
		t.Fatal("not deleted", err)
	}
}

func TestMemoryScopesAndReview(t *testing.T) {
	isolateResources(t)
	lib := readCatalog(t)
	project := &memory.Project{Key: "git.example/demo", Name: "演示项目", Roots: []string{t.TempDir()}}
	add := func(text, status, scope string, pinned bool) *memory.Memory {
		m, _, err := memory.Save(memory.Input{Text: &text, Status: &status, Scope: &scope, Pinned: &pinned}, memory.FromAgent, &memory.Source{Agent: "demo"}, project)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	pinned := add("first", memory.Active, memory.Global, true)
	add("second", memory.Active, memory.ScopeOf(project), false)
	add("third", memory.Superseded, memory.Global, false)
	candidate := add("fourth", memory.Candidate, "agent:demo", false)
	add("fifth", memory.Active, "agent:demo-other", false)
	b := readBook(t, lib)
	if rows := b.filter("", "", ""); len(rows) != 3 || rows[0].item.ID != pinned.ID {
		t.Fatal("pinned order")
	}
	if len(b.filter(memory.Archived, "", "third")) != 1 {
		t.Fatal("superseded entry missing")
	}
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	d.OpenResourceKind(memoryKind)
	d.SetAgentFilter("demo")
	if b.counts[d.selectedMemoryScope(b)] != 1 || len(b.filter(memory.Candidate, d.selectedMemoryScope(b), "fourth")) != 1 {
		t.Fatal("incorrect Agent scope")
	}
	d.setMemoryStatus(b, candidate, memory.Active, "批准")
	h.submit("批准")
	got, err := memory.Get(candidate.ID)
	if err != nil || got.Status != memory.Active || got.Origin != memory.FromAgent {
		t.Fatal("approval changed origin", err)
	}
	d.SetAgentFilter("")
	d.SetResourceFilters(project.Roots[0], "")
	if rows := b.filter("", d.selectedMemoryScope(b), "演示项目"); len(rows) != 1 || rows[0].item.Text != "second" {
		t.Fatal("project scope")
	}
	d.SetResourceFilters("", "archived|global")
	p, filter := d.ResourceFilters()
	d.OpenResourceKind(memoryKind)
	d.SetResourceFilters(p, filter)
	if d.memoryScope != memory.Global || d.resourceFilter != memory.Archived {
		t.Fatal("memory history")
	}
}

func TestMemoryCreationUsesSelectedScope(t *testing.T) {
	dir := t.TempDir()
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{{Dir: dir}}})
	d.Shelf.Data = readCatalog(t)
	d.OpenResourceKind(memoryKind)
	d.SetResourceFilters(dir, "")
	d.NewMemory()
	view := editorView(h.sheet)
	if h.sheet.Dirty() {
		t.Fatal("new memory already modified")
	}
	enterEditorText(t, view, "记忆内容", "only for this project")
	if !h.sheet.Dirty() {
		t.Fatal("missed draft")
	}
	h.submit("记住")
	scope := memory.ScopeOf(memory.ProjectOf(dir))
	d.SetAgentFilter("demo@wsl:Ubuntu")
	d.NewMemory()
	enterEditorText(t, editorView(h.sheet), "记忆内容", "only for this agent")
	h.submit("记住")
	b := readBook(t, d.Shelf.Data)
	if b.counts[memory.Global] != 0 || b.counts[scope] != 1 || b.counts["agent:demo"] != 1 {
		t.Fatal("memory scope did not follow the filter", b.counts)
	}
}

func TestMemoryMinimumSize(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	lib := readCatalog(t)
	b := readBook(t, lib)
	if _, err := b.save(t.Context(), nil, memoryDraft{text: "本机测试先运行隔离用例\n第二行", kind: memory.Preference, scope: memory.Global, tags: "test, Go"}); err != nil {
		t.Fatal(err)
	}
	lib.memories.Data = readBook(t, lib)
	m := lib.memories.Data.rows[memory.Active][0].item
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{ContentWidth: 536}, Host: h}
	d.Shelf.Data = lib
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).PaddingTop(117).Children(func() { d.LibraryView(c, lib) })
	}, 560, 420)
	for _, label := range []string{"检查更新", "技能选项", "新建技能", "安装技能", "选择 记忆", "新建记忆", "记忆详情 " + m.ID, "编辑记忆 " + m.ID, "归档", "记忆状态 待审核", "记忆状态 已归档"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.Y < 117 || r.X+r.W > 560 || r.Y+r.H > 420 {
			t.Fatalf("%s outside viewport: %v %v", label, ok, r)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if label == "新建记忆" && (h.sheet == nil || h.sheet.Submit != "记住") {
			t.Fatal("missing add form")
		}
		if label == "记忆详情 "+m.ID && (h.sheet == nil || h.sheet.Title != "记忆详情") {
			t.Fatal("missing details")
		}
		if label == "归档" && (h.sheet == nil || h.sheet.Submit != "归档") {
			t.Fatal("missing archive confirmation")
		}
	}
}

func TestMemoryCommand(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	d.NewMemory()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
	}, 460, 500)
	if !tt.HasText("偏好") || !tt.HasText("全局") {
		t.Fatal("incorrect defaults")
	}
	label, ok := tt.Find("记忆内容")
	if !ok {
		t.Fatal("missing editor")
	}
	tt.ClickAt(50, label.Y+label.H+32)
	tt.Type("New memory from command")
	h.submit("记住")
	lib := readCatalog(t)
	b := readBook(t, lib)
	if rows := b.filter(memory.Active, memory.Global, "from command"); len(rows) != 1 || rows[0].item.Kind != memory.Preference {
		t.Fatal("command failed to save a global preference")
	}
}
