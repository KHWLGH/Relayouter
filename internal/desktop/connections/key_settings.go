package connections

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// The management actions and Save each read and replace the provider file.
// Serialize local key edits from the final read through verification.
var keySettingsMu sync.Mutex

type keyTarget struct {
	info    ProviderInfo
	key     provider.KeyInfo
	account *provider.Login
	ref     string
	before  [sha256.Size]byte
}

func (t *keyTarget) snapshot(p *provider.Provider) {
	t.info.addressDigest = addresses(p).digest()
	t.before = t.revision(p)
}

// KeyInfo omits both the proxy and the secret. A rotation with the same
// AccessKey ID must also invalidate an editor that could remove that pair.
func (t keyTarget) revision(p *provider.Provider) [sha256.Size]byte {
	own := p.AccountProxies[t.ref]
	route, _ := keyProxyDigest(widgets.Fallback(own, p.Proxy))
	data, _ := json.Marshal([]any{p.Preset, p.Proxy, own, route, p.Headers,
		p.AccessKeyID, p.SecretAccessKey, p.SessionToken, p.KeyAccessKeys[t.ref]})
	return sha256.Sum256(data)
}

func (t keyTarget) read() (*provider.Provider, error) {
	if t.account == nil {
		return currentKey(t.info, t.key)
	}
	if t.ref == "" || t.info.checkAccount(*t.account) != nil {
		return nil, core.ErrChanged
	}
	live, err := t.info.requestTarget()
	if err != nil || live.Account == nil {
		return nil, core.ErrChanged
	}
	return live, nil
}

func (t keyTarget) current(ctx context.Context) (*provider.Provider, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	live, err := t.read()
	if err != nil || t.revision(live) != t.before {
		return nil, core.ErrChanged
	}
	return live, ctx.Err()
}

// A handler can fail after persisting the edit. Read the intended target
// back before offering a retry. Never surface an upstream response body.
func (t keyTarget) result(writeErr error) (string, error) {
	live, err := t.read()
	if err != nil || t.revision(live) != t.before {
		if writeErr != nil {
			return "", errors.New("保存失败，请刷新后核对当前设置")
		}
		return "", errors.New("未能确认保存结果，请刷新后核对当前设置")
	}
	if writeErr != nil {
		return "设置已保存，后续处理未确认，请刷新核对", nil
	}
	return "已保存", nil
}

type keySetting struct {
	summary string
	sheet   *core.Sheet
}

// Preserve the row number on unnamed keys even when their masks match.
func (t keyTarget) keyName() string {
	name := t.key.Name
	if name == "" {
		i := slices.IndexFunc(t.info.Keys, func(k provider.KeyInfo) bool { return k.ID == t.ref })
		if i < 0 {
			return t.key.Masked
		}
		name = fmt.Sprintf("密钥 %02d", i+1)
	}
	return name + "  " + t.key.Masked
}

func (t keyTarget) heading(c *ui.Context, name string) {
	widgets.Row(c, 36).Gap(10).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, t.info.Name, 14, widgets.Body)), t.info.Name)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Ink)).TextAlign(ui.End).Grow(1.6), name)
	})
}

func (d *Manager) keySettings(p ProviderInfo, k provider.KeyInfo, live *provider.Provider) []keySetting {
	target := keyTarget{info: p, key: k, ref: k.ID}
	target.snapshot(live)
	several := len(live.Keys) > 1 || live.Key != "" && len(live.Keys) > 0
	var options []keySetting
	if several || k.Plan != "" {
		if plans := keyPlanChoices(live, k.Plan); len(plans) > 1 {
			options = append(options, target.planSetting(plans, magpieapi.Local))
		}
	}
	if several || live.AccountProxies[k.ID] != "" {
		options = append(options, target.proxySetting(live, target.keyName()))
	}
	if supported := keyTakesAccess(live, k.Plan); k.AccessKey != nil || several && supported {
		options = append(options, target.accessSetting(supported, magpieapi.Local))
	}
	for _, option := range options {
		option.sheet.Back = true
		option.sheet.Success = d.Tell
	}
	return options
}

func keySettingsRow(c *ui.Context, options []keySetting, open func(*core.Sheet)) {
	if len(options) == 0 {
		return
	}
	widgets.Rule(c)
	widgets.Row(c, 56).Gap(6).Children(func() {
		for _, option := range options {
			s := option.sheet
			widgets.Flex(widgets.Action(c, s.Title, func() { open(s) })).Height(50).PaddingX(6).Gap(4).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Label(c, s.Title, 14, widgets.Ink).FontWeight(600)
					widgets.Tip(c, widgets.Label(c, option.summary, 12, widgets.Body), option.summary)
				})
				widgets.Icon(c, "next", 14, widgets.Body)
			})
		}
	})
	widgets.Rule(c)
}

func (d *Manager) accountProxyLink(c *ui.Context, p ProviderInfo, a provider.Login) {
	ref := strings.ToLower(strings.TrimSpace(a.User))
	if ref == "" {
		return
	}
	widgets.LinkRow(c, "账号代理", "为此账号选择代理或直连", func() {
		name := d.accountName(p.ID, a.User, p.aliases[a.User])
		d.Host.Prepare("账号代理", func(ctx context.Context) (*core.Sheet, error) {
			target := keyTarget{info: p, account: &a, ref: ref}
			live, err := target.read()
			if err != nil {
				return nil, err
			}
			target.snapshot(live)
			s := target.proxySetting(live, name).sheet
			s.Success = d.Tell
			return s, ctx.Err()
		})
	})
}
