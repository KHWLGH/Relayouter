package connections

import (
	"context"
	"errors"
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
	next := start()
	if next.ID == st.ID {
		t.Fatal("a retry must create an independent flow")
	}
	d := Manager{Runtime: &core.Runtime{}}
	form := d.authorization(t.Context(), target, next)
	form.Dismiss()
	var canceled provider.SignInState
	watchSignIn(ctx, next, func(s provider.SignInState) { canceled = s })
	if canceled.State != "canceled" {
		t.Fatal("dismissing the editor left the callback active")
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
