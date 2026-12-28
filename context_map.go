package main

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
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
	for _, tile := range tiles {
		t := tile.rect
		rect := ui.Rect{X: b.X + t.X*b.W, Y: b.Y + t.Y*b.H, W: max(0, t.W*b.W-2), H: max(0, t.H*b.H-2)}
		if rect.W == 0 || rect.H == 0 {
			continue
		}
		color := partColor(tile.kind)
		if !focus.matches(tile.promptCell) {
			color = ink.Alpha(.055)
		}
		p.Fill(rect, color, 2)
		if focus.active && focus.matches(tile.promptCell) {
			p.Stroke(rect, ink, 2, 1.6)
		}
		if rect.W >= 72 && rect.H >= 24 && focus.matches(tile.promptCell) {
			text := ink
			switch tile.kind {
			case gateway.PartSystem, gateway.PartTools, gateway.PartSkills:
				text = reverse
			}
			p.Text(rect.X+8, rect.Y+5, partNames[tile.kind], 12, text)
		}
	}
}

type promptLine struct {
	part  *gateway.PromptPart
	index int
}

func (l promptLine) tokens() int { return l.part.Items[l.index].Tokens }

// A recorded prompt is immutable. Reuse the layout on pointer moves,
// scrolling, and switching between the two visualizations.
type promptLayout struct {
	prompt       *gateway.Prompt
	parts        []gateway.PromptPart
	kinds        []namedValue
	all, visible []promptLine
	kind         string
	cells        *[gridCount]promptCell
	tiles        []promptTile
}

func (d *desktop) preparePrompt(r requestPrompt) {
	if d.contentsRoute != r.point.ID {
		d.contentsRoute = r.point.ID
		d.contentsLimit = 0
	}
	view := &d.promptLayout
	if view.prompt != r.prompt {
		p := r.prompt
		*view = promptLayout{prompt: p, parts: p.Parts, kinds: []namedValue{{"", "全部"}}}
		if p.Window > p.Tokens {
			view.parts = append(slices.Clip(p.Parts), gateway.PromptPart{Tokens: p.Window - p.Tokens})
		}
		for i := range p.Parts {
			part := &p.Parts[i]
			if len(part.Items) == 0 || part.Kind == gateway.PartUpstream {
				continue
			}
			view.kinds = append(view.kinds, namedValue{part.Kind, fallback(partNames[part.Kind], part.Kind)})
			for j := range part.Items {
				view.all = append(view.all, promptLine{part, j})
			}
		}
		slices.SortStableFunc(view.all, func(a, b promptLine) int { return cmp.Compare(b.tokens(), a.tokens()) })
		if !slices.ContainsFunc(view.kinds, func(v namedValue) bool { return v.value == d.contentsKind }) {
			d.contentsKind = ""
		}
		view.visible = view.all
	}
	if view.kind != d.contentsKind {
		view.kind = d.contentsKind
		view.visible = view.all
		if view.kind != "" {
			view.visible = nil
			for _, line := range view.all {
				if line.part.Kind == view.kind {
					view.visible = append(view.visible, line)
				}
			}
		}
	}
	if d.options.ContextMap {
		if view.tiles == nil {
			view.tiles = mapTiles(view.parts)
		}
	} else if view.cells == nil {
		cells := promptCells(view.prompt)
		view.cells = &cells
	}
}

func promptEntry(it gateway.PromptItem) gateway.PromptEntry {
	return gateway.PromptEntry{Name: it.Name, Tag: it.Tag, Tokens: it.Tokens, N: it.N}
}

func (d *desktop) promptContents(c *ui.Context, r requestPrompt, focus *promptHighlight) {
	kinds, rows := d.promptLayout.kinds, d.promptLayout.visible
	if len(kinds) == 1 {
		return
	}
	rule(c)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(18).PaddingY(12).Children(func() {
		ui.Row(c).Gap(10).Shrink(0).AlignItems(ui.Center).Children(func() {
			heading(c, "内容明细")
			label(c, number(len(rows)), 14, body)
		})
		flex(ui.Row(c)).Justify(ui.End).Wrap().Gap(4).Children(func() {
			for _, k := range kinds {
				tabControl(c, "筛选内容 "+k.name, k.name, d.contentsKind == k.value, func() {
					d.contentsKind = k.value
					d.contentsLimit = 0
				})
			}
		})
	})
	limit := max(8, d.contentsLimit)
	for _, v := range rows[:min(len(rows), limit)] {
		it := v.part.Items[v.index]
		name := promptItemName(promptEntry(it))
		if it.N > 1 && it.Tag != "turns" && it.Tag != "more" {
			name += fmt.Sprintf(" × %d", it.N)
		}
		key := fmt.Sprintf("查看内容 %s %d", v.part.Kind, v.index)
		b := action(c, key, func() { d.openPromptItem(r.point, *v.part, v.index) }).FillWidth().Height(44).Gap(13)
		cell := promptCell{v.part.Kind, v.index}
		if b.Hovered() {
			*focus = promptHighlight{cell, true}
		}
		if focus.active && focus.matches(cell) {
			b.Background(shade)
		}
		b.Children(func() {
			ui.Box(c).Size(10, 10).Background(partColor(v.part.Kind))
			label(c, fallback(partNames[v.part.Kind], v.part.Kind), 13, body).Width(68)
			flex(label(c, name, 14, ink)).Tooltip(name)
			ui.Column(c).Width(112).Children(func() { meter(c, float64(it.Tokens)/float64(max(1, rows[0].tokens())), 4) })
			label(c, number(it.Tokens), 14, ink).Font(tokens.Font.Mo).Width(85).TextAlign(ui.End)
			icon(c, "next", 14, body)
		})
	}
	if len(rows) > 8 {
		title := fmt.Sprintf("显示全部 %d 项", len(rows))
		if limit > 8 {
			title = "收起"
		}
		button(c, title, false, func() {
			if limit > 8 {
				d.contentsLimit = 0
			} else {
				d.contentsLimit = len(rows)
			}
		}).MarginY(10)
	}
}
