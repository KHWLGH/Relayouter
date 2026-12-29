package connections

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestKeySettingsLayout(t *testing.T) {
	read := keySettingsFixture(t)
	p := read()
	target := fixtureKeyTarget(p, 1)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), Section: "03-Providers"}}
	d.Providers.Data = &ProviderCatalog{Sources: map[string]ProviderInfo{p.ID: target.info}}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1120, 760, 2}} {
		for _, dark := range []bool{false, true} {
			widgets.Theme(dark)
			h.sheet = nil
			d.ContentWidth = float32(size.w)
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				if h.sheet == nil {
					ui.Column(c).FillHeight().Width(d.credentialWidth()).Children(func() {
						for i, k := range target.info.Keys {
							d.upstreamRow(c.Key(k.ID), target.info, k, i)
						}
					})
					return
				}
				s := h.sheet
				ui.Column(c.Key(s.Title)).Width(510).FillHeight().Background(widgets.Paper).PaddingX(26).Font(widgets.Tokens.Font.En).Children(func() {
					widgets.Row(c, 66).Children(func() { widgets.Label(c, s.Title, 24, widgets.Ink).FontWeight(700) })
					widgets.Rule(c)
					widgets.ScrollPage(c, "form", func() {
						ui.Box(c).Height(20)
						s.Body(c)
					})
					widgets.Rule(c)
					widgets.Row(c, 66).Gap(12).Justify(ui.End).Children(func() {
						widgets.Button(c, "取消", false, func() {
							if s.Dismiss != nil {
								s.Dismiss()
							}
							h.sheet = nil
						})
						widgets.Button(c, widgets.Fallback(s.Submit, "保存"), true, func() {})
					})
				})
			}, size.w, size.h)
			tt.SetDark(dark)
			tt.SetScale(size.scale)
			click := func(label string) {
				t.Helper()
				editorClick(t, tt, label)
			}
			privateField := func(label string) {
				t.Helper()
				field, ok := tt.AccessByRole(ui.RoleTextField, label)
				if !ok || !field.Password || field.Value != "" {
					t.Fatalf("%s exposed its value to accessibility", label)
				}
			}
			check := func(labels ...string) {
				t.Helper()
				tt.Frame()
				for _, label := range labels {
					r, ok := tt.Find(label)
					if !ok || r.X < 25 || r.X+r.W > 485 || r.Y < 66 || r.Y+r.H > float32(size.h)-66 || r.W < 20 {
						t.Fatalf("%dx%d scale %v dark=%t: clipped %s %v", size.w, size.h, size.scale, dark, label, r)
					}
				}
				for _, hidden := range []string{"private-id", "private-secret", "parent-id", "parent-secret", "password", "synthetic-", "proxy.invalid", "entered-value"} {
					if tt.HasText(hidden) {
						t.Fatal("credentials were visible in the editor")
					}
				}
				if tt.Image().Bounds().Empty() {
					t.Fatal("empty headless frame")
				}
			}
			open := "编辑密钥 " + target.ref
			click(open)
			check("套餐与地区", "密钥代理", "访问密钥", "Agent Plan", "已单独设置", "路由权重")
			click("套餐与地区")
			check("Agent Plan")
			click("Agent Plan")
			click("选择此密钥使用的套餐或地区 api")
			check("Pay as you go")
			click("取消")
			click(open)
			click("密钥代理")
			check("更换代理地址")
			click("更换代理地址")
			click("代理地址")
			tt.Type("http://u:entered-value@proxy.invalid:8444")
			check("撤销代理更改", "代理地址")
			privateField("代理地址")
			click("撤销代理更改")
			if tt.HasText("http://主机") {
				t.Fatal("undo retained the editable custom proxy")
			}
			click("取消")
			click(open)
			click("访问密钥")
			click("独立访问密钥 更换")
			click("输入访问密钥 ID")
			tt.Type("entered-value")
			click("输入Secret Access Key")
			tt.Type("entered-value")
			check("输入访问密钥 ID", "输入Secret Access Key")
			privateField("输入访问密钥 ID")
			privateField("输入Secret Access Key")
			click("独立访问密钥 移除")
			check("独立访问密钥 保留")
			click("取消")
		}
	}
	if got := read(); got.AccountProxies[target.ref] != p.AccountProxies[target.ref] || got.KeyAccessKeys[target.ref] != p.KeyAccessKeys[target.ref] || got.Keys[0].Plan != "agent" {
		t.Fatal("canceling a subform persisted changes")
	}
}

func TestKeySettingsFormActions(t *testing.T) {
	read := keySettingsFixture(t)
	widgets.LoadDesign()
	p := read()
	first := fixtureKeyTarget(p, 0)
	client := keySettingsClient(t, first)
	access := first.accessSetting(true, client).sheet
	tt := modelSheetTester(access)
	changeModelField(t, tt, "输入访问密钥 ID", "entered-id")
	changeModelField(t, tt, "输入Secret Access Key", "entered-secret")
	if _, err := access.Apply(t.Context()); err != nil || read().KeyAccessKeys[first.ref].Secret != "entered-secret" {
		t.Fatal("access form did not persist the new value")
	}
	access.Dismiss()
	tt.Frame()
	if tt.HasText("entered-id") || tt.HasText("entered-secret") {
		t.Fatal("dismissed form retained credentials")
	}
	p = read()
	first = fixtureKeyTarget(p, 0)
	plan := first.planSetting(keyPlanChoices(p, first.key.Plan), client).sheet
	tt = modelSheetTester(plan)
	editorClick(t, tt, "跟随供应商 · Coding Plan")
	editorClick(t, tt, "选择此密钥使用的套餐或地区 agent")
	if _, err := plan.Apply(t.Context()); err != nil || read().KeyPlan != "agent" {
		t.Fatal("plan form did not persist the new value")
	}
	p = read()
	first = fixtureKeyTarget(p, 0)
	proxy := first.proxySetting(p, first.keyName()).sheet
	tt = modelSheetTester(proxy)
	editorClick(t, tt, "直连")
	editorClick(t, tt, "选择连接方式 custom")
	changeModelField(t, tt, "代理地址", "127.0.0.1:8111")
	if _, err := proxy.Apply(t.Context()); err != nil || read().ProxyChoice() != "127.0.0.1:8111" {
		t.Fatal("proxy form did not persist the new value")
	}
}
