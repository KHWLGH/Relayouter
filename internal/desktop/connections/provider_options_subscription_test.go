package connections

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderOptionsSubscription(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	const proxy = "http://user:synthetic-pass@127.0.0.1:4360"
	p := provider.Provider{
		ID: "codex", Name: "ChatGPT", Account: &provider.Account{Agent: "codex", User: "synthetic-user"},
		Responses: "http://127.0.0.1:4361/v1", Proxy: proxy, Socket: provider.SocketOff,
		AccountProxies: map[string]string{"synthetic-user": "direct"},
		Headers:        map[string]string{"X-Token": "synthetic-header"}, Icon: "openai", Unredacted: true,
	}
	v := newProviderEditor(&p)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { v.subscriptionFields(c) })
	}, 508, 600)
	click := func(label string) { editorClick(t, tt, label) }
	if tt.HasText("synthetic-") || tt.HasText("请求与认证") || tt.HasText("上游传输") || tt.HasText("更换图片") {
		t.Fatal("subscription editor showed protected data or key-only controls")
	}
	click("显示名称")
	tt.Type("Alias")
	click("更换代理地址")
	click("代理地址")
	tt.Type("socks5://test:synthetic-new@127.0.0.1:4362")
	tt.Frame()
	if tt.HasText("synthetic-") {
		t.Fatal("subscription proxy replacement was visible")
	}
	click("撤销代理更改")
	click("Responses WebSocket 自动")
	click("使用 Responses 原生上下文压缩")
	out := p
	out.AccountProxies = map[string]string{"synthetic-user": "http://127.0.0.1:4363"}
	if !sameSubscriptionOptions(&p, &out) || v.apply(&out) != nil || out.Proxy != proxy || out.Socket != provider.SocketAuto ||
		!out.NativeCompaction || out.DisplayName != "Alias" || out.AccountProxies["synthetic-user"] != "http://127.0.0.1:4363" || !out.Unredacted ||
		out.Headers["X-Token"] != p.Headers["X-Token"] || out.Icon != p.Icon || p.NativeCompaction {
		t.Fatal("provider-level changes overwrote another account or unrelated options")
	}
	click("自定义地址")
	click("选择上游代理 direct")
	if v.apply(&out) != nil || out.Proxy != "direct" {
		t.Fatal("subscription did not accept direct mode")
	}
	for _, change := range []func(*provider.Provider){
		func(q *provider.Provider) { q.Proxy = "direct" },
		func(q *provider.Provider) { q.Socket = provider.SocketOn },
		func(q *provider.Provider) { q.NativeCompaction = true },
	} {
		live := p
		change(&live)
		if sameSubscriptionOptions(&live, &p) {
			t.Fatal("concurrent subscription change was missed")
		}
	}
	for _, agent := range []string{"copilot", "claude"} {
		q := p
		q.ID, q.Account = agent, &provider.Account{Agent: agent}
		v = newProviderEditor(&q)
		tt.Frame()
		if tt.HasText("Responses WebSocket") || tt.HasText("原生上下文压缩") != (agent == "copilot") {
			t.Fatal("subscription options did not follow Magpie capabilities")
		}
		v.options.socket, v.options.compact = provider.SocketOn, true
		if v.apply(&q) != nil || q.Socket != provider.SocketOff || q.NativeCompaction != (agent == "copilot") {
			t.Fatal("unsupported subscription options were applied")
		}
	}
}

func TestProviderOptionsSubscriptionProxyValidation(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{Name: "Example", Account: &provider.Account{Agent: "fixture"}, Proxy: "direct"}
	v := newProviderEditor(&p)
	v.name = "unsaved"
	v.options.proxyMode = "custom"
	for _, raw := range []string{"ftp://synthetic-pass@127.0.0.1", "127.0.0.1:65536", "http://127.0.0.1:4364?key=synthetic"} {
		v.options.proxy.text = raw
		if err := v.apply(&p); err == nil || strings.Contains(err.Error(), "synthetic") || p.Proxy != "direct" || p.DisplayName != "" {
			t.Fatal("invalid proxy disclosed the input or partly changed the subscription")
		}
	}
	cfg := settings.Load()
	cfg.Proxies = []settings.NamedProxy{{ID: "local", Name: "Example", URL: "http://127.0.0.1:4364"}}
	if settings.Save(cfg) != nil {
		t.Fatal("isolated proxy save failed")
	}
	v = newProviderEditor(&p)
	v.options.proxyMode = settings.ProxyRef("local")
	cfg.Proxies[0].URL = "http://127.0.0.1:4365"
	if settings.Save(cfg) != nil || !errors.Is(v.apply(&p), core.ErrChanged) || p.Proxy != "direct" {
		t.Fatal("stale proxy choice was applied")
	}
}
