package appupdate

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Resolve the route without dialing a proxy, consulting DNS or fetching a feed.
func updateRoute(t *testing.T, host string) string {
	t.Helper()
	ctx, err := withProxy(netproxy.With(t.Context(), "direct"))
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+host+"/feed", nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := netproxy.Func(req)
	if err != nil {
		t.Fatal("failed to resolve proxy")
	}
	if u == nil {
		return ""
	}
	return u.Host
}

func TestUpdateProxyMigration(t *testing.T) {
	const custom = "https://user:private-password@private.invalid:4444"
	for _, tc := range []struct{ label, choice, host string }{
		{"跟随全局设置", "", "global.invalid:1111"},
		{"直连", "direct", ""},
		{"已保存代理", "@east", "east.invalid:2222"},
		{"自定义地址", custom, "private.invalid:4444"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			testenv.IsolateAccounts(t)
			s := settings.Defaults()
			s.Proxy, s.UpdateProxy, s.UpdateProxyCustom = "http://global.invalid:1111", tc.choice, custom
			s.Proxies = []settings.NamedProxy{{ID: "east", Name: "East", URL: "http://east.invalid:2222", Pass: "private-login"}}
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(settings.Path())
			if err != nil {
				t.Fatal(err)
			}
			if ProxyLabel() != tc.label {
				t.Fatal("incorrect summary")
			}
			data, err := os.ReadFile(proxyPath())
			if err != nil || len(data) == 0 || bytes.Contains(data, []byte("private-")) || bytes.Contains(data, []byte(".invalid")) {
				t.Fatal("missing or unprotected selection", err)
			}
			if after, err := os.ReadFile(settings.Path()); err != nil || !bytes.Equal(before, after) {
				t.Fatal("migration modified shared settings")
			}
			if err := settings.Edit(func(s *settings.Settings) error {
				s.UpdateProxy = "http://other.invalid:5555"
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if got, err := LoadProxy(); err != nil || got != tc.choice || updateRoute(t, "192.0.2.1") != tc.host {
				t.Fatal("lost independent route after Magpie edit", err)
			}
			if err := EditProxy(func(string) (string, error) { return "", nil }); err != nil {
				t.Fatal(err)
			}
			if err := settings.Edit(func(s *settings.Settings) error {
				s.Proxy = "@east"
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if updateRoute(t, "192.0.2.1") != "east.invalid:2222" || updateRoute(t, "192.168.1.2") != "" {
				t.Fatal("inheritance did not follow the live global route and its LAN bypass")
			}
		})
	}
}

func TestUpdateProxyDamagedFiles(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	bad := []byte("{private-broken")
	for _, invalid := range [][]byte{bad, nil, []byte("null")} {
		if err := os.WriteFile(settings.Path(), invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadProxy(); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("migrated or disclosed an unreadable profile")
		}
		if _, err := os.Stat(proxyPath()); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("failed migration was marked complete")
		}
	}
	if err := os.WriteFile(settings.Path(), []byte(`{"updateProxy":"direct"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if ProxyLabel() != "直连" {
		t.Fatal("migration could not retry")
	}
	if err := os.WriteFile(settings.Path(), bad, 0600); err != nil {
		t.Fatal(err)
	}
	if updateRoute(t, "192.0.2.1") != "" {
		t.Fatal("independent direct route changed with shared settings")
	}
	if err := EditProxy(func(string) (string, error) { return "@missing", nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := withProxy(t.Context()); err == nil {
		t.Fatal("unreadable registry allowed a fallback")
	}
	if err := os.WriteFile(settings.Path(), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := withProxy(t.Context()); err == nil {
		t.Fatal("missing reference allowed a fallback")
	}
	if err := os.WriteFile(proxyPath(), bad, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := withProxy(t.Context()); err == nil || strings.Contains(err.Error(), "private-") {
		t.Fatal("corrupt selection allowed a fallback or disclosed data")
	}
	if err := EditProxy(func(string) (string, error) { return "", nil }); err == nil {
		t.Fatal("overwrote an unreadable choice")
	}
	if data, err := os.ReadFile(proxyPath()); err != nil || !bytes.Equal(data, bad) {
		t.Fatal("corrupt selection was changed")
	}
}
