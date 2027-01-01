package widgets

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func Values(labels []string) []NamedValue {
	values := make([]NamedValue, len(labels))
	for i, label := range labels {
		values[i] = NamedValue{Value: label, Name: label}
	}
	return values
}

func Choice(c *ui.Context, title string, ptr *string, items []string) {
	NamedChoice(c, title, ptr, Values(items))
}

func NamedChoice(c *ui.Context, title string, value *string, values []NamedValue) {
	Label(c, title, 14, Body).MarginTop(13).MarginBottom(6)
	choose := func(id string) { *value = id }
	if FitsChoices(c, values, 204) {
		ChoiceBar(c, title, *value, values, false, choose)
		return
	}
	SelectValue(c, title, *value, values, choose).FillWidth()
}

// Measure only short sets. Model and provider catalogs can have thousands
// of entries, and their popovers allocate rows only after a click.
func FitsChoices(c *ui.Context, values []NamedValue, available float32) bool {
	if len(values) < 2 || len(values) > 6 {
		return false
	}
	for _, v := range values {
		width, _ := c.MeasureText(0, ui.Span{Text: i18n.T(v.Name), Size: 13, Font: c.Theme().Font})
		available -= width + 21
	}
	return available >= 6
}

func ChoiceBar(c *ui.Context, key, current string, values []NamedValue, busy bool, choose func(string)) ui.Element {
	return choiceBar(c, key, current, values, busy, choose, false)
}

func ChoiceTabs(c *ui.Context, key, current string, values []NamedValue, choose func(string)) ui.Element {
	return choiceBar(c, key, current, values, false, choose, true).FillWidth()
}

// SheetChoices keeps adjacent controls in one column even when the labels
// use different amounts of space. Long values retain their natural widths.
func SheetChoices(c *ui.Context, key, current string, values []NamedValue, choose func(string)) ui.Element {
	const width = 300
	if !fitsSegments(c, values, width) {
		return ChoiceBar(c, key, current, values, false, choose).PaddingX(0)
	}
	return choiceBar(c, key, current, values, false, choose, true).Width(width)
}

func fitsSegments(c *ui.Context, values []NamedValue, width float32) bool {
	if len(values) < 2 {
		return false
	}
	cell := (width - 2*float32(len(values)-1)) / float32(len(values))
	for _, item := range values {
		w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(item.Name), Font: c.Theme().Font, Size: 13, Weight: 650})
		if w+18 > cell {
			return false
		}
	}
	return true
}

// Align settings that share a control column, including the selected segment.
func SettingChoice(c *ui.Context, key, current string, values []NamedValue, busy bool, width float32, choose func(string)) {
	if width >= SettingControlWidth && len(values) <= 4 && fitsSegments(c, values, SettingControlWidth) {
		choiceBar(c, key, current, values, busy, choose, true).Width(SettingControlWidth)
		return
	}
	SelectValue(c, key, current, values, choose).Width(min(SettingControlWidth, max(112, width))).Disabled(busy)
}

func choiceBar(c *ui.Context, key, current string, values []NamedValue, busy bool, choose func(string), equal bool) ui.Element {
	row := ui.Row(c.Key(key)).Label(i18n.T(key)).AlignItems(ui.Center).Gap(2)
	if equal {
		row.Height(30).Background(Soft).Radius(Tokens.Sizes.CornerRadius)
	} else {
		row.Padding(3)
	}
	return row.Children(func() {
		for _, item := range values {
			segment := Segment(c, key+" "+item.Name, item.Name, item.Value == current, func() {
				if item.Value != current {
					choose(item.Value)
				}
			}).Label(i18n.T(key) + " " + i18n.T(item.Name)).Disabled(busy)
			if equal {
				Flex(segment).Height(30)
			}
		}
	})
}

func SelectValue(c *ui.Context, key, current string, values []NamedValue, change func(string)) ui.Element {
	icon := "switch"
	switch {
	case strings.Contains(key, "排序"):
		icon = "sort"
	case strings.Contains(key, "模型"):
		icon = "model"
	case strings.Contains(key, "策略") || key == "趋势分组":
		icon = "路由组"
	case strings.Contains(key, "趋势") || strings.Contains(key, "指标"):
		icon = "01-Usage"
	case strings.Contains(key, "间隔"):
		icon = "clock"
	}
	return PickValue(c, key, icon, Fallback(NameOf(values, current), "默认"), current, values, change)
}

func PickValue(c *ui.Context, key, icon, title, current string, values []NamedValue, change func(string)) ui.Element {
	b := Tip(c, ui.ButtonBase(c.Key(key)).Label(i18n.T(key)).Cursor(ui.CursorPointer).Height(30).PaddingX(8).Gap(6).Radius(Tokens.Sizes.CornerRadius), i18n.T(key)+"\n"+i18n.T(title))
	p := ui.Local(b, "picker", func() UsagePicker { return UsagePicker{} })
	b.OnClick(func() {
		if p.Open {
			p.Open = false
			return
		}
		options := make([]Item, len(values))
		for i, item := range values {
			options[i] = Item{ID: item.Value, Name: item.Name}
		}
		*p = UsagePicker{Open: true, Focus: true, Options: options, Visible: slices.Clone(options)}
	})
	b.Background(Soft)
	if b.Hovered() || p.Open {
		b.Background(Shade)
	}
	b.Children(func() {
		Icon(c, icon, 15, Body)
		Flex(Label(c, title, 13, Ink))
	})
	if p.Open {
		p.Popup(c, b, key, current, false, true, change)
	}
	return b
}
