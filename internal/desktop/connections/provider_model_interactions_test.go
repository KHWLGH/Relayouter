package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderModelViewOrder(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := ProviderInfo{ID: "sample", Mode: "listed", Allowed: map[string]bool{}, makers: map[string]string{}}
	var models []catalog.Model
	for _, id := range []string{"model-10", "gpt-5.9", "gpt-5.10-preview", "gpt-5.10", "claude-1", "model-2", "gpt-1", "gpt-5.10-20251201", "gpt-5.10-20251001", "remote", "local"} {
		m := catalog.Model{ID: id, Name: id}
		switch {
		case id == "remote":
			m.By = catalog.ByGroup
		case id == "local":
			m.By, m.Local = "Ollama", "ollama"
		case strings.HasPrefix(id, "gpt-"):
			p.makers[id] = "openai"
			m.Released = "2025-01-01"
			if id == "gpt-1" {
				m.Released = "2026-01-01"
			}
		case strings.HasPrefix(id, "claude-"):
			p.makers[id] = "claude-color"
		}
		models = append(models, m)
		p.AllModels = append(p.AllModels, widgets.Item{ID: id, Name: id})
	}
	before := modelIDs(p.AllModels)
	meta := p.presentation(models)
	var got []string
	for _, m := range models {
		got = append(got, m.ID)
	}
	slices.SortFunc(got, func(a, b string) int { return meta[a].rank - meta[b].rank })
	expected := "remote local claude-1 gpt-1 gpt-5.10 gpt-5.10-20251201 gpt-5.10-20251001 gpt-5.10-preview gpt-5.9 model-2 model-10"
	if strings.Join(got, " ") != expected || !slices.Equal(before, modelIDs(p.AllModels)) {
		t.Fatal("wrong display order or mutated vendor order", got)
	}
	p.Mode = "selected"
	p.AllModels[1].Name = "Shared"
	p.AllModels[2].Name = "Shared"
	p.Models = p.AllModels[1:2]
	p.picks = modelIDs(p.Models)
	p.Allowed["gpt-5.9"] = true
	p.fresh = map[string]bool{"gpt-5.10-preview": true}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	e := modelEditFixture(&d, p)
	e.width = 600
	e.draft.view.modelState.presentation = p.presentation(models)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { e.view(c) })
	}, 600, 700)
	if tt.HasText("显示其余 9 个模型") || !tt.HasText("Shared  ·  gpt-5.9") || !tt.HasText("Shared  ·  gpt-5.10-preview") || !tt.HasText("提供 remote") {
		t.Fatal("expected all models with disambiguating IDs", tt.Texts())
	}
	order := func() []string {
		var ids []string
		for _, line := range e.chips.lines {
			for _, m := range line.items {
				ids = append(ids, m.item.ID)
			}
		}
		return ids
	}
	ordered := order()
	if len(ordered) != len(models) || ordered[0] != "gpt-5.9" || len(modelIDSet(ordered)) != len(models) {
		t.Fatal("expected selected model first and every ID exactly once", ordered)
	}
	for _, label := range []string{"全选 OpenAI", "取消本组 OpenAI", "0 / 5"} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("maker controls ignored pinned models: %s", label)
		}
	}
	clickModelControl(t, tt, "展开或折叠 OpenAI")
	if got := modelIDs(e.batchRows()); !slices.Contains(got, "gpt-5.9") || slices.Contains(got, "gpt-5.10") || !maps.Equal(modelIDSet(got), modelIDSet(order())) {
		t.Fatal("batch targets were not the visible results", got, order())
	}
	clickModelControl(t, tt, "模型批量操作")
	if !tt.HasText("启用筛选结果 (5)") || !tt.HasText("停用筛选结果 (1)") {
		t.Fatal("batch menu included folded models or skipped a pinned model", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	clickModelControl(t, tt, "模型查找")
	tt.Type("sample/remote")
	tt.Frame()
	if !tt.HasText("提供 remote") || tt.HasText("提供 gpt-5.9") {
		t.Fatal("qualified search returned unrelated models")
	}
	clickModelControl(t, tt, "清除模型搜索")
	if !slices.Equal(order(), ordered) || e.pending() {
		t.Fatal("clearing search changed picks or did not restore the directory")
	}
	e.draft.toggle([]string{"model-2"}, true)
	tt.Frame()
	if !slices.Equal(order(), ordered) || !slices.Equal(before, modelIDs(p.AllModels)) {
		t.Fatal("a toggle moved the next target or sorted the vendor list in place")
	}
	rows := preferenceRows(e.draft.view, settings.Ref(), "gpt-5.9")
	rows[0].value.name = "model-10"
	e.draft.stagePreferences(rows)
	tt.Frame()
	if !tt.HasText("model-10  ·  gpt-5.9") || tt.HasText("Shared  ·  gpt-5.10-preview") {
		t.Fatal("draft alias did not update ambiguous labels", tt.Texts())
	}
}

func mountedModelEditor(d *Manager, p ProviderInfo) modelEditor {
	e := modelEditFixture(d, p)
	d.activeModels = e.providerModelPanel
	return e
}

func TestProviderModelPreferences(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"first", "second"}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	if err := provider.SetModelName(p.ID+"/second", "Saved"); err != nil {
		t.Fatal(err)
	}
	p = read()
	edit := mountedModelEditor(&d, p)
	edit.editModelPreferences("")
	s := h.sheet
	tt := modelSheetTester(s)
	saveRoutePreview(t, "model-preferences", tt)
	clickModelControl(t, tt, "模型别名 first")
	tt.Type("My model")
	clickModelControl(t, tt, "搜索模型")
	tt.Type("second")
	tt.Frame()
	if tt.HasText("模型别名 first") || !s.Dirty() {
		t.Fatal("search lost an in-progress edit")
	}
	clickModelControl(t, tt, "图片输入 second")
	clickModelControl(t, tt, "选择图片输入 on")
	if name, _ := provider.ModelName(p.ID, "first"); name != "" {
		t.Fatal("saved on type")
	}
	applyModelSheet(t, s)
	cfg := settings.Ref()
	if cfg.ModelNames[p.ID+"/first"] != "My model" || cfg.ModelNames[p.ID+"/second"] != "Saved" || !cfg.ModelImages[p.ID+"/second"] || !slices.Equal(read().picks, p.picks) {
		t.Fatal("preferences overwrote unrelated settings")
	}
	edit = mountedModelEditor(&d, read())
	edit.editModelPreferences("first")
	s = h.sheet
	tt = modelSheetTester(s)
	if field, ok := tt.Access("模型别名 first"); !ok || field.Value != "My model" {
		t.Fatal("reopening lost the saved alias")
	}
	if tt.HasText("搜索模型") || tt.HasText("模型别名 second") {
		t.Fatal("a single model opened the whole provider")
	}
	clickModelControl(t, tt, "模型别名 first")
	tt.Type("pending")
	if err := provider.SetModelName(p.ID+"/first", "Elsewhere"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || settings.Ref().ModelNames[p.ID+"/first"] != "Elsewhere" {
		t.Fatal("stale alias was overwritten", err)
	}
}

func TestProviderModelAccountResults(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	ids := []string{"one", "two"}
	users := []string{"private-first", "private-second"}
	options := []widgets.NamedValue{{Value: "account-0", Name: "A"}, {Value: "account-1", Name: "B"}}
	probe := syntheticModelTester{single: []provider.Result{{Status: 403, Error: "private-detail"}, {OK: true}}}
	checks, err := probeAccountModels(t.Context(), probe, users, options, ids)
	if err != nil || len(checks) != 4 || strings.Contains(fmt.Sprint(checks), "private-") {
		t.Fatal("wrong account test results", err)
	}
	for i, check := range checks {
		if check.key != options[i%2] || check.id != ids[i/2] || check.failed != (i < 2) {
			t.Fatal("wrong account scope", i)
		}
	}
	panel := &providerModelPanel{}
	panel.recordTests(checks)
	if len(panel.tests) > 0 {
		t.Fatal("an account test changed model-wide status")
	}
	panel.recordTests([]modelCheck{{id: "one", failed: true}})
	panel.recordTests([]modelCheck{{id: "one", skipped: true, key: options[0]}})
	if !panel.tests["one"].failed {
		t.Fatal("skipping a single account cleared a model-wide result")
	}
	panel.recordTests([]modelCheck{{id: "one", skipped: true}})
	if len(panel.tests) > 0 {
		t.Fatal("a skipped re-test left a stale failure selected")
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := ProviderInfo{ID: "sample", login: "sample", accounts: []provider.Login{
		{User: users[0], On: true}, {User: users[1], On: true}, {User: "paused", On: true, Paused: true},
	}}
	d.testProviderModels(p, ids)
	tt := modelSheetTester(h.sheet)
	clickModelControl(t, tt, "测试账号")
	clickModelControl(t, tt, "全部启用账号 (2)")
	if !tt.HasText("2 × 2 = 4 组") || tt.HasText("测试密钥") || strings.Contains(strings.Join(tt.Texts(), " "), "private-") {
		t.Fatal("wrong account scope or exposed account names", tt.Texts())
	}
	tt = modelSheetTester(d.modelResults(p, checks, nil))
	if !tt.HasText("筛选测试账号") || tt.HasText("停用失败模型") {
		t.Fatal("reported one account as a model-wide failure", tt.Texts())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	checks, err = probeAccountModels(ctx, probe, users, options, ids)
	if err != nil || len(checks) != 4 || slices.ContainsFunc(checks, func(c modelCheck) bool { return c.failed || !c.skipped || c.key.Value == "" }) {
		t.Fatal("cancellation lost account scope", err)
	}
}

func TestProviderModelGroupDraft(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	const a, b = "first/first-model", "second/second-model"
	g := provider.Group{ID: "existing", Routing: provider.Weighted, Members: []string{a}, Pick: a}
	g.SetMemberWeight(a, 2.5)
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: &providerEditorHost{t: t}}
	d.Providers.Data = cat
	e := modelEditFixture(&d, cat.Sources["first"])
	e.draft.setListing("grouped")
	if hint := e.modelVisibilityHint("first-model"); !strings.Contains(hint, g.ID) {
		t.Fatalf("missing the group keeping the model out of client lists: %q", hint)
	}
	for _, id := range []string{"", g.ID} {
		s := d.groupFormWithMember(cat, id, false, nil, nil, b)
		tt := groupEditorTester(s, 560, 950)
		if !s.Dirty() || !tt.HasText("上移成员 "+b) || tt.HasText("上移成员 "+a) != (id != "") {
			t.Fatalf("incorrect group draft for %q: %v", id, tt.Texts())
		}
		if !slices.Equal(cat.Stored[g.ID].Members, []string{a}) || !slices.Equal(storedRouteGroup(t, g.ID).Members, []string{a}) {
			t.Fatal("adding the candidate changed the stored group before save")
		}
		if id != "" {
			if _, err := s.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			if saved := storedRouteGroup(t, id); !slices.Equal(saved.Members, []string{a, b}) || saved.MemberWeight(a) != 2.5 || saved.Pick != a {
				t.Fatal("adding a member overwrote existing group settings", saved)
			}
		}
	}
}
