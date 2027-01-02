package connections

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type syntheticModelTester struct {
	every  []provider.KeyTest
	single []provider.Result
}

func (s syntheticModelTester) TestModels(context.Context, []string) []provider.Result {
	return s.single
}
func (s syntheticModelTester) TestEveryKey(context.Context, []string) []provider.KeyTest {
	return s.every
}

func TestProviderModelKeyResults(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := ProviderInfo{Keys: []provider.KeyInfo{
		{ID: "first", On: true, Masked: "***1234"},
		{ID: "off", Masked: "***9999"},
		{ID: "third", On: true, Masked: "***1234"},
		{ID: "third", On: true, Masked: "***1234"},
	}}
	keys := p.modelTestKeys()
	if len(keys) != 2 || keys[0].Name == keys[1].Name || keys[1].Value != "third" {
		t.Fatal("key scope did not match enabled unique fingerprints", keys)
	}
	ids := []string{"custom", "other"}
	refused := provider.Result{Error: "private-response", Status: 401, Account: "private-account"}
	probe := syntheticModelTester{every: []provider.KeyTest{
		{ID: "third", Name: "private-name", Results: []provider.Result{refused, refused}},
		{ID: "first", Results: []provider.Result{
			{Model: "vendor-model", OK: true, Queued: "private-queue"},
			{Status: 403, Refused: true, Error: "private-detail"},
		}},
	}}
	checks, err := probeModelGroup(t.Context(), probe, keys, ids)
	if err != nil || len(checks) != 4 || checks[0].id != "custom" || checks[0].key != keys[0] || checks[0].failed ||
		!checks[1].failed || !checks[2].failed || !checks[3].skipped || strings.Contains(fmt.Sprint(checks), "private-") {
		t.Fatal("mixed key results leaked or were misattributed", err)
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	tt := modelSheetTester(d.modelCheckResults(p, checks))
	if !tt.HasText("可用 0   失败 2   跳过 1   排队 1") || tt.HasText("停用失败模型") || tt.HasText("private-") {
		t.Fatal("wrong key coverage or offered a global change")
	}
	clickModelControl(t, tt, "筛选测试密钥")
	clickModelControl(t, tt, "选择筛选测试密钥 first")
	clickModelControl(t, tt, "仅看失败模型")
	if !tt.HasText("可用 0   失败 1   跳过 0   排队 1") || tt.HasText("custom") || !tt.HasText("other") || tt.HasText("停用失败模型") {
		t.Fatal("narrowing results lost key isolation", tt.Texts())
	}
	probe.single = []provider.Result{{Status: 403}, {}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	single, err := probeModelGroup(ctx, probe, keys[1:], ids)
	if err != nil || len(single) != 2 || single[0].key != keys[1] || !single[1].skipped || modelSheetTester(d.modelCheckResults(p, single)).HasText("停用失败模型") {
		t.Fatal("single-key failure or timeout treated as model-wide")
	}
	probe.every[0].ID = "stale"
	if _, err := probeModelGroup(t.Context(), probe, keys, ids); !errors.Is(err, core.ErrChanged) {
		t.Fatal("unexpected key result used", err)
	}
}

func TestProviderModelKeyScope(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"synthetic-disabled", "second-disabled"}, nil)
	widgets.LoadDesign()
	live, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Keys = []provider.KeyAccount{{Key: "synthetic-second-2345"}, {Key: "synthetic-off-3456", Off: true}}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetDisabledModels([]string{live.ID + "/synthetic-disabled", live.ID + "/second-disabled"}); err != nil {
		t.Fatal(err)
	}
	p := read()
	keys := p.modelTestKeys()
	if len(keys) != 2 {
		t.Fatal("disabled key was included")
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { showTestChip(c, &d, p, p.Models[0], 458) })
	}, 458, 420)
	clickModelControl(t, tt, "模型操作 "+p.Models[0].ID)
	clickModelControl(t, tt, "测试此模型")
	if h.sheet == nil || h.sheet.SubmitLocal == nil {
		t.Fatal("missing key choice on a model")
	}
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "测试密钥")
	clickModelControl(t, tt, "选择测试密钥 *")
	if !tt.HasText("1 × 2 = 2 组") || tt.HasText(live.Key) || tt.HasText(live.Keys[1].Key) {
		t.Fatal("matrix confirmation had an incorrect scope")
	}
	// Disabled models are skipped before any network operation.
	h.sheet.SubmitLocal()
	if !modelSheetTester(h.sheet).HasText("可用 0   失败 0   跳过 2") {
		t.Fatal("disabled model was not skipped on both keys")
	}
	ids := modelIDs(p.Models)
	tt = ui.NewTester(func(c *ui.Context) {
		widgets.Row(c, 42).Children(func() { d.providerRequests(c, p) })
	}, 458, 44)
	clickModelControl(t, tt, "测试模型")
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "测试目标模型")
	clickModelControl(t, tt, "选择测试目标模型 "+ids[1])
	clickModelControl(t, tt, "测试密钥")
	clickModelControl(t, tt, "选择测试密钥 "+keys[1].Value)
	h.sheet.SubmitLocal()
	tt = modelSheetTester(h.sheet)
	if !tt.HasText(ids[1]) || tt.HasText(ids[0]) || !tt.HasText(keys[1].Name) || tt.HasText(keys[0].Name) {
		t.Fatal("single request did not keep the selected model and key")
	}
	d.testProviderModels(p, ids)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "测试密钥")
	clickModelControl(t, tt, "选择测试密钥 *")
	if !tt.HasText("2 × 2 = 4 组") {
		t.Fatal("batch lost part of the selection")
	}
	if _, err := p.checkModelsOn(t.Context(), ids, p.Keys[2].ID); !errors.Is(err, core.ErrChanged) {
		t.Fatal("disabled key could be pinned", err)
	}
	live.Keys[0].Off = true
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if _, err := p.checkModelsOn(t.Context(), ids, "*"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale key confirmation accepted", err)
	}
}
