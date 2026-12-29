package connections

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestSubscriptionSwitch(t *testing.T) {
	testenv.IsolateAccounts(t)
	// These two synthetic sign-ins are kept by Magpie. Their first choice
	// changes in logins.json alone, without writing an agent's own login.
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`[
		{"agent":"chatgpt-api","user":"one@test.invalid","on":true,"first":true,"auth":{"clientId":"one","refresh":"sample-one"}},
		{"agent":"chatgpt-api","user":"two@test.invalid","on":true,"auth":{"clientId":"two","refresh":"sample-two"}}
	]`)
	if err := os.WriteFile(filepath.Join(settings.Dir(), "logins.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	load := func() ProviderInfo {
		t.Helper()
		p, err := provider.Find(provider.ChatGPTAPIID)
		if err != nil || p.Account == nil {
			t.Fatal("missing isolated subscription", err)
		}
		info := ProviderInfo{ID: p.ID, Name: p.Shown(), Host: p.Host()}
		info.readAccounts(p)
		if len(info.accounts) != 2 {
			t.Fatal("incorrect account count", len(info.accounts))
		}
		return info
	}
	original := load()
	target := original.accounts[1]
	if _, err := original.switchAccount(target); err != nil {
		t.Fatal(err)
	}
	current := load()
	if current.activeUser() != target.User || !current.accounts[1].On {
		t.Fatal("switch did not keep the former active account in rotation")
	}
	if err := original.setAccount(target, false, 0); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a stale account toggle", err)
	}
	if err := current.setAccount(current.accounts[1], false, time.Hour); err != nil {
		t.Fatal(err)
	}
	paused := load()
	a := paused.accounts[1]
	if a.On || a.OffUntil == nil || !a.OffUntil.After(time.Now()) || !strings.Contains(accountStatus(a), "停用至") {
		t.Fatal("missing timed pause")
	}
	if err := paused.setAccount(a, true, 0); err != nil {
		t.Fatal(err)
	}
	restored := load()
	if !restored.accounts[1].On || restored.accounts[1].OffUntil != nil {
		t.Fatal("resuming did not clear the pause")
	}
	if err := provider.SetAccountName(restored.ID, a.User, "Work"); err != nil {
		t.Fatal(err)
	}
	if err := restored.checkAccount(restored.accounts[1]); !errors.Is(err, core.ErrChanged) {
		t.Fatal("overwrote a different alias", err)
	}
	renamed := load()
	if renamed.aliases[a.User] != "Work" {
		t.Fatal("alias did not persist")
	}
	d := Manager{Runtime: &core.Runtime{}}
	if rows := d.FindAccounts(renamed, "@test.invalid", 4); len(rows) > 0 {
		t.Fatal("a hidden user matched by email")
	}
	if rows := d.FindAccounts(renamed, "work", 4); len(rows) != 1 || rows[0].ID != a.User || rows[0].Name != "Work" {
		t.Fatal("alias could not locate the right account")
	}
	d.Options.RevealAccounts = true
	if rows := d.FindAccounts(renamed, "@test.invalid", 1); len(rows) != 1 {
		t.Fatal("account lookup ignored visibility or result limit")
	}
	if err := renamed.removeProvider(); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(provider.Hidden(), func(p provider.Provider) bool { return p.ID == renamed.ID }) {
		t.Fatal("hidden subscription cannot be restored")
	}
	if err := provider.ShowAccount(renamed.ID); err != nil {
		t.Fatal(err)
	}
	if load().aliases[a.User] != "Work" {
		t.Fatal("restoring the subscription lost account settings")
	}
}

func TestBrowserCallbackRecovery(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.SignInLinkOnly = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	target := signInTarget{id: "gemini", name: "Gemini CLI", user: "sample@test.invalid"}
	options := target.options()
	if !options.Away || options.User != target.user {
		t.Fatal("lost link-only mode or account for renewal")
	}
	// Magpie opens a local callback listener for Gemini. Exercise the
	// browser refusal path only. No token exchange takes place.
	start := func() provider.SignInState {
		t.Helper()
		st, err := provider.StartSignInWith(target.id, options)
		if err != nil || st.State != "waiting" || st.URL == "" || !st.PasteCallback {
			t.Fatal("could not start the local callback", err)
		}
		t.Cleanup(func() { provider.CancelSignIn(st.ID) })
		return st
	}
	st := start()
	if openSignInPage(st, "", true) || openSignInPage(st, st.URL, false) || !openSignInPage(st, "", false) {
		t.Fatal("unexpected browser launch policy")
	}
	u, err := url.Parse(st.URL)
	if err != nil {
		t.Fatal("bad authorization address")
	}
	redirect := u.Query().Get("redirect_uri")
	if err := provider.SubmitSignInCallback(st.ID, redirect+"?state=unrelated&error=access_denied"); err == nil {
		t.Fatal("unrelated callback was accepted")
	}
	if current, ok := provider.SignInStatus(st.ID); !ok || current.State != "waiting" {
		t.Fatal("a rejected paste prevented retry")
	}
	refused := redirect + "?state=" + url.QueryEscape(u.Query().Get("state")) + "&error=access_denied"
	if err := provider.SubmitSignInCallback(st.ID, refused); err == nil {
		t.Fatal("expected browser refusal")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var failed provider.SignInState
	watchSignIn(ctx, st, func(s provider.SignInState) { failed = s })
	if failed.State != "failed" || openSignInPage(failed, "", false) {
		t.Fatal("failed authorization should offer retry")
	}
	// The refusal arrived before the prepared sheet reached the window.
	host := &authorizationHost{}
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	host.form = d.authorization(t.Context(), target, st)
	host.form.Opened()
	if host.form.SubmitLocal == nil || host.form.Submit != "重新登录" || !balanceTester(host.form).HasText("授权请求被拒绝") {
		t.Fatal("the first frame still offered a refused authorization")
	}
	host.form.Dismiss()
	next := start()
	if next.ID == st.ID {
		t.Fatal("a retry must create an independent flow")
	}
	if currentSignIn(st.ID).State != "canceled" {
		t.Fatal("a replaced login still appears active")
	}
	form := d.authorization(t.Context(), target, next)
	form.Dismiss()
	var canceled provider.SignInState
	watchSignIn(ctx, next, func(s provider.SignInState) { canceled = s })
	if canceled.State != "canceled" {
		t.Fatal("dismissing the editor left the callback active")
	}
}

type authorizationHost struct {
	Host
	form                   *core.Sheet
	invalidated, refreshed bool
}

func (h *authorizationHost) Showing(s *core.Sheet) bool { return h.form == s }
func (h *authorizationHost) PromptSheet(s *core.Sheet) {
	h.form.Dismiss()
	h.form = s
}
func (h *authorizationHost) InvalidateRelated()      { h.invalidated = true }
func (h *authorizationHost) FetchSection(force bool) { h.refreshed = force }

// This transport has no network fallback. The OAuth exchange ends in
// memory before any profile lookup or credential storage can take place.
type refusedExchange struct{ calls int }

func (f *refusedExchange) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	if r.Method != http.MethodPost || r.URL.Path != "/token" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		return nil, errors.New("unexpected OAuth request")
	}
	f.calls++
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	w.WriteString(`{"error":"invalid_grant","error_description":"invalid_grant for private-fixture-code"}`)
	return w.Result(), nil
}

func TestAuthorizationRefusedExchange(t *testing.T) {
	testenv.IsolateAccounts(t)
	fixture := &refusedExchange{}
	original := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: fixture}
	t.Cleanup(func() { http.DefaultClient = original })
	target := signInTarget{id: "gemini", name: "Gemini CLI"}
	st, err := provider.StartSignInWith(target.id, provider.SignInOptions{Away: true})
	if err != nil {
		t.Fatal(err)
	}
	defer provider.CancelSignIn(st.ID)
	u, err := url.Parse(st.URL)
	if err != nil {
		t.Fatal("invalid sign-in link")
	}
	callback := u.Query().Get("redirect_uri") + "?state=" + url.QueryEscape(u.Query().Get("state")) + "&code=private-fixture-code"
	if err := provider.SubmitSignInCallback(st.ID, callback); err == nil || fixture.calls != 1 {
		t.Fatal("expected one in-memory exchange and a refusal")
	}
	failed := currentSignIn(st.ID)
	if failed.State != "failed" || !failed.AfterPage {
		t.Fatal("expected a failure after browser authorization")
	}
	host := &authorizationHost{}
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	host.form = d.authorization(t.Context(), target, failed)
	defer host.form.Dismiss()
	host.form.Opened()
	tt := balanceTester(host.form)
	if !tt.HasText("授权码无效") || tt.HasText("private-fixture-code") || host.form.SubmitLocal == nil || host.refreshed {
		t.Fatal("unexpected result after a refused token exchange")
	}
}

func TestAuthorizationTerminalAndPluginStates(t *testing.T) {
	testenv.IsolateAccounts(t)
	host := &authorizationHost{}
	d := Manager{Runtime: &core.Runtime{Section: "03-Providers"}, Host: host}
	target := signInTarget{id: "fixture", name: "Example", user: "renew@test.invalid", plugin: true}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.pluginStep(ctx, target, plugin.Provider{}, 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("dismissed prompt attempted to continue plugin login")
	}
	st := provider.SignInState{ID: "fixture-synchronous", State: "done", Agent: "plugin-fixture", User: "different@test.invalid"}
	host.form = d.authorization(t.Context(), target, st)
	host.form.Opened()
	if host.form != nil || !host.invalidated || !host.refreshed || d.ProviderMenu.Selected != st.Agent ||
		!strings.Contains(d.Notice, "另一个账号") || strings.Contains(d.Notice, "@") {
		t.Fatal("synchronous plugin success lost its provider or renewal notice")
	}
	st = provider.SignInState{State: "waiting", Opened: true, URL: "https://example.invalid/first", Code: "ABCD-1234"}
	if openSignInPage(st, "", false) {
		t.Fatal("a CLI-opened login was opened twice")
	}
	st.Opened = false
	if !openSignInPage(st, "https://example.invalid/previous", false) {
		t.Fatal("missed a plugin's second page")
	}
	for _, secret := range []string{st.Code, st.URL, "private-fixture-code"} {
		if issue := signInIssue("rejected "+secret, "private-fixture-code", st); issue == "" || strings.Contains(issue, secret) {
			t.Fatal("plugin refusal exposed a login value")
		}
	}
	st.State, st.Error, st.AfterPage = "failed", "expired_token", true
	host.form = d.authorization(t.Context(), target, st)
	defer host.form.Dismiss()
	host.form.Opened()
	tt := balanceTester(host.form)
	if !tt.HasText("授权已超时") || !tt.HasText("换取账号凭据时失败") || tt.HasText(st.Code) || host.form.SubmitLocal == nil {
		t.Fatal("expired exchange did not offer a fresh login")
	}
}

func TestLoginChooser(t *testing.T) {
	testenv.IsolateAccounts(t)
	targets := loginTargets([]plugin.Provider{
		{ID: "acme", Name: "Example", Methods: []plugin.Method{{Type: "oauth"}, {Type: "api"}}},
		{ID: "public"},
	})
	if !slices.ContainsFunc(targets, func(v signInTarget) bool { return v.id == "acme" && v.plugin }) ||
		slices.ContainsFunc(targets, func(v signInTarget) bool { return v.id == "public" }) {
		t.Fatal("wrong plugin methods in login list")
	}
	for _, bad := range []string{"http://example.test", "file:///tmp/page", "https://user:password@example.test", "javascript:run()"} {
		if loginHost(bad) != "" {
			t.Fatal("accepted unsafe login address")
		}
	}
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{}}
	chooser := d.loginChooser(targets, nil)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { chooser.Body(c) })
	}, 454, 550)
	tt.Frame()
	tt.TypeKey(0, ui.KeyA, "acme")
	tt.Frame()
	if !tt.HasText("Example") || tt.HasText("Codex · ChatGPT") {
		t.Fatal("plugin login search did not filter the list")
	}
}
