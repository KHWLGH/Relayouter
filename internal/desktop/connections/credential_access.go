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
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type credentialNavigation struct {
	selected, search, sub, tab, modelQuery string
	visibility                             uint64
}

func (d *Manager) credentialNavigation() credentialNavigation {
	return credentialNavigation{
		selected: d.ProviderMenu.Selected, search: d.ProviderMenu.Search,
		sub: d.Sub, tab: d.ProviderTab, modelQuery: d.modelQuery,
		visibility: d.keyVisibility,
	}
}

func (d *Manager) canReadCredentials() bool {
	return d.Section == "03-Providers" && !d.Saving && !d.Providers.Busy && d.Host.Showing(nil) &&
		!d.Picker.Open && !d.focusModels && (d.Win == nil || d.Win.IsFocused()) && d.Ctx.Err() == nil
}

type credentialResult struct {
	value string
	err   error
}

// Each click owns a separate result channel, even when reopening the
// same key immediately. Only the focused action can consume its result.
type credentialRead struct {
	id       string
	nav      credentialNavigation
	copyOnly bool
	cancel   context.CancelFunc
	pending  <-chan credentialResult
	value    string
	until    time.Time
}

func (v *credentialList) hide() {
	if r := v.read; r != nil {
		r.cancel()
		*r = credentialRead{}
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

func (d *Manager) accessKeys(window ui.Services, v *credentialList, p ProviderInfo, keys []provider.KeyInfo, copyOnly bool) {
	v.hide()
	if !d.canReadCredentials() || copyOnly && d.Win == nil || len(keys) == 0 || !copyOnly && len(keys) != 1 {
		return
	}
	ctx, cancel := context.WithCancel(d.Ctx)
	pending := make(chan credentialResult, 1)
	v.read = &credentialRead{
		id: keys[0].ID, nav: d.credentialNavigation(), copyOnly: copyOnly,
		cancel: cancel, pending: pending,
	}
	go func() {
		key, err := readCredentials(ctx, magpieapi.Local, p, keys)
		if ctx.Err() != nil {
			return
		}
		pending <- credentialResult{value: key, err: err}
		window.Invalidate()
	}()
}

func (d *Manager) pollCredential(c *ui.Context, v *credentialList, button ui.Element) {
	r := v.read
	if button.FocusLeft() {
		v.hide()
		return
	}
	select {
	case result := <-r.pending:
		r.pending = nil
		switch {
		case result.err != nil:
			v.hide()
			d.ReportError(result.err)
		case r.copyOnly:
			v.hide()
			d.copyCredential(result.value)
		default:
			r.value, r.until = result.value, c.Now().Add(30*time.Second)
		}
	default:
	}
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
	window := c.Services()
	active := v.read != nil && v.read.id == k.ID
	reveal := active && !v.read.copyOnly
	icon, label := "reveal", "查看密钥明文"
	if reveal {
		icon, label = "mask", "隐藏密钥"
	}
	eye := widgets.IconAction(c, icon, "上游密钥显隐", func() {
		if reveal {
			v.hide()
		} else {
			d.accessKeys(window, v, p, []provider.KeyInfo{k}, false)
		}
	})
	widgets.Tip(c, eye.Label(i18n.T(label)), label).Disabled(busy)
	copyKey := widgets.Quick(c, "copy", "复制密钥", func() {
		d.accessKeys(window, v, p, []provider.KeyInfo{k}, true)
	}).Disabled(busy)
	if reveal {
		d.pollCredential(c, v, eye)
	} else if active {
		d.pollCredential(c, v, copyKey)
	}
}

func (v *credentialList) showKey(c *ui.Context, k provider.KeyInfo) {
	r := v.read
	if r == nil || r.copyOnly || r.id != k.ID {
		return
	}
	if r.value == "" {
		widgets.Label(c, "正在读取…", 12, widgets.Body).MarginBottom(6)
		return
	}
	c.After(r.until.Sub(c.Now()))
	// Plain text is deliberately not selectable: the explicit copy action
	// marks the clipboard as confidential, including on Windows.
	ui.Column(c).FillWidth().Padding(8).MarginBottom(6).Background(widgets.Soft).Radius(5).Children(func() {
		ui.Text(c, r.value).AccessHidden(true).FillWidth().Font(widgets.Tokens.Font.Mo).FontSize(13).TextColor(widgets.Ink).LineHeight(1.45)
	})
}
