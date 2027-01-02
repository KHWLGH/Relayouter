package widgets

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPickerSameAccountFoldsOnlyAlternatives(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	rows := []ModelOption{
		{Value: "a/current", Key: "a/current", Name: "Current", Same: true, Group: "a", GroupName: "Alpha"},
		{Value: "a/one", Key: "a/one", Name: "One", Same: true, Group: "a", GroupName: "Alpha", Vendor: "Alpha"},
		{Value: "a/two", Key: "a/two", Name: "Two", Same: true, Group: "a", GroupName: "Alpha"},
		{Value: "direct", Key: "direct", Name: "One", Group: ModelDirect, GroupName: "直连", Vendor: "Alpha", Source: "Alpha · 直连"},
		{Value: "b/other", Key: "b/other", Name: "Other", Group: "b", GroupName: "Beta"},
	}
	p := ModelPicker{Focus: true}
	p.Bind(rows, "a/current")
	var picked []int
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			p.View(c, ModelView{Name: "模型", Current: "a/current", Width: 530, Height: 320, Choose: func(i int) { picked = append(picked, i) }})
		})
	}, 530, 320)
	const fold = "同一账号的网关模型（2）"
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	if !tt.HasText(fold) || !slices.Equal(p.Visible, []int{0, 3, 4}) || p.fold.at != 2 {
		t.Fatal(p.Visible, p.fold, tt.Texts())
	}
	click(fold)
	if !slices.Equal(p.Visible, []int{0, 3, 1, 2, 4}) || len(picked) != 0 || !tt.Focused("查找模型") {
		t.Fatal("pointer expansion lost focus or selected a model", p.Visible, picked, tt.Texts())
	}
	p.Bind(rows, "a/current")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if p.unfold || len(picked) != 0 {
		t.Fatal("Enter did not collapse", picked)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(picked, []int{4}) {
		t.Fatal("fold shifted selection", picked)
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(picked, []int{4, 1}) {
		t.Fatal("could not pick first expanded option", picked)
	}
	click(fold)
	tt.Type("a/two")
	tt.Frame()
	if tt.HasText(fold) || !slices.Equal(p.Visible, []int{2}) {
		t.Fatal("search hid fold member", p.Visible, tt.Texts())
	}
	click("收藏模型 a/two")
	click("清除搜索")
	click("收藏模型")
	if p.lineCount() != 1 || !slices.Equal(p.Visible, []int{2}) {
		t.Fatal("favorite was folded", p.Visible)
	}
	click("Alpha")
	if !tt.HasText(fold) || !slices.Equal(p.Visible, []int{0}) {
		t.Fatal("group lost its own fold", tt.Texts())
	}
	click(fold)
	click("选择模型 a/two")
	if !slices.Equal(picked, []int{4, 1, 2}) {
		t.Fatal("wrong provider after filter", picked)
	}
}

func TestPickerTierConfirmationAndStaleScope(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	row := ModelOption{Value: "magpie/a/m", Key: "a/m", Name: "Main", Group: "a", GroupName: "Alpha", Tier: ModelTier{Agent: "Example", Scope: "demo", UltraOK: true, Own: true}}
	p := ModelPicker{Focus: true}
	p.Bind([]ModelOption{row}, "other")
	var writes []string
	blocked := false
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			p.View(c, ModelView{Width: 530, Height: 210, Name: "模型", Blocked: blocked,
				Choose: func(i int) { t.Fatal("speed changed the active model", i) },
				SaveTier: func(i int, tier string) {
					if i != 0 {
						t.Fatal(i)
					}
					writes = append(writes, tier)
				},
			})
		})
	}, 530, 210)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	click("开启快速 a/m")
	if len(writes) != 0 || !tt.HasText("仅在供应商支持时使用快速模式，可能产生额外费用。") {
		t.Fatal("missing price confirmation", writes, tt.Texts())
	}
	click("取消")
	click("开启快速 a/m")
	changed := row
	changed.Tier.Scope = "different"
	p.Bind([]ModelOption{changed}, "other")
	tt.Frame()
	if p.confirmTier != nil || len(writes) != 0 {
		t.Fatal("stale scope survived refresh")
	}
	click("开启快速 a/m")
	blocked = true
	tt.Frame()
	_ = tt.Click("开启快速")
	if len(writes) != 0 {
		t.Fatal("busy picker submitted")
	}
	blocked = false
	tt.Frame()
	click("开启快速")
	row.Tier.Fast = true
	p.Bind([]ModelOption{row}, "other")
	tt.Frame()
	click("开启极速 a/m")
	if !tt.HasText("极速可能产生额外费用。不支持极速的账号将使用快速模式。") {
		t.Fatal("missing fallback notice", tt.Texts())
	}
	click("开启极速")
	row.Tier.Ultra = true
	p.Bind([]ModelOption{row}, "other")
	tt.Frame()
	click("关闭加速 a/m")
	if !slices.Equal(writes, []string{"priority", "ultrafast", ""}) {
		t.Fatal("wrong tier transition", writes)
	}
}
