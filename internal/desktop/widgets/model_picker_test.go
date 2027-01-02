package widgets

import (
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPickerFiltersScopedChoices(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	var p ModelPicker
	opts := []ModelOption{
		{Value: "magpie/a/v4", Name: "DeepSeek V4", Key: "a/v4", Group: "a", GroupName: "OpenRouter", Source: "OpenRouter · 网关", Badge: "免费"},
		{Value: "b/v4", Name: "DeepSeek V4", Key: "b/v4", Group: "b", GroupName: "Paid", Source: "Paid · 网关"},
		{Value: "group/my", Name: "Chat", Key: "group/my", Group: ModelRoutes, GroupName: "路由组"},
	}
	p.Bind(opts, "b/v4")
	p.Focus = true
	picked := -1
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			p.View(c, ModelView{Width: 340, Height: 256, Name: "模型", Current: "b/v4", Choose: func(i int) { picked = i }})
		})
	}, 340, 256)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	if !slices.Equal(p.Visible, []int{1, 0, 2}) {
		t.Fatal("did not pin current model", p.Visible)
	}
	click("收藏模型 magpie/a/v4")
	click("收藏模型")
	if picked != -1 || !slices.Equal(p.Visible, []int{0}) {
		t.Fatal("starring changed the selection or conflated sources", p.Visible, picked)
	}
	click("全部模型")
	tt.Type("openrouter V4 免费")
	tt.Frame()
	if !slices.Equal(p.Visible, []int{0}) {
		t.Fatal("search did not match terms across fields", p.Search, p.Visible)
	}
	tt.Key(0, ui.KeyEnter)
	if picked != 0 {
		t.Fatal("did not submit filtered model")
	}
	click("清除搜索")
	click("路由组")
	if !slices.Equal(p.Visible, []int{2}) {
		t.Fatal("wrong group", p.Visible)
	}
	RememberModel("a/v4")
	RememberModel("group/my")
	RememberModel("other/hidden")
	click("最近使用")
	if !slices.Equal(p.Visible, []int{2, 0}) {
		t.Fatal("recents escaped caller's choices or lost order", p.Visible)
	}
	var other ModelPicker
	other.Bind([]ModelOption{{Value: "a/v4", Key: "a/v4"}}, "")
	other.selectGroup(modelStars)
	if len(other.Visible) != 1 {
		t.Fatal("favorites failed to follow the same ref across agents")
	}
	fromDisk, err := readModelPreferences(p.path)
	if err != nil || !fromDisk.Favorites["a/v4"] || !slices.Equal(fromDisk.Recent, []string{"other/hidden", "group/my", "a/v4"}) {
		t.Fatal("preferences not saved", fromDisk, err)
	}
}

func TestModelPickerRanksByMatchThenObservedTime(t *testing.T) {
	testenv.IsolateAccounts(t)
	var p ModelPicker
	rows := []ModelOption{
		{Value: "v/fast", Name: "GPT 6 mini", ReplyTime: 0.4},
		{Value: "v/g-p-t-6", Name: "Experimental", ReplyTime: 2.1},
		{Value: "v/name", Name: "GPT 6"},
		{Value: "a/gpt-6", Name: "GPT 6", ReplyTime: 3.1, GroupName: "Vendor A"},
		{Value: "b/gpt-6", Name: "GPT 6", ReplyTime: 1.7},
		{Value: "other", Name: "Other", Keywords: "gpt 6", ReplyTime: 0.1},
	}
	p.Bind(rows, "other")
	for query, want := range map[string][]int{
		" GPT 6 ":    {4, 3, 2, 0, 5, 1},
		"GPT6":       {4, 1, 3},
		"vendor gpt": {3},
		"a/gpt-6":    {3},
	} {
		p.Search = query
		p.filterRows()
		if !slices.Equal(p.Visible, want) {
			t.Errorf("%q: got %v, want %v", query, p.Visible, want)
		}
	}
}

func TestModelPickerDatedAliasKeepsCurrentAndStarred(t *testing.T) {
	testenv.IsolateAccounts(t)
	var p ModelPicker
	rows := []ModelOption{
		{Value: "a/base", Key: "a/base", Group: "a"},
		{Value: "a/base-2026", Key: "a/base-2026", Group: "a", Alias: "a/base"},
		{Value: "b/base", Key: "b/base", Group: "b", Alias: "a/base"},
	}
	p.Bind(rows, "")
	if !slices.Equal(p.Visible, []int{0, 2}) || p.sections[3].n != 1 {
		t.Fatal("deduplication lost a source or miscounted the group", p.Visible, p.sections)
	}
	p.Bind(rows, "a/base-2026")
	if !slices.Equal(p.Visible, []int{1, 2}) {
		t.Fatal("lost selected dated model", p.Visible)
	}
	if err := editModelPreferences(p.path, rows[1].Key, true); err != nil {
		t.Fatal(err)
	}
	p.Bind(rows, "")
	if !slices.Equal(p.Visible, []int{1, 2}) {
		t.Fatal("lost favorite dated model", p.Visible)
	}
	p.Bind(rows, "a/base")
	if !slices.Equal(p.Visible, []int{0, 2}) {
		t.Fatal("favorite displaced current alias", p.Visible)
	}
	p.Search = "a/base-2026"
	p.filterRows()
	if !slices.Equal(p.Visible, []int{1}) {
		t.Fatal("dated ID no longer searchable", p.Visible)
	}
}

func TestPickerPreferencesDoNotOverwriteCorruptFile(t *testing.T) {
	testenv.IsolateAccounts(t)
	file := t.TempDir() + "/old.json"
	if err := os.WriteFile(file, []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := editModelPreferences(file, "a/v4", true); err == nil {
		t.Fatal("accepted unreadable file")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "{bad" {
		t.Fatal("overwrote original", err)
	}
}

func TestPickerRequiresReselectionWhenSourceChanges(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	p := ModelPicker{Focus: true}
	p.Bind([]ModelOption{{Value: "same", Name: "Model", Key: "a/name", Group: "a"}}, "")
	writes := 0
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			p.View(c, ModelView{Width: 320, Height: 230, Name: "模型", Choose: func(int) { writes++ }})
		})
	}, 320, 230)
	for range 2 {
		p.Bind([]ModelOption{{Value: "same", Name: "Model", Key: "b/name", Group: "b"}}, "")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
	}
	if writes != 0 {
		t.Fatal("accepted a changed route under the old cursor")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if writes != 1 {
		t.Fatal("could not select the new route explicitly", writes)
	}
}

func TestPickModelsAppliesOnceInSelectionOrder(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	catalog := []NamedValue{{Value: "a/one", Name: "First"}, {Value: "b/two", Name: "Second"}, {Value: "group/three", Name: "Pool"}}
	var got []string
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			PickModels(c, "添加路由成员", "plus", "搜索模型或路由组", catalog, func(ids []string) { got = append(got, ids...) }).FillWidth()
		})
	}, 380, 360)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("添加路由成员")
	click("选择添加路由成员 b/two")
	click("选择添加路由成员 a/one")
	if len(got) != 0 {
		t.Fatal("saved draft selection")
	}
	click("添加")
	if !slices.Equal(got, []string{"b/two", "a/one"}) {
		t.Fatal("batch order or callback", got)
	}
	click("添加路由成员")
	click("选择添加路由成员 a/one")
	catalog = catalog[1:]
	tt.Frame()
	if _, ok := tt.Find("选择添加路由成员 a/one"); ok || len(got) != 2 {
		t.Fatal("stale selection after catalog refresh")
	}
}

func TestModelPickerLargeCatalogKeys(t *testing.T) {
	testenv.IsolateAccounts(t)
	LoadDesign()
	rows := make([]ModelOption, 2500)
	for i := range rows {
		id := "provider/model-" + strconv.Itoa(i)
		rows[i] = ModelOption{Value: id, Key: id, Name: id, Group: "provider", GroupName: "Test"}
	}
	var selected string
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			PickModelRows(c, "添加路由成员", "plus", "搜索模型或路由组", rows, func(ids []string) { selected = ids[0] })
		})
	}, 358, 360)
	if err := tt.Click("添加路由成员"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyPageDown)
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("添加"); err != nil || selected != rows[len(rows)-1].Value {
		t.Fatal("last model in a virtual list not selected", selected, err)
	}
}
