package connections

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func (d *Manager) providerSheet(presets []provider.PresetDef) *core.Sheet {
	return d.newProviderSheet(presets, "")
}

func savedProviderOptions(t *testing.T, id string) *provider.Provider {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil || p.ID != id {
		t.Fatal("isolated provider missing")
	}
	return p
}

func editorClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("could not click %s: %v", label, err)
	}
	tt.Frame()
}

func TestProviderOptionsSheetRoundTrip(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	host := &providerEditorHost{t: t}
	d := Manager{Host: host, Runtime: &core.Runtime{Ctx: t.Context()}}
	host.sheet = d.providerSheet(nil)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { host.sheet.Body(c) })
	}, 508, 740)
	click := func(label string) { editorClick(t, tt, label) }
	enter := func(label, text string) {
		click(label)
		if !tt.Focused(label) {
			t.Fatalf("focus did not reach %s", label)
		}
		tt.Type(text)
		tt.Frame()
	}
	const key, token, password = "synthetic-inference", "synthetic-header", "synthetic-proxy"
	const proxy = "socks5://local:" + password + "@127.0.0.1:4103"
	const base = "http://127.0.0.1:4102"
	defaults := settings.Load()
	if !tt.HasText("默认请求脱敏") || tt.HasText("路由组可覆盖") {
		t.Fatal("new provider did not start with the default masking policy")
	}
	click("不脱敏发送")
	click("快捷填写")
	enter("快捷填写内容", "curl.exe "+base+"/v1/responses -H 'Authorization: Bearer "+key+"'")
	click("填入表单")
	if !tt.HasText("OpenAI Responses") || tt.HasText(key) || host.sheet.Issue != "" {
		t.Fatal("quick fill failed to select the protocol or exposed a key")
	}
	click("更多地址")
	click("从主地址补齐")
	click("图片与视频格式 火山方舟")
	click("请求与认证")
	click("Anthropic 认证头 x-api-key")
	click("添加额外请求头")
	enter("额外请求头 1 名称", "X-Auth-Token")
	enter("额外请求头 1 值", token)
	click("添加额外请求体")
	enter("额外请求体 1 名称", "!temperature")
	enter("额外请求体 1 值", "0.25")
	enter("输入透传请求头", "X-Tenant")
	enter("输入透传响应头", "X-Trace")
	if tt.HasText(token) {
		t.Fatal("header value leaked")
	}
	click("代理与兼容")
	click("跟随全局设置")
	click("选择上游代理 custom")
	enter("代理地址", proxy)
	if tt.HasText(password) {
		t.Fatal("proxy password leaked")
	}
	click("上游传输 仅流式")
	click("Responses WebSocket 自动")
	click("发送客户端的 User-Agent")
	click("强制使用 HTTP/1.1")
	click("使用 Responses 原生上下文压缩")
	id, err := host.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal("submit failed")
	}
	p := savedProviderOptions(t, id)
	if !p.Unredacted || !p.SkipsRedaction() {
		t.Fatal("the new provider lost its explicit unmasked setting")
	}
	if cfg := settings.Load(); cfg.MaskingOff != defaults.MaskingOff || cfg.Redact != defaults.Redact {
		t.Fatal("provider setting changed the gateway masking policy")
	}
	if p.Key != key || p.BaseAPI != "responses" || p.Responses != base+"/v1" || p.Chat != p.Responses ||
		p.Anthropic != base || p.Gemini != base+"/v1beta" || p.AuthHeader != provider.AuthXAPIKey {
		t.Fatal("protocol or inference key did not round trip")
	}
	if p.Headers["X-Auth-Token"] != token || string(p.ExtraBody["!temperature"]) != "0.25" ||
		!slices.Equal(p.PassHeaders, []string{"X-Tenant"}) || !slices.Equal(p.ReplyHeaders, []string{"X-Trace"}) {
		t.Fatalf("custom request fields: header=%t body=%t pass=%t reply=%t", p.Headers["X-Auth-Token"] == token,
			string(p.ExtraBody["!temperature"]) == "0.25", slices.Equal(p.PassHeaders, []string{"X-Tenant"}), slices.Equal(p.ReplyHeaders, []string{"X-Trace"}))
	}
	if p.Proxy != proxy || p.Socket != provider.SocketAuto || p.MediaAPI != provider.MediaArk ||
		!p.NativeCompaction || !p.HTTP1 || !p.MagpieUserAgent || !p.StreamOnly || p.StreamOff {
		t.Fatalf("network or compatibility mismatch: proxy=%t socket=%t media=%t compact=%t http1=%t ua=%t streamonly=%t off=%t",
			p.Proxy == proxy, p.Socket == provider.SocketAuto, p.MediaAPI == provider.MediaArk, p.NativeCompaction, p.HTTP1, p.MagpieUserAgent, p.StreamOnly, p.StreamOff)
	}
	d.editAddresses(id)
	tt.Frame()
	click("基础设置")
	if !tt.HasText("路由组可覆盖") || !tt.HasText("本地中转") {
		t.Fatal("reopened provider omitted the scope of unmasked requests")
	}
	if !tt.HasText("OpenAI Responses") || tt.HasText(key) {
		t.Fatal("reopened editor lost its primary protocol or leaked the key")
	}
	click("请求与认证")
	click("更换额外请求头 1")
	enter("额外请求头 1 值", "synthetic-replacement")
	click("撤销额外请求头 1")
	click("移除额外请求体 1")
	click("撤销额外请求体 1")
	if tt.HasText(token) || tt.HasText("0.25") || tt.HasText("synthetic-replacement") {
		t.Fatal("saved request values were displayed")
	}
	click("代理与兼容")
	click("更换代理地址")
	enter("代理地址", "http://127.0.0.1:4104")
	click("撤销代理更改")
	if tt.HasText(password) {
		t.Fatal("a proxy credential reached the reopened sheet")
	}
	click("上游传输 仅非流式")
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal("edit failed")
	}
	p = savedProviderOptions(t, id)
	if p.Proxy != proxy || p.Headers["X-Auth-Token"] != token || string(p.ExtraBody["!temperature"]) != "0.25" ||
		p.StreamOnly || !p.StreamOff || p.Socket != provider.SocketAuto || p.Key != key || !p.Unredacted {
		t.Fatal("undo or mutually exclusive streaming choices lost settings")
	}
	d.editAddresses(id)
	tt.Frame()
	click("开关 不脱敏发送")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := host.sheet.Apply(ctx); !errors.Is(err, context.Canceled) || !savedProviderOptions(t, id).SkipsRedaction() {
		t.Fatal("canceling the edit changed provider masking")
	}
	if _, err := host.sheet.Apply(t.Context()); err != nil || savedProviderOptions(t, id).Unredacted {
		t.Fatal("could not restore the provider's default masking policy")
	}
}

func TestProviderOptionsUnredactedSpecial(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	for _, tc := range []struct {
		p    provider.Provider
		note string
	}{
		{provider.Provider{Account: &provider.Account{}, DisplayName: "Alias"}, "订阅服务商"},
		{provider.Provider{Preset: provider.RemoteMagpiePreset, Name: "Remote", Chat: "http://127.0.0.1:4115/v1"}, "远程 Magpie"},
	} {
		tc.p.Unredacted = true
		v := newProviderEditor(&tc.p)
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { v.maskingField(c) })
		}, 508, 260)
		if !tt.HasText(tc.note) {
			t.Fatal("missing destination-specific notice")
		}
		editorClick(t, tt, "不脱敏发送")
		out := tc.p
		if err := v.apply(&out); err != nil || out.Unredacted || out.DisplayName != tc.p.DisplayName || !tc.p.SkipsRedaction() {
			t.Fatal("masking edit changed the original provider or lost its display name")
		}
		editorClick(t, tt, "开关 不脱敏发送")
		if err := v.apply(&out); err != nil || !out.SkipsRedaction() {
			t.Fatal("restoring unmasked delivery failed")
		}
	}
}

func TestProviderOptionsProtectedDraft(t *testing.T) {
	testenv.IsolateAccounts(t)
	const secret = "synthetic-private"
	p := provider.Provider{
		ID: "draft", Name: "Sample", Chat: "http://127.0.0.1:4105/v1", Key: "synthetic-key",
		Headers:   map[string]string{"Authorization": secret, "X-Tenant": "keep"},
		ExtraBody: provider.ExtraBody{"custom": json.RawMessage(`{"nested":[1,true]}`)},
		Proxy:     "http://name:" + secret + "@127.0.0.1:4106", NoBalanceProbe: true,
		Models: []string{"model-a"}, KeyProtocol: provider.Chat, Routing: provider.Rotate,
	}
	if provider.Save(p) != nil {
		t.Fatal("fixture failed")
	}
	before := savedProviderOptions(t, p.ID)
	v := newProviderEditor(before)
	o := &v.options
	o.headers[0].replace, o.headers[0].text = true, "synthetic-new"
	o.headers[1].remove = true
	o.body = append(o.body, &providerParam{name: "temperature", providerValue: providerValue{text: "0.7"}})
	o.proxyMode = "direct"
	if before.Headers["Authorization"] != secret || before.Headers["X-Tenant"] != "keep" || len(before.ExtraBody) != 1 {
		t.Fatal("draft changed the original")
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editAddresses(p.ID)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled edit proceeded")
	}
	got := savedProviderOptions(t, p.ID)
	if !sameProviderOptions(got, before) || got.Headers["Authorization"] != secret {
		t.Fatal("staging an edit wrote to the provider")
	}
	if v.save() != nil {
		t.Fatal("saving the replacement failed")
	}
	got = savedProviderOptions(t, p.ID)
	if got.Proxy != "direct" || got.Headers["Authorization"] != "synthetic-new" || len(got.Headers) != 1 {
		t.Fatal("proxy or header replacement failed")
	}
	if string(got.ExtraBody["custom"]) != string(before.ExtraBody["custom"]) || string(got.ExtraBody["temperature"]) != "0.7" {
		t.Fatal("body field was not preserved on replacement")
	}
	if got.KeyProtocol != before.KeyProtocol || !got.NoBalanceProbe || !slices.Equal(got.Models, before.Models) || got.Routing != before.Routing {
		t.Fatal("replacement affected unrelated fields")
	}
	for _, change := range []func(*provider.Provider){
		func(p *provider.Provider) { p.Proxy = "" },
		func(p *provider.Provider) { p.ExtraBody["temperature"] = json.RawMessage("0.5") },
		func(p *provider.Provider) { p.PassHeaders = []string{"X-Tenant"} },
		func(p *provider.Provider) { p.AuthHeader = provider.AuthBearer },
		func(p *provider.Provider) { p.Unredacted = true },
		func(p *provider.Provider) { p.StreamOnly = true },
		func(p *provider.Provider) { p.Headers["Authorization"] = secret },
	} {
		v := newProviderEditor(savedProviderOptions(t, p.ID))
		live := savedProviderOptions(t, p.ID)
		change(live)
		if provider.Save(*live) != nil || !errors.Is(v.save(), core.ErrChanged) {
			t.Fatal("an overlapping edit was not rejected")
		}
	}
}

func TestProviderOptionsValidation(t *testing.T) {
	testenv.IsolateAccounts(t)
	const secret = "synthetic-private"
	p := provider.Provider{ID: "safe", Name: "Sample", Chat: "http://127.0.0.1:4105/v1", Headers: map[string]string{"X-One": secret}}
	param := func(name, value string) *providerParam {
		return &providerParam{name: name, providerValue: providerValue{text: value}}
	}
	for _, mutate := range []func(*providerOptions){
		func(o *providerOptions) { o.headers = append(o.headers, param("x-ONE", secret)) },
		func(o *providerOptions) { o.headers = append(o.headers, param("invalid name", secret)) },
		func(o *providerOptions) { o.headers = append(o.headers, param("X-Test", secret+"\r\nX-Extra: 1")) },
		func(o *providerOptions) { o.headers[0].replace = true },
		func(o *providerOptions) { o.body = []*providerParam{param("!model", "true")} },
		func(o *providerOptions) { o.body = []*providerParam{param("x", secret)} },
		func(o *providerOptions) { o.body = []*providerParam{param("x", "1"), param("!x", "2")} },
		func(o *providerOptions) { o.pass = "Authorization" },
		func(o *providerOptions) { o.reply = "Set-Cookie" },
		func(o *providerOptions) { o.proxyMode, o.proxy.text = "custom", "ftp://"+secret+"@host.test" },
		func(o *providerOptions) { o.proxyMode = "@missing" },
		func(o *providerOptions) { o.compact = true },
		func(o *providerOptions) { o.streamOff, o.streamOnly = true, true },
	} {
		v := newProviderEditor(&p)
		v.unredacted = true
		mutate(&v.options)
		out := p
		if err := v.apply(&out); err == nil || strings.Contains(err.Error(), secret) || out.Headers["X-One"] != secret || out.Unredacted {
			t.Fatal("unsafe option accepted, partially applied or disclosed")
		}
	}
	if strings.Contains(providerSaveError(errors.New("invalid credentials file "+secret)).Error(), secret) {
		t.Fatal("raw validation error exposed a credential")
	}
}
