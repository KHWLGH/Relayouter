package desktop

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// A single missing price goes straight to its editor. For several models
// the same searchable list as the filters shows the largest spenders first.
func (d *desktop) PricePicker(c *ui.Context, anchor ui.Element, counts func() map[string]int) {
	const key = "未计价模型"
	anchor.Cursor(ui.CursorPointer).OnClick(func() {
		if d.Picker.Key == key && d.Picker.Open {
			d.Picker = widgets.UsagePicker{}
			return
		}
		usage := counts()
		options := make([]widgets.Item, 0, len(usage))
		for model, n := range usage {
			if model != "" {
				options = append(options, widgets.Item{ID: model, Name: model, Note: widgets.ShortNum(n) + " Token"})
			}
		}
		switch len(options) {
		case 0:
			d.Tell("未记录可设置价格的模型名称")
		case 1:
			d.ModelPrice(options[0].ID)
		default:
			slices.SortFunc(options, func(a, b widgets.Item) int {
				return cmp.Or(cmp.Compare(usage[b.ID], usage[a.ID]), cmp.Compare(a.ID, b.ID))
			})
			d.Picker = widgets.UsagePicker{Key: key, Open: true, Focus: true, Options: options, Visible: slices.Clone(options)}
		}
	})
	if d.Picker.Key == key && d.Picker.Open {
		d.Picker.Popup(c, anchor, key, "", false, true, d.ModelPrice)
	}
}
