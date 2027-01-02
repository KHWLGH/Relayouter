package widgets

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// The fold is a virtual row. Visible contains only actual option indices,
// so no placeholder can accidentally reach a caller's save callback.
type modelFold struct {
	at     int
	models []int
}

func (p *ModelPicker) foldSame(query string) {
	p.fold = modelFold{models: p.fold.models[:0]}
	if query != "" || p.group == modelStars || p.group == modelRecent {
		return
	}
	items := p.Visible[:0]
	for _, idx := range p.Visible {
		m := p.Rows[idx]
		if m.Same && m.Value != p.current {
			if len(p.fold.models) == 0 {
				p.fold.at = len(items)
			}
			p.fold.models = append(p.fold.models, idx)
			continue
		}
		items = append(items, idx)
	}
	if len(p.fold.models) == 0 {
		return
	}
	// Place the alternatives after the Agent's own models for this vendor,
	// or at the position of the first folded option in a filtered group.
	first := p.Rows[p.fold.models[0]]
	for i, idx := range items {
		m := p.Rows[idx]
		if m.Group == first.Group || first.Vendor != "" && strings.EqualFold(m.Vendor, first.Vendor) {
			p.fold.at = i + 1
		}
	}
	p.Visible = items
	if p.unfold {
		p.Visible = slices.Insert(p.Visible, p.fold.at, p.fold.models...)
	}
}

func (p *ModelPicker) lineCount() int {
	if len(p.fold.models) > 0 {
		return len(p.Visible) + 1
	}
	return len(p.Visible)
}

func (p *ModelPicker) lineOf(i int) int {
	if len(p.fold.models) > 0 && i >= p.fold.at {
		return i + 1
	}
	return i
}

func (p *ModelPicker) isFold(line int) bool {
	return len(p.fold.models) > 0 && line == p.fold.at
}

// optionAt is called only for selectable lines.
func (p *ModelPicker) optionAt(line int) int {
	if len(p.fold.models) > 0 && line > p.fold.at {
		line--
	}
	return p.Visible[line]
}

func (p *ModelPicker) toggleFold() {
	at, ids := p.fold.at, p.fold.models
	if len(ids) == 0 {
		return
	}
	if p.unfold {
		p.Visible = slices.Delete(p.Visible, at, at+len(ids))
	} else {
		p.Visible = slices.Insert(p.Visible, at, ids...)
	}
	p.Cursor, p.Focus, p.unfold = at, true, !p.unfold
	p.list.ScrollIntoView(at)
}

var foldOpen = Symbol("M5 9l7 7 7-7")
var foldClosed = Symbol("M9 5l7 7-7 7")

func (p *ModelPicker) foldRow(c *ui.Context, height float32) {
	m := p.Rows[p.fold.models[0]]
	label := i18n.F("同一账号的网关模型（%d）", len(p.fold.models))
	tip := i18n.T("这些模型使用当前 Agent 登录的账号，展开后可选择通过网关调用。")
	if m.Account != "" {
		tip = m.Account + "\n" + tip
	}
	btn := RawTip(c, Action(c, "same-account", p.toggleFold).Label(label).FillWidth().Height(height).Gap(6).PaddingX(5).KeepFocus(), tip)
	p.hover(btn, p.fold.at)
	if p.Cursor == p.fold.at {
		btn.Background(SelectedFill).Border(1, Line)
	}
	btn.Children(func() {
		modelIcon(c, m.Group, m.Icon)
		if m.Account != "" && height >= 39 {
			Flex(ui.Column(c)).Gap(1).Children(func() {
				RawLabel(c, label, 13, Ink).TruncateMiddle()
				RawLabel(c, m.Account, 12, Body).TruncateMiddle()
			})
		} else {
			Flex(RawLabel(c, label, 13, Ink)).TruncateMiddle()
			if m.Account != "" {
				RawLabel(c, m.Account, 12, Body).MaxWidthPercent(36).TruncateMiddle()
			}
		}
		icon := foldClosed
		if p.unfold {
			icon = foldOpen
		}
		ui.Icon(c, icon).Size(15, 15).TextColor(Body)
	})
}
