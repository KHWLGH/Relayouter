package connections

import (
	"context"
	"reflect"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Both buttons own the same read. Only the active controls in this window
// can consume its result, even if the same key is reopened immediately.
type gatewayKeyTarget struct {
	id, masked, sub, selected, search string
	visibility                        uint64
	view                              *GatewayView
	sheet                             *core.Sheet
}

type gatewayCopy struct {
	target  gatewayKeyTarget
	cancel  context.CancelFunc
	pending <-chan string
	reveal  bool
	value   string
	until   time.Time
}

func (b *gatewayCopy) Close() error {
	if b.cancel != nil {
		b.cancel()
	}
	*b = gatewayCopy{}
	return nil
}

func gatewayKeySlot(c *ui.Context) **gatewayCopy {
	return ui.Local(c.Root(), "gateway-copy", func() *gatewayCopy { return nil })
}

func (b *gatewayCopy) start(parent context.Context, window ui.Services, target gatewayKeyTarget, k Caller, reveal bool) {
	ctx, cancel := context.WithCancel(parent)
	result := make(chan string, 1)
	*b = gatewayCopy{target: target, cancel: cancel, pending: result, reveal: reveal}
	go func() {
		if ctx.Err() != nil {
			return
		}
		value, err := k.update("copy-key", access.Change{})
		if ctx.Err() != nil {
			return
		}
		if err != nil || value == "" || access.Masked(value) != k.Masked {
			value = ""
		}
		result <- value
		window.Invalidate()
	}()
}

// Consume on the UI thread, after checking focus, selection and the
// owning sheet. A canceled read's channel is never reused.
func (b *gatewayCopy) poll(c *ui.Context, d *Manager) {
	select {
	case value := <-b.pending:
		b.pending = nil
		switch {
		case value == "":
			message := "无法复制密钥，请刷新后重试"
			if b.reveal {
				message = "无法查看密钥，请刷新后重试"
			}
			b.Close()
			d.Tell(message)
		case !b.reveal:
			b.Close()
			d.copyCredential(value)
		default:
			b.value, b.until = value, c.Now().Add(30*time.Second)
		}
	default:
	}
	if b.value != "" {
		if left := b.until.Sub(c.Now()); left > 0 {
			c.After(left)
		} else {
			b.Close()
		}
	}
}

func (d *Manager) gatewayCopyButton(c *ui.Context, k Caller, sheet *core.Sheet) {
	actions := ui.Row(c.Key("网关密钥访问 " + k.ID)).AlignItems(ui.Center).Gap(4).Shrink(0)
	owner := ui.Local(actions, "read", func() gatewayCopy { return gatewayCopy{} })
	latest := gatewayKeySlot(c)
	target := gatewayKeyTarget{
		id: k.ID, masked: k.Masked, sheet: sheet, sub: d.Sub,
		selected: d.keyMenu.Selected, search: d.keyMenu.Search,
		visibility: d.keyVisibility,
	}
	if sheet == nil {
		target.view = d.Gate.Data
	} else {
		// A creation result owns its redacted row while the list reloads.
		actions.MarginY(8)
	}
	busy := d.Saving || sheet == nil && d.Gate.Busy || k.ID == "" || k.Masked == ""
	if owner.cancel != nil {
		if busy || owner.target != target || d.Section != "Gateway" || !d.Host.Showing(sheet) ||
			c.WindowHidden() || !c.WindowActive() || actions.FocusLeft() || d.Picker.Open ||
			d.Win != nil && !d.Win.IsFocused() || d.Ctx.Err() != nil {
			owner.Close()
		} else {
			owner.poll(c, d)
		}
	}
	window := c.Services()
	read := func(reveal bool) {
		if busy || d.Section != "Gateway" || !d.Host.Showing(sheet) || !reveal && d.Win == nil {
			return
		}
		if *latest != nil {
			(*latest).Close()
		}
		*latest = owner
		owner.start(d.Ctx, window, target, k, reveal)
	}
	actions.Children(func() {
		if sheet != nil || d.Sub == "网关密钥" {
			icon, label := "reveal", "查看密钥明文"
			if owner.reveal {
				icon, label = "mask", "隐藏密钥"
			}
			// Keep the same focus target when the eye switches to "hide".
			eye := widgets.IconAction(c, icon, "网关密钥显隐", func() {
				if owner.reveal {
					owner.Close()
				} else {
					read(true)
				}
			})
			widgets.Tip(c, eye.Label(i18n.T(label)), label).Disabled(busy)
		}
		copyKey := func() { read(false) }
		switch {
		case sheet != nil:
			widgets.Button(c, "复制完整密钥", true, copyKey).Disabled(busy)
		case d.Sub != "网关密钥":
			widgets.Quick(c, "copy", "复制密钥 "+k.Name, copyKey).Disabled(busy)
		case d.DetailWidth() < 420:
			widgets.Quick(c, "copy", "复制密钥", copyKey).Disabled(busy)
		default:
			widgets.IconButton(c, "copy", "复制密钥", false, copyKey).Disabled(busy)
		}
	})
}

func gatewayKeyValue(c *ui.Context, k Caller, sheet *core.Sheet) {
	b := *gatewayKeySlot(c)
	if b == nil || !b.reveal || b.target.sheet != sheet || b.target.id != k.ID || b.target.masked != k.Masked {
		return
	}
	if b.value == "" {
		widgets.Label(c, "正在读取…", 12, widgets.Body).MarginBottom(6)
		return
	}
	// Only the explicit copy action uses the confidential clipboard.
	ui.Column(c).FillWidth().Shrink(0).Padding(8).MarginBottom(6).Background(widgets.Soft).Radius(5).Children(func() {
		ui.Text(c, b.value).AccessHidden(true).FillWidth().Font(widgets.Tokens.Font.Mo).FontSize(13).TextColor(widgets.Ink).LineHeight(1.45)
	})
}

func (k Caller) matchesGatewayView(view *GatewayView) bool {
	if view == nil {
		return false
	}
	current, ok := view.Callers[k.ID]
	return ok && reflect.DeepEqual(current.Key, k.Key)
}

func (d *Manager) showSecret(k Caller) {
	s := &core.Sheet{Title: "保存网关密钥"}
	view := d.Gate.Data
	awaitingSave := d.Gate.Busy || !k.matchesGatewayView(view)
	stale := false
	s.Body = func(c *ui.Context) {
		if latest := d.Gate.Data; !stale && latest != view {
			view = latest
			stale = view != nil && !k.matchesGatewayView(view)
			// Let the list catch up with this save. Later rotations can
			// preserve both ID and mask, so retire reads on every refresh.
			read := *gatewayKeySlot(c)
			if read != nil && read.target.sheet == s && (stale || !awaitingSave) {
				read.Close()
			}
			awaitingSave = awaitingSave && view == nil
		}
		if stale {
			widgets.Paragraph(c, "网关密钥已变更或删除，请在网关密钥页重新查看。")
			return
		}
		widgets.RawKeyValue(c, i18n.T("应用名称"), k.Name)
		widgets.KeyValue(c, "密钥", k.Masked)
		d.gatewayCopyButton(c, k, s)
		gatewayKeyValue(c, k, s)
		widgets.Rule(c)
		widgets.Paragraph(c, "明文显示 30 秒。可随时在网关密钥页重新查看或复制。")
	}
	d.Host.PromptSheet(s)
}
