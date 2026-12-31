package connections

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func checkFormDirty(t *testing.T, s *core.Sheet, want bool) {
	t.Helper()
	if s.Dirty == nil || s.Dirty() != want {
		t.Fatalf("%s: expected Dirty() = %t", s.Title, want)
	}
}

func TestProviderEditorDirtyPresets(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	first, second := provider.Preset("ollama"), provider.Preset(provider.OMLXPreset)
	s := d.providerSheet([]provider.PresetDef{*first, *second})
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { s.Body(c) })
	}, 528, 850)
	click := func(label string) { editorClick(t, tt, label) }
	choose := func(id string) {
		click("供应商预设")
		click("选择供应商预设 " + id)
	}
	dirty := func(want bool) {
		t.Helper()
		checkFormDirty(t, s, want)
		if tt.HasText("synthetic-") {
			t.Fatal("an input disclosed its key")
		}
	}
	dirty(false)
	choose(first.ID)
	choose(second.ID)
	click("自定义供应商")
	click("快捷填写")
	click("内置图标")
	changeModelField(t, tt, "搜索内置图标", "openai")
	click("内置图标")
	dirty(false)
	changeModelField(t, tt, "快捷填写内容", "synthetic-example")
	click("快捷填写")
	dirty(true)
	choose(first.ID)
	dirty(true)
	click("自定义供应商")
	click("快捷填写")
	changeModelField(t, tt, "快捷填写内容", "")
	dirty(false)

	changeModelField(t, tt, "供应商 ID", first.ID)
	changeModelField(t, tt, "输入 API Key", "synthetic-custom")
	choose(first.ID)
	changeModelField(t, tt, "显示名称", "Edited")
	changeModelField(t, tt, "输入服务器地址", "127.0.0.1:4381")
	click("输入 API Key")
	tt.Type("synthetic-first")
	click("请求与认证")
	click("添加额外请求头")
	changeModelField(t, tt, "额外请求头 1 名称", "X-Draft")
	changeModelField(t, tt, "额外请求头 1 值", "synthetic-header")
	click("基础设置")
	choose(second.ID)
	if tt.HasText("Edited") {
		t.Fatal("preset inherited another draft's name")
	}
	changeModelField(t, tt, "输入 API Key", "synthetic-second")
	choose(first.ID)
	dirty(true)
	id, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := savedProviderOptions(t, id)
	if p.Preset != first.ID || p.Name != "Edited" || p.Chat != "http://127.0.0.1:4381/v1" ||
		p.Key != "synthetic-first" || len(p.Keys) != 0 || p.Headers["X-Draft"] != "synthetic-header" {
		t.Fatal("saving crossed preset boundaries or lost a draft field")
	}
	s.Dismiss()
	checkFormDirty(t, s, false)
}

func TestProviderEditorDirtyChangesAndUndo(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := provider.Provider{
		ID: "dirty-editor", Name: "Example", Chat: "http://127.0.0.1:4380/v1", Key: "synthetic-saved",
		Headers: map[string]string{"X-Token": "synthetic-header"}, PassHeaders: []string{"X-A", "X-B"},
		Addresses: []string{"https://other.test/v1"}, NoBalanceProbe: true,
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.OpenProviderField(p.ID, "request", "额外请求头")
	s := h.sheet
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { s.Body(c) })
	}, 528, 860)
	click := func(label string) { editorClick(t, tt, label) }
	dirty := func(want bool) {
		t.Helper()
		checkFormDirty(t, s, want)
	}
	click("添加额外请求体")
	click("更换额外请求头 1")
	changeModelField(t, tt, "输入透传请求头", "X-A,X-B")
	dirty(false)
	changeModelField(t, tt, "额外请求头 1 值", "synthetic-new")
	dirty(true)
	click("撤销额外请求头 1")
	dirty(false)
	click("移除额外请求头 1")
	dirty(true)
	click("撤销额外请求头 1")
	click("更多地址")
	click("添加备用地址")
	dirty(false)
	click("移除备用地址 1")
	dirty(true)
	click("撤销备用地址 1")
	click("代理与兼容")
	click("基础设置")
	click("提取图标")
	dirty(false)
	changeModelField(t, tt, "网站或图片地址", "icons.test")
	click("内置图标")
	dirty(true)
	click("提取图标")
	click("更多地址")
	dirty(true)
	click("基础设置")
	changeModelField(t, tt, "网站或图片地址", "")
	dirty(false)
	changeModelField(t, tt, "显示名称", "")
	dirty(true)
	changeModelField(t, tt, "显示名称", "  Example ")
	changeModelField(t, tt, "OpenAI Chat", "  http://127.0.0.1:4380/v1  ")
	dirty(false)
	click("不脱敏发送")
	dirty(true)
	click("不脱敏发送")
	dirty(false)
}

func TestProviderEditorDirtySpecialFields(t *testing.T) {
	testenv.IsolateAccounts(t)
	v := newProviderEditor(&provider.Provider{Account: &provider.Account{}, Name: "Account", Icon: "openai"})
	if v.dirty() {
		t.Fatal("untouched subscription was dirty")
	}
	v.name = "Alias"
	if !v.dirty() {
		t.Fatal("missed subscription alias")
	}
	v.name, v.options.proxyMode = "", "direct"
	if !v.dirty() {
		t.Fatal("missed subscription network change")
	}
	p, _ := provider.FromPreset("bailian-decision")
	p.Decide = strings.ReplaceAll(p.Decide, provider.WorkspaceID, "workspace-a")
	v = newProviderEditor(&p)
	if v.workspace == "" || v.dirty() {
		t.Fatal("restoring a workspace looked like an edit")
	}
	v.workspace = ""
	if !v.dirty() {
		t.Fatal("missed clearing the workspace")
	}
	p, _ = provider.FromPreset("ollama")
	v = newProviderEditor(&p)
	initial := v.server
	v.server = strings.TrimPrefix(initial, "http://")
	if v.dirty() {
		t.Fatal("an implicit default scheme changed the local server")
	}
	v.server = "127.0.0.1:4383"
	if v.moveServer() != nil || !v.dirty() {
		t.Fatal("missed a server move")
	}
	v.server = initial
	if v.moveServer() != nil || v.dirty() {
		t.Fatal("server restore still dirty")
	}
	v = newProviderEditor(&provider.Provider{Chat: "vendor://private"})
	v.field("chat").replace = true
	if !v.dirty() {
		t.Fatal("missed private address removal")
	}
	v.field("chat").replace = false
	v.icon.replace(providerIconChoice{data: []byte("draft")})
	if !v.dirty() {
		t.Fatal("missed an uploaded picture")
	}
	v.icon.undo()
	if v.dirty() {
		t.Fatal("undoing the picture did not restore a clean form")
	}
}
