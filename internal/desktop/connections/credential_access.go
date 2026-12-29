package connections

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Only one row owns a read, including while it is still in flight. Each
// click gets a new owner, even when reopening the same key immediately.
type credentialRead struct {
	id     string
	cancel context.CancelFunc
	value  string
	until  time.Time
}

func (v *credentialList) hide() {
	if r := v.read; r != nil {
		r.cancel()
		r.value = ""
		v.read = nil
	}
}

func readCredentials(ctx context.Context, client magpieapi.Client, p ProviderInfo, keys []provider.KeyInfo) (string, error) {
	if len(keys) == 0 {
		return "", core.ErrChanged
	}
	if len(keys) == 1 {
		if _, err := currentKey(p, keys[0]); err != nil {
			return "", err
		}
	} else {
		if err := currentKeyList(p); err != nil {
			return "", err
		}
		if slices.EqualFunc(keys, p.Keys, sameKey) {
			return client.AllProviderKeys(ctx, p.ID, keys)
		}
	}
	// A filtered selection must never request the unselected values.
	values := make([]string, 0, len(keys))
	for _, k := range keys {
		key, err := client.ProviderKey(ctx, p.ID, k.ID)
		if err != nil {
			return "", err
		}
		if provider.Mask(key) != k.Masked {
			return "", core.ErrChanged
		}
		values = append(values, key)
	}
	return strings.Join(values, "\n"), ctx.Err()
}

func (d *Manager) accessKeys(v *credentialList, p ProviderInfo, keys []provider.KeyInfo, copyOnly bool) {
	v.hide()
	if d.Win == nil || d.Saving || d.Providers.Busy || !d.Host.Showing(nil) || len(keys) == 0 || !copyOnly && len(keys) != 1 {
		return
	}
	ctx, cancel := context.WithCancel(d.Ctx)
	r := &credentialRead{cancel: cancel}
	if !copyOnly {
		r.id = keys[0].ID
	}
	v.read = r
	catalog := d.Providers.Data
	selected, search, sub, tab := d.ProviderMenu.Selected, d.ProviderMenu.Search, d.Sub, d.ProviderTab
	go func() {
		key, err := readCredentials(ctx, magpieapi.Local, p, keys)
		if ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			if v.read != r || ctx.Err() != nil {
				return
			}
			if d.Providers.Data != catalog || d.Saving || d.Providers.Busy || !d.Host.Showing(nil) ||
				d.Section != "03-Providers" || d.Sub != sub || d.ProviderTab != tab || !d.Win.IsFocused() ||
				d.ProviderMenu.Selected != selected || d.ProviderMenu.Search != search {
				v.hide()
				return
			}
			if err != nil {
				v.hide()
				d.Tell(core.ErrorText(err))
				return
			}
			if copyOnly {
				v.hide()
				d.copyCredential(key)
				return
			}
			r.value, r.until = key, time.Now().Add(30*time.Second)
		})
	}()
}

func (d *Manager) copyCredential(value string) {
	if err := mygo.Clipboard.Write(transfer.TextData(value), mygo.ClipboardOptions{Concealed: true}); err != nil {
		d.Tell("无法写入剪贴板，请重试")
		return
	}
	d.Tell("已复制到剪贴板")
}

func (d *Manager) keyAccessButtons(c *ui.Context, v *credentialList, p ProviderInfo, k provider.KeyInfo) {
	busy := d.Saving || d.Providers.Busy
	if v.read != nil && v.read.id == k.ID {
		widgets.Quick(c, "mask", "隐藏密钥", v.hide)
	} else {
		widgets.Quick(c, "reveal", "查看密钥明文", func() { d.accessKeys(v, p, []provider.KeyInfo{k}, false) }).Disabled(busy)
	}
	widgets.Quick(c, "copy", "复制密钥", func() { d.accessKeys(v, p, []provider.KeyInfo{k}, true) }).Disabled(busy)
}

func (v *credentialList) showKey(c *ui.Context, k provider.KeyInfo) {
	r := v.read
	if r == nil || r.id != k.ID {
		return
	}
	if r.value == "" {
		widgets.Label(c, "正在读取…", 12, widgets.Body).MarginBottom(6)
		return
	}
	if left := time.Until(r.until); left > 0 {
		c.After(left)
	} else {
		v.hide()
		return
	}
	// Plain text is deliberately not selectable: the explicit copy action
	// marks the clipboard as confidential, including on Windows.
	ui.Column(c).FillWidth().Padding(8).MarginBottom(6).Background(widgets.Soft).Radius(5).Children(func() {
		ui.Text(c, r.value).FillWidth().Font(widgets.Tokens.Font.Mo).FontSize(13).TextColor(widgets.Ink).LineHeight(1.45)
	})
}
