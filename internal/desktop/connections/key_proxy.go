package connections

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type keyProxyDraft struct {
	mode    string
	custom  providerValue
	choices []widgets.NamedValue
	digests map[string][sha256.Size]byte
}

func newKeyProxyDraft(p *provider.Provider, ref string) keyProxyDraft {
	return newProxyOverride(p, p.AccountProxies[ref])
}

func newProxyOverride(p *provider.Provider, current string) keyProxyDraft {
	// Reuse the provider editor's safe proxy labels and group snapshots.
	o := newProviderOptions(p)
	for i, choice := range o.proxies {
		if choice.Value == "" {
			o.proxies[i].Name = "跟随供应商"
		}
	}
	return keyProxyDraft{mode: proxyChoice(current), choices: o.proxies, digests: o.proxyDigests}
}

func (v *keyProxyDraft) label(mode string) string {
	for _, choice := range v.choices {
		if mode == choice.Value {
			return choice.Name
		}
	}
	return "原代理已不可用"
}

func (v *keyProxyDraft) providerLabel(proxy string) string {
	if proxy == "" {
		return "跟随全局设置"
	}
	if proxyChoice(proxy) == "custom" {
		return "已隐藏自定义地址"
	}
	return v.label(proxyChoice(proxy))
}

func (v *keyProxyDraft) fields(c *ui.Context, s *core.Sheet, original, parent string) {
	if parent != "" {
		widgets.KeyValue(c, "供应商代理", parent)
		widgets.Rule(c)
	}
	widgets.Row(c, 48).Gap(8).Children(func() {
		widgets.Label(c, "连接方式", 14, widgets.Ink)
		widgets.Flex(widgets.PickValue(c, "连接方式", "switch", v.label(v.mode), v.mode, v.choices, func(mode string) {
			v.mode, s.Issue = mode, ""
		}))
		if v.mode != original || v.custom.replace {
			widgets.Button(c, "撤销", false, func() {
				v.mode, v.custom, s.Issue = original, providerValue{}, ""
			}).Label(i18n.T("撤销代理更改"))
		} else if original == "custom" {
			widgets.Button(c, "更换", false, func() { v.custom.replace = true }).Label(i18n.T("更换代理地址"))
		}
	})
	if v.mode == "custom" {
		if original == "custom" && !v.custom.replace {
			providerHint(c, "已保留代理地址和登录信息。")
		} else {
			providerInput(c, "代理地址", "http://主机:端口 或 socks5://主机:端口", &v.custom.text).Password().FillWidth()
		}
	}
}

// Keep only fingerprints in the sheet, including for the global route.
// The live custom address is read again under the update proxy lock.
func (d *Manager) EditUpdateProxy() {
	d.Host.Prepare("更新代理", func(ctx context.Context) (*core.Sheet, error) {
		current, err := appupdate.LoadProxy()
		if err != nil {
			return nil, err
		}
		cur := settings.RefWhole()
		if cur == nil {
			return nil, errors.New("无法读取更新代理")
		}
		before := sha256.Sum256([]byte(current))
		global := sha256.Sum256([]byte(cur.Proxy))
		o := newProviderOptions(&provider.Provider{})
		v := keyProxyDraft{mode: proxyChoice(current), choices: o.proxies, digests: o.proxyDigests}
		original := v.mode
		s := &core.Sheet{Title: "更新代理", Submit: "保存代理"}
		s.Body = func(c *ui.Context) {
			v.fields(c, s, original, "")
			providerHint(c, "仅用于 Relayouter 检查和下载更新。跟随全局设置时使用当前上游代理。")
		}
		s.Dirty = func() bool { return v.mode != original || v.mode == "custom" && v.custom.text != "" }
		s.Apply = func(ctx context.Context) (string, error) {
			keySettingsMu.Lock()
			defer keySettingsMu.Unlock()
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", appupdate.EditProxy(func(live string) (string, error) {
				latest := settings.RefWhole()
				if latest == nil || sha256.Sum256([]byte(live)) != before {
					return "", core.ErrChanged
				}
				if v.mode == "" && sha256.Sum256([]byte(latest.Proxy)) != global {
					return "", core.ErrChanged
				}
				next, err := v.resolve(live, latest.Proxy)
				if err != nil {
					return "", err
				}
				return next, ctx.Err()
			})
		}
		s.Dismiss = func() { v.custom = providerValue{} }
		return s, ctx.Err()
	})
}

func (t keyTarget) proxySetting(p *provider.Provider, name string) keySetting {
	v := newKeyProxyDraft(p, t.ref)
	original, parent := v.mode, v.providerLabel(p.Proxy)
	s := &core.Sheet{Title: "密钥代理", Submit: "保存代理"}
	if t.account != nil {
		s.Title = "账号代理"
	}
	s.Body = func(c *ui.Context) {
		t.heading(c, name)
		v.fields(c, s, original, parent)
		providerHint(c, "跟随供应商会移除此项的独立代理。模型单独指定的代理优先。")
	}
	s.Dirty = func() bool {
		return v.mode != original || v.mode == "custom" && strings.TrimSpace(v.custom.text) != ""
	}
	s.Dismiss = func() { v.mode, v.custom = original, providerValue{} }
	s.Apply = func(ctx context.Context) (string, error) { return t.saveProxy(ctx, v) }
	return keySetting{summary: v.label(original), sheet: s}
}

func (v keyProxyDraft) resolve(old, parent string) (string, error) {
	switch v.mode {
	case "custom":
		if proxyChoice(old) == "custom" && !v.custom.replace {
			return old, nil
		}
		raw := strings.TrimSpace(v.custom.text)
		if !validKeyProxy(raw) {
			return "", errors.New("请填写有效的 HTTP、HTTPS 或 SOCKS5 代理地址")
		}
		return raw, nil
	case "direct":
		return v.mode, nil
	case "":
		if !settings.IsProxyRef(parent) {
			return "", nil
		}
	}
	// Inheriting a named proxy also depends on the address and credentials
	// behind the reference, including each member of a failover group.
	ref := widgets.Fallback(v.mode, parent)
	if digest, ok := keyProxyDigest(ref); !ok || digest != v.digests[ref] {
		return "", core.ErrChanged
	}
	return v.mode, nil
}

func keyProxyDigest(ref string) ([sha256.Size]byte, bool) {
	if !settings.IsProxyRef(ref) {
		return [sha256.Size]byte{}, false
	}
	return proxyDigestIn(ref, settings.Ref().Proxies)
}

func proxyDigestIn(ref string, all []settings.NamedProxy) ([sha256.Size]byte, bool) {
	i := slices.IndexFunc(all, func(p settings.NamedProxy) bool { return settings.ProxyRef(p.ID) == ref })
	if i >= 0 {
		return savedProxyDigest(all[i], all), true
	}
	return [sha256.Size]byte{}, false
}

func validKeyProxy(raw string) bool {
	if proxyChoice(raw) != "custom" || raw == "custom" || settings.CheckProxy(raw) != nil {
		return false
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n != 0
	}
	return true
}

func (t keyTarget) saveProxy(ctx context.Context, v keyProxyDraft) (string, error) {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	live, err := t.current(ctx)
	if err != nil {
		return "", err
	}
	old := live.AccountProxies[t.ref]
	next, err := v.resolve(old, live.Proxy)
	if err != nil {
		return "", err
	}
	if next == old {
		return "已保留原有代理", nil
	}
	// Only touch the selected fingerprint or normalized login on a fresh
	// provider. Other rows, including disabled ones, retain their values.
	if next == "" {
		delete(live.AccountProxies, t.ref)
	} else {
		if live.AccountProxies == nil {
			live.AccountProxies = make(map[string]string)
		}
		live.AccountProxies[t.ref] = next
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	t.before = t.revision(live)
	return t.result(provider.Save(*live))
}
