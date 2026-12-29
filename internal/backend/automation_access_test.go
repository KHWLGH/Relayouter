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
)

type testRelay struct {
	address string
	hits    atomic.Int32
}

// Report which credential actually arrived at the upstream. Count even
// malformed requests, so a locally rejected call cannot reach it unnoticed.
func automationRelay(t *testing.T, addr string) *testRelay {
	t.Helper()
	relay := &testRelay{address: addr}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		relay.hits.Add(1)
		var input struct{ Model string }
		key := map[string]string{"Bearer sample-key": "primary", "Bearer sample-secondary": "work"}[r.Header.Get("Authorization")]
		if r.URL.Path != "/v1/chat/completions" || key == "" ||
			json.NewDecoder(r.Body).Decode(&input) != nil || (input.Model != "demo" && input.Model != "other") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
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
	body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, "localtest/"+model)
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
	} else if err != nil || res.StatusCode != http.StatusOK || calls != 1 || !bytes.Contains(data, []byte("served "+model+" via "+want)) {
		t.Fatalf("%s expected %s: HTTP %d, %d upstream calls, %v, %.300s", caller, want, res.StatusCode, calls, err, data)
	}
	t.Logf("%s %s: HTTP %d, upstream requests %d, key %q", caller, model, res.StatusCode, calls, want)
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
	work := "localtest/" + provider.KeyID("sample-secondary")
	ui.press(ui.find("账号范围"))
	ui.press(ui.find("授权账号 " + work + " 指定"))
	ui.snapshot(previews, "background-key-accounts.png")
	save(models, []string{work})
	relay.ask(t, "key", secret, "demo", "work")
	relay.ask(t, "key", secret, "other", "")
	ui.press(ui.find("模型范围"))
	ui.press(ui.find("授权范围 禁用模型"))
	save([]string{access.NoModels}, []string{work})
	relay.ask(t, "key", secret, "demo", "")
	ui.press(ui.find("模型范围"))
	ui.press(ui.find("授权范围 默认"))
	save(nil, []string{work})
	relay.ask(t, "key", secret, "other", "work")
	ui.press(ui.find("账号范围"))
	ui.press(ui.find("授权账号 " + work + " 排除"))
	save(nil, []string{"localtest/!" + provider.KeyID("sample-secondary")})
	relay.ask(t, "key", secret, "demo", "primary")
	ui.hiddenWindows(1)
}
