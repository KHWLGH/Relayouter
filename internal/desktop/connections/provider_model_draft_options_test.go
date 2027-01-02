package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderDraftOptionsTogether(t *testing.T) {
	const id = "answer"
	read := modelFixture(t, "http://127.0.0.1:1", []string{id, "judge"}, nil)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	h := &modelPriceHost{providerEditorHost: &providerEditorHost{t: t}}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	ref, judge := p.ID+"/"+id, p.ID+"/judge"
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelEffortOverrides = map[string][]string{ref: {"low", "high"}}
		s.ModelProxies = map[string]string{judge: "direct"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e := mountedModelEditor(d, read())
	e.editModelPreferences(id)
	parent := h.sheet
	controls := modelSheetTester(parent)
	controls.SetSize(760, 1120)
	controls.Frame()
	stage := func() {
		t.Helper()
		s := h.sheet
		if s.Apply != nil || s.SubmitLocal == nil || s.Submit != "完成" {
			t.Fatal("model setting bypassed the parent sheet", s.Title)
		}
		s.SubmitLocal()
		if h.sheet != parent {
			t.Fatal("failed to return to model settings", s.Title, s.Issue)
		}
		controls.Frame()
	}
	clickModelControl(t, controls, "单模型价格 "+id)
	tt := modelSheetTester(h.sheet)
	changeModelField(t, tt, "输入单价", "2")
	h.sheet.SubmitLocal()
	if h.sheet == nil || h.sheet.Issue == "" || e.draft.dirty() {
		t.Fatal("accepted incomplete price")
	}
	changeModelField(t, tt, "输出单价", "4")
	stage()
	clickModelControl(t, controls, "模型代理 "+id)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "跟随供应商")
	clickModelControl(t, tt, "选择连接方式 global")
	stage()
	clickModelControl(t, controls, "推理等级 "+id)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "推理等级 自选")
	if _, ok := tt.Find("推理等级 medium"); ok {
		t.Fatal("the subset editor offered a level outside the capabilities")
	}
	clickModelControl(t, tt, "推理等级 low")
	stage()
	clickModelControl(t, controls, "按轮选择推理强度 "+id)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "推理决策模型")
	clickModelControl(t, tt, "选择推理决策模型 "+judge)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "额外计费") {
		t.Fatal("missing cost disclosure")
	}
	stage()
	clickModelControl(t, controls, "单模型价格 "+id)
	if _, ok := modelSheetTester(h.sheet).Find("恢复默认价格"); !ok {
		t.Fatal("reopening an unsaved price lost the draft")
	}
	if got := readOverrides(settings.Ref(), ref); got.proxy != "" || got.price != "" || got.decider != "" || got.efforts != "" {
		t.Fatal("a child sheet wrote live configuration")
	}
	stage()
	applyModelSheet(t, parent)
	if h.usage != 1 {
		t.Fatal("price changes should refresh usage once", h.usage)
	}
	cfg := settings.Ref()
	price, bad := cfg.ModelPrices[ref].Price()
	if bad != "" || price.Input != 2 || price.Output != 4 || cfg.ModelProxies[ref] != provider.ModelProxyGlobal ||
		cfg.ModelProxies[judge] != "direct" || cfg.ModelEffortDeciders[ref] != judge ||
		!slices.Equal(cfg.ModelEfforts[ref], []string{"low"}) || !slices.Equal(cfg.ModelEffortOverrides[ref], []string{"low", "high"}) {
		t.Fatal("saving the draft lost a setting or changed an unrelated model")
	}
	e = mountedModelEditor(d, read())
	e.editDraftEffort(id, false)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "推理等级 禁用")
	applyModelSheet(t, h.sheet)
	cfg = settings.Ref()
	if !cfg.ModelReasonless[ref] || len(cfg.ModelEfforts[ref]) > 0 || cfg.ModelEffortDeciders[ref] != judge || len(cfg.ModelEffortOverrides[ref]) != 2 {
		t.Fatal("disabling reasoning changed the decider or capabilities")
	}
}

func TestProviderDraftOptionProxyChange(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"answer"}, nil)
	widgets.LoadDesign()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies = []settings.NamedProxy{{ID: "local", Name: "Synthetic", URL: "http://127.0.0.1:1"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	e := mountedModelEditor(&Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}, read())
	e.editDraftProxy("answer")
	tt := modelSheetTester(h.sheet)
	clickModelControl(t, tt, "跟随供应商")
	clickModelControl(t, tt, "选择连接方式 @local")
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies[0].URL = "http://127.0.0.1:2"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || len(settings.Ref().ModelProxies) != 0 {
		t.Fatal("committed a proxy whose address changed after review", err)
	}
}

func TestProviderDraftOptionLostDecider(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"answer", "judge"}, nil)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	p := read()
	if err := provider.SaveGroup(provider.Group{ID: "review", Members: []string{p.ID + "/judge"}}); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	e := mountedModelEditor(&Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}, read())
	e.editDraftEffort("answer", true)
	tt := modelSheetTester(h.sheet)
	clickModelControl(t, tt, "推理决策模型")
	clickModelControl(t, tt, "选择推理决策模型 group/review")
	if err := provider.SwitchGroup("review", false); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || provider.ModelEffortBy(p.ID, "answer") != "" {
		t.Fatal("accepted a group disabled before Save", err)
	}
}

func TestProviderDraftPriceBeforeAdd(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	p := provider.Provider{ID: "new-model", Name: "New", Key: "sample", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true}
	e := mountedModelEditor(&Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}},
		ProviderInfo{ID: p.ID, AllModels: []widgets.Item{{ID: "answer"}}})
	e.creating, e.form = newProviderEditor(&p), &core.Sheet{Title: "添加供应商"}
	e.creating.modelPanel = e.providerModelPanel
	e.editDraftPrice("answer")
	tt := modelSheetTester(h.sheet)
	changeModelField(t, tt, "输入单价", "0")
	changeModelField(t, tt, "输出单价", "0")
	s := h.sheet
	s.SubmitLocal()
	if s.Issue != "" || h.sheet != e.form || e.draft.view.preferences["answer"].after.price == "" || len(settings.Ref().ModelPrices) > 0 {
		t.Fatal("Add Provider lost the draft's zero price or wrote it too early", s.Issue)
	}
}
