package inspector

import (
	"cmp"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// A tile belongs to a single item, or to its whole category when the
// items would be too small to select. Coordinates are fractions of the map.
type promptTile struct {
	promptCell
	weight int
	rect   ui.Rect
}

// Group near half the remaining weight and divide along the longer edge.
// Recursive splits keep each category together and preserve token areas.
func splitTiles(tiles []promptTile, rect ui.Rect) {
	if len(tiles) == 0 {
		return
	}
	if len(tiles) == 1 {
		tiles[0].rect = rect
		return
	}
	total := 0
	for _, t := range tiles {
		total += t.weight
	}
	i, first := 1, tiles[0].weight
	for i < len(tiles)-1 && 2*first+tiles[i].weight <= total {
		first += tiles[i].weight
		i++
	}
	fraction := float32(first) / float32(total)
	a, b := rect, rect
	if rect.W >= rect.H {
		a.W = rect.W * fraction
		b.W, b.X = rect.W-a.W, rect.X+a.W
	} else {
		a.H = rect.H * fraction
		b.H, b.Y = rect.H-a.H, rect.Y+a.H
	}
	splitTiles(tiles[:i], a)
	splitTiles(tiles[i:], b)
}

func mapTiles(parts []gateway.PromptPart) []promptTile {
	tiles := make([]promptTile, 0, len(parts))
	for i, part := range parts {
		if part.Tokens > 0 {
			tiles = append(tiles, promptTile{promptCell: promptCell{kind: part.Kind, item: i}, weight: part.Tokens})
		}
	}
	slices.SortStableFunc(tiles, func(a, b promptTile) int { return cmp.Compare(b.weight, a.weight) })
	splitTiles(tiles, ui.Rect{W: 1, H: 1})
	var out []promptTile
	for _, t := range tiles {
		p := parts[t.item]
		t.item = -1
		area := t.rect.W * t.rect.H
		if area < .04 || len(p.Items) < 2 {
			if len(p.Items) == 1 {
				t.item = 0
			}
			out = append(out, t)
			continue
		}
		group := make([]promptTile, 0, len(p.Items))
		rest := 0
		for j, it := range p.Items {
			if it.Tokens <= 0 {
				continue
			}
			if area*float32(it.Tokens)/float32(p.Tokens) < .008 || len(group) >= 10 {
				rest += it.Tokens
				continue
			}
			group = append(group, promptTile{promptCell: promptCell{kind: p.Kind, item: j}, weight: it.Tokens})
		}
		if rest > 0 {
			group = append(group, promptTile{promptCell: t.promptCell, weight: rest})
		}
		if len(group) == 0 {
			out = append(out, t)
			continue
		}
		splitTiles(group, t.rect)
		out = append(out, group...)
	}
	return out
}

func tileAt(tiles []promptTile, x, y float32) promptCell {
	for _, t := range tiles {
		r := t.rect
		if x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H {
			return t.promptCell
		}
	}
	return promptCell{item: -1}
}

func paintMap(p *ui.Painter, b ui.Rect, tiles []promptTile, focus promptHighlight) {
	// A grouped tile only represents the items without their own tile.
	hasItem := focus.active && focus.item >= 0 && slices.ContainsFunc(tiles, func(t promptTile) bool {
		return t.promptCell == focus.promptCell
	})
	for _, tile := range tiles {
		t := tile.rect
		w, h := t.W*b.W, t.H*b.H
		inset := min(1, min(w, h)*.1)
		rect := ui.Rect{X: b.X + t.X*b.W + inset, Y: b.Y + t.Y*b.H + inset, W: w - 2*inset, H: h - 2*inset}
		emphasis := focus.emphasis(tile.promptCell)
		if hasItem && tile.item < 0 {
			emphasis = mutedPart
		}
		paintPart(p, rect, tile.kind, emphasis)
		name := partNames[tile.kind]
		labelWidth := float32(utf8.RuneCountInString(name)) * 12
		if name == "" || rect.W < labelWidth+14 || rect.H < 24 || emphasis == mutedPart {
			continue
		}
		text := widgets.Reverse
		if tile.kind == "" {
			text = widgets.Ink
		}
		if promptStyles[tile.kind].pattern != solidPart {
			p.Fill(ui.Rect{X: rect.X + 4, Y: rect.Y + 3, W: labelWidth + 6, H: 18}, partColor(p, tile.kind), 2)
		}
		p.Text(rect.X+7, rect.Y+5, name, 12, text)
	}
}

type promptLine struct {
	Part  *gateway.PromptPart
	index int
}

func (l promptLine) Tokens() int { return l.Part.Items[l.index].Tokens }

// A recorded prompt is immutable. Reuse the layout on pointer moves,
// scrolling, and switching between the two visualizations.
type promptLayout struct {
	prompt       *gateway.Prompt
	parts        []gateway.PromptPart
	kinds        []widgets.NamedValue
	all, Visible []promptLine
	kind         string
	Cells        *[gridCount]promptCell
	Tiles        []promptTile
}

func (d *Inspector) PreparePrompt(r RequestPrompt) {
	if d.contentsRoute != r.Point.ID {
		d.contentsRoute = r.Point.ID
		d.contentsLimit = 0
	}
	view := &d.PromptLayout
	if view.prompt != r.Prompt {
		p := r.Prompt
		*view = promptLayout{prompt: p, parts: p.Parts, kinds: []widgets.NamedValue{{Value: "", Name: "全部"}}}
		if p.Window > p.Tokens {
			view.parts = append(slices.Clip(p.Parts), gateway.PromptPart{Tokens: p.Window - p.Tokens})
		}
		for i := range p.Parts {
			part := &p.Parts[i]
			if len(part.Items) == 0 || part.Kind == gateway.PartUpstream {
				continue
			}
			view.kinds = append(view.kinds, widgets.NamedValue{Value: part.Kind, Name: widgets.Fallback(partNames[part.Kind], part.Kind)})
			for j := range part.Items {
				view.all = append(view.all, promptLine{part, j})
			}
		}
		slices.SortStableFunc(view.all, func(a, b promptLine) int { return cmp.Compare(b.Tokens(), a.Tokens()) })
		if !slices.ContainsFunc(view.kinds, func(v widgets.NamedValue) bool { return v.Value == d.ContentsKind }) {
			d.ContentsKind = ""
		}
		view.Visible = view.all
	}
	if view.kind != d.ContentsKind {
		view.kind = d.ContentsKind
		view.Visible = view.all
		if view.kind != "" {
			view.Visible = nil
			for _, line := range view.all {
				if line.Part.Kind == view.kind {
					view.Visible = append(view.Visible, line)
				}
			}
		}
	}
	if d.Options.ContextMap {
		if view.Tiles == nil {
			view.Tiles = mapTiles(view.parts)
		}
	} else if view.Cells == nil {
		cells := promptCells(view.prompt)
		view.Cells = &cells
	}
}

func promptEntry(it gateway.PromptItem) gateway.PromptEntry {
	return gateway.PromptEntry{Name: it.Name, Tag: it.Tag, Tokens: it.Tokens, N: it.N}
}

func (d *Inspector) promptContents(c *ui.Context, r RequestPrompt, focus *promptHighlight) {
	kinds, rows := d.PromptLayout.kinds, d.PromptLayout.Visible
	if len(kinds) == 1 || len(rows) == 0 {
		return
	}
	widgets.Rule(c)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).PaddingY(12).Children(func() {
		ui.Row(c).Gap(10).Shrink(0).AlignItems(ui.Center).Children(func() {
			widgets.Heading(c, "内容明细")
			widgets.Label(c, widgets.Number(len(rows)), 14, widgets.Body)
		})
		widgets.Flex(ui.Row(c)).Justify(ui.End).Wrap().Gap(2).Children(func() {
			for _, k := range kinds {
				widgets.TabControl(c, "筛选内容 "+k.Name, k.Name, d.ContentsKind == k.Value, func() {
					d.ContentsKind = k.Value
					d.contentsLimit = 0
				})
			}
		})
	})
	limit := max(8, d.contentsLimit)
	meterWidth := min(146, max(64, d.ContentWidth*.16))
	valueWidth := max(70, float32(len(widgets.Number(rows[0].Tokens())))*9)
	for _, v := range rows[:min(len(rows), limit)] {
		it := v.Part.Items[v.index]
		name := promptItemName(promptEntry(it))
		if it.N > 1 && it.Tag != "turns" && it.Tag != "more" {
			name += fmt.Sprintf(" × %d", it.N)
		}
		key := fmt.Sprintf("查看内容 %s %d", v.Part.Kind, v.index)
		b := widgets.Action(c, key, func() { d.openPromptItem(r.Point, *v.Part, v.index) }).FillWidth().Height(40).Gap(8).PaddingLeft(8)
		cell := promptCell{v.Part.Kind, v.index}
		linkPromptRow(b, cell, focus)
		b.Children(func() {
			partSwatch(c, v.Part.Kind)
			widgets.Label(c, widgets.Fallback(partNames[v.Part.Kind], v.Part.Kind), 13, widgets.Body).Width(60).Shrink(0)
			widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Ink)), name)
			ui.Box(c).Size(meterWidth, 8).Shrink(0).Background(widgets.Shade).Radius(2).Draw(func(p *ui.Painter, rect ui.Rect) {
				rect.W *= float32(it.Tokens) / float32(max(1, rows[0].Tokens()))
				paintPart(p, rect, cell.kind, normalPart)
			})
			widgets.Label(c, widgets.Number(it.Tokens), 14, widgets.Ink).Font(widgets.Tokens.Font.Mo).Width(valueWidth).Shrink(0).TextAlign(ui.End)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	}
	if len(rows) > 8 {
		title := fmt.Sprintf("显示全部 %d 项", len(rows))
		if limit > 8 {
			title = "收起"
		}
		widgets.Button(c, title, false, func() {
			if limit > 8 {
				d.contentsLimit = 0
			} else {
				d.contentsLimit = len(rows)
			}
		}).MarginY(10)
	}
}
