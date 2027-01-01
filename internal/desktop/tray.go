package desktop

import (
	"github.com/egoist/mygo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/assets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *desktop) closeToTray() bool {
	return d.tray != nil && !d.quitOnClose && !d.quitting
}

func (d *desktop) revealWindow() {
	if d.Win == nil || d.quitting {
		return
	}
	if d.prepareMainView != nil {
		d.prepareMainView()
	}
	if d.trayPanel != nil {
		d.trayPanel.Close()
	}
	if backgroundAutomation {
		return
	}
	d.Win.Show()
	// Windows can apply a launcher's SW_HIDE to the first ShowWindow
	// call even when the user requested the window from the tray.
	if !d.Win.IsVisible() {
		d.Win.Show()
	}
	if d.Win.IsMinimized() {
		d.Win.Restore()
	}
	d.Win.Focus()
}

func (d *desktop) installTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "Relayouter", Icon: assets.Icon, ToolTip: "Relayouter"})
	if err != nil {
		d.Tell("无法创建系统托盘，关闭窗口将退出程序")
		return
	}
	d.tray = tray
	tray.OnClick(func() {
		if d.refreshDisplay(settings.RefWhole()).Tray == "window" {
			d.revealWindow()
		} else if d.trayPanel != nil {
			d.trayPanel.Close()
		} else {
			click := mygo.Screen.CursorScreenPoint()
			d.openPanel(false, &click)
		}
	})
	d.updateTray()
	// MyGo on Windows displays the menu immediately after this callback.
	tray.OnRightClick(d.updateTray)
}

func (d *desktop) GatewayStatus() string {
	switch {
	case d.GatewayBusy && d.Running != nil:
		return "网关正在停止"
	case d.GatewayBusy:
		return "正在检查网关"
	case d.Running != nil:
		return "内置网关运行中"
	case d.externalGateway:
		return "其他进程正在提供网关"
	case d.GatewayRetrying:
		return "等待网关端口释放"
	case d.GatewayFailure != "":
		return "网关启动失败"
	default:
		return "网关未运行"
	}
}

func trayAction(label string, run func()) *mygo.MenuItem {
	return &mygo.MenuItem{Label: i18n.T(label), Click: func(*mygo.MenuItem, *mygo.Window) { run() }}
}

func (d *desktop) fromTray(fn func()) func() {
	open := func() {
		if d.quitting {
			return
		}
		d.revealWindow()
		if fn != nil && d.Dialog == nil && !d.Saving {
			d.commands = false
			fn()
		}
	}
	return func() {
		// A flyout can only be destroyed after its input frame finishes.
		if d.Win != nil {
			d.Win.Update(open)
		} else {
			open()
		}
	}
}

func (d *desktop) updateTray() {
	if d.tray == nil {
		return
	}
	d.QuotaChanged()
	d.tray.SetMenu(mygo.NewMenu(d.trayItems()))
}

func (d *desktop) trayItems() []*mygo.MenuItem {
	items := []*mygo.MenuItem{
		trayAction("打开 Relayouter", d.revealWindow),
		trayAction("快速面板", func() { d.openPanel(false, nil) }),
		trayAction("切换模型", func() { d.openPanel(true, nil) }),
	}
	if d.Win != nil && d.Win.IsVisible() && !d.Win.IsMinimized() {
		items = append(items, trayAction("隐藏到托盘", d.Win.Hide))
	}
	items = append(items, mygo.Separator())
	for _, tab := range []string{"概览", "额度", "请求", "会话", "上下文"} {
		items = append(items, trayAction(tab, d.fromTray(func() { d.SelectTab(tab) })))
	}
	items = append(items, mygo.Separator(),
		trayAction(i18n.T(d.GatewayStatus())+"  "+gateway.Addr(), d.fromTray(func() { d.Visit("Gateway", "") })),
		trayAction("复制 OpenAI 兼容地址", func() { d.CopyText(gateway.URL() + "/v1") }))
	if !d.GatewayBusy && !d.externalGateway {
		if d.Running != nil {
			items = append(items, trayAction("停止本机网关", d.StopGateway))
		} else {
			items = append(items, trayAction("启动网关", d.StartGateway))
		}
	}
	items = append(items, mygo.Separator(),
		trayAction("托盘设置", d.fromTray(func() { d.OpenSettings("托盘") })),
		trayAction("通用设置", d.fromTray(func() { d.OpenSettings("通用") })),
		trayAction("关于与更新", d.fromTray(func() { d.OpenSettings("关于与更新") })),
		trayAction("退出 Relayouter", mygo.App.Quit))
	return items
}
