package desktop

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/assets"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Reuse the desktop's async sheets without starting its settings, tray,
// gateway or background jobs. Closing this window leaves the choice open.
func openFirstStorage(s datadir.State, ready func(*mygo.Window)) {
	widgets.LoadDesign()
	d := newDesktop()
	d.applyAppearance()
	ctx, cancel := context.WithCancel(context.Background())
	d.Ctx = ctx
	work := mygo.Screen.PrimaryDisplay().WorkArea
	d.Win = mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("为 Relayouter 选择数据目录"), BackgroundColor: d.paperColor(),
		Width: min(600, work.Width), Height: min(510, work.Height),
		MinWidth: min(500, work.Width), MinHeight: min(450, work.Height),
		Content: ui.View(func(c *ui.Context) {
			d.firstStorageView(c, s, func(string) { ready(d.Win) })
		}),
	})
	_ = d.Win.SetIcon(assets.Icon)
	stopTheme := mygo.Theme.OnUpdated(d.applyAppearance)
	stopReveal := mygo.App.OnSecondInstance(func([]string, string) { d.revealWindow() })
	d.Win.OnClose(func(e *mygo.CloseEvent) {
		if d.Saving {
			e.PreventDefault()
		}
	})
	d.Win.OnClosed(func() {
		stopReveal()
		stopTheme()
		cancel()
		d.PromptSheet(nil)
	})
}

func (d *desktop) firstStorageView(c *ui.Context, s datadir.State, done func(string)) {
	c.SetTheme(widgets.WindowTheme)
	_, height := c.Size()
	ui.Column(c).Fill().Background(widgets.Paper).Font(widgets.Tokens.Font.En).PaddingX(28).Children(func() {
		widgets.Scroll(c).Children(func() {
			ui.Column(c).FillWidth().PaddingTop(26).Shrink(0).Children(func() {
				d.FirstStorage(c, s, done)
			})
		})
		widgets.Rule(c)
		widgets.Row(c, 60).Gap(10).Children(func() {
			widgets.Flex(ui.Text(c, i18n.T("取消后，下次启动时再选择。"))).Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).MaxLines(2)
			widgets.Button(c, "取消并退出", false, func() { d.Win.Close() })
		})
		if d.Dialog != nil {
			d.renderDialog(c, height)
		} else if c.Shortcut(0, ui.KeyEscape) {
			d.Win.Close()
		}
	})
}
