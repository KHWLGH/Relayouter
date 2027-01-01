package desktop

import (
	"fmt"
	"math"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Match Magpie's window_rule.go and textsize.go in logical pixels. MyGo
// already handles display DPI. User zoom applies only to the view.
const (
	defaultWidth, defaultHeight = 660, 600
	minWidth, minHeight         = 560, 420
	railWidth                   = 52
)

var zoomSteps = []int{80, 90, 100, 110, 115, 120, 125, 150}

func validZoom(percent int) int {
	if slices.Contains(zoomSteps, percent) {
		return percent
	}
	return 100
}

// Keep the content area at least as wide as the compact window when the
// translated navigation needs more room.
func navigationRail() float32 {
	switch i18n.Lang() {
	case "de":
		return 88
	case "en", "ja", "ko":
		return 78
	case "zh-TW":
		return 62
	}
	return railWidth
}

func (d *desktop) sidebarWidth(width float32) float32 {
	rail := navigationRail()
	if d.preferTopNav || width < minWidth+rail {
		return 0
	}
	return rail
}

func (d *desktop) toggleRail(width float32) {
	d.preferTopNav = d.sidebarWidth(width) > 0
	if width < minWidth+navigationRail() {
		// Make room on an explicit toggle, but allow resizing back to the top bar.
		target := math.Ceil(float64(minWidth+navigationRail()) * float64(d.zoomPercent) / 100)
		d.fitWindow(false, int(target))
	}
	d.SavePreferences()
}

func (d *desktop) initialWindow(work mygo.Rectangle) mygo.WindowOptions {
	width, height := defaultWidth, defaultHeight
	if d.savedWidth >= minWidth && d.savedHeight >= minHeight {
		width, height = d.savedWidth, d.savedHeight
	}
	// Zooming out keeps the same resize limits. Zooming in grows them.
	mw := max(minWidth, minWidth*d.zoomPercent/100)
	mh := max(minHeight, minHeight*d.zoomPercent/100)
	if work.Width > 0 {
		width, mw = min(width, work.Width), min(mw, work.Width)
	}
	if work.Height > 0 {
		height, mh = min(height, work.Height), min(mh, work.Height)
	}
	return mygo.WindowOptions{
		Title: "Relayouter", Width: max(width, mw), Height: max(height, mh),
		MinWidth: mw, MinHeight: mh,
		TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, TitleBarHeight: widgets.CaptionHeight,
	}
}

func (d *desktop) fitWindow(reset bool, requestedWidth int) {
	if d.Win == nil {
		return
	}
	if reset && d.Win.IsMaximized() {
		d.Win.Unmaximize()
	}
	b := d.Win.Bounds()
	work := mygo.Screen.DisplayMatching(b).WorkArea
	opts := d.initialWindow(work)
	d.Win.SetMinimumSize(opts.MinWidth, opts.MinHeight)
	if d.Win.IsMaximized() || d.Win.IsFullScreen() {
		return
	}
	width := max(opts.MinWidth, min(requestedWidth, work.Width))
	if !reset && b.Width >= width && b.Height >= opts.MinHeight {
		return
	}
	b.Width, b.Height = max(b.Width, width), max(b.Height, opts.MinHeight)
	if reset {
		b.Width, b.Height = opts.Width, opts.Height
	}
	b.X = max(work.X, min(b.X, work.X+work.Width-b.Width))
	b.Y = max(work.Y, min(b.Y, work.Y+work.Height-b.Height))
	d.Win.SetBounds(b)
}

func (d *desktop) resetWindow() {
	d.savedWidth, d.savedHeight, d.zoomPercent = 0, 0, 100
	d.preferTopNav = false
	d.fitWindow(true, 0)
	d.SavePreferences()
}

func (d *desktop) setZoom(percent int) {
	if percent == d.zoomPercent {
		return
	}
	d.zoomPercent = validZoom(percent)
	d.fitWindow(false, 0)
	d.SavePreferences()
}

func (d *desktop) stepZoom(step int) {
	i := slices.Index(zoomSteps, d.zoomPercent)
	d.setZoom(zoomSteps[min(len(zoomSteps)-1, max(0, i+step))])
}

func (d *desktop) zoomMenu(m *ui.Menu) {
	for _, percent := range zoomSteps {
		if m.Item(fmt.Sprintf("%d%%", percent)).Checked(d.zoomPercent == percent).Chosen() {
			d.setZoom(percent)
		}
	}
	m.Separator()
	if m.Item(i18n.T("恢复默认窗口") + "  660 × 600").Chosen() {
		d.resetWindow()
	}
}

func (d *desktop) applyZoom(c *ui.Context) {
	w, h := c.Size()
	// Work from window DIPs on every frame, including the second layout
	// pass after SetZoom. A small work area can cap the preferred scale.
	w = float32(math.Round(float64(w * c.Zoom())))
	h = float32(math.Round(float64(h * c.Zoom())))
	scale := min(float32(d.zoomPercent)/100, w/minWidth, h/minHeight)
	if scale > 0 {
		c.SetZoom(scale)
	}
}
