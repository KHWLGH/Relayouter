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
	for _, size := range [][3]int{{560, 420, 182}, {1120, 820, 90}, {1120, 820, 740}, {720, 480, 240}} {
		p := ModelPicker{Open: true}
		p.Bind(rows, "a/main")
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(WindowTheme)
			ui.Column(c).Fill().PaddingTop(float32(size[2])).Children(func() {
				b := Button(c, "选择模型", false, nil)
				p.Popup(c, b, ModelView{Name: "模型", Current: "a/main", SearchName: "搜索模型", SaveTier: func(int, string) {}}, nil)
			})
		}, size[0], size[1])
		tt.SetScale(2)
		tt.Frame()
		for _, name := range []string{"搜索模型", "Last provider", "选择模型 d/end", "收藏模型 b/other"} {
			r, ok := tt.Find(name)
			if !ok || r.Y < 34 || r.Y+r.H > float32(size[1]) || r.X < 0 || r.X+r.W > float32(size[0]) || r.H < 24 {
				t.Errorf("%v: clipped %q %+v", size, name, r)
			}
		}
		first, _ := tt.Find("收藏模型 a/main")
		second, _ := tt.Find("收藏模型 b/other")
		if first.X != second.X {
			t.Errorf("unaligned favorites %v %v", first, second)
		}
		field, _ := tt.Find("搜索模型")
		if size[0] > 900 && field.W < 660 {
			t.Errorf("search too narrow %+v", field)
		}
		source, _ := tt.Find(rows[1].Source)
		name, _ := tt.Find(rows[1].Name)
		if source.Y <= name.Y || source.W < 100 {
			t.Errorf("source collided with name %+v %+v", source, name)
		}
	}
}
