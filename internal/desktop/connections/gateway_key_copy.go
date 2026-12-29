package connections

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// The button owns its request. A copy on any other row of the same window
// cancels it, as does removing the button or hiding the window.
type gatewayCopy struct {
	cancel context.CancelFunc
}

func (b *gatewayCopy) Close() error {
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	return nil
}

func (d *Manager) gatewayCopyButton(c *ui.Context, k Caller, sheet *core.Sheet) {
	var button ui.Element
	switch {
	case sheet != nil:
		button = widgets.Button(c, "复制完整密钥", true, nil)
	case d.Sub == "网关密钥":
		button = widgets.IconButton(c, "copy", "复制密钥", false, nil)
	default:
		button = widgets.Quick(c, "copy", "复制密钥 "+k.Name, nil)
	}

	owner := ui.Local(button, k.ID, func() gatewayCopy { return gatewayCopy{} })
	latest := ui.Local(c.Root(), "gateway-copy", func() *gatewayCopy { return nil })
	busy := d.Saving || sheet == nil && d.Gate.Busy
	if owner.cancel != nil && (busy || c.WindowHidden() || !c.WindowActive() || !d.Host.Showing(sheet)) {
		owner.Close()
	}
	button.Disabled(busy).OnClick(func() {
		if d.Win == nil || !d.Host.Showing(sheet) {
			return
		}
		if *latest != nil {
			(*latest).Close()
		}
		ctx, cancel := context.WithCancel(d.Ctx)
		owner.cancel, *latest = cancel, owner
		view, sub := d.Gate.Data, d.Sub
		selected, search := d.keyMenu.Selected, d.keyMenu.Search
		go func() {
			value, err := k.update("copy-key", access.Change{})
			if ctx.Err() != nil {
				return
			}
			d.Win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				owner.Close()
				*latest = nil
				if d.Section != "Gateway" || d.Sub != sub || !d.Host.Showing(sheet) || !d.Win.IsFocused() || d.Saving ||
					sheet == nil && (view != d.Gate.Data || d.Gate.Busy || d.keyMenu.Selected != selected || d.keyMenu.Search != search) {
					return
				}
				if err != nil || value == "" || access.Masked(value) != k.Masked {
					d.Tell("无法复制密钥，请刷新后重试")
					return
				}
				d.copyCredential(value)
			})
		}()
	})
}

func (d *Manager) showSecret(k Caller) {
	s := &core.Sheet{Title: "保存网关密钥"}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "应用", k.Name)
		widgets.KeyValue(c, "密钥", k.Masked)
		widgets.Rule(c)
		widgets.Paragraph(c, "可随时在网关密钥页重新复制。")
		d.gatewayCopyButton(c, k, s)
	}
	d.Host.PromptSheet(s)
}
