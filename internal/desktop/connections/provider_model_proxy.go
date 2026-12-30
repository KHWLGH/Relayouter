package connections

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// A model override applies to every key and account. Restoring inheritance
// must also check the routes that were hidden behind the override.
func modelProxyRevision(p *provider.Provider, cfg *settings.Settings, ref string) [sha256.Size]byte {
	routes := map[string][sha256.Size]byte{}
	add := func(choice string) {
		if _, seen := routes[choice]; !seen && settings.IsProxyRef(choice) {
			routes[choice], _ = proxyDigestIn(choice, cfg.Proxies)
		}
	}
	add(cfg.ModelProxies[ref])
	add(cfg.Proxy)
	add(p.Proxy)
	for _, choice := range p.AccountProxies {
		add(choice)
	}
	data, _ := json.Marshal([]any{cfg.ModelProxies[ref], cfg.Proxy, p.Proxy, p.AccountProxies, routes})
	return sha256.Sum256(data)
}

func (v keyProxyDraft) resolveModel(old, parent string) (string, error) {
	if v.mode == provider.ModelProxyGlobal {
		return v.mode, nil
	}
	// "global" only exists for models. A key's custom address logic
	// would otherwise preserve it as a previously entered host.
	if old == provider.ModelProxyGlobal {
		old = ""
	}
	next, err := v.resolve(old, parent)
	if err != nil {
		return "", err
	}
	if clean, err := provider.CleanModelProxy(next); err != nil || clean != next || next == provider.ModelProxyGlobal {
		return "", errors.New("请填写有效的代理地址，或直接选择连接方式")
	}
	return next, nil
}

func (d *Manager) OpenModelProxy(p ProviderInfo, m widgets.Item) {
	const title = "模型代理"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		// An unselected model can still pin a saved proxy.
		if m.ID == "" || m.ID == "*" || !slices.ContainsFunc(p.AllModels, func(row widgets.Item) bool { return row.ID == m.ID }) {
			return nil, core.ErrChanged
		}
		live, err := p.currentModels(ctx)
		if err != nil {
			return nil, err
		}
		ref := p.ID + "/" + m.ID
		cfg, err := settings.RefChecked()
		if err != nil {
			return nil, errors.New("无法读取模型代理设置")
		}
		before := modelProxyRevision(live, cfg, ref)
		current := strings.TrimSpace(cfg.ModelProxies[ref])
		v := newProxyOverride(live, current)
		v.choices = slices.Insert(v.choices, 1, widgets.NamedValue{Value: provider.ModelProxyGlobal, Name: "跟随全局设置"})
		if current == provider.ModelProxyGlobal {
			v.mode = current
		}
		original, parent := v.mode, v.providerLabel(live.Proxy)
		s := &core.Sheet{Back: true, Title: title, Submit: "保存代理"}
		s.Body = func(c *ui.Context) {
			widgets.KeyValue(c, "模型", ref)
			v.fields(c, s, original, parent)
			providerHint(c, "跟随供应商时，优先使用账号或密钥的独立代理。其他连接方式会覆盖这些设置，仅对当前模型生效。")
		}
		s.Dismiss = func() { v.custom = providerValue{} }
		s.Apply = func(ctx context.Context) (string, error) {
			keySettingsMu.Lock()
			defer keySettingsMu.Unlock()
			latest, err := p.currentModels(ctx)
			if err != nil {
				return "", err
			}
			now, err := settings.RefChecked()
			if err != nil || before != modelProxyRevision(latest, now, ref) {
				return "", core.ErrChanged
			}
			old := strings.TrimSpace(now.ModelProxies[ref])
			next, err := v.resolveModel(old, latest.Proxy)
			if err != nil || next == old {
				return "", err
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if err := provider.SetModelProxy(ref, next); err != nil {
				return "", errors.New("无法保存模型代理，请检查代理设置和文件权限")
			}
			return "", nil
		}
		return s, ctx.Err()
	})
}
