package connections

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func identityBar(c *ui.Context, id, icon, name, subtitle string, actions func()) {
	widgets.Row(c, 64).PaddingX(10).Gap(9).Background(widgets.Soft).Radius(10).Children(func() {
		widgets.Brand(c, id, icon, 34)
		widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
			widgets.Tip(c, widgets.Label(c, name, 17, widgets.Ink).FontWeight(680), name)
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

func (d *Manager) confirmProviderDelete(p ProviderInfo) {
	if p.login != "" {
		d.Host.Confirm("隐藏 "+p.Name, "将此订阅移出供应商列表和网关路由。登录凭据和模型选择会保留，可在「登录订阅」中恢复。", "隐藏", p.removeProvider)
		return
	}
	d.Host.Confirm("删除 "+p.Name, "删除「"+p.Name+"」及其上游密钥。引用它的模型和路由组可能无法继续工作。", "删除", p.removeProvider)
}

func (p ProviderInfo) removeProvider() error {
	current, err := provider.Find(p.ID)
	if err != nil {
		return err
	}
	if current.ID != p.ID || current.Shown() != p.Name || current.Host() != p.Host || (current.Account != nil) != (p.login != "") {
		return core.ErrChanged
	}
	if current.Account == nil && !slices.EqualFunc(current.KeyList(), p.Keys, func(a, b provider.KeyInfo) bool {
		return a.ID == b.ID && a.Name == b.Name
	}) {
		return core.ErrChanged
	}
	return provider.Delete(p.ID)
}
