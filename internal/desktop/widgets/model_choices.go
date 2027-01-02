package widgets

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// PickModel keeps the caller's exact choices, including field-specific
// defaults. A dialog for routes must not inherit an Agent's visibility.
func PickModel(c *ui.Context, key, icon, title, current string, values []NamedValue, change func(string)) ui.Element {
	return modelButton(c, key, icon, title, current, values, nil, change, nil)
}

// PickModels adds several new members together in selection order.
func PickModels(c *ui.Context, key, icon, title string, values []NamedValue, add func([]string)) ui.Element {
	return modelButton(c, key, icon, title, "", values, nil, nil, add)
}

// PickModelRows lets a member picker keep source names, badges and brand icons.
func PickModelRows(c *ui.Context, key, icon, title string, rows []ModelOption, add func([]string)) ui.Element {
	return modelButton(c, key, icon, title, "", nil, rows, nil, add)
}

type modelButtonState struct {
	ModelPicker
	choices []NamedValue
}

func modelButton(c *ui.Context, key, icon, title, current string, values []NamedValue, supplied []ModelOption, change func(string), add func([]string)) ui.Element {
	b := Tip(c, ui.ButtonBase(c.Key(key)).Label(i18n.T(key)).Cursor(ui.CursorPointer).Height(30).PaddingX(8).Gap(6).Radius(Tokens.Sizes.CornerRadius), i18n.T(key)+"\n"+i18n.T(title))
	p := ui.Local(b, "picker", func() modelButtonState { return modelButtonState{} })
	b.OnClick(func() {
		if p.Open {
			p.Open = false
			return
		}
		*p = modelButtonState{ModelPicker: ModelPicker{Open: true, Focus: true}, choices: slices.Clone(values)}
		if add != nil {
			p.selected = []string{}
		}
		if supplied != nil {
			p.Bind(slices.Clone(supplied), current)
			return
		}
		rows := make([]ModelOption, len(values))
		for i, opt := range values {
			title := Fallback(opt.Name, opt.Value)
			row := ModelOption{Value: opt.Value, Name: title}
			if group, _, ok := strings.Cut(opt.Value, "/"); ok && group != "" {
				row.Group, row.GroupName, row.Key = group, group, opt.Value
				if group == "group" || group == "auto" {
					row.Group, row.GroupName = ModelRoutes, i18n.T("路由组")
				}
				if title != opt.Value {
					row.Source = opt.Value
				}
			} else {
				row.Name = i18n.T(title)
			}
			rows[i] = row
		}
		p.Bind(rows, current)
	})
	b.Background(Soft)
	if b.Hovered() || p.Open {
		b.Background(Shade)
	}
	b.Children(func() {
		if icon != "" {
			Icon(c, icon, 15, Body)
		}
		Flex(Label(c, title, 13, Ink)).TruncateMiddle()
	})
	if p.Open && (!slices.Equal(p.choices, values) || values == nil && !slices.Equal(p.Rows, supplied) || current != p.current) {
		p.Open = false
	}
	if p.Open {
		p.Popup(c, b, ModelView{Name: key, Current: current, Choose: func(i int) {
			if opt := p.Rows[i]; opt.Value != current {
				change(opt.Value)
			}
		}}, add)
	}
	return b
}
