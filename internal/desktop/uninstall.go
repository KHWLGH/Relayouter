package desktop

import (
	"context"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/assets"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Use the same single-instance lock as Run. A running desktop will reveal
// its window. A cold review only needs the Agents catalog and its dialogs.
func RunUninstallReview() {
	mygo.App.SetName("Relayouter")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	profile, err := datadir.StartUninstallReview()
	loadStartupLanguage()
	d := newDesktop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.Ctx, d.Section = ctx, "Agents"
	mygo.App.OnSecondInstance(func([]string, string) { d.revealWindow() })
	mygo.App.WhenReady(func() {
		if err != nil {
			mygo.Dialog.Error(i18n.T("无法检查 Agent 接入"), i18n.T(err.Error()))
			mygo.App.Quit()
			return
		}
		widgets.LoadDesign()
		d.applyAppearance()
		work := mygo.Screen.PrimaryDisplay().WorkArea
		d.Win = mygo.NewWindow(mygo.WindowOptions{
			Title: i18n.T("Relayouter 卸载前检查"), BackgroundColor: d.paperColor(),
			Width: min(defaultWidth, work.Width), Height: min(defaultHeight, work.Height),
			MinWidth: min(minWidth, work.Width), MinHeight: min(minHeight, work.Height),
			Content: ui.View(func(c *ui.Context) { d.uninstallView(c, profile) }),
		})
		_ = d.Win.SetIcon(assets.Icon)
		d.Win.OnClose(func(e *mygo.CloseEvent) {
			if d.deferQuit() {
				e.PreventDefault()
			}
		})
		d.Win.OnClosed(func() {
			cancel()
			d.PromptSheet(nil)
		})
		d.Reload()
	})
	if runErr := mygo.App.Run(); runErr != nil {
		log.Print(runErr)
	}
	if err == nil {
		backend.Shutdown()
	}
}

func (d *desktop) uninstallView(c *ui.Context, profile string) {
	c.SetTheme(widgets.WindowTheme)
	_, h := c.Size()
	ui.Column(c).Fill().Background(widgets.Paper).Font(widgets.Tokens.Font.En).PaddingX(24).Children(func() {
		widgets.TitleRow(c, "已接入的 Agent", profile, func() {
			widgets.IconButton(c, "refresh", "重新检测", false, d.Reload).Disabled(d.Saving || d.Agents.Busy)
		})
		widgets.Rule(c)
		widgets.ScrollPage(c, "uninstall", func() {
			ui.Box(c).Height(14)
			widgets.Paragraph(c, "按当前数据目录的记录逐个预览，确认「断开接入」后才会恢复配置。断开也会影响使用同一配置的 Magpie 和其他程序。")
			widgets.Paragraph(c, "要保留的接入可直接跳过。手动接入的客户端请在各自的设置中改回。")
			core.ShowData(d.Reload, c, &d.Agents, d.ConnectedAgents)
		})
		widgets.Rule(c)
		widgets.Row(c, 56).Justify(ui.End).Children(func() {
			widgets.Button(c, "关闭检查窗口", true, mygo.App.Quit).Disabled(d.Saving)
		})
		d.overlays(c, h)
	})
}
