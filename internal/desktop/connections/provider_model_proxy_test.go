package connections

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestProviderModelProxy(t *testing.T) {
	const model = "vendor/demo"
	read := modelFixture(t, "http://127.0.0.1:1", []string{model, "sibling"}, nil)
	widgets.LoadDesign()
	p := read()
	live, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	const private = "http://user:private-password@parent.invalid:8080"
	live.Proxy = private
	live.AccountProxies = map[string]string{provider.KeyID(live.Key): "direct"}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	ref := p.ID + "/" + model
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies = []settings.NamedProxy{
			{ID: "first", Name: "First", URL: "http://first.invalid:8080"},
			{ID: "second", Name: "Second", URL: "http://second.invalid:8080", Pass: "private-member"},
			{ID: "pool", Name: "Pool", Members: []string{"first", "second"}},
		}
		s.ModelProxies = map[string]string{ref: "@pool", p.ID + "/sibling": "direct"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	open := func() *ui.Tester {
		t.Helper()
		p = read()
		m := p.modelsIn(model, "")[0]
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().PaddingX(16).PaddingTop(300).Children(func() {
				d.providerModelRow(c, p, m, 528)
			})
		}, 560, 540)
		clickModelControl(t, tt, "模型操作 "+model)
		clickModelControl(t, tt, "模型代理")
		form := modelSheetTester(h.sheet)
		if form.HasText("private-") || form.HasText(".invalid") || strings.Contains(m.Note, ".invalid") {
			t.Fatal("proxy address or credential in a form or catalog label")
		}
		return form
	}
	check := func(preference, effective string) {
		t.Helper()
		current, err := provider.Find(p.ID)
		if err != nil || provider.ModelProxy(p.ID, model) != preference || current.ProxyChoiceFor(model) != effective ||
			current.Proxy != private || current.ProxyChoice() != "direct" || provider.ModelProxy(p.ID, "sibling") != "direct" {
			t.Fatal("wrong model route or a sibling, key or provider route changed")
		}
	}
	check("@pool", "@pool")
	form := open()
	if !strings.Contains(p.modelsIn(model, "")[0].Note, "模型代理") {
		t.Error("missing override in the model list")
	}
	clickModelControl(t, form, "Pool")
	clickModelControl(t, form, "选择连接方式 global")
	applyModelSheet(t, h.sheet)
	check("global", "")
	form = open()
	clickModelControl(t, form, "跟随全局设置")
	clickModelControl(t, form, "选择连接方式 custom")
	for _, value := range []string{"http://user:private-bad@host.invalid:70000", "off", "settings", "global"} {
		changeModelField(t, form, "代理地址", value)
		if _, err := h.sheet.Apply(t.Context()); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("invalid or reserved address accepted or disclosed")
		}
	}
	const custom = "socks5h://local:private-override@node.invalid:1080"
	changeModelField(t, form, "代理地址", custom)
	applyModelSheet(t, h.sheet)
	check(custom, custom)
	form = open()
	clickModelControl(t, form, "更换代理地址")
	changeModelField(t, form, "代理地址", "localhost:8080")
	clickModelControl(t, form, "撤销代理更改")
	applyModelSheet(t, h.sheet)
	check(custom, custom)
	choosePool := func() {
		t.Helper()
		form := open()
		clickModelControl(t, form, "自定义地址")
		// The seventh entry is just below the six visible choices.
		form.Key(0, ui.KeyEnd)
		clickModelControl(t, form, "选择连接方式 @pool")
	}
	choosePool()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies[1].Pass = "changed"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("a changed failover member was accepted", err)
	}
	check(custom, custom)
	choosePool()
	applyModelSheet(t, h.sheet)
	check("@pool", "@pool")
	form = open()
	clickModelControl(t, form, "Pool")
	// Reopening starts at the active group, with the first row off screen.
	form.Key(0, ui.KeyHome)
	clickModelControl(t, form, "跟随供应商")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled edit committed", err)
	}
	applyModelSheet(t, h.sheet)
	check("", "direct")
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("old form accepted after the route changed", err)
	}
	form = open()
	clickModelControl(t, form, "跟随供应商")
	clickModelControl(t, form, "选择连接方式 direct")
	applyModelSheet(t, h.sheet)
	check("direct", "direct")
	form = open()
	clickModelControl(t, form, "直连")
	clickModelControl(t, form, "跟随供应商")
	delete(live.AccountProxies, provider.KeyID(live.Key))
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || provider.ModelProxy(p.ID, model) != "direct" {
		t.Fatal("old form restored an unreviewed inherited route", err)
	}
}

func TestProxyModelReferenceRemoval(t *testing.T) {
	rows := proxyFixture(t)
	widgets.LoadDesign()
	const ref = "gone/vendor/demo"
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelProxies = map[string]string{ref: "@east", "other/test": "@west"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	open := func() *core.Sheet {
		t.Helper()
		d.ManageProxies()
		clickModelControl(t, modelSheetTester(h.sheet), "模型引用 East")
		form := modelSheetTester(h.sheet)
		if form.HasText("other/test") || form.HasText(".invalid") || form.HasText("private-") {
			t.Fatal("unrelated model or proxy credentials exposed")
		}
		clickModelControl(t, form, "解除 "+ref)
		return h.sheet
	}
	stale := open()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelProxies[ref] = "direct"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || settings.Ref().ModelProxies[ref] != "direct" {
		t.Fatal("old reference list erased a newer route", err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelProxies[ref] = "@east"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	applyModelSheet(t, open())
	if s := settings.Ref(); len(s.ModelProxies) != 1 || s.ModelProxies["other/test"] != "@west" {
		t.Fatal("reset did not target the selected model alone")
	}
	if err := editProxyDraft(rows[0]).save(t.Context(), rows, true); err != nil {
		t.Fatal("unused proxy is still pinned", err)
	}
}
