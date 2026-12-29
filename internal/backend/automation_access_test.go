//go:build windows && smoke

package backend_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// Report which credential actually arrived at the upstream. Count even
// malformed requests, so a locally rejected call cannot reach it unnoticed.
func automationRelay(t *testing.T) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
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
	return &hits
}

func (ui *automation) checkProviderAccess(addr, previews string, hits *atomic.Int32) {
	t := ui.t
	t.Helper()
	ask := func(agent, want string) {
		t.Helper()
		const body = `{"model":"localtest/demo","messages":[{"role":"user","content":"hi"}]}`
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/v1/chat/completions", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+gateway.TokenFor(agent))
		req.Header.Set("Content-Type", "application/json")
		client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
		before := hits.Load()
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		calls := hits.Load() - before
		if want == "" {
			if err != nil || res.StatusCode != http.StatusForbidden || calls != 0 {
				t.Fatalf("blocked %s: HTTP %d, %d upstream calls, %v, %.300s", agent, res.StatusCode, calls, err, data)
			}
		} else if err != nil || res.StatusCode != http.StatusOK || calls != 1 || !bytes.Contains(data, []byte("served demo via "+want)) {
			t.Fatalf("%s expected %s: HTTP %d, %d upstream calls, %v, %.300s", agent, want, res.StatusCode, calls, err, data)
		}
		t.Logf("%s: HTTP %d, upstream requests %d, key %q", agent, res.StatusCode, calls, want)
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
	ui.search("codex", "Codex")
	ui.find("断开接入")
}
