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

func TestModelPickerPopupFitsBothPanes(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	rows := []ModelOption{
		{Value: "a/main", Name: "GPT-6.3-Astra", Group: "a", GroupName: "OpenAI", Source: "OpenAI · 网关", Badge: "922K"},
		{Value: "b/other", Name: "GPT-6.3 Astra", Group: "b", GroupName: "Example API", Source: "Example API · 网关", Badge: "1.05M", Tier: ModelTier{Agent: "test"}},
		{Value: "c/test", Name: "deepseek-flash", Group: "c", GroupName: "DeepSeek"},
		{Value: "d/end", Name: "Qwen4 35B-A3B", Group: "d", GroupName: "Last provider"},
	}
	for i := range rows {
		rows[i].Key = rows[i].Value
	}
	for _, size := range [][3]int{{560, 420, 182}, {560, 420, 222}, {900, 610, 182}, {1120, 820, 90}, {1120, 820, 740}, {720, 480, 240}} {
		p := ModelPicker{}
		p.Bind(rows, "a/main")
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(WindowTheme)
			ui.Column(c).Fill().PaddingTop(float32(size[2])).Children(func() {
				b := Button(c, "选择模型", false, func() {
					p.Open = !p.Open
					p.Focus = p.Open
				}).Width(240)
				p.Popup(c, b, ModelView{Name: "模型", Current: "a/main", SearchName: "搜索模型", SaveTier: func(int, string) {}}, nil)
			})
		}, size[0], size[1])
		tt.SetScale(2)
		tt.Frame()
		anchor, ok := tt.Find("选择模型")
		if !ok {
			t.Fatal("missing model field")
		}
		tt.ClickAt(anchor.X+anchor.W/2, anchor.Y+anchor.H/2)
		tt.Frame()
		popup, ok := tt.AccessByRole(ui.RolePopup, "")
		box := popup.Bounds
		if !ok || box.X < 0 || box.X+box.W > float32(size[0]) || box.Y < 34 || box.Y+box.H > float32(size[1]) || box.W > 600 {
			t.Fatalf("%v: invalid popup %v", size, box)
		}
		if box.Y < anchor.Y+anchor.H+pickerGap && box.Y+box.H > anchor.Y-pickerGap {
			t.Errorf("%v: popup %v covers model field %v", size, box, anchor)
		}
		visible := func(name string) {
			t.Helper()
			r, ok := tt.Find(name)
			if !ok || r.Y < box.Y || r.Y+r.H > box.Y+box.H || r.X < box.X || r.X+r.W > box.X+box.W || r.H < 24 {
				t.Errorf("%v: clipped %q %+v", size, name, r)
			}
		}
		visible("搜索模型")
		visible("收藏模型 b/other")
		first, _ := tt.Find("收藏模型 a/main")
		second, _ := tt.Find("收藏模型 b/other")
		if first.X != second.X {
			t.Errorf("unaligned favorites %v %v", first, second)
		}
		field, _ := tt.Find("搜索模型")
		if size[0] > 900 && field.W < 500 {
			t.Errorf("search too narrow %+v", field)
		}
		source, _ := tt.Find(rows[1].Source)
		name, _ := tt.Find(rows[1].Name)
		if source.Y <= name.Y || source.W < 100 {
			t.Errorf("source collided with name %+v %+v", source, name)
		}
		if size[1] <= 480 {
			group, _ := tt.Find("全部模型")
			tt.Scroll(group.X+10, group.Y+10, 0, 500)
			tt.Key(0, ui.KeyEnd)
			tt.Frame()
		}
		visible("Last provider")
		visible("选择模型 d/end")
		tt.ClickAt(anchor.X+anchor.W/2, anchor.Y+anchor.H/2)
		tt.Frame()
		if p.Open {
			t.Errorf("%v: cannot close popup by clicking the original field", size)
		}
	}
}

func TestModelPickerMultiPopupLeavesFieldVisible(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	items := []NamedValue{{Value: "one"}, {Value: "two"}, {Value: "three"}}
	var added []string
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().PaddingTop(220).Children(func() {
			PickModels(c, "添加路由成员", "plus", "选择模型", items, func(ids []string) { added = ids }).FillWidth()
		})
	}, 560, 420)
	tt.SetScale(1.25)
	if err := tt.Click("添加路由成员"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	field, _ := tt.Find("添加路由成员")
	popup, ok := tt.AccessByRole(ui.RolePopup, "")
	if !ok || popup.Bounds.Y < 34 || popup.Bounds.Y+popup.Bounds.H > field.Y-pickerGap {
		t.Fatalf("expected popup above field: %v, %v", popup.Bounds, field)
	}
	if err := tt.Click("添加"); err != nil || !slices.Equal(added, []string{"three"}) {
		t.Fatal("multi-select footer unreachable", added, err)
	}
}
