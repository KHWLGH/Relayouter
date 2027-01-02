package desktop

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Machine preferences keep their original storage and side effects while
// sharing the category rows and search results with Magpie settings.
func (d *desktop) LocalSetting(c *ui.Context, field preferences.Preference, width float32) {
	switch field.Key {
	case "windowZoom":
		widgets.SettingRow(c).Gap(8).Children(func() {
			widgets.Flex(widgets.Label(c, field.Title, 14, widgets.Ink))
			ui.Row(c).Width(widgets.SettingControlWidth).AlignItems(ui.Center).Gap(5).Children(func() {
				widgets.Tip(c, widgets.Button(c, "−", false, func() { d.stepZoom(-1) }).Size(28, 30).PaddingX(4).Disabled(d.zoomPercent == zoomSteps[0]), "缩小   Ctrl −")
				widgets.Tip(c, ui.ButtonBase(c.Key(field.Title)).Label(i18n.T(field.Title)).Size(64, 30).Border(1, widgets.Line).Radius(widgets.Tokens.Sizes.CornerRadius).Cursor(ui.CursorPointer),
					"选择缩放比例   Ctrl + / − / 0").PopoverMenuButton(d.zoomMenu).Children(func() {
					widgets.Label(c, fmt.Sprintf("%d%%  ⌄", d.zoomPercent), 13, widgets.Ink)
				})
				widgets.Tip(c, widgets.Button(c, "＋", false, func() { d.stepZoom(1) }).Size(28, 30).PaddingX(4).Disabled(d.zoomPercent == zoomSteps[len(zoomSteps)-1]), "放大   Ctrl +")
				widgets.Flex(widgets.Button(c, "恢复默认窗口", false, d.resetWindow)).PaddingX(5).Height(30).MarginLeft(4)
			})
		})
		widgets.Rule(c)
	case "startAtLogin":
		widgets.SwitchRow(c, field.Title, d.openAtLogin, false, func(enabled bool) {
			err := mygo.App.SetOpenAtLogin(enabled)
			d.refreshLoginItem()
			if err != nil {
				d.Tell("无法更新系统启动项，" + err.Error())
			} else if d.openAtLogin != enabled {
				d.Tell("系统未应用启动项更改，请检查任务管理器中的启动应用")
			}
		})
	case "closeToTray":
		d.localToggle(c, field.Title, &d.quitOnClose)
	case "autoGateway":
		d.localToggle(c, field.Title, &d.manualGateway)
	case "autoPrices":
		d.networkSwitch(c, field.Title, d.network.Prices, func(on bool) {
			d.network.Prices = on
			d.updatePriceTask()
		})
	case "autoFX":
		d.networkSwitch(c, field.Title, !d.network.DisableFX, func(on bool) {
			d.network.DisableFX = !on
			d.applyNetwork()
		})
	case "egress":
		d.networkSwitch(c, field.Title, d.network.Region, func(on bool) {
			d.network.Region = on
			d.applyNetwork()
		})
	case "allowCodexRestart":
		d.codexRestartSetting(c, field.Title)
	case "resourceSync":
		widgets.SwitchRow(c, field.Title, !d.PauseResourceSync.Load(), false, func(enabled bool) {
			d.PauseResourceSync.Store(!enabled)
			d.SavePreferences()
		})
		ui.Text(c, i18n.T("内置网关在 WSL 唤醒或工作树变化时同步全库分配，每天发布记忆摘要。")).FontSize(13).TextColor(widgets.Body).FillWidth().MarginY(8).PaddingX(widgets.SettingInset)
	case "refreshEvery":
		widgets.SettingRow(c).Gap(10).Children(func() {
			widgets.Flex(ui.Text(c, i18n.T(field.Title)).Font(c.Theme().Font).FontSize(14).TextColor(widgets.Ink))
			current := widgets.Fallback(d.Options.RefreshEvery, "5")
			widgets.SelectValue(c, "本机用量检查间隔", current, refreshChoices, d.setRefreshEvery).Width(field.PickerWidth(c, width))
		})
		ui.Text(c, d.refreshHint()).FontSize(13).TextColor(widgets.Body).FillWidth().MarginY(8).PaddingX(widgets.SettingInset)
		widgets.Rule(c)
	}
}

func (d *desktop) codexRestartSetting(c *ui.Context, title string) {
	locked := backend.CodexRestartLocked()
	widgets.SwitchRow(c, title, d.allowCodexRestart && !locked, locked, func(enabled bool) {
		d.allowCodexRestart = enabled
		d.SavePreferences()
		if d.prefError != "" {
			d.allowCodexRestart = false
		}
		backend.AllowCodexRestart(d.allowCodexRestart)
	})
	hint := "接入或断开后，可在当前任务完成时手动重启 Codex。"
	if locked {
		hint = "环境变量 RELAYOUTER_NO_CODEX_RESTART 已关闭自动重启。"
	} else if d.allowCodexRestart {
		hint = "接入或断开时，内置网关可能重启本机其他配置目录的 Codex 后台服务。"
	}
	ui.Text(c, i18n.T(hint)).FontSize(13).TextColor(widgets.Body).FillWidth().MarginY(8).PaddingX(widgets.SettingInset)
}
