package widgets

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func TestPickerKeepsUserNames(t *testing.T) {
	LoadDesign()
	i18n.Set("en")
	t.Cleanup(func() { i18n.Set("zh") })
	for _, kind := range []string{"项目", "Agent", "供应商", "标签", "模型"} {
		p := &UsagePicker{}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(WindowTheme)
			ui.Row(c).FillWidth().Height(38).Children(func() {
				p.Field(c, kind, "current", "设置", false, func() []Item {
					return []Item{{ID: "other", Name: "通用", Note: "全部"}}
				}, func(string) {})
			})
		}, 390, 360)
		if err := tt.Click("设置"); err != nil {
			t.Fatalf("translated user-supplied %s: %v", kind, err)
		}
		if !tt.HasText("通用") || !tt.HasText("全部") {
			t.Fatalf("translated the option or note for %s: %v", kind, tt.Texts())
		}
	}
}
