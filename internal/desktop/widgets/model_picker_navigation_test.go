package widgets

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestModelPickerWrapHoverAndGroupReset(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	var saved []int
	p := ModelPicker{Focus: true}
	p.Bind([]ModelOption{
		{Value: "", Reset: true, Name: "默认", Label: "重置"},
		{Value: "a/one", Key: "a/one", Group: "a", GroupName: "Alpha", Name: "One", Label: "first"},
		{Value: "b/two", Key: "b/two", Group: "b", GroupName: "Beta", Name: "Two", Label: "second"},
		{Value: "c/off", Key: "c/off", Group: "c", GroupName: "Inactive", Name: "Off", Label: "blocked", Disabled: true},
	}, "")
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			p.View(c, ModelView{Name: "模型", Width: 590, Height: 330, Choose: func(i int) { saved = append(saved, i) }})
		})
	}, 590, 330)
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Key(0, ui.KeyEnter)
	if len(saved) != 0 || p.Cursor != 3 {
		t.Fatal("Ctrl+P or locked item", p.Cursor, saved)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Ctrl, ui.KeyN)
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(saved, []int{0, 1}) {
		t.Fatal("wrap or Ctrl+N", saved)
	}
	r, ok := tt.Find("second")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Move(r.X+30, r.Y+r.H/2)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(saved, []int{0, 1, 2, 1}) {
		t.Fatal("hover or keyboard after hover", saved)
	}
	if err := tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(p.Visible, []int{0, 2}) {
		t.Fatal("reset missing from group", p.Visible)
	}
}
