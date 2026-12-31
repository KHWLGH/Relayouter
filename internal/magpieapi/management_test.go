package magpieapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func isolateManagement(t *testing.T) string {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	previous := localHandler
	localHandler = func() http.Handler {
		t.Fatal("native write reached the GUI handler")
		return nil
	}
	t.Cleanup(func() { localHandler = previous })
	return root
}

func TestUsageArrangement(t *testing.T) {
	isolateManagement(t)
	ctx := t.Context()
	var reply struct{ OK bool }
	post := func(body string) error {
		return Local.Call(ctx, "usage/arrange", nil, json.RawMessage(body), &reply)
	}
	if err := post(`{"order":[" a ","a","b"],"panelHidden":["a"],"agentsHidden":["app"],"cardsHidden":["a|plan"],"windowsHidden":["b|5 hours"],"bound":{"from":" a ","to":" b "}}`); err != nil || !reply.OK {
		t.Fatal("arrange", err, reply)
	}
	if err := post(`{"order":null,"panelHidden":[],"count":{"client":" My-App ","as":" codex "}}`); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	if !slices.Equal(s.UsageOrder, []string{"a", "b"}) || len(s.PanelUsageHidden) != 0 ||
		!slices.Equal(s.UsageAgentsHidden, []string{"app"}) || !slices.Equal(s.UsageCardsHidden, []string{"a|plan"}) ||
		!slices.Equal(s.UsageWindowsHidden, []string{"b|5 hours"}) || s.UsageBound["a"] != "b" || s.ClientAgents["my-app"] != "codex" {
		t.Fatal("partial edit lost part of the layout")
	}
	icon, err := provider.StoreIcon([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("字", 48)
	if err := Local.SetClientLook(ctx, " My-App ", long+"尾", " "+icon); err != nil {
		t.Fatal(err)
	}
	before := settings.Ref()
	if before.ClientLooks["My-App"] != (settings.ClientLook{Name: long, Icon: icon}) {
		t.Fatal("display name case, rune limit or stored icon lost")
	}
	for _, bad := range []string{
		`{"count":{"client":"claude-code","as":"codex"}}`,
		`{"count":{"client":"other","as":"codex"}}`,
		`{"count":{"client":"magpie-dev","as":"codex"}}`,
		`{"count":{"client":"tool","as":"magpie"}}`,
		`{"count":{"client":"tool","as":"unknown"}}`,
		`{"look":{"client":"Codex","name":"Mine"}}`,
		`{"look":{"client":"tool","name":"Mine","icon":"file:../../settings.json"}}`,
		`{"look":{"client":"tool","name":"Mine","icon":"file:0123456789abcdef.png"}}`,
		`{"look":{"client":"tool","name":"Mine","icon":"https://example.org"}}`,
		`{"bound":{"from":"a","to":"a"}}`,
		`{"bound":{"from":"c","to":"a"}}`,
		`{"bound":{"from":"b","to":"c"},"order":[],"look":{"client":"My-App","name":""},"count":{"client":"my-app","as":""}}`,
	} {
		if err := post(bad); err == nil || !strings.HasPrefix(err.Error(), `本机接口 (400) {"error":`) {
			t.Errorf("unexpected result for %s: %v", bad, err)
		}
	}
	if after := settings.Ref(); !reflect.DeepEqual(before, after) {
		t.Fatal("a rejected edit changed settings")
	}
	if err := post(`{"bound":{"from":"a","to":""},"look":{"client":"other","name":" My  Tools "}}`); err != nil {
		t.Fatal(err)
	}
	if err := Local.SetClientLook(ctx, "My-App", " ", "obsolete"); err != nil {
		t.Fatal(err)
	}
	after := settings.Ref()
	if len(after.UsageBound) != 0 || len(after.ClientLooks) != 1 || after.ClientLooks["other"].Name != "My Tools" || before.ClientLooks["My-App"].Icon != icon {
		t.Fatal("clearing a look or binding changed another entry or the previous snapshot")
	}
}

func TestCheckinSettings(t *testing.T) {
	isolateManagement(t)
	ctx := t.Context()
	for _, by := range []string{"", "trae", "minimax", "qoder", "relay: alpha", "plugin:extra"} {
		if err := Local.SetProviderCheckin(ctx, by, true); err != nil {
			t.Fatal(by, err)
		}
	}
	s := settings.Load()
	if !s.WorkBuddyCheckin || !s.TraeCheckin || !s.MiniMaxCheckin || !s.QoderCheckin ||
		!provider.RelayCheckinOn(s, "alpha") || !provider.PluginCheckinOn(s, "extra") || !provider.PluginCheckinOn(s, "qoder") {
		t.Fatal("missing provider switch or plugin default")
	}
	if err := Local.SetProviderCheckin(ctx, "plugin:qoder", false); err != nil {
		t.Fatal(err)
	}
	if err := Local.Call(ctx, "settings/relay-checkin", nil, map[string]string{"provider": " alpha "}, nil); err != nil {
		t.Fatal(err)
	}
	const key = "plugin:extra|User"
	for _, account := range []string{key, "other", key, key} {
		if err := Local.SetAccountCheckin(ctx, account, false); err != nil {
			t.Fatal(err)
		}
	}
	s = settings.Load()
	if _, ok := s.PluginCheckins["qoder"]; !ok || provider.PluginCheckinOn(s, "qoder") ||
		!s.QoderCheckin || !s.PluginCheckins["extra"] || len(s.RelayCheckins) != 0 ||
		!slices.Equal(s.CheckinOff, []string{"other", key}) || len(s.CheckinAllOff) != 0 {
		t.Fatal("wrong check-in override or exclusions")
	}
	for _, account := range []string{key, "other"} {
		if err := Local.SetAccountCheckin(ctx, account, true); err != nil {
			t.Fatal(err)
		}
	}
	if settings.Ref().CheckinOff != nil {
		t.Fatal("empty exclusion list was retained")
	}
	for _, by := range []string{"plugin:", "relay: ", "unknown"} {
		if err := Local.SetProviderCheckin(ctx, by, true); err == nil {
			t.Errorf("accepted %q", by)
		}
	}
	if err := Local.SetAccountCheckin(ctx, "", false); err == nil || err.Error() != `本机接口 (400) {"error":"no account"}` {
		t.Fatal("missing account", err)
	}
	if err := Local.Call(ctx, "settings/trae-checkin", nil, map[string]string{"on": "true"}, nil); err == nil || !settings.Ref().TraeCheckin {
		t.Fatal("invalid switch changed settings", err)
	}
}

func TestManagementCancellationAndWarmErrors(t *testing.T) {
	isolateManagement(t)
	page := managementError(errors.New("502: <html><title>Bad   Gateway</title><body>private text</body></html>"))
	if !strings.Contains(page.Error(), `"what":"502: Bad Gateway"`) || strings.Contains(page.Error(), "private text") {
		t.Fatal("proxy page was not summarized", page)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Local.SetProviderCheckin(ctx, "", true); !errors.Is(err, context.Canceled) || settings.Ref().WorkBuddyCheckin {
		t.Fatal("canceled change", err)
	}
	for agent, reason := range map[string]string{"codex": "no ChatGPT account", "claude": "no Claude account", "other": "has no warm-up"} {
		err := Local.WarmNow(t.Context(), agent, "missing")
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("warm %s: %v", agent, err)
		}
	}
}

func TestWarmNowUsesSelectedAccount(t *testing.T) {
	root := isolateManagement(t)
	token := func(payload string) string {
		return "fixture." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".test"
	}
	id := token(`{"email":"sample@test.invalid","https://api.openai.com/auth":{"chatgpt_plan_type":"pro","chatgpt_account_id":"fixture"}}`)
	access := token(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(time.Hour).Unix()))
	auth := fmt.Sprintf(`{"auth_mode":"chatgpt","tokens":{"id_token":%q,"access_token":%q,"account_id":"fixture"}}`, id, access)
	if err := os.WriteFile(filepath.Join(root, "auth.json"), []byte(auth), 0600); err != nil {
		t.Fatal(err)
	}
	models := `{"models":[{"slug":"gpt-5.5","display_name":"GPT-5.5","visibility":"list","priority":1}]}`
	if err := os.WriteFile(filepath.Join(root, "models_cache.json"), []byte(models), 0600); err != nil {
		t.Fatal(err)
	}
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/responses" || r.Header.Get("chatgpt-account-id") != "fixture" {
			t.Error("unexpected warm-up target")
		}
		if sent.Add(1) == 2 {
			http.Error(w, "usage limit reached", http.StatusTooManyRequests)
		}
	}))
	defer server.Close()
	previous := provider.CodexBase
	provider.CodexBase = server.URL
	defer func() { provider.CodexBase = previous }()

	ctx := t.Context()
	if err := Local.WarmNow(ctx, "codex", "sample@test.invalid"); err == nil || sent.Load() != 0 {
		t.Fatal("account discovery disabled", err)
	}
	t.Setenv("MAGPIE_NO_ACCOUNTS", "0")
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	if err := Local.WarmNow(ctx, "codex", "SAMPLE@test.invalid"); err != nil || sent.Load() != 1 {
		t.Fatal("warm-up", err, sent.Load())
	}
	err := Local.Call(ctx, "warm-now", nil, map[string]string{"agent": "codex", "user": "sample@test.invalid"}, nil)
	if err == nil || !strings.Contains(err.Error(), "429 Too Many Requests: usage limit reached") || sent.Load() != 2 {
		t.Fatal("missing vendor error", err, sent.Load())
	}
}

func TestManagementCustomHandler(t *testing.T) {
	isolateManagement(t)
	ctx := t.Context()
	var path string
	var body map[string]any
	client := Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		body = nil
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Fatal("expected a JSON POST")
		}
		w.WriteHeader(http.StatusForbidden)
	})}
	check := func(err error, route, want string) {
		t.Helper()
		var expected map[string]any
		if json.Unmarshal([]byte(want), &expected) != nil || path != "/api/"+route || !reflect.DeepEqual(body, expected) ||
			err == nil || err.Error() != "当前身份无权读取此内容" {
			t.Fatalf("expected %s %s, got %s %v, %v", route, want, path, body, err)
		}
	}
	check(client.CountClient(ctx, "tool", "codex"), "usage/arrange", `{"count":{"client":"tool","as":"codex"}}`)
	check(client.SetClientLook(ctx, "tool", "Name", ""), "usage/arrange", `{"look":{"client":"tool","name":"Name","icon":""}}`)
	check(client.SetProviderCheckin(ctx, "", true), "settings/workbuddy-checkin", `{"provider":"","on":true}`)
	check(client.SetProviderCheckin(ctx, "plugin:id:1", false), "settings/plugin-checkin", `{"provider":"id:1","on":false}`)
	check(client.SetAccountCheckin(ctx, "a", false), "settings/checkin-account", `{"key":"a","on":false}`)
	check(client.WarmNow(ctx, "claude", "u"), "warm-now", `{"agent":"claude","user":"u"}`)
	if _, err := os.Stat(settings.Path()); !os.IsNotExist(err) {
		t.Fatal("custom handler wrote local settings", err)
	}
}
