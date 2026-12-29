package inspector

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type promptPattern uint8

const (
	solidPart promptPattern = iota
	horizontalPart
	verticalPart
	risingPart
	fallingPart
)

type promptStyle struct {
	light, dark ui.Color
	pattern     promptPattern
}

type partEmphasis uint8

const (
	normalPart partEmphasis = iota
	mutedPart
	focusedPart
)

func (f promptHighlight) emphasis(cell promptCell) partEmphasis {
	if !f.active {
		return normalPart
	}
	if f.kind == cell.kind && (f.item < 0 || cell.item < 0 || f.item == cell.item) {
		return focusedPart
	}
	return mutedPart
}

// Keep the same mark at every scale, from a single cell to a map tile.
// The neutral outlined mark belongs only to unused context.
var promptStyles = map[string]promptStyle{
	gateway.PartSystem:   {ui.Hex("#313948"), ui.Hex("#E0E4ED"), solidPart},
	gateway.PartTools:    {ui.Hex("#28768E"), ui.Hex("#77C4DB"), horizontalPart},
	gateway.PartSkills:   {ui.Hex("#81599B"), ui.Hex("#CE9BE4"), fallingPart},
	gateway.PartMemory:   {ui.Hex("#906A1C"), ui.Hex("#E4C56E"), verticalPart},
	gateway.PartFiles:    {ui.Hex("#377C65"), ui.Hex("#76C6A3"), solidPart},
	gateway.PartResults:  {ui.Hex("#B35628"), ui.Hex("#F3A77C"), risingPart},
	gateway.PartChat:     {ui.Hex("#405CA2"), ui.Hex("#97AFFF"), solidPart},
	gateway.PartUpstream: {ui.Hex("#69717C"), ui.Hex("#A2A9B1"), horizontalPart},
	"":                   {ui.Hex("#E3E4E2"), ui.Hex("#353637"), solidPart},
}

func partColor(p *ui.Painter, kind string) ui.Color {
	style, ok := promptStyles[kind]
	if !ok {
		return widgets.Body
	}
	if p.Theme().Dark {
		return style.dark
	}
	return style.light
}

func partTexture(p *ui.Painter, r ui.Rect, pattern promptPattern, ink ui.Color) {
	if pattern == solidPart || min(r.W, r.H) < 4 {
		return
	}
	// Keep strokes inside their mark, including narrow adjacent tiles.
	var lines ui.Path
	x, y, w, h := r.X+1, r.Y+1, r.W-2, r.H-2
	step := min(float32(9), max(5, min(w, h)/4))
	switch pattern {
	case horizontalPart:
		for dy := float32(2); dy < h; dy += step {
			lines.MoveTo(x, y+dy).LineTo(x+w, y+dy)
		}
	case verticalPart:
		for dx := float32(2); dx < w; dx += step {
			lines.MoveTo(x+dx, y).LineTo(x+dx, y+h)
		}
	case risingPart, fallingPart:
		for d := float32(3); d < w+h; d += step {
			x1, x2 := max(0, d-h), min(d, w)
			y1, y2 := d-x1, d-x2
			if pattern == fallingPart {
				y1, y2 = h-y1, h-y2
			}
			lines.MoveTo(x+x1, y+y1).LineTo(x+x2, y+y2)
		}
	}
	p.StrokePath(&lines, 1.2, ink)
}

func paintPart(p *ui.Painter, r ui.Rect, kind string, emphasis partEmphasis) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	fill := partColor(p, kind)
	edge := widgets.Dim
	if emphasis == mutedPart {
		fill = fill.Mix(widgets.Soft, .72)
		edge = edge.Mix(widgets.Soft, .75)
	}
	p.Fill(r, fill, 1.3)
	if kind == "" {
		edge = edge.Mix(fill, .53)
		if emphasis == focusedPart {
			edge = widgets.Body
		}
		p.Stroke(r, edge, 1.3, 1)
		return
	}
	partTexture(p, r, promptStyles[kind].pattern, fill.Mix(widgets.Reverse, .58))
	if emphasis == focusedPart {
		p.Stroke(r, widgets.Ink, 1.3, min(1.8, min(r.W, r.H)*.12))
	}
}

func partSwatch(c *ui.Context, kind string) {
	ui.Box(c).Size(14, 14).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		paintPart(p, r, kind, normalPart)
	})
}

// All rows read the final hover in Draw, after both the legend and the
// ranking have been built. A legend row represents every item of its kind.
func linkPromptRow(row ui.Element, cell promptCell, focus *promptHighlight) {
	if row.Hovered() {
		*focus = promptHighlight{cell, true}
	}
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if focus.emphasis(cell) != focusedPart {
			return
		}
		accent := partColor(p, cell.kind)
		if cell.kind == "" {
			accent = widgets.Body
		}
		p.Fill(r, accent.Alpha(.15), 4)
		p.Fill(ui.Rect{X: r.X, Y: r.Y + 4, W: 3, H: r.H - 8}, accent, 1.5)
	})
}
