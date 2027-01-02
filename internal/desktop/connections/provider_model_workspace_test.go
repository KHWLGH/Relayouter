package connections

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderSingleMakerCatalog(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := ProviderInfo{ID: "sample", Mode: "selected", Allowed: map[string]bool{"gpt-2": true, "gpt-4": true}}
	for _, id := range []string{"gpt-1", "gpt-2", "gpt-3", "gpt-4"} {
		m := widgets.Item{ID: id, Name: id}
		p.AllModels = append(p.AllModels, m)
		if p.Allowed[id] {
			p.Models = append(p.Models, m)
		}
	}
	p.picks = modelIDs(p.Models)
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	e := modelEditFixture(&d, p)
	e.width = 680
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { e.view(c) })
	}, 680, 320)
	var top, edge float32
	for i, id := range []string{"gpt-2", "gpt-4", "gpt-1", "gpt-3"} {
		r, ok := tt.Find("提供 " + id)
		if !ok || r.X < edge || i > 0 && r.Y != top {
			t.Errorf("one maker should pack into one row, selected first: %s %+v", id, r)
		}
		top, edge = r.Y, r.X+r.W
	}
	if tt.HasText("展开或折叠") || tt.HasText("全选") || tt.HasText("取消本组") {
		t.Errorf("unexpected controls for one maker: %v", tt.Texts())
	}
	clickModelControl(t, tt, "模型批量操作")
	if !tt.HasText("启用全部 (2)") || !tt.HasText("停用全部 (2)") {
		t.Fatal("batch menu must still reach the complete catalog", tt.Texts())
	}
}

func TestProviderChipNamesAndMenu(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	names := []string{"gpt-6.3-astra", "gpt-6.2-astra", "GPT-6-Astra", "模型测试 GPT-6.1"}
	p := ProviderInfo{ID: "test", Mode: "selected", Allowed: map[string]bool{names[0]: true}}
	for _, id := range names {
		p.AllModels = append(p.AllModels, widgets.Item{ID: id, Name: id, Note: "922K 上下文"})
	}
	p.Models = p.AllModels[:1]
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	e := modelEditFixture(&d, p)
	want := map[string]float32{}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		for _, id := range names {
			want[id], _ = c.MeasureText(0, ui.Span{Text: id, Font: chipFont(c, id), Size: 13, Weight: 550})
		}
		w, _ := c.Size()
		e.width = w - 24
		ui.Column(c).Fill().Padding(12).Font(widgets.Tokens.Font.En).Background(widgets.Paper).Children(func() { e.renderChips(c, p.AllModels) })
	}, 530, 200)
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		tt.SetScale(scale)
		tt.Frame()
		if _, ok := tt.Find("922K"); ok {
			t.Errorf("scale %g: repeated context sizes should only appear on hover", scale)
		}
		for _, id := range names {
			if a, ok := tt.AccessByRole(ui.RoleButton, "提供 "+id); !ok || !strings.Contains(a.Description, "922K 上下文") {
				t.Fatalf("missing context size on %s", id)
			}
			chip, ok := tt.Find("提供 " + id)
			action, okAction := tt.Find("模型操作 " + id)
			label, okLabel := tt.Find(id)
			if !ok || !okAction || !okLabel || label.W+0.5 < want[id] || label.X+label.W > action.X || action.X+action.W > chip.X+chip.W-3 || action.Y < chip.Y+2 || action.Y+action.H > chip.Y+chip.H-2 {
				t.Fatalf("scale %g, %s want %.1f, label %+v menu %+v chip %+v", scale, id, want[id], label, action, chip)
			}
		}
	}
	button, _ := tt.Find("模型操作 " + names[0])
	tt.Move(button.X+button.W/2, button.Y+button.H/2)
	tt.Frame()
	saveRoutePreview(t, "model-chips-hover", tt)
	clickModelControl(t, tt, "模型操作 "+names[0])
	if !tt.HasText("模型设置") || e.pending() {
		t.Fatal("the menu toggled the model or failed to open")
	}
}

func TestProviderPreferencesWorkspace(t *testing.T) {
	const one = "gpt-6.3-astra"
	const two = "deepseek-flash"
	read := modelFixture(t, "http://127.0.0.1:1", []string{one, two, "qwen4-35b-a3b", "gpt-6.2-astra"}, nil)
	widgets.LoadDesign()
	host := &providerEditorHost{t: t}
	d := Manager{Host: host, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(&d, read())
	e.editModelPreferences("")
	s := host.sheet
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(26).Font(widgets.Tokens.Font.En).Background(widgets.Paper).Children(func() {
			widgets.Row(c, 66).Children(func() { widgets.Label(c, s.Title, 22, widgets.Ink).FontWeight(700) })
			widgets.Rule(c)
			ui.Column(c).FillWidth().PaddingTop(20).PaddingBottom(28).Children(func() { s.Body(c) })
			widgets.Rule(c)
			widgets.Row(c, 66).Justify(ui.End).Children(func() {
				widgets.Button(c, widgets.Fallback(s.Submit, "保存"), true, func() { applyModelSheet(t, s) })
			})
		})
	}, 920, 810)
	changeModelField(t, tt, "模型别名 "+one, "Astra Pro")
	changeModelField(t, tt, "上下文窗口 "+one, "128k")
	changeModelField(t, tt, "最大输出 "+one, "oops")
	if !strings.Contains(s.Problem(), one) || !s.Dirty() {
		t.Fatal("expected a model-specific invalid limit")
	}
	clickModelControl(t, tt, "模型设置 "+two)
	if !strings.Contains(s.Problem(), one) {
		t.Fatal("switching model discarded the invalid input")
	}
	changeModelField(t, tt, "最大输出 "+two, "8k")
	clickModelControl(t, tt, "模型设置 "+one)
	if f, ok := tt.Access("最大输出 " + one); !ok || f.Value != "oops" {
		t.Fatal("input lost on navigation", f.Value)
	}
	changeModelField(t, tt, "最大输出 "+one, "16k")
	if s.Problem() != "" {
		t.Fatal(s.Problem())
	}
	tt.Move(0, 0)
	tt.Frame()
	saveRoutePreview(t, "model-settings-wide", tt)
	clickModelControl(t, tt, "已修改")
	if tt.HasText("模型设置 qwen4-35b-a3b") || !tt.HasText("模型设置 "+two) {
		t.Fatal("modified filter did not keep just the edited models")
	}
	clickModelControl(t, tt, "已修改")
	clickModelControl(t, tt, "模型操作 "+one)
	clickModelControl(t, tt, "模型参数")
	clickModelControl(t, tt, "模型备注")
	if host.sheet == s {
		t.Fatal("no direct link to model parameters")
	}
	changeModelField(t, modelSheetTester(host.sheet), "编辑模型备注", "nested")
	host.sheet.SubmitLocal()
	if host.sheet != s || read().contexts[one] != 0 || provider.ModelNote(e.info.ID, one) != "" {
		t.Fatal("a nested change bypassed the parent")
	}
	tt.SetSize(560, 420)
	tt.Frame()
	saveRoutePreview(t, "model-settings-small", tt)
	if input, ok := tt.Find("最大输出 " + one); !ok || input.H < 29 || input.Y+input.H > 325 {
		t.Fatalf("narrow layout clipped the last field %+v", input)
	}
	clickModelControl(t, tt, "下一个模型")
	if !tt.HasText("模型别名 " + two) {
		t.Fatal("compact model switch failed")
	}
	clickModelControl(t, tt, "上一个模型")
	applyModelSheet(t, s)
	p := read()
	if p.contexts[one] != 128000 || p.contexts[two] != 0 || p.outputs[p.ID+"/"+one] != 16000 || p.outputs[p.ID+"/"+two] != 8000 {
		t.Fatal("published limits differ")
	}
	if settings.Ref().ModelNames[p.ID+"/"+one] != "Astra Pro" || provider.ModelNote(p.ID, one) != "nested" {
		t.Fatal("saving limits lost the nested note or alias")
	}
}
