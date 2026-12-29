package connections

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderEditorQuickFill(t *testing.T) {
	testenv.IsolateAccounts(t)
	const base = "http://127.0.0.1:4110"
	const key = "synthetic-auth"
	for _, example := range []struct{ text, api, address string }{
		{"$env:ANTHROPIC_BASE_URL = '" + base + "/v1/messages'\n$env:ANTHROPIC_AUTH_TOKEN = '" + key + "'", "anthropic", base},
		{`{"env":{"OPENAI_BASE_URL":"` + base + `/v1","OPENAI_API_KEY":"` + key + `"}}`, "chat", base + "/v1"},
		{"curl -H 'x-goog-api-key: " + key + "' " + base + "/v1beta/models/demo:generateContent", "gemini", base + "/v1beta"},
		{"curl.exe " + base + "/v1/responses -H \"Authorization: Bearer " + key + "\"", "responses", base + "/v1"},
		{base + "/v1/systemone\n" + key, "decide", base + "/v1"},
	} {
		v := newProviderEditor(&provider.Provider{})
		v.adding, v.key = true, "old-draft"
		if v.fillSetup(example.text) != nil || v.key != key || v.baseAPI != example.api ||
			v.field(example.api).text != example.address || v.fill.undo == nil {
			t.Fatalf("offline fill failed for %s", example.api)
		}
		v.fill.undo()
		if v.key != "old-draft" || v.name != "" || v.baseAPI != "chat" || v.draftURLs() != (endpoints{}) {
			t.Fatal("undo did not restore the initial draft")
		}
	}
	v := newProviderEditor(&provider.Provider{})
	v.adding = true
	for _, bad := range []string{
		"curl -x " + base + " https://second.test/v1 -H 'Authorization: Bearer " + key + "'",
		"curl http://account:" + key + "@127.0.0.1:4110/v1/responses",
		"OPENAI_BASE_URL=" + base + "/?token=" + key,
		"OPENAI_BASE_URL=" + base + "\nANTHROPIC_BASE_URL=https://second.test\nOPENAI_API_KEY=" + key,
		"OPENAI_API_KEY=first-secret\nANTHROPIC_API_KEY=" + key,
		"file:///c:/example",
	} {
		if err := v.fillSetup(bad); err == nil || strings.Contains(err.Error(), key) || v.key != "" || v.draftURLs() != (endpoints{}) {
			t.Fatal("invalid setup disclosed information or changed the draft")
		}
	}
	if v.fillSetup("curl "+base+"/v1/chat/completions -H 'Authorization: Bearer $TOKEN'") != nil || v.key != "" {
		t.Fatal("environment placeholder became a saved credential")
	}
	v.chooseAPI("anthropic")
	if v.field("chat").text != "" || v.field("anthropic").text != base {
		t.Fatal("an unsaved base did not follow the protocol choice")
	}
	v.field("gemini").text = base + "/independent"
	if v.completeAPIs() != nil || v.field("gemini").text != base+"/independent" || v.field("responses").text != base+"/v1" {
		t.Fatal("completion replaced a configured protocol")
	}
	original := provider.Provider{Name: "Local", Chat: base + "/v1", Gemini: "vendor://private"}
	v = newProviderEditor(&original)
	v.chooseAPI("responses")
	if v.field("chat").text != original.Chat || v.field("responses").text != "" {
		t.Fatal("switching protocols moved a saved address")
	}
	if out := original; v.apply(&out) == nil {
		t.Fatal("an empty primary protocol was accepted")
	}
	v.chooseAPI("chat")
	if v.completeAPIs() != nil || v.field("gemini").text != "" || v.draftURLs().gemini != original.Gemini {
		t.Fatal("completion moved a protected address")
	}
}

func TestProviderEditorPresetOptions(t *testing.T) {
	testenv.IsolateAccounts(t)
	preset := func(id string) *providerEditor {
		t.Helper()
		p, err := provider.FromPreset(id)
		if err != nil {
			t.Fatal("missing built-in preset")
		}
		v := newProviderEditor(&p)
		v.adding = true
		return v
	}
	local := preset("ollama")
	local.field("chat").text = "127.0.0.1:4111"
	if local.moveServer() != nil || local.field("chat").text != "http://127.0.0.1:4111/v1" ||
		local.field("anthropic").text != "http://127.0.0.1:4111" || local.field("decide").text != local.field("chat").text {
		t.Fatal("local preset paths did not move with the server")
	}
	bailian := preset("bailian-decision")
	out := *bailian.before
	if bailian.apply(&out) == nil {
		t.Fatal("unfilled workspace template was accepted")
	}
	bailian.workspace = "ws-demo"
	if bailian.apply(&out) != nil || !strings.Contains(out.Decide, "ws-demo.") {
		t.Fatal("workspace was not applied to the decision API")
	}
	aws := preset("bedrock")
	region := aws.preset.Regions[1]
	if aws.replaceEndpoints(endpoints{chat: region.Chat, responses: region.Responses, anthropic: region.Anthropic}) != nil {
		t.Fatal("region unavailable")
	}
	aws.options.accessID.text, aws.options.secret.text, aws.options.session.text = "synthetic-id", "synthetic-secret", "synthetic-session"
	out = *aws.before
	if err := aws.apply(&out); err != nil || out.Chat != region.Chat || out.Responses != region.Responses || out.Anthropic != region.Anthropic ||
		!out.SignsWithAccessKey() || out.SessionToken != aws.options.session.text || aws.before.SecretAccessKey != "" {
		t.Fatal("region and temporary AWS credentials did not stage together")
	}
	if thirdPartyAuth(out) || thirdPartyAuth(provider.Provider{Anthropic: "https://api.anthropic.com"}) {
		t.Fatal("native authentication offered relay headers")
	}
	v := newProviderEditor(&out)
	v.options.accessID = providerValue{text: "other-id", replace: true}
	next := out
	if v.apply(&next) == nil || next.AccessKeyID != out.AccessKeyID {
		t.Fatal("a changed AWS ID reused the previous secret")
	}
	v.options.secret = providerValue{text: "other-secret", replace: true}
	if v.apply(&next) != nil || next.SessionToken != "" {
		t.Fatal("a rotated AWS identity reused a previous session")
	}
	vertex := preset(provider.VertexPreset)
	vertex.project = "demo-project"
	vertex.options.credentials.text = "~/demo-file.json"
	vertex.options.impersonate.text = "service@example.test"
	vertex.field("vertex").text = "https://relay.test"
	out = *vertex.before
	if vertex.apply(&out) == nil {
		t.Fatal("Google credentials targeted a custom server")
	}
	vertex.field("vertex").text = ""
	if vertex.apply(&out) != nil || out.Vertex.Credentials != vertex.options.credentials.text || out.Vertex.Impersonate != vertex.options.impersonate.text {
		t.Fatal("Vertex credentials were not staged")
	}
}

func TestProviderEditorSavedProxy(t *testing.T) {
	testenv.IsolateAccounts(t)
	set := func(url string) {
		cfg := settings.Load()
		cfg.Proxies = []settings.NamedProxy{{ID: "fixture", Name: "Local", URL: url, User: "local-user", Pass: "synthetic-pass"}}
		if settings.Save(cfg) != nil {
			t.Fatal("isolated proxy fixture failed")
		}
	}
	set("http://127.0.0.1:4112")
	p := provider.Provider{Name: "Sample", Chat: "http://127.0.0.1:4111/v1"}
	v := newProviderEditor(&p)
	ref := settings.ProxyRef("fixture")
	if widgets.NameOf(v.options.proxies, ref) != "Local" {
		t.Fatal("saved proxy label missing")
	}
	v.options.proxyMode = ref
	next := p
	if v.apply(&next) != nil || next.Proxy != ref {
		t.Fatal("saved proxy reference did not round trip")
	}
	set("http://127.0.0.1:4113")
	if !errors.Is(v.apply(&p), core.ErrChanged) || p.Proxy != "" {
		t.Fatal("replaced proxy target was accepted")
	}
}

func TestProviderEditorMultiKeyAdd(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Error("unexpected request to the model fixture")
			http.NotFound(w, r)
			return
		}
		model := map[string]string{"Bearer synthetic-first": "first-model", "Bearer synthetic-second": "second-model"}[r.Header.Get("Authorization")]
		if model == "" {
			t.Error("expected one synthetic key per request")
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"object":"list","data":[{"id":%q}]}`, model)
	}))
	defer server.Close()
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	s := d.providerSheet(nil)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { s.Body(c) })
	}, 508, 560)
	editorClick(t, tt, "显示名称")
	tt.Type("fixture")
	editorClick(t, tt, "OpenAI Chat")
	tt.Type(server.URL + "/v1")
	editorClick(t, tt, "输入 API Key")
	tt.Type("synthetic-first, synthetic-second, synthetic-first")
	tt.Frame()
	if !tt.HasText("2 把") || tt.HasText("synthetic-") {
		t.Fatal("the multi-key entry count or masking failed")
	}
	id, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal("multi-key addition failed")
	}
	p := savedProviderOptions(t, id)
	if p.Key != "synthetic-first" || len(p.Keys) != 1 || p.Keys[0].Key != "synthetic-second" {
		t.Fatal("multi-key addition was not deduplicated")
	}
	s.Success(id)
	if calls.Load() != 2 || !strings.Contains(d.Notice, "读取 2 个模型") || strings.Contains(d.Notice, "synthetic-") {
		t.Fatal("one fetch per key or the success notice was missing")
	}
	for i, k := range p.KeyList() {
		want := []string{"first-model", "second-model"}[i]
		if !slices.Equal(p.AccountModels[k.ID], []string{want}) {
			t.Fatal("the saved key did not receive its own model list")
		}
	}
}
