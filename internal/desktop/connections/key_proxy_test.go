package connections

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestKeySettingsProxyRoundTrip(t *testing.T) {
	read := keySettingsFixture(t)
	p := read()
	first, second, off := fixtureKeyTarget(p, 0), fixtureKeyTarget(p, 1), fixtureKeyTarget(p, 2)
	v := newKeyProxyDraft(p, second.ref)
	if v.mode != "custom" || v.custom.text != "" {
		t.Fatal("saved address was exposed in an editable field")
	}
	if _, err := second.saveProxy(t.Context(), v); err != nil || !maps.Equal(p.AccountProxies, read().AccountProxies) {
		t.Fatal("opening the proxy editor changed the stored address")
	}
	v.custom.replace = true
	for _, raw := range []string{"", "direct", "@gone", "socks5://user:private-password@host:70000", "ftp://user:private-password@host", "http://:100"} {
		v.custom.text = raw
		if msg, err := second.saveProxy(t.Context(), v); msg != "" || err == nil || strings.Contains(err.Error(), "private-password") {
			t.Fatal("invalid address accepted or disclosed")
		}
	}
	const newProxy = "socks5h://local:updated-password@host.invalid:8080"
	v.custom.text = newProxy
	if _, err := second.saveProxy(t.Context(), v); err != nil {
		t.Fatal(err)
	}
	if _, err := off.saveProxy(t.Context(), keyProxyDraft{mode: "direct"}); err != nil {
		t.Fatal(err)
	}
	if _, err := first.saveProxy(t.Context(), keyProxyDraft{}); err != nil {
		t.Fatal(err)
	}
	got := read()
	q := got.WithKey(got.Keys[0])
	if got.ProxyChoice() != p.Proxy || q.ProxyChoice() != newProxy || got.AccountProxies[off.ref] != "direct" ||
		len(got.AccountProxies) != 2 || !got.Keys[1].Off || !maps.Equal(got.KeyAccessKeys, p.KeyAccessKeys) || got.Keys[0].Plan != "agent" {
		t.Fatal("effective proxy or preserved sibling settings are wrong")
	}
	if _, err := second.saveProxy(t.Context(), keyProxyDraft{}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("an old editor cleared a proxy whose password changed")
	}
	second = fixtureKeyTarget(got, 1)
	if _, _, err := provider.ReplaceKey(got.ID, second.ref, "synthetic-rotated-0000"); err != nil {
		t.Fatal("isolated rotation failed")
	}
	if _, err := second.saveProxy(t.Context(), keyProxyDraft{}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("rotation with an identical mask escaped the stale edit check")
	}
	got = read()
	rotated := got.KeyList()[1]
	if got.AccountProxies[rotated.ID] != newProxy || got.KeyAccessKeys[rotated.ID] != p.KeyAccessKeys[second.ref] || rotated.Plan != "agent" {
		t.Fatal("the rotated key lost its independent settings")
	}
}

func TestKeySettingsSavedProxy(t *testing.T) {
	read := keySettingsFixture(t)
	if settings.Edit(func(s *settings.Settings) error {
		s.Proxies = []settings.NamedProxy{
			{ID: "lab-a", Name: "线路一", URL: "http://a.invalid:8010"},
			{ID: "lab-b", Name: "线路二", URL: "socks5://b.invalid:8020", User: "demo", Pass: "sensitive-pass"},
			{ID: "lab", Name: "故障切换组", Members: []string{"lab-a", "lab-b"}},
		}
		return nil
	}) != nil {
		t.Fatal("could not save synthetic proxies")
	}
	p := read()
	target := fixtureKeyTarget(p, 1)
	v := newKeyProxyDraft(p, target.ref)
	v.mode = "@lab"
	if v.label(v.mode) != "故障切换组" {
		t.Fatal("proxy group missing")
	}
	if settings.Edit(func(s *settings.Settings) error {
		s.Proxies[1].Pass = "rotated-pass"
		return nil
	}) != nil {
		t.Fatal("could not rotate group member")
	}
	if _, err := target.saveProxy(t.Context(), v); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted an edited group member")
	}
	v = newKeyProxyDraft(p, target.ref)
	v.mode = "@lab"
	if _, err := target.saveProxy(t.Context(), v); err != nil || read().AccountProxies[target.ref] != "@lab" {
		t.Fatal("saved proxy group was not stored by reference")
	}
	p = read()
	target = fixtureKeyTarget(p, 1)
	if settings.Edit(func(s *settings.Settings) error {
		s.Proxies[1].URL = "socks5://changed.invalid:8020"
		return nil
	}) != nil {
		t.Fatal("could not change a proxy in use")
	}
	if _, err := target.saveProxy(t.Context(), keyProxyDraft{mode: "direct"}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a stale override after the active group changed")
	}
	target = fixtureKeyTarget(p, 1)
	p.Proxy = "direct"
	if provider.Save(*p) != nil {
		t.Fatal("could not change parent proxy")
	}
	if _, err := target.saveProxy(t.Context(), keyProxyDraft{}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("inherited an unreviewed provider proxy")
	}
}

func TestKeySettingsConcurrentChanges(t *testing.T) {
	read := keySettingsFixture(t)
	p := read()
	target := fixtureKeyTarget(p, 1)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := target.saveProxy(ctx, keyProxyDraft{}); !errors.Is(err, context.Canceled) {
		t.Fatal("accepted canceled proxy edit")
	}
	result := make(chan error, 2)
	for _, v := range []keyProxyDraft{{mode: "direct"}, {}} {
		go func() {
			_, err := target.saveProxy(t.Context(), v)
			result <- err
		}()
	}
	a, b := <-result, <-result
	if !(a == nil && errors.Is(b, core.ErrChanged) || b == nil && errors.Is(a, core.ErrChanged)) {
		t.Fatal("two conflicting saves both committed or both failed")
	}
	p = read()
	target = fixtureKeyTarget(p, 1)
	p.Responses += "/other"
	if provider.Save(*p) != nil {
		t.Fatal("could not change the endpoint")
	}
	if _, err := target.saveAccess(t.Context(), keySettingsClient(t, target), keyAccessDraft{mode: "clear"}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("changed a secret after a same-host endpoint edit")
	}
}

func subscriptionSettingsFixture(t *testing.T) (*provider.Provider, ProviderInfo) {
	t.Helper()
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal("isolated settings folder unavailable")
	}
	data := []byte(`[
		{"agent":"chatgpt-api","user":"one@test.invalid","on":true,"first":true,"auth":{"clientId":"one","refresh":"sample-one"}},
		{"agent":"chatgpt-api","user":"Two@test.invalid","on":true,"auth":{"clientId":"two","refresh":"sample-two"}}
	]`)
	if os.WriteFile(filepath.Join(settings.Dir(), "logins.json"), data, 0600) != nil {
		t.Fatal("could not save isolated logins")
	}
	id := provider.ChatGPTAPIID
	p, err := provider.Find(id)
	if err != nil || p.Account == nil {
		t.Fatal("could not find isolated logins")
	}
	p.Proxy = "http://u:parent-password@proxy.invalid:8111"
	p.AccountProxies = map[string]string{"one@test.invalid": "http://a.invalid:8122"}
	if provider.Save(*p) != nil {
		t.Fatal("could not save subscription settings")
	}
	info := ProviderInfo{ID: id, Host: p.Host(), Name: p.Shown()}
	info.readAccounts(p)
	if len(info.accounts) != 2 {
		t.Fatal("missing subscription account")
	}
	return p, info
}

func TestKeySettingsSubscriptionProxy(t *testing.T) {
	p, info := subscriptionSettingsFixture(t)
	id := p.ID
	account := info.accounts[1]
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	open := func() *core.Sheet {
		t.Helper()
		d.accountDetails(info, account)
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
		}, 458, 600)
		editorClick(t, tt, "账号代理")
		return h.sheet
	}
	edit := open()
	tt := modelSheetTester(edit)
	if text := strings.Join(tt.Texts(), " "); strings.Contains(text, "@test.invalid") || strings.Contains(text, "parent-password") {
		t.Fatal("proxy editor exposed hidden account or parent address")
	}
	editorClick(t, tt, "跟随供应商")
	editorClick(t, tt, "选择连接方式 direct")
	if _, err := edit.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if provider.ProxyOfLogin(id, " TWO@test.invalid ") != "direct" || provider.ProxyOfLogin(id, "one@test.invalid") != "http://a.invalid:8122" || provider.ProxyOf(id) != p.Proxy {
		t.Fatal("account proxy not applied to the normalized login alone")
	}
	edit = open()
	tt = modelSheetTester(edit)
	editorClick(t, tt, "直连")
	editorClick(t, tt, "跟随供应商")
	if _, err := edit.Apply(t.Context()); err != nil || provider.ProxyOfLogin(id, account.User) != p.Proxy {
		t.Fatal("account did not return to provider proxy")
	}
	edit = open()
	tt = modelSheetTester(edit)
	editorClick(t, tt, "跟随供应商")
	editorClick(t, tt, "选择连接方式 direct")
	if provider.SetAccountName(id, account.User, "changed") != nil {
		t.Fatal("could not rename isolated account")
	}
	if _, err := edit.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || provider.ProxyOfLogin(id, account.User) != p.Proxy {
		t.Fatal("stale account edit was accepted")
	}
}
