package widgets

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const TipDelay = 850 * time.Millisecond

type tipRest struct {
	since  time.Time
	bounds ui.Rect
	x, y   float32
}

// MyGo selects the innermost target, handles dismissal and suppresses
// tips behind menus. Its toolbar grace period would otherwise skip the
// delay on the next row. Keep a separate rest time for each target.
func Tip(c *ui.Context, target ui.Element, text string) ui.Element {
	if text == "" {
		return target
	}
	target.Description(text)
	rest := ui.Local(target, "relayouter.tip", func() tipRest { return tipRest{} })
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
		rest.since = time.Time{}
	} else {
		bounds := target.Bounds()
		dx, dy := x-rest.x, y-rest.y
		if rest.since.IsZero() || bounds != rest.bounds || dx*dx+dy*dy > 36 {
			*rest = tipRest{c.Now(), bounds, x, y}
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
			// Both coordinates are in content DIPs, including list scrolling
			// and window zoom. Let MyGo flip the bubble at window edges.
			point := ui.Box(c).Absolute().Left(x).Top(y).Size(1, 1).IgnoreInput(true)
			tip.AttachTo(point, ui.AnchorBottomLeft, ui.AnchorTopLeft).MarginTop(18).AttachEdgeMargin(6)
		} else if !target.FocusVisible() {
			tip.Size(0, 0)
			return
		}
		w, h := c.Size()
		tip.MaxWidth(min(340, w-16)).MaxHeight(h-16).Padding(6, 9).Radius(6).
			Background(Ink).TextColor(Reverse).FontSize(13).Font(c.Theme().Font).
			Children(func() { ui.Text(c, text) })
	})
	return target
}
