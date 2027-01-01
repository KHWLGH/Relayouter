package connections

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestCredentialRoutingWeight(t *testing.T) {
	p, info := subscriptionSettingsFixture(t)
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	open := func() *ui.Tester {
		t.Helper()
		d.accountDetails(info, info.accounts[1])
		details := trafficTester(h.sheet, 458)
		for _, label := range []string{"模型范围", "额外模型", "路由权重"} {
			if _, found := details.Find(label); !found {
				t.Fatal("missing account link", label)
			}
		}
		editorClick(t, details, "路由权重")
		return trafficTester(h.sheet, 312)
	}
	tt := open()
	if strings.Contains(strings.Join(tt.Texts(), " "), "@test.invalid") || !tt.HasText("50.0%") {
		t.Fatal("private account or invalid share")
	}
	checkFormDirty(t, h.sheet, false)
	changeCredentialField(t, tt, "输入账号权重", "2.25")
	if _, err := h.sheet.Apply(t.Context()); err == nil || h.sheet.Problem() == "" {
		t.Fatal("accepted out-of-range precision")
	}
	changeCredentialField(t, tt, "输入账号权重", "2.5")
	if h.sheet.Problem() != "" || !tt.HasText("71.4%") {
		t.Fatal("missing fractional weight preview")
	}
	applyModelSheet(t, h.sheet)
	q := savedProviderOptions(t, p.ID)
	if q.AccountWeight("TWO@test.invalid") != 2.5 || q.AccountWeight("one@test.invalid") != 1 || q.Routing != p.Routing {
		t.Fatal("wrong account or changed strategy")
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale weight saved")
	}
	tt = open()
	editorClick(t, tt, "恢复默认权重")
	applyModelSheet(t, h.sheet)
	if len(savedProviderOptions(t, p.ID).AccountWeightsShown()) != 0 {
		t.Fatal("weight not reset")
	}
	tt = open()
	changeCredentialField(t, tt, "输入账号权重", "3")
	if err := provider.SetAccountWeight(p.ID, "one@test.invalid", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale share preview accepted")
	}
}

func TestCredentialRoutingDirtyKey(t *testing.T) {
	p, target, _, _ := credentialModelsFixture(t)
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	s := d.keyDetailsSheet(target.info, target.key, p)
	tt := trafficTester(s, 458)
	changeCredentialField(t, tt, "名称", "unsaved")
	for _, label := range []string{"模型范围", "额外模型"} {
		editorClick(t, tt, label)
		if s.Issue == "" || h.sheet != nil {
			t.Fatal("dirty key changed editor")
		}
	}
}
