package connections

import (
	"errors"
	"maps"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestProviderModelParameters(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"gpt-synthetic", "other"}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	found := p.modelsIn("gpt-synthetic", "")
	if len(found) != 1 || found[0].ID != "gpt-synthetic" || !p.Allowed["gpt-synthetic"] {
		t.Fatal("could not find the selected model", found)
	}
	m := found[0]
	ref := p.ID + "/" + m.ID
	open := func(id, title string) {
		mountedModelEditor(&d, read()).draftOption(id, title, parameterEditor(title))
	}
	open(m.ID, "系统提示词")
	tt := modelSheetTester(h.sheet)
	const prompt = "追加到 Agent 系统提示词之后"
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(prompt) {
		t.Fatal("prompt did not receive focus")
	}
	tt.Type("synthetic instruction")
	tt.Frame()
	applyModelSheet(t, h.sheet)
	if provider.ModelSystemPrompt(p.ID, m.ID) != "synthetic instruction" || provider.ModelSystemPrompt(p.ID, "other") != "" {
		t.Fatal("system prompt was not scoped to one model")
	}
	open(m.ID, "系统提示词")
	tt = modelSheetTester(h.sheet)
	tt.Key(0, ui.KeyTab)
	tt.Type("discard this edit")
	tt.Frame()
	if err := provider.SetModelSystemPrompt(ref, "from another edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("a stale prompt replaced the current text", err)
	}
	open(m.ID, "模型备注")
	changeModelField(t, modelSheetTester(h.sheet), "编辑模型备注", "a    note")
	applyModelSheet(t, h.sheet)
	open(m.ID, "服务速度")
	clickModelControl(t, modelSheetTester(h.sheet), "服务速度 Fast")
	applyModelSheet(t, h.sheet)
	if provider.ModelTier(p.ID, m.ID) != "priority" || provider.ModelNote(p.ID, m.ID) != "a note" || provider.ModelSystemPrompt(p.ID, m.ID) != "from another edit" {
		t.Fatal("independent parameters did not survive a second edit")
	}
	open(m.ID, "服务速度")
	clickModelControl(t, modelSheetTester(h.sheet), "服务速度 标准")
	applyModelSheet(t, h.sheet)
	open(m.ID, "系统提示词")
	tt = modelSheetTester(h.sheet)
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	applyModelSheet(t, h.sheet)
	cfg := settings.Ref()
	if cfg.ModelSystemPrompts[ref] != "" || cfg.ModelTiers[ref] != "" || cfg.ModelNotes[ref] != "a note" {
		t.Fatal("reset changed an unrelated parameter")
	}
	open("other", "服务速度")
	if h.sheet.Apply != nil {
		t.Fatal("unsupported speed offered on the other model")
	}
}

func TestProviderModelHeaders(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"one", "two"}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	m := p.Models[0]
	ref := p.ID + "/" + m.ID
	const synthetic = "synthetic-only-header"
	if err := provider.SetModelHeaders(ref, map[string]string{"X-Route": synthetic}); err != nil {
		t.Fatal(err)
	}
	mountedModelEditor(&d, read()).draftOption(m.ID, "模型请求头", parameterEditor("模型请求头"))
	tt := modelSheetTester(h.sheet)
	if tt.HasText(synthetic) {
		t.Fatal("existing value was rendered")
	}
	clickModelControl(t, tt, "更换模型请求头 1")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("blank replacement erased a stored value")
	}
	clickModelControl(t, tt, "撤销模型请求头 1")
	clickModelControl(t, tt, "添加模型请求头")
	changeModelField(t, tt, "模型请求头 2 名称", "x-route")
	changeModelField(t, tt, "模型请求头 2 值", "second")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("duplicate header names accepted")
	}
	changeModelField(t, tt, "模型请求头 2 名称", "X-Other")
	applyModelSheet(t, h.sheet)
	if !maps.Equal(provider.ModelHeaders(p.ID, m.ID), map[string]string{"X-Route": synthetic, "X-Other": "second"}) {
		t.Fatal("new header affected preserved value")
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale headers", err)
	}
	mountedModelEditor(&d, read()).draftOption(m.ID, "模型请求头", parameterEditor("模型请求头"))
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "移除模型请求头 1")
	clickModelControl(t, tt, "移除模型请求头 2")
	applyModelSheet(t, h.sheet)
	if len(provider.ModelHeaders(p.ID, m.ID)) != 0 {
		t.Fatal("saved headers survived removal")
	}
}

func TestProviderModelParametersMenu(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"custom"}, nil)
	widgets.LoadDesign()
	p := read()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(16).PaddingTop(260).Children(func() {
			showTestChip(c, &d, p, p.Models[0], 528)
		})
	}, 560, 420)
	clickModelControl(t, tt, "模型操作 custom")
	// At minimum height the menu scrolls above the chip. Keep the test at
	// that height and reach the lower actions through the visible menu.
	if r, _ := tt.Find("模型参数"); r.H == 0 {
		anchor, ok := tt.Find("模型设置")
		if !ok || anchor.H == 0 {
			t.Fatal("model menu not visible")
		}
		tt.Scroll(anchor.X+anchor.W/2, anchor.Y+anchor.H/2, 0, 5*anchor.H)
	}
	clickModelControl(t, tt, "模型参数")
	clickModelControl(t, tt, "系统提示词")
	if h.sheet == nil || h.sheet.Apply == nil || h.sheet.Title != "系统提示词" {
		t.Fatal("model row did not open the parameter editor")
	}
}
