package resources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func accountView(t *testing.T, h *resourceDialog) *ui.Tester {
	t.Helper()
	view := editorView(h.sheet)
	text := strings.Join(view.Texts(), "") + h.sheet.Issue
	for _, secret := range []string{"private-fixture", "code_challenge=", "state=", "access-", "refresh-"} {
		if strings.Contains(text, secret) {
			t.Fatal("credential appeared in the account sheet")
		}
	}
	return view
}

func clickAccount(t *testing.T, h *resourceDialog, action string) {
	t.Helper()
	if err := accountView(t, h).Click(action); err != nil {
		t.Fatal(action, err)
	}
}

func TestMCPAccountsHeaders(t *testing.T) {
	s := &library.Server{Name: "sample", Transport: "sse", URL: "https://example.invalid/mcp?key=private-fixture",
		Headers: map[string]string{"Authorization": "private-fixture-base"}}
	saved := &library.Library{MCP: []*library.Server{s}}
	d, h := editorFixture(t, saved)
	lib := readCatalog(t)
	d.serverAccounts(lib, s.Name)
	if accountView(t, h).HasText("OAuth") {
		t.Fatal("SSE offered OAuth")
	}
	clickAccount(t, h, "添加请求头账号")
	view := accountView(t, h)
	enterEditorText(t, view, "账号名称", " Test ")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted empty headers")
	}
	enterEditorText(t, view, "值", "Bearer private-fixture")
	if strings.Contains(strings.Join(view.Texts(), ""), "private-fixture") {
		t.Fatal("header value visible during input")
	}
	if err := view.Click("添加请求头"); err != nil {
		t.Fatal(err)
	}
	enterEditorText(t, view, "请求头 2", "authorization")
	if _, err := h.sheet.Apply(t.Context()); err == nil || strings.Contains(err.Error(), "private-fixture") {
		t.Fatal("duplicate header not safely rejected")
	}
	if err := view.Click("移除请求头 2"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled write", err)
	}
	h.submit("添加并使用")
	if _, err := readMCPAccounts(t.Context(), lib, s.Name); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale library accepted")
	}
	got, err := storedServer(s.Name)
	if err != nil || len(got.Accounts) != 1 || got.Account != got.Accounts[0].ID || got.Accounts[0].Name != "Test" ||
		got.Accounts[0].Headers["Authorization"] != "Bearer private-fixture" || got.Headers["Authorization"] != s.Headers["Authorization"] {
		t.Fatal("adding an account lost credentials or failed to select it")
	}
	if h.sheet == nil || h.sheet.Title != "登录与账号" {
		t.Fatal("did not resume account management")
	}
	clickAccount(t, h, "切换")
	h.submit("切换")
	got, err = storedServer(s.Name)
	if err != nil || got.Account != "" || len(got.Accounts) != 1 {
		t.Fatal("default headers not restored")
	}
	d.serverAccounts(readCatalog(t), s.Name)
	clickAccount(t, h, "切换")
	h.submit("切换")
	d.serverAccounts(readCatalog(t), s.Name)
	clickAccount(t, h, "移除 Test")
	h.submit("移除")
	got, err = storedServer(s.Name)
	if err != nil || got.Account != "" || len(got.Accounts) != 0 || got.Headers["Authorization"] != s.Headers["Authorization"] {
		t.Fatal("removal did not restore default headers")
	}
}

func TestMCPAccountsOAuthApp(t *testing.T) {
	s := &library.Server{Name: "sample", Transport: "http", URL: "https://example.invalid/mcp",
		OAuth:    &library.OAuthApp{ClientID: "private-fixture-id", ClientSecret: "private-fixture-secret"},
		Accounts: []library.Account{{ID: "1", Name: "Test", Headers: map[string]string{"X-Key": "private-fixture"}}}, Account: "1"}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	d.serverAccounts(readCatalog(t), s.Name)
	clickAccount(t, h, "OAuth 应用")
	view := accountView(t, h)
	enterEditorText(t, view, "回调端口", "65536")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("invalid callback port accepted")
	}
	enterEditorText(t, view, "回调端口", "4132")
	h.submit("保存设置")
	got, err := storedServer(s.Name)
	if err != nil || got.OAuth == nil || got.OAuth.ClientID != s.OAuth.ClientID || got.OAuth.ClientSecret != s.OAuth.ClientSecret || got.OAuth.CallbackPort != 4132 {
		t.Fatal("port edit lost private app credentials")
	}
	d.serverAccounts(readCatalog(t), s.Name)
	clickAccount(t, h, "OAuth 应用")
	view = accountView(t, h)
	enterEditorText(t, view, "客户端 ID", "other")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("original secret reused with another client ID")
	}
	if err := view.Click("移除自有应用，改用自动注册"); err != nil {
		t.Fatal(err)
	}
	h.submit("保存设置")
	got, err = storedServer(s.Name)
	if err != nil || got.OAuth != nil || got.Account != "1" || len(got.Accounts) != 1 {
		t.Fatal("removing app changed header accounts")
	}
}

func TestMCPAccountsOAuth(t *testing.T) {
	fake := mcpauthtest.New(t)
	s := &library.Server{Name: "mock", Transport: "http", URL: fake.URL}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	// Keep the library revision fixed to exercise the separate sign-in guard.
	changed := mcpauth.Changed
	mcpauth.Changed = nil
	t.Cleanup(func() { mcpauth.Changed = changed })
	lib := readCatalog(t)
	start := func(add bool, label string) mcpauth.State {
		t.Helper()
		p, err := readMCPAccounts(t.Context(), lib, s.Name)
		if err != nil {
			t.Fatal(err)
		}
		st, err := p.startLogin(t.Context(), add, label)
		if err != nil || st.State != "waiting" || !st.PasteCallback {
			t.Fatal("mock OAuth discovery failed", err)
		}
		t.Cleanup(func() { mcpauth.Cancel(st.ID) })
		return st
	}
	p, err := readMCPAccounts(t.Context(), lib, s.Name)
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.SignInLinkOnly = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st := start(false, "")
	form := p.authorization(d, t.Context(), st)
	h.PromptSheet(form)
	form.Opened()
	view := accountView(t, h)
	enterEditorText(t, view, "回调地址", "http://localhost/callback?code=private-fixture")
	if strings.Contains(strings.Join(view.Texts(), ""), "private-fixture") {
		t.Fatal("pasted callback visible")
	}
	form.Dismiss()
	if now, _ := mcpauth.Progress(st.ID); now.State != "canceled" {
		t.Fatal("dismissal left OAuth callback active")
	}
	st = start(false, "")
	parent, cancel := context.WithCancel(t.Context())
	pending := p.authorization(d, parent, st)
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if now, _ := mcpauth.Progress(st.ID); now.State == "canceled" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cancellation before Opened left the listener active")
		}
		time.Sleep(time.Millisecond)
	}
	pending.Dismiss()

	// Stop the fake browser at the redirect and submit the loopback URL
	// through Magpie, without opening a system browser or using a clipboard.
	browser := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	finish := func(st mcpauth.State) {
		t.Helper()
		resp, err := browser.Get(st.URL)
		if err != nil {
			t.Fatal("mock authorization failed")
		}
		resp.Body.Close()
		callback := resp.Header.Get("Location")
		if mcpauth.Submit(st.ID, callback+"-unrelated") == nil {
			t.Fatal("wrong state accepted")
		}
		if err := mcpauth.Submit(st.ID, callback); err != nil {
			t.Fatal("valid callback failed")
		}
	}
	st = start(false, "")
	finish(st)
	form = p.authorization(d, t.Context(), st)
	h.PromptSheet(form)
	form.Opened()
	form.Dismiss()
	if h.sheet != nil || !d.Shelf.Stale || !mcpauth.SignedIn(s.Name, s.URL) {
		t.Fatal("completed authorization not recognized")
	}
	d.serverAccounts(lib, s.Name)
	clickAccount(t, h, "注销全部账号")
	finish(start(true, "Work"))
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale sign-out would remove a new account")
	}
	d.serverAccounts(lib, s.Name)
	clickAccount(t, h, "添加 OAuth 账号")
	enterEditorText(t, accountView(t, h), "账号名称", "work")
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("duplicate OAuth label accepted")
	}
	d.serverAccounts(lib, s.Name)
	clickAccount(t, h, "切换")
	h.submit("切换")
	if mcpauth.InUse(s.Name) != "1" {
		t.Fatal("OAuth switch failed")
	}
	d.serverAccounts(lib, s.Name)
	clickAccount(t, h, "移除 账号 1")
	h.submit("移除")
	finish(start(false, ""))
	d.serverAccounts(lib, s.Name)
	if !accountView(t, h).HasText("Work") || len(mcpauth.Accounts(s.Name)) != 1 {
		t.Fatal("re-login lost the remaining labeled account")
	}
	s.URL = fake.URL + "/changed"
	writeCatalog(t, &library.Library{MCP: []*library.Server{s}})
	d.serverAccounts(readCatalog(t), s.Name)
	view = accountView(t, h)
	if view.HasText("Work") || view.HasText("注销全部账号") || !view.HasText("其他地址") {
		t.Fatal("offered credentials belonging to another server address")
	}
	s.URL = fake.URL
	writeCatalog(t, &library.Library{MCP: []*library.Server{s}})
	finish(start(true, "Second"))
	d.serverAccounts(lib, s.Name)
	clickAccount(t, h, "注销全部账号")
	h.submit("全部注销")
	if len(mcpauth.Accounts(s.Name)) != 0 {
		t.Fatal("sign-out did not clear OAuth accounts")
	}
}

func TestMCPAccountsLoginEffects(t *testing.T) {
	fake := mcpauthtest.New(t)
	fake.RefuseRegistration = true
	s := &library.Server{Name: "mock", Transport: "http", URL: fake.URL}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	lib := readCatalog(t)
	d.serverAccounts(lib, s.Name)
	clickAccount(t, h, "登录")
	if len(fake.MetadataPaths) != 0 {
		t.Fatal("contacted the OAuth server before confirmation")
	}
	h.sheet.SubmitLocal()
	if h.sheet.Opened == nil || !accountView(t, h).HasText("直连") {
		t.Fatal("missing refusal feedback")
	}
	h.sheet.Opened()
	got, err := storedServer(s.Name)
	if err != nil || got.Hub != library.HubDirect || !d.Shelf.Stale {
		t.Fatal("registration refusal did not refresh the route")
	}
	for _, unsupported := range []*library.Server{
		{Name: "local", Transport: "stdio", Command: "fixture"},
		{Name: "plugin", Transport: "http", URL: fake.URL, Plugin: "fixture"},
		{Name: "bridge", Transport: "http", URL: fake.URL, Bridge: "fixture"},
	} {
		writeCatalog(t, &library.Library{MCP: []*library.Server{unsupported}})
		if _, err := readMCPAccounts(t.Context(), readCatalog(t), unsupported.Name); err == nil {
			t.Fatal("offered managed accounts for", unsupported.Name)
		}
	}
}

func TestMCPAccountsReconnect(t *testing.T) {
	var calls atomic.Int32
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if r.URL.Path != gateway.MCPReconnectPath || json.NewDecoder(r.Body).Decode(&in) != nil || in.Name != "mock" {
			t.Error("unexpected gateway request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		calls.Add(1)
		json.NewEncoder(w).Encode(map[string]bool{"reconnected": true})
	}))
	defer owner.Close()
	t.Setenv("MAGPIE_ADDR", owner.Listener.Addr().String())
	fake := mcpauthtest.New(t)
	fake.OpenInitialize, fake.Tools = true, []string{"read"}
	s := &library.Server{Name: "mock", Transport: "http", URL: fake.URL}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	lib := readCatalog(t)
	d.serverAccounts(lib, s.Name)
	clickAccount(t, h, "重新连接")
	if calls.Load() != 0 || len(fake.Calls) > 0 {
		t.Fatal("opening the panel made a connection")
	}
	h.submit("重连并检查")
	if calls.Load() != 1 || !strings.Contains(d.Notice, "1 个工具") {
		t.Fatal("external owner or tool check", d.Notice)
	}
	d.Running = &core.LocalGateway{}
	d.reconnectServer(lib, s.Name)
	h.submit("重连并检查")
	if calls.Load() != 1 || !strings.Contains(d.Notice, "1 个工具") {
		t.Fatal("in-process reconnect used the external gateway", d.Notice)
	}
}

func TestMCPAccountsSafety(t *testing.T) {
	p := mcpAccounts{headers: []widgets.Item{{Name: "Work"}}}
	for _, name := range []string{"", "work", "ab\ncd", strings.Repeat("名", 61)} {
		if p.checkLabel(name, false) == nil {
			t.Fatal("invalid account label accepted")
		}
	}
	if p.checkLabel(strings.Repeat("名", 60), false) != nil || p.checkLabel("", true) != nil {
		t.Fatal("valid account label rejected")
	}
	for _, raw := range []string{"file:///example", "https://user:pass@example.invalid/path", "http://example.invalid", "https:///path", "custom:run"} {
		if mcpLoginHost(raw) != "" {
			t.Fatal("unsafe browser target accepted")
		}
	}
	if mcpLoginHost("https://example.invalid/login?state=private-fixture") != "example.invalid" {
		t.Fatal("login host exposed query or path")
	}
	raw := &url.Error{Op: "GET", URL: "https://example.invalid?code=private-fixture", Err: errors.New("private-fixture")}
	if strings.Contains(mcpLoginError(raw).Error(), "private-fixture") || strings.Contains(mcpAccountResult(nil, raw).Error(), "private-fixture") {
		t.Fatal("raw error leaked")
	}
	msg, err := changeResult("", mcpAccountResult(&library.Result{Problems: []library.Problem{{What: "private-fixture"}}}, raw))
	if err != nil || !strings.Contains(msg, "同步") || strings.Contains(msg, "private-fixture") {
		t.Fatal("committed sync error not handled safely")
	}
}
