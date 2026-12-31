package connections

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// A widget's caption and its input can share a label. Target the input.
func changeCredentialField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || field.ReadOnly || field.Offscreen {
		t.Fatalf("missing input %s", label)
	}
	r := field.Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type(value)
	tt.Frame()
}

func TestUpstreamKeyDirtyModes(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &credentialHost{}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.addUpstreamKey(ProviderInfo{ID: "demo", Name: "Demo"})
	s := h.sheet
	tt := modelSheetTester(s)
	click := func(label string) { editorClick(t, tt, label) }
	click("添加方式 批量粘贴")
	checkFormDirty(t, s, false)
	changeCredentialField(t, tt, "批量 API Key", "synthetic-one synthetic-two")
	click("添加方式 单把添加")
	checkFormDirty(t, s, true)
	if _, err := s.Apply(t.Context()); err == nil || err.Error() != "请输入密钥" {
		t.Fatal("empty single input tried to submit the hidden batch")
	}
	changeCredentialField(t, tt, "API Key", "synthetic-single")
	click("添加方式 批量粘贴")
	if !tt.HasText("已识别 2 把密钥") || tt.HasText("synthetic-") {
		t.Fatal("lost or disclosed the batch")
	}
	changeCredentialField(t, tt, "批量 API Key", "")
	checkFormDirty(t, s, true)
	click("添加方式 单把添加")
	changeCredentialField(t, tt, "API Key", "")
	checkFormDirty(t, s, false)
	changeCredentialField(t, tt, "名称", "Primary")
	checkFormDirty(t, s, true)
	changeCredentialField(t, tt, "名称", " ")
	checkFormDirty(t, s, false)
	click("跟随供应商")
	click("选择协议 chat")
	checkFormDirty(t, s, true)
	changeCredentialField(t, tt, "API Key", "synthetic-new")
	s.Dismiss()
	checkFormDirty(t, s, false)
}

func TestUpstreamKeyDirtyChildren(t *testing.T) {
	p := keySettingsFixture(t)()
	widgets.LoadDesign()
	target := fixtureKeyTarget(p, 1)
	target.info.KeyBalanceAuth = true
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.ManageKey(target.info, target.key)
	parent := h.sheet
	parent.Opened()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c.Key(h.sheet.Title)).Fill().Children(func() { h.sheet.Body(c) })
	}, 510, 800)
	click := func(label string) { editorClick(t, tt, label) }
	back := func() {
		t.Helper()
		if h.sheet == parent || !h.sheet.Back {
			t.Fatal("missing return path to key details")
		}
		if h.sheet.Dismiss != nil {
			h.sheet.Dismiss()
			checkFormDirty(t, h.sheet, false)
		}
		h.sheet = parent
		tt.Frame()
	}
	changeCredentialField(t, tt, "路由权重", "1.0")
	checkFormDirty(t, parent, false)
	changeCredentialField(t, tt, "名称", "Edited")
	checkFormDirty(t, parent, true)
	click("最后错误")
	if h.sheet != parent || parent.Issue == "" {
		t.Fatal("opening the requests page abandoned the name edit")
	}
	click("替换密钥")
	changeCredentialField(t, tt, "新密钥", p.Keys[0].Key)
	checkFormDirty(t, h.sheet, false)
	changeCredentialField(t, tt, "新密钥", "synthetic-new")
	checkFormDirty(t, h.sheet, true)
	back()
	checkFormDirty(t, parent, true)
	click("消费上限")
	if parent.Opened != nil || !parent.Back {
		t.Fatal("prepared child cannot return to the key details draft")
	}
	back()
	click("独立余额账号")
	checkFormDirty(t, h.sheet, false)
	changeCredentialField(t, tt, "输入余额令牌", "synthetic-balance")
	checkFormDirty(t, h.sheet, true)
	back()
	checkFormDirty(t, parent, true)
	changeCredentialField(t, tt, "名称", target.key.Name)
	checkFormDirty(t, parent, false)
	click("访问密钥")
	click("独立访问密钥 更换")
	checkFormDirty(t, h.sheet, false)
	changeCredentialField(t, tt, "输入Secret Access Key", "synthetic-access")
	click("独立访问密钥 保留")
	checkFormDirty(t, h.sheet, false)
	click("独立访问密钥 更换")
	checkFormDirty(t, h.sheet, true)
	back()
	click("访问密钥")
	checkFormDirty(t, h.sheet, false)
	click("独立访问密钥 移除")
	checkFormDirty(t, h.sheet, true)
	back()
	click("密钥代理")
	click("更换代理地址")
	checkFormDirty(t, h.sheet, false)
	changeCredentialField(t, tt, "代理地址", "127.0.0.1:8432")
	checkFormDirty(t, h.sheet, true)
	back()
	click("套餐与地区")
	click("Agent Plan")
	click("选择此密钥使用的套餐或地区 api")
	checkFormDirty(t, h.sheet, true)
	back()
	checkFormDirty(t, parent, false)
}

func TestKeyInputDirty(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &credentialHost{}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.CreateKey()
	create := h.sheet
	d.gatewayKeyForm(&Caller{})
	rotate := h.sheet
	login := d.pluginKey(signInTarget{}, plugin.Provider{Methods: []plugin.Method{{Type: "api"}}}, 0, nil)
	for _, s := range []*core.Sheet{create, rotate, login} {
		field := "输入已有密钥"
		if s == login {
			field = "API Key"
		}
		tt := modelSheetTester(s)
		checkFormDirty(t, s, false)
		changeCredentialField(t, tt, field, "synthetic-secret")
		checkFormDirty(t, s, true)
		changeCredentialField(t, tt, field, "")
		checkFormDirty(t, s, false)
		changeCredentialField(t, tt, field, "synthetic-removed")
		s.Dismiss()
		checkFormDirty(t, s, false)
	}
}
