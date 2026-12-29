package inspector

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type promptStyle struct {
	light, dark ui.Color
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
var promptStyles = map[string]promptStyle{
	gateway.PartSystem:   {ui.Hex("#313948"), ui.Hex("#E0E4ED")},
	gateway.PartTools:    {ui.Hex("#28768E"), ui.Hex("#77C4DB")},
	gateway.PartSkills:   {ui.Hex("#81599B"), ui.Hex("#CE9BE4")},
	gateway.PartMemory:   {ui.Hex("#906A1C"), ui.Hex("#E4C56E")},
	gateway.PartFiles:    {ui.Hex("#377C65"), ui.Hex("#76C6A3")},
	gateway.PartResults:  {ui.Hex("#B35628"), ui.Hex("#F3A77C")},
	gateway.PartChat:     {ui.Hex("#405CA2"), ui.Hex("#97AFFF")},
	gateway.PartUpstream: {ui.Hex("#69717C"), ui.Hex("#A2A9B1")},
	"":                   {ui.Hex("#DDDEDC"), ui.Hex("#3B3C3D")},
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

func paintPart(p *ui.Painter, r ui.Rect, kind string, emphasis partEmphasis) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	fill := partColor(p, kind)
	if emphasis == mutedPart {
		fill = fill.Mix(widgets.Soft, .72)
	}
	p.Fill(r, fill, 1.3)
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
