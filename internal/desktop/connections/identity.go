package connections

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func identityBar(c *ui.Context, id, icon, name, subtitle string, actions func()) {
	widgets.Row(c, 64).Gap(9).Children(func() {
		widgets.Brand(c, id, icon, 34)
		widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
			widgets.RawTip(c, widgets.RawLabel(c, name, 17, widgets.Ink).FontWeight(680), name)
			widgets.Tip(c, widgets.Label(c, subtitle, 12, widgets.Body), subtitle)
		})
		ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(actions)
	})
}

func identityAction(c *ui.Context, compact bool, icon, title string, run func()) ui.Element {
	if compact {
		return widgets.Quick(c, icon, title, run)
	}
	return widgets.IconButton(c, icon, title, false, run)
}

// Host is also the opaque value used to detect configuration changes.
// Older Magpie versions may include URL user information in that value.
func (p ProviderInfo) DisplayHost() string {
	host := p.Host
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		host = host[i+1:]
	}
	if p.privateHost || host == "" || strings.ContainsAny(host, "/?#\\") || redact.Scrub(host) != host {
		return p.ID
	}
	return host
}

func (d *Manager) providerIdentity(c *ui.Context, p ProviderInfo) {
	_, height := c.Size()
	compact := height < 540 || d.DetailWidth() < 420
	h, logo, title := float32(56), float32(34), float32(18)
	if compact {
		h, logo, title = 48, 30, 16
	}
	widgets.Row(c, h).Gap(8).Children(func() {
		widgets.Brand(c, p.ID, p.Icon, logo)
		widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
			widgets.RawTip(c, widgets.RawLabel(c, p.Name, title, widgets.Ink).FontWeight(700).TruncateMiddle(), p.Name)
			host := p.DisplayHost()
			widgets.RawTip(c, widgets.RawLabel(c, host, 12, widgets.Body).TruncateMiddle(), host)
		})
		ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			d.providerControls(c, p)
		})
	})
}

func providerText(c *ui.Context, text string, size float32, weight int, color ui.Color) {
	line := ui.Text(c, text).FillWidth().FontSize(size).FontWeight(weight).TextColor(color).LineHeight(1.25).MaxLines(2)
	widgets.RawTip(c, line, text)
}

func (d *Manager) providerControls(c *ui.Context, p ProviderInfo) {
	busy := d.Saving || d.Providers.Busy
	width := d.DetailWidth()
	d.Host.PluginActions(c, "provider", p.ID, p.Name)
	button := func(icon, verb, title string, run func()) {
		if width < 350 || icon == "mask" {
			widgets.Quick(c, icon, title, run).Disabled(busy)
			return
		}
		if width < 410 {
			icon = ""
		}
		widgets.Tip(c, widgets.IconButton(c, icon, verb, false, run).Label(i18n.T(title)), title).Disabled(busy)
	}
	button("edit", "编辑", "编辑配置", func() { d.editAddresses(p.ID) })
	if p.login == "" {
		widgets.MoreMenu(c, "供应商更多操作", func(m *ui.Menu) {
			if m.Item(i18n.T("复制供应商")).Chosen() {
				d.copyProvider(p)
			}
			if m.Item(i18n.T("修改供应商 ID")).Chosen() {
				d.renameProvider(p)
			}
			m.Separator()
			if m.Item(i18n.T("删除供应商")).Chosen() {
				d.confirmProviderDelete(p)
			}
		}).Disabled(busy)
	} else {
		button("mask", "隐藏", "隐藏订阅供应商", func() { d.confirmProviderDelete(p) })
	}
	tip := widgets.SwitchText(!p.off) + "供应商"
	if p.offUntil != nil {
		tip = pauseStatus(p.offUntil) + "，点击提前启用"
	}
	if !p.off || p.offUntil != nil {
		widgets.Quick(c.Key(p.ID), "clock", "临时停用供应商", nil).Disabled(busy).PopoverMenuButton(d.pauseMenu(p.Name, func(pause time.Duration) error {
			return p.setEnabled(false, pause)
		}))
	}
	enabled := !p.off
	widgets.Tip(c, widgets.Switch(c.Key("供应商开关"), &enabled).Label(i18n.T("启用供应商")), tip).Disabled(busy).OnChange(func() {
		d.Host.Change("已"+widgets.SwitchText(!p.off)+p.Name, func() error {
			return p.setEnabled(p.off, 0)
		})
	})
}

func (d *Manager) confirmProviderDelete(p ProviderInfo) {
	s := core.Confirmation("删除供应商", "删除「%s」及其上游密钥。引用它的模型和路由组可能无法继续工作。", "删除", p.removeProvider, p.Name)
	if p.login != "" {
		s = core.Confirmation("隐藏订阅供应商", "将「%s」移出供应商列表和网关路由。登录凭据和模型选择会保留，可在「登录订阅」中恢复。", "隐藏", p.removeProvider, p.Name)
	}
	if panel := d.modelPanels[p.ID]; panel != nil && panel.pending() {
		body := s.Body
		s.Body = func(c *ui.Context) {
			body(c)
			if p.login == "" {
				widgets.Paragraph(c, "删除后，这家供应商未保存的模型草稿也会丢失。")
			} else {
				widgets.Paragraph(c, "隐藏后，可重新显示供应商继续编辑，退出应用前请保存草稿。")
			}
			widgets.Button(c, "返回模型草稿", false, func() {
				d.Host.PromptSheet(nil)
				d.selectAccount(p.ID, "")
				d.ProviderTab, d.focusModels = "可用模型", true
			})
		}
		if p.login == "" {
			s.Success = func(string) {
				delete(d.modelPanels, p.ID)
				d.Tell("已删除供应商")
			}
		}
	}
	d.Host.PromptSheet(s)
}

func (p ProviderInfo) removeProvider() error {
	current, err := provider.Find(p.ID)
	if err != nil {
		return err
	}
	if current.ID != p.ID || current.Shown() != p.Name || current.Host() != p.Host || current.Hidden || current.Forgot ||
		(p.Icon != "" && current.Icon != p.Icon) || (current.Account != nil) != (p.login != "") {
		return core.ErrChanged
	}
	if current.Account == nil && !slices.EqualFunc(current.KeyList(), p.Keys, func(a, b provider.KeyInfo) bool {
		return a.ID == b.ID && a.Name == b.Name
	}) {
		return core.ErrChanged
	}
	return provider.Delete(p.ID)
}
