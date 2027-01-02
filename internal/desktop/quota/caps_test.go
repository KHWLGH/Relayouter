package quota

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestWindowCapRules(t *testing.T) {
	now := time.Now()
	w := provider.QuotaWindow{CapID: "weekly", Limit: 200, Unit: "credits", Amount: 140, Used: 69.9}
	for _, bad := range []string{"0", "100", "99.99", "-3", "NaN", "0xAA"} {
		if _, issue := parseCapRule(w, shareCap, bad, ""); issue == "" {
			t.Fatal("invalid share accepted", bad)
		}
	}
	for _, bad := range []string{"0", "1e20", "1,2", "-1", "NaN", "Inf", "10 credits"} {
		if _, issue := parseCapRule(w, amountCap, "", bad); issue == "" {
			t.Fatal("invalid amount accepted", bad)
		}
	}
	rule, issue := parseCapRule(w, amountCap, "", "140")
	if issue != "" || !rule.reached(w, 80, now) || rule.effective(w, 80) != 70 {
		t.Fatal("amount cap used the rounded share instead of the count")
	}
	w.Limit = 0
	if rule.reached(w, 80, now) || !rule.reached(w, 65, now) {
		t.Fatal("missing total did not use the account share")
	}
	w.OwnCap = true
	if rule.reached(w, 65, now) {
		t.Fatal("aside window inherited the account share")
	}
	rule, issue = parseCapRule(w, shareCap, "69,9%", "")
	if issue != "" || !rule.reached(w, 0, now) {
		t.Fatal("decimal threshold missing")
	}
	w.ResetsAt = &now
	if rule.reached(w, 0, now) {
		t.Fatal("expired reading blocked a new window")
	}
}

func TestWindowCapRecovery(t *testing.T) {
	widgets.LoadDesign()
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, widgets.DisplayZone())
	soon, later := now.Add(time.Hour), now.AddDate(0, 0, 2)
	windows := []provider.QuotaWindow{
		{CapID: "5 hours", Used: 80, ResetsAt: &soon},
		{CapID: "weekly", Used: 75, ResetsAt: &later},
		{CapID: "model", Used: 99, CapsSome: true},
	}
	s := capSettings{WindowCaps: provider.WindowCaps{All: 75}}
	if result := capEffect(windows, s, now); !strings.Contains(result, "01/03 10:00") {
		t.Fatal("did not wait for both windows", result)
	}
	s.Models = []string{"demo"}
	if effect := capEffect(windows, s, now); !strings.Contains(effect, "部分模型") {
		t.Fatal(effect)
	}
	s.Models = nil
	windows[1].ResetsAt = nil
	if result := capEffect(windows, s, now); !strings.Contains(result, "待供应商更新") {
		t.Fatal("invented recovery time", result)
	}
	s.All = 90
	if result := capEffect(windows, s, now); !strings.Contains(result, "部分模型") {
		t.Fatal("model-specific cap affected all models", result)
	}
}

type capTestHost struct {
	Host
	t     *testing.T
	sheet *core.Sheet
}

func (h *capTestHost) PromptSheet(s *core.Sheet) { h.sheet = s }
func (h *capTestHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	s, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.sheet = s
}

func capTestView(s *core.Sheet) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { s.Body(c) })
	}, 300, 1080)
}

func clickCap(t *testing.T, v *ui.Tester, label string) {
	t.Helper()
	if r, ok := v.Find(label); !ok || r.X < 0 || r.X+r.W > 301 || r.W < 15 {
		t.Fatalf("missing or clipped at 300 dp: %s %v %v", label, r, v.Texts())
	}
	if err := v.Click(label); err != nil {
		t.Fatal(err)
	}
	v.Frame()
}

func TestWindowCapEditor(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	vendor := provider.Provider{ID: "go", Name: "Go", Chat: "https://opencode.ai/zen/go/v1", Key: "private-first", Keys: []provider.KeyAccount{{Key: "private-second"}}}
	if err := provider.Save(vendor); err != nil {
		t.Fatal(err)
	}
	refs := vendor.AccountIDs()
	target := allowance.CapTarget{ID: refs[1].ID, Ref: refs[1].ID, Key: true}
	q := provider.SubscriptionQuota{Provider: vendor.ID, User: "private-label", Key: target.Ref, Windows: []provider.QuotaWindow{
		{Name: "5 hours", Unit: "credits", Amount: 40, Limit: 100, Used: 40},
		{Name: "Weekly", Used: 70},
		{Name: "Unlimited", Unlimited: true},
	}}
	q = provider.WithCappedList([]provider.SubscriptionQuota{q})[0]
	h := &capTestHost{t: t}
	d := &Dashboard{Runtime: &core.Runtime{}, Host: h}
	d.openCaps(q, target)
	panel := h.sheet
	view := capTestView(panel)
	if strings.Contains(strings.Join(view.Texts(), ""), "private-") || view.HasText("Unlimited") {
		t.Fatal("exposed credential or unsupported window")
	}
	clickCap(t, view, "账号默认上限")
	editor := capTestView(h.sheet)
	clickCap(t, editor, "分流方式 按比例")
	clickCap(t, editor, "70%")
	save := func() {
		t.Helper()
		if !h.sheet.Dirty() || !h.sheet.Resume || h.sheet.Problem() != "" {
			t.Fatal("form did not accept changes", h.sheet.Problem())
		}
		v, err := h.sheet.Apply(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		h.sheet.Success(v)
	}
	save()
	view.Frame()
	if !view.HasText("已达上限") {
		t.Fatal("overview did not update after save", view.Texts())
	}
	clickCap(t, view, "5 小时")
	editor = capTestView(h.sheet)
	clickCap(t, editor, "分流方式 按量")
	if h.sheet.Problem() == "" {
		t.Fatal("blank amount accepted")
	}
	r, ok := editor.Find("已用数量（credits）")
	if !ok {
		t.Fatal("missing amount input")
	}
	editor.ClickAt(r.X+14, r.Y+r.H+26)
	editor.Type("40")
	editor.Frame()
	if !editor.HasText("已达上限") {
		t.Fatal("missing live preview", editor.Texts())
	}
	save()
	caps := provider.AccountCapsOf(q.Provider, target.Ref)
	if caps.All != 70 || caps.Amounts["5 hours"] != 40 || provider.AccountCapsOf(q.Provider, refs[0].ID).All != 0 {
		t.Fatal("cap applied to wrong key or window")
	}
	view.Frame()
	clickCap(t, view, "5 小时")
	editor = capTestView(h.sheet)
	clickCap(t, editor, "分流方式 不限制")
	save()
	caps = provider.AccountCapsOf(q.Provider, target.Ref)
	if caps.Window("5 hours") != 100 || caps.Amounts["5 hours"] != 0 {
		t.Fatal("override did not replace amount")
	}
	view.Frame()
	clickCap(t, view, "5 小时")
	editor = capTestView(h.sheet)
	clickCap(t, editor, "分流方式 跟随账号")
	save()
	if provider.AccountCapsOf(q.Provider, target.Ref).Window("5 hours") != 0 {
		t.Fatal("could not restore inheritance")
	}
	view.Frame()
	clickCap(t, view, "账号默认上限")
	editor = capTestView(h.sheet)
	clickCap(t, editor, "80%")
	if err := provider.SetAccountCapModels(q.Provider, target.Ref, []string{"limited"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("model scope change went unnoticed", err)
	}
	d.openCaps(q, target)
	panel = h.sheet
	view = capTestView(panel)
	if !view.HasText("limited") {
		t.Fatal("missing model scope", view.Texts())
	}
	clickCap(t, view, "分流模型")
	scope := capTestView(h.sheet)
	r, ok = scope.Find("模型 ID（每行一个）")
	if !ok {
		t.Fatal("missing model id input")
	}
	scope.ClickAt(r.X+14, r.Y+r.H+26)
	scope.Key(ui.Cmd, ui.KeyA)
	scope.Type("next")
	scope.Frame()
	save()
	if got := provider.AccountCapsOf(q.Provider, target.Ref); got.All != 70 || len(got.Models) != 1 || got.Models[0] != "next" {
		t.Fatal("model scope not applied", got)
	}
	view.Frame()
	clickCap(t, view, "账号默认上限")
	editor = capTestView(h.sheet)
	clickCap(t, editor, "80%")
	if err := provider.SetAccountCap(q.Provider, target.Ref, 83.7); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || provider.AccountCapOf(q.Provider, target.Ref) != 83.7 {
		t.Fatal("stale form overwrote another change", err)
	}
}
