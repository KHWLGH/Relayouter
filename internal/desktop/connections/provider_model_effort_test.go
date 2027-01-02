package connections

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestProviderModelEffortMenu(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"answer"}, nil)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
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
	clickModelControl(t, tt, "模型操作 answer")
	clickModelControl(t, tt, "协议与能力")
	clickModelControl(t, tt, "按轮选择推理强度")
	if h.sheet == nil || h.sheet.Title != "按轮选择推理强度" || h.sheet.Apply == nil {
		t.Fatal("missing effort chooser in model menu")
	}
}

func TestProviderModelEffort(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"answer", "judge"}, nil)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	ref, judge := p.ID+"/answer", p.ID+"/judge"
	if err := provider.SaveGroup(provider.Group{ID: "judges", Members: []string{judge}}); err != nil {
		t.Fatal(err)
	}
	open := func() *core.Sheet {
		t.Helper()
		p = read()
		for _, m := range p.AllModels {
			if m.ID == "answer" {
				if by := provider.ModelEffortBy(p.ID, m.ID); by != "" && !strings.Contains(m.Note, by) {
					t.Fatal("model row omitted decision model")
				}
				mountedModelEditor(&d, p).editDraftEffort(m.ID, true)
				return h.sheet
			}
		}
		t.Fatal("missing test model")
		return nil
	}
	for _, chosen := range []string{judge, "group/judges"} {
		s := open()
		tt := modelSheetTester(s)
		checkFormDirty(t, s, false)
		editorClick(t, tt, "推理决策模型")
		editorClick(t, tt, "选择推理决策模型 "+chosen)
		checkFormDirty(t, s, true)
		if !strings.Contains(strings.Join(tt.Texts(), " "), "额外计费") || provider.ModelEffortBy(p.ID, "answer") == chosen {
			t.Fatal("missing disclosure or saved early")
		}
		applyModelSheet(t, s)
		if by := provider.ModelEffortBy(p.ID, "answer"); by != chosen {
			t.Fatalf("got %q, want %q", by, chosen)
		}
		if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatal("accepted stale decider")
		}
	}
	cfg, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ModelEffortDeciders[ref] = "deleted/missing"
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	s := open()
	if s.Problem() == "" {
		t.Fatal("unavailable choice appeared valid")
	}
	tt := trafficTester(s, 312)
	editorClick(t, tt, "恢复跟随客户端")
	if s.Problem() != "" {
		t.Fatal(s.Problem())
	}
	applyModelSheet(t, s)
	if provider.ModelEffortBy(p.ID, "answer") != "" {
		t.Fatal("failed to clear unavailable decider")
	}
	if err := provider.SetModelEffortBy(ref, judge); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelReasonless(ref, true); err != nil {
		t.Fatal(err)
	}
	s = open()
	if s.Problem() == "" {
		t.Fatal("disabled reasoning allowed decider")
	}
	editorClick(t, trafficTester(s, 312), "恢复跟随客户端")
	applyModelSheet(t, s)
	if !settings.Ref().ModelReasonless[ref] || provider.ModelEffortBy(p.ID, "answer") != "" {
		t.Fatal("clearing decider reenabled reasoning")
	}
}
