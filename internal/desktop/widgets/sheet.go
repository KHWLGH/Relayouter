package widgets

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func Pending(c *ui.Context, message string) {
	Row(c, 54).Gap(9).Center().Children(func() {
		ui.Spinner(c).Size(16, 16).TextColor(Body)
		Label(c, message, 14, Body)
	})
}

// DetailHeader identifies the object inside a sheet with a generic title.
// Long names and state labels stay accessible even at the minimum window size.
func DetailHeader(c *ui.Context, icon, title, subtitle, status string) {
	Row(c, 62).Gap(12).Children(func() {
		if icon != "" {
			if Icons[icon] == nil {
				icon = "details"
			}
			ui.Box(c).Size(38, 38).Shrink(0).Background(Soft).Radius(9).Center().Children(func() {
				Icon(c, icon, 22, Ink)
			})
		}
		Flex(ui.Column(c)).Gap(4).Children(func() {
			Tip(c, Label(c, title, 17, Ink).FontWeight(700), title)
			if subtitle != "" {
				Tip(c, Label(c, subtitle, 13, Body), subtitle)
			}
		})
		if status != "" {
			ui.Row(c).MaxWidthPercent(32).PaddingX(9).Height(25).Center().Radius(12).Background(Shade).Children(func() {
				Tip(c, Label(c, status, 13, Ink).MinWidth(0), status)
			})
		}
	})
	Rule(c)
}

// FormSection keeps the hint next to the inputs it explains. Allow the
// description to wrap rather than clipping instructions in compact windows.
func FormSection(c *ui.Context, title, hint string) {
	Heading(c, title).MarginTop(19).MarginBottom(5)
	if hint != "" {
		ui.Text(c, i18n.T(hint)).FillWidth().Font(c.Theme().Font).FontSize(13).LineHeight(1.5).TextColor(Body).MarginBottom(5)
	}
}
