package widgets

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const TipDelay = 650 * time.Millisecond

type tipRest struct {
	since  time.Time
	bounds ui.Rect
	x, y   float32
	text   string
}

func restFor(target ui.Element) *tipRest {
	return ui.Local(target, "relayouter.tip", func() tipRest { return tipRest{} })
}

// Charts only calculate the value under the cursor. Register the anchor
// before entry as MyGo picks its tooltip from the preceding frame, and
// discard the last point's timestamp as soon as the pointer leaves.
func ChartPointer(c *ui.Context, chart ui.Element) (float32, float32, bool) {
	x, y, over := chart.PointerPosition()
	if !over {
		*restFor(chart) = tipRest{}
		ui.TooltipBase(c, chart, func(tip ui.Element) { tip.Size(0, 0) })
	}
	return x, y, over
}

// MyGo selects the innermost target, handles dismissal and suppresses
// tips behind menus. Its toolbar grace period would otherwise skip the
// delay on the next row. Keep a separate rest time for each target.
func Tip(c *ui.Context, target ui.Element, text string) ui.Element {
	return RawTip(c, target, i18n.T(text))
}

func RawTip(c *ui.Context, target ui.Element, text string) ui.Element {
	return showTip(c, target, text, false)
}

// Keep a multi-line card readable even when the pointer is on its edge
// and the popup flips above it near the bottom of the window.
func CardTip(c *ui.Context, target ui.Element, text string) ui.Element {
	return showTip(c, target, i18n.T(text), true)
}

func showTip(c *ui.Context, target ui.Element, text string, outside bool) ui.Element {
	if text == "" {
		return target
	}
	target.Description(text)
	rest := restFor(target)
	over := target.Hovered()
	var x, y float32
	if over || target.IsDisabled() {
		// PointerPosition on a label makes it an input target, stealing
		// clicks from its surrounding button. Track the window instead.
		x, y, over = c.Root().PointerPosition()
		if over {
			lx, ly, ok := target.WindowToLocal(x, y)
			r := target.Bounds()
			over = ok && lx >= 0 && ly >= 0 && lx < r.W && ly < r.H
		}
	}
	if !over {
		*rest = tipRest{}
	} else {
		bounds := target.Bounds()
		dx, dy := x-rest.x, y-rest.y
		// A filtered list can replace a row at exactly the same position.
		if rest.since.IsZero() || text != rest.text || bounds != rest.bounds || dx*dx+dy*dy > 36 {
			*rest = tipRest{since: c.Now(), bounds: bounds, x: x, y: y, text: text}
			c.After(TipDelay)
		}
	}
	ui.TooltipBase(c, target, func(tip ui.Element) {
		if over {
			if remaining := TipDelay - c.Now().Sub(rest.since); remaining > 0 {
				c.After(remaining)
				tip.Size(0, 0)
				return
			}
		} else if !target.FocusVisible() {
			tip.Size(0, 0)
			return
		}
		if !over {
			tip.AttachTo(target, ui.AnchorBottom, ui.AnchorTop).MarginTop(9)
		} else {
			// Keep the horizontal origin at the pointer. A card excludes
			// its entire height on either side when the bubble flips.
			height, gap := float32(1), float32(18)
			if outside {
				y, height, gap = rest.bounds.Y, rest.bounds.H, 9
			}
			point := ui.Box(c).Absolute().Left(x).Top(y).Size(1, height).IgnoreInput(true)
			tip.AttachTo(point, ui.AnchorBottomLeft, ui.AnchorTopLeft).MarginTop(gap)
		}
		w, h := c.Size()
		tip.AttachEdgeMargin(8).MaxWidth(min(340, w-16)).MaxHeight(h-16).Padding(8, 11).Radius(6).
			Background(Ink).TextColor(Reverse).FontSize(13).Font(c.Theme().Font).
			Children(func() { ui.Text(c, text) })
	})
	return target
}
