//go:build windows && smoke

package backend_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

type testRelay struct {
	address string
	hits    atomic.Int32
	limited atomic.Int32
}

// Report which credential actually arrived at the upstream. Count even
// malformed requests, so a locally rejected call cannot reach it unnoticed.
func automationRelay(t *testing.T, addr string) *testRelay {
	t.Helper()
	relay := &testRelay{address: addr}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		relay.hits.Add(1)
		var input struct{ Model string }
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&input) != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		key := map[string]string{
			"Bearer sample-key": "primary", "Bearer sample-secondary": "work",
			"Bearer sample-limited": "limited", "Bearer sample-reserve": "backup",
		}[r.Header.Get("Authorization")]
		switch {
		case key == "limited" && input.Model == "retry":
			relay.limited.Add(1)
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"message":"Rate limit reached for requests","type":"requests","code":"rate_limit_exceeded"}}`)
			return
		case key == "backup" && input.Model == "standby":
		case (key == "primary" || key == "work") && (input.Model == "demo" || input.Model == "other"):
		default:
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"id":"test","object":"chat.completion","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"served %s via %s"},"finish_reason":"stop"}],"usage":{"prompt_tokens":14,"completion_tokens":2,"total_tokens":16}}`, input.Model, input.Model, key)
	}))
	t.Cleanup(upstream.Close)
	if err := provider.Save(provider.Provider{
		ID: "localtest", Name: "Local", Chat: upstream.URL + "/v1", Key: "sample-key", KeyName: "通用",
		Keys: []provider.KeyAccount{{Key: "sample-secondary", Name: "研发"}}, Routing: provider.Ordered,
		Models: []string{"demo", "other"}, NoBalanceProbe: true,
	}); err != nil {
		t.Fatal(err)
	}
	return relay
}

func (r *testRelay) ask(t *testing.T, caller, token, model, want string) {
	t.Helper()
	r.checkRoute(t, caller, token, "localtest/"+model, model, want, 1)
}

func (r *testRelay) checkRoute(t *testing.T, caller, token, requested, model, want string, attempts int) {
	t.Helper()
	body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, requested)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+r.address+"/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	before := r.hits.Load()
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	calls := r.hits.Load() - before
	if want == "" {
		if err != nil || res.StatusCode != http.StatusForbidden || calls != 0 {
			t.Fatalf("blocked %s: HTTP %d, %d upstream calls, %v, %.300s", caller, res.StatusCode, calls, err, data)
		}
	} else if err != nil || res.StatusCode != http.StatusOK || int(calls) != attempts || !bytes.Contains(data, []byte("served "+model+" via "+want)) {
		t.Fatalf("%s expected %s: HTTP %d, %d upstream calls, %v, %.300s", caller, want, res.StatusCode, calls, err, data)
	}
	t.Logf("%s %s: HTTP %d, upstream requests %d, model %q, key %q", caller, requested, res.StatusCode, calls, model, want)
}

func (ui *automation) checkProviderAccess(previews string, relay *testRelay) {
	t := ui.t
	t.Helper()
	ask := func(agent, want string) {
		t.Helper()
		relay.ask(t, agent, gateway.TokenFor(agent), "demo", want)
	}
	save := func(only bool, key string) {
		t.Helper()
		ui.press(ui.find("保存"))
		waitUntil(t, "provider's Agent preferences did not persist", func() bool {
			p, err := provider.Find("localtest")
			return err == nil && p.ServesAgent("codex") && p.ServesAgent("claude") != only && p.AgentAccounts["codex"] == key
		})
		ui.find("可用 Agent")
	}
	ui.search("localtest", "Local")
	ui.press(ui.find("可用 Agent"))
	ui.press(ui.find("使用范围 仅限所选"))
	ui.press(ui.find("切换允许 codex"))
	ui.press(ui.find("分配凭据 codex"))
	work := provider.KeyID("sample-secondary")
	ui.press(ui.find("选择分配凭据 codex " + work))
	ui.hiddenWindows(1)
	for _, node := range ui.nodes() {
		if node.Label == "已保存" || strings.Contains(node.Label, "sample-key") || strings.Contains(node.Label, "sample-secondary") {
			t.Fatal("provider editor exposed a credential or kept the previous form's notice")
		}
	}
	ui.snapshot(previews, "background-provider-agents.png")
	save(true, work)
	ask("codex", "work")
	ask("claude", "")
	ui.checkFallbacks(previews, relay)
	ask("claude", "")
	ui.press(ui.find("可用 Agent"))
	ui.press(ui.find("使用范围 全部 Agent"))
	save(false, work)
	ask("codex", "work")
	ask("claude", "primary")
	ui.press(ui.find("可用 Agent"))
	ui.press(ui.find("分配凭据 codex"))
	ui.press(ui.find("选择分配凭据 codex "))
	save(false, "")
	ask("codex", "primary")
}

// The source currently serves only Codex. Reuse the mock server but give
// every fallback a distinct key and model so the response proves the route.
func (ui *automation) checkFallbacks(previews string, relay *testRelay) {
	t := ui.t
	t.Helper()
	source, err := provider.Find("localtest")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []provider.Provider{
		{ID: "spare", Name: "Reserve", Chat: source.Chat, Key: "sample-reserve", Models: []string{"standby"}, NoBalanceProbe: true},
		{ID: "limited", Name: "Rate Limited", Chat: source.Chat, Key: "sample-limited", Models: []string{"retry"}, NoBalanceProbe: true},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	save := func(order ...string) {
		t.Helper()
		ui.press(ui.find("保存"))
		waitUntil(t, "provider fallback order did not persist", func() bool {
			p, err := provider.Find("localtest")
			return err == nil && slices.Equal(p.Fallback, order) && !p.ServesAgent("claude")
		})
		ui.find("备用模型")
	}
	const first, last = "limited/retry", "spare/standby"
	ui.press(ui.find("备用模型"))
	ui.press(ui.find("添加备用模型"))
	ui.press(ui.find("选择添加备用模型 " + last))
	save(last)
	relay.checkRoute(t, "claude", gateway.TokenFor("claude"), "localtest/demo", "standby", "backup", 1)
	relay.ask(t, "codex", gateway.TokenFor("codex"), "demo", "work")
	ui.press(ui.find("备用模型"))
	ui.press(ui.find("添加备用模型"))
	ui.press(ui.find("选择添加备用模型 " + first))
	ui.press(ui.find("备用模型移到首位 " + first))
	ui.snapshot(previews, "background-fallbacks.png")
	save(first, last)
	relay.checkRoute(t, "claude", gateway.TokenFor("claude"), "localtest/demo", "standby", "backup", 2)
	if relay.limited.Load() != 1 {
		t.Fatal("rate-limited provider was not tried once")
	}
	ui.press(ui.find("备用模型"))
	ui.press(ui.find("移除备用模型 " + first))
	ui.press(ui.find("移除备用模型 " + last))
	save()
	relay.ask(t, "claude", gateway.TokenFor("claude"), "demo", "")
	for _, enable := range []bool{true, false} {
		ui.search("全局备用模型", "全局备用模型")
		var want []string
		if enable {
			ui.press(ui.find("添加备用模型"))
			ui.press(ui.find("选择添加备用模型 " + last))
			want = []string{last}
		} else {
			ui.press(ui.find("移除备用模型 " + last))
		}
		ui.press(ui.find("保存"))
		waitUntil(t, "global fallback order did not persist", func() bool {
			return slices.Equal(settings.Ref().Fallback, want)
		})
		ui.find("备用模型")
		if enable {
			relay.checkRoute(t, "claude", gateway.TokenFor("claude"), "localtest/demo", "standby", "backup", 1)
		}
	}
	for _, id := range []string{"limited", "spare"} {
		if err := provider.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	ui.hiddenWindows(1)
}

func (ui *automation) checkKeyScope(previews string, relay *testRelay) {
	t := ui.t
	t.Helper()
	secret, err := access.Update("add-key", access.Change{Name: "Test client"})
	if err != nil {
		t.Fatal(err)
	}
	save := func(models, accounts []string) {
		t.Helper()
		ui.press(ui.find("保存"))
		waitUntil(t, "gateway key rules did not persist", func() bool {
			keys, err := access.List()
			return err == nil && len(keys) == 1 && slices.Equal(keys[0].Models, models) && slices.Equal(keys[0].Accounts, accounts)
		})
		ui.find("模型范围")
	}
	ui.search("网关密钥", "网关密钥")
	ui.press(ui.find("模型范围"))
	ui.press(ui.find("切换授权模型 localtest/demo"))
	ui.snapshot(previews, "background-key-models.png")
	models := []string{"localtest/demo"}
	save(models, nil)
	relay.ask(t, "key", secret, "demo", "primary")
	relay.ask(t, "key", secret, "other", "")
	const alias = "daily-chat"
	ui.press(ui.find("模型别名"))
	ui.press(ui.find("添加别名"))
	ui.press(ui.find("选择添加别名 localtest/demo"))
	ui.find("模型别名 1")
	ui.input("text", alias)
	ui.snapshot(previews, "background-key-alias.png")
	ui.press(ui.find("保存"))
	waitUntil(t, "key's alias did not replace its target in /v1/models", func() bool {
		ids := listedModels(t, relay.address, secret, "test-client")
		return slices.Contains(ids, alias) && !slices.Contains(ids, "localtest/demo") && !slices.Contains(ids, "localtest/other")
	})
	ui.find("账号范围")
	relay.checkRoute(t, "alias", secret, alias, "demo", "primary", 1)
	work := "localtest/" + provider.KeyID("sample-secondary")
	ui.press(ui.find("账号范围"))
	ui.press(ui.find("授权账号 " + work + " 指定"))
	ui.snapshot(previews, "background-key-accounts.png")
	save(models, []string{work})
	relay.ask(t, "key", secret, "demo", "work")
	relay.ask(t, "key", secret, "other", "")
	relay.checkRoute(t, "alias", secret, alias, "demo", "work", 1)
	ui.press(ui.find("模型范围"))
	ui.press(ui.find("授权范围 禁用模型"))
	save([]string{access.NoModels}, []string{work})
	relay.ask(t, "key", secret, "demo", "")
	relay.checkRoute(t, "alias", secret, alias, "demo", "", 0)
	ui.press(ui.find("模型范围"))
	ui.press(ui.find("授权范围 默认"))
	save(nil, []string{work})
	relay.ask(t, "key", secret, "other", "work")
	ui.press(ui.find("模型别名"))
	ui.press(ui.find("别名目标 1"))
	ui.press(ui.find("选择别名目标 1 localtest/other"))
	ui.press(ui.find("保存"))
	ui.find("模型别名")
	relay.checkRoute(t, "alias", secret, alias, "other", "work", 1)
	ui.press(ui.find("模型别名"))
	ui.press(ui.find("移除别名 1"))
	ui.press(ui.find("保存"))
	waitUntil(t, "key's original model list did not return", func() bool {
		ids := listedModels(t, relay.address, secret, "test-client")
		return !slices.Contains(ids, alias) && slices.Contains(ids, "localtest/demo") && slices.Contains(ids, "localtest/other")
	})
	ui.press(ui.find("账号范围"))
	ui.press(ui.find("授权账号 " + work + " 排除"))
	save(nil, []string{"localtest/!" + provider.KeyID("sample-secondary")})
	relay.ask(t, "key", secret, "demo", "primary")
	ui.hiddenWindows(1)
}
