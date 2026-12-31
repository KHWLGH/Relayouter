package resources

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestSubagentModelSelectionAndRoundTrip(t *testing.T) {
	d, h := agentEditorFixture(t, &library.Library{
		MCP: []*library.Server{{Name: "docs", Transport: "stdio", Command: "docs"}},
	})
	if err := libraryResult(library.CreateSkill("format-code", "Format", []string{})); err != nil {
		t.Fatal(err)
	}
	d.editResource("子 Agent", "")
	form := h.sheet
	view := editorView(form)
	enterEditorText(t, view, "名称", "reviewer")
	enterEditorText(t, view, "说明", "检查代码中的边界条件")
	enterEditorText(t, view, "内容", "检查分支边界，解释每一处问题。")
	groupTestClick(t, view, "选择模型")
	if !h.sheet.Back {
		t.Fatal("model picker lost the draft")
	}
	drawMCPPreview(t, h.sheet, "subagent-models", 492)
	v := editorView(h.sheet)
	groupTestClick(t, v, "搜索子 Agent 模型")
	v.Type("sonnet")
	if v.HasText("opus") {
		t.Fatal("model search ignored the query")
	}
	groupTestClick(t, v, "选择模型 sonnet")
	if h.sheet != form {
		t.Fatal("did not restore the editor")
	}
	clickAccount(t, h, "选择技能")
	clickAccount(t, h, "选择技能 format-code")
	h.sheet.SubmitLocal()
	clickAccount(t, h, "选择 MCP 服务")
	clickAccount(t, h, "选择MCP 服务 docs")
	h.sheet.SubmitLocal()
	clickAccount(t, h, "选择 claude")
	drawMCPPreview(t, h.sheet, "subagent-editor", 948)
	h.submit("")
	loaded := readCatalog(t)
	s := onlyRow(t, loaded, "子 Agent")
	if s.model != "sonnet" || !slices.Equal(s.Agents, []string{"claude"}) || !loaded.matches(s, "sonnet") || !strings.Contains(loaded.SearchTerms(s), "sonnet") {
		t.Fatal("model, search or assignments did not survive save", s)
	}
	file := filepath.Join(appdir.ClaudeDir(), "agents", "reviewer.md")
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), "model: sonnet") || !strings.Contains(string(b), "format-code") || !strings.Contains(string(b), "docs") {
		t.Fatal("Claude file lacks selected fields", err, string(b))
	}
	d.OpenResourceDetails(loaded, "子 Agent", s)
	clickAccount(t, h, "选择模型")
	clickAccount(t, h, "由 Agent 选择")
	h.submit("")
	b, err = os.ReadFile(file)
	if err != nil || strings.Contains(string(b), "model:") || onlyRow(t, readCatalog(t), "子 Agent").model != "" {
		t.Fatal("reset did not remove model", err)
	}
}

func TestSubagentImportedModelAndFront(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	file := filepath.Join(t.TempDir(), "reviewer.md")
	if err := edit.WritePrivate(file, []byte("---\nname: reviewer\ndescription: check\nmodel: sonnet\ncolor: green\n---\nReview\n")); err != nil {
		t.Fatal(err)
	}
	d.OpenResourceImport(readCatalog(t), "子 Agent")
	readSourceForm(t, h, file)
	clickAccount(t, h, "选择子 Agent reviewer")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	d.editResource("子 Agent", "reviewer")
	if onlyRow(t, readCatalog(t), "子 Agent").model != "sonnet" {
		t.Fatal("model missing after import")
	}
	clickAccount(t, h, "选择模型")
	clickAccount(t, h, "选择模型 opus")
	clickAccount(t, h, "编辑附加 YAML 配置")
	v := editorView(h.sheet)
	enterEditorText(t, v, "附加配置", "model: sonnet")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted a competing model in the YAML header")
	}
	enterEditorText(t, v, "附加配置", "color: blue")
	h.submit("")
	saved, err := storedLibrary()
	if err != nil || len(saved.Subagents) != 1 {
		t.Fatal("subagent missing", err)
	}
	s := saved.Subagents[0]
	if s.Model != "opus" || len(s.Front) != 1 || s.Front[0].YAML != "color: blue" || s.From == nil {
		t.Fatal("import lost model or auxiliary keys", s)
	}
}

func TestSubagentLegacyModelReset(t *testing.T) {
	s := &library.Subagent{Name: "reviewer", Description: "Review", Prompt: "Check changes", Shape: "claude",
		Front: []library.SubagentFront{{Key: "model", YAML: "model: sonnet"}}}
	d, h := editorFixture(t, &library.Library{Subagents: []*library.Subagent{s}})
	d.editResource("子 Agent", s.Name)
	clickAccount(t, h, "选择模型")
	clickAccount(t, h, "由 Agent 选择")
	h.submit("")
	if got := onlyRow(t, readCatalog(t), "子 Agent").model; got != "" {
		t.Fatal("old YAML value overrode a model reset", got)
	}
}

func TestSubagentModelCatalogAndEffort(t *testing.T) {
	_, h := editorFixture(t, &library.Library{})
	entries := []provider.Entry{
		{ID: "demo/review", Name: "代码审查", Context: 128000, Provider: &provider.Provider{ID: "demo", Name: "本机服务"}, Efforts: []string{"medium", "high"}},
		{ID: "group/fallback", Group: "fallback", Name: "自动切换", Efforts: []string{"low"}},
	}
	models := subagentChoices(entries, "group/fallback", &settings.Settings{})
	if models.checkEffort("reviewer", "", "high") == nil || models.checkEffort("reviewer", "demo/review", "high") != nil ||
		models.checkEffort("reviewer", "demo/review", "max") == nil || models.checkEffort("reviewer", "local/custom", "max") != nil ||
		!hasCodex([]string{"codex@wsl:Ubuntu"}) || hasCodex([]string{"codex-other"}) {
		t.Fatal("effort restrictions diverge from selected model")
	}
	ids := func(current string, agents ...string) []string {
		var out []string
		for _, m := range models.choicesFor(current, agents) {
			out = append(out, m.id)
		}
		return out
	}
	if !slices.Equal(ids("", "codex@wsl:Ubuntu"), []string{"", "demo/review", "group/fallback"}) ||
		slices.Contains(ids("", "claude"), "demo/review") || !slices.Contains(ids("demo/review", "claude"), "demo/review") ||
		!slices.Contains(ids("", "claude", "codex"), "opus") || models.byID["demo/review"].window != "128K" {
		t.Fatal("picker offered incompatible models or dropped a saved one")
	}
	var got string
	h.PromptSheet(models.picker("gone/local", nil, func(id string) { got = id }))
	drawMCPPreview(t, h.sheet, "subagent-catalog", 605)
	v := editorView(h.sheet)
	groupTestClick(t, v, "搜索子 Agent 模型")
	v.Type("本机服务 代码")
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if got != "demo/review" {
		t.Fatal("picked label instead of id")
	}
	h.PromptSheet(models.picker(got, []string{"codex"}, func(id string) { got = id }))
	clickAccount(t, h, "选择模型 group/fallback")
	if got != "group/fallback" {
		t.Fatal("group did not use its routing id")
	}
}
