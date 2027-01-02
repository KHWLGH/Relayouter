package connections

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type connectionPageHost struct {
	agentPageHost
	quota string
}

func (h *connectionPageHost) PluginActions(c *ui.Context, _, _, _ string) {
	widgets.Quick(c, "插件", "插件操作", func() {})
}

func (h *connectionPageHost) AccountVisibility(c *ui.Context) {
	widgets.Quick(c, "reveal", "显示账号", func() {}).Size(32, 34)
}

func (h *connectionPageHost) OpenProviderQuota(id string) { h.quota = id }

func connectionPage(t *testing.T, section string) (*Manager, *ui.Tester) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	d := &Manager{Host: new(connectionPageHost), Runtime: &core.Runtime{Ctx: t.Context(), Section: section, ContentWidth: 536}}
	options := []agent.Option{{Value: "first", Label: "First", Ref: "alpha/one"}, {Value: "second", Label: "Second", Ref: "beta/two"}}
	a := AgentInfo{
		ID: "sample", Name: "Sample Agent", Fields: []widgets.Item{{ID: "model", Name: "主模型", Note: "first"}},
		Choices: map[string][]widgets.NamedValue{"model": agentChoices(options, nil)},
		Options: map[string][]agent.Option{"model": options},
	}
	d.Agents.Data = &AgentCatalog{Items: []widgets.Item{{ID: a.ID, Name: a.Name}}, Agents: map[string]AgentInfo{a.ID: a}}
	cat := &ProviderCatalog{Sources: map[string]ProviderInfo{}}
	for _, id := range []string{"alpha", "beta"} {
		p := ProviderInfo{ID: id, Name: "Provider " + id, Host: id + ".test", login: id, Mode: "selected", Ready: true}
		p.aliases = map[string]string{}
		for i := range 8 {
			user := fmt.Sprintf("%s-%d", id, i)
			p.accounts = append(p.accounts, provider.Login{User: user, On: true})
			p.aliases[user] = user
		}
		p.AllModels = []widgets.Item{{ID: "one", Name: "One"}, {ID: "two", Name: "Two"}}
		p.Models = p.AllModels[:1]
		p.Allowed = map[string]bool{"one": true}
		cat.Items = append(cat.Items, widgets.Item{ID: id, Name: p.Name})
		cat.Sources[id] = p
	}
	d.Providers.Data = cat
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		d.ConnectionShortcuts(c)
		ui.Column(c).Fill().Children(func() {
			if section == "Agents" {
				d.AgentView(c, d.Agents.Data)
			} else {
				d.ProviderView(c, cat)
			}
		})
	}, 536, 303)
	return d, tt
}

func TestConnectionPageLayout(t *testing.T) {
	// The minimum 560 × 420 desktop leaves 536 × 303 for these two panes.
	for _, section := range []string{"Agents", "03-Providers"} {
		t.Run(section, func(t *testing.T) {
			d, tt := connectionPage(t, section)
			for _, width := range []int{466, 536, 626, 1140, 1360} {
				d.ContentWidth = float32(width)
				tt.SetSize(width, 303)
				tt.Frame()
				left := d.ContentWidth - d.DetailWidth()
				checkRow := func(labels ...string) {
					t.Helper()
					right := left
					var center float32
					for i, label := range labels {
						r, ok := tt.Find(label)
						if !ok || r.X < right-0.1 || r.W < 26 || r.X+r.W > d.ContentWidth+0.1 || r.Y < 0 || r.Y+r.H > 303 {
							t.Fatalf("width %d: %s outside row or overlapping previous edge %.1f: %+v", width, label, right, r)
						}
						if i > 0 && (r.Y+r.H/2 < center-1 || r.Y+r.H/2 > center+1) {
							t.Fatalf("width %d: %s not aligned with row center %.1f: %+v", width, label, center, r)
						}
						right, center = r.X+r.W, r.Y+r.H/2
					}
				}
				plugin, _ := tt.Find("插件操作")
				if plugin.X-left < 130 {
					t.Fatalf("width %d left only %.1f for icon, name and state", width, plugin.X-left)
				}
				if section == "Agents" {
					checkRow("插件操作", "移到 Agent 列表和托盘首位", "接入网关", "查看会话")
					checkRow("技能", "MCP 服务", "指令集", "网关", "请求路由")
					checkRow("快捷切换", "模型列表", "上下文与压缩")
					if d.DetailWidth() >= 380 {
						checkRow("快捷切换", "模型列表", "上下文与压缩", "高级设置", "配置预览")
					} else {
						checkRow("高级设置")
						checkRow("配置预览")
					}
					continue
				}
				checkRow("插件操作", "编辑配置", "供应商更多操作", "启用供应商")
				checkRow("查找订阅账号", "显示账号", "账号额度", "登录账号")
				if d.DetailWidth() < parallelModelsWidth {
					checkRow("订阅账号", "可用模型", "测试模型")
				} else {
					checkRow("订阅账号", "可用模型", "测试模型", "展开模型列表")
					checkRow("模型查找", "拉取模型", "模型批量操作")
				}
				if tt.HasText("供应商请求记录") || tt.HasText("临时停用供应商") || tt.HasText("隐藏订阅供应商") {
					t.Fatal("secondary provider actions should be in the menu")
				}
				clickModelControl(t, tt, "供应商更多操作")
				if !tt.HasText("临时停用供应商") || !tt.HasText("隐藏订阅供应商") || tt.HasText("删除供应商") {
					t.Fatal("wrong actions for subscription", tt.Texts())
				}
				clickModelControl(t, tt, "供应商请求记录")
				if d.Host.(*connectionPageHost).query.Provider != "alpha" {
					t.Fatal("request action lost provider scope")
				}
			}
			if section == "03-Providers" {
				for _, id := range []string{"one", "two"} {
					if _, ok := tt.Find("提供 " + id); !ok {
						t.Fatal("missing provider chip", id, tt.Texts())
					}
					if _, ok := tt.Find("设为主模型 alpha/" + id); ok {
						t.Fatal("provider must not assign models")
					}
				}
			}
		})
	}
}

func TestAgentModelReferenceSearch(t *testing.T) {
	d, tt := connectionPage(t, "Agents")
	d.ContentWidth = 1140
	tt.SetSize(1140, 620)
	clickModelControl(t, tt, "查找 Agent 模型")
	tt.Type("beta/two")
	tt.Frame()
	if !tt.HasText("使用模型 Second") || tt.HasText("使用模型 First") {
		t.Fatal("could not filter by the displayed gateway reference")
	}
	tt.Type("missing")
	tt.Frame()
	if !tt.HasText("没有匹配的模型") {
		t.Fatal("stale model after empty search")
	}
	clickModelControl(t, tt, "清除 Agent 模型搜索")
	if !tt.HasText("使用模型 First") || !tt.HasText("使用模型 Second") {
		t.Fatal("clear did not restore Agent choices")
	}
}

func TestProviderNewModelHeader(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := Manager{Host: &providerEditorHost{t: t}, Runtime: &core.Runtime{Ctx: t.Context()}}
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.id = true, "draft-source"
	form := &core.Sheet{Title: "添加供应商", Width: 346}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.newProviderModels(c, form, v) })
	}, 296, 280)
	checkHeader := func() {
		t.Helper()
		title, ok := tt.Find("选择可用模型")
		refresh, found := tt.Find("拉取模型")
		if !ok || !found || refresh.W < 24 || title.X+title.W > refresh.X || refresh.X+refresh.W > 296 || tt.HasText("添加") || tt.HasText("模型 ID") {
			t.Error("unexpected collapsed model controls", title, refresh, tt.Texts())
		}
		if cancel, ok := tt.Find("取消模型修改"); ok && (cancel.X < title.X+title.W || cancel.X+cancel.W > refresh.X) {
			t.Error("cancel overlaps a header control", title, cancel, refresh)
		}
	}
	checkHeader()
	clickModelControl(t, tt, "选择可用模型")
	clickModelControl(t, tt, "模型 ID")
	tt.Type("manual")
	tt.Frame()
	clickModelControl(t, tt, "添加模型")
	clickModelControl(t, tt, "选择可用模型")
	checkHeader()
	clickModelControl(t, tt, "选择可用模型")
	if !tt.HasText("提供 manual") {
		t.Fatal("collapsing the new provider lost a manually added model", tt.Texts())
	}
}

func TestProviderSingleFilterReset(t *testing.T) {
	_, tt := connectionPage(t, "03-Providers")
	checkReset := func(clear string) {
		t.Helper()
		if !tt.HasText("没有匹配的模型") || tt.HasText("清除搜索和筛选") {
			t.Error("a single filter should use only its own reset", clear, tt.Texts())
		}
		if field, ok := tt.Find("模型 ID"); !ok || field.H < 28 || field.Y+field.H > 303 {
			t.Error("empty state pushed model input out of the panel", field)
		}
		clickModelControl(t, tt, clear)
		if !tt.HasText("提供 one") || !tt.HasText("提供 two") {
			t.Fatal("clearing the filter did not restore the model list", clear)
		}
	}
	clickModelControl(t, tt, "可用模型")
	clickModelControl(t, tt, "模型查找")
	tt.Type("missing")
	tt.Frame()
	checkReset("清除模型搜索")
	clickModelControl(t, tt, "分类")
	clickModelControl(t, tt, "免费模型")
	checkReset("清除筛选")
}

func TestProviderSearchTransitions(t *testing.T) {
	d, tt := connectionPage(t, "03-Providers")
	clickModelControl(t, tt, "搜索供应商")
	tt.Type("provider one")
	tt.Key(0, ui.KeyDown)
	if d.ProviderMenu.Selected != "beta" || !tt.HasText("beta.test") {
		t.Fatal("keyboard selection did not follow the filtered provider list")
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	if d.ProviderMenu.Selected != "alpha" || d.ProviderMenu.Search != "" || !tt.Focused("搜索供应商") {
		t.Fatal("confirming a filtered provider must clear the query and keep focus")
	}
	tt.Type("beta.test two")
	tt.Key(0, ui.KeyEscape)
	if d.ProviderMenu.Search != "" || !tt.HasText("alpha.test") {
		t.Fatal("Escape should restore the selected provider")
	}
	clickModelControl(t, tt, "可用模型")
	clickModelControl(t, tt, "模型查找")
	tt.Type("two")
	tt.Frame()
	clickModelControl(t, tt, "选择 alpha")
	if d.modelQuery != "two" {
		t.Error("clicking the displayed provider cleared its model query")
	}
	clickModelControl(t, tt, "搜索供应商")
	tt.Type("beta")
	tt.Frame()
	if d.modelQuery != "" || !tt.HasText("beta.test") || !tt.HasText("提供 one") {
		t.Error("provider search carried over a previous model query", tt.Texts())
	}
	tt.Type("missing")
	tt.Frame()
	if !tt.HasText("暂无匹配的供应商") || tt.HasText("模型查找") {
		t.Fatal("empty provider search kept stale details")
	}
	clickModelControl(t, tt, "清除供应商搜索")
	if !tt.Focused("搜索供应商") || !tt.HasText("alpha.test") {
		t.Fatal("clearing provider search lost focus or explicit selection")
	}
	d.OpenProviderModel("alpha", "one")
	tt.Frame()
	if !tt.Focused("模型查找") || d.modelQuery != "one" || tt.HasText("提供 two") {
		t.Error("model navigation lost the explicit query", tt.Texts())
	}
	clickModelControl(t, tt, "分类")
	clickModelControl(t, tt, "免费模型")
	if !tt.HasText("没有匹配的模型") {
		t.Fatal("missing filtered empty state")
	}
	clickModelControl(t, tt, "订阅账号")
	clickModelControl(t, tt, "可用模型")
	if !tt.HasText("没有匹配的模型") {
		t.Fatal("switching tabs dropped the active model filter")
	}
	d.ContentWidth = 1140
	tt.SetSize(1140, 620)
	checkModelMatches(t, tt, 0)
	if !tt.HasText("没有匹配的模型") {
		t.Fatal("switching to parallel columns lost the active filter or result count")
	}
	clickModelControl(t, tt, "清除搜索和筛选")
	if filter, ok := tt.Access("分类"); !ok || filter.Description != "分类" || !tt.HasText("提供 one") || !tt.HasText("提供 two") {
		t.Fatal("reset did not restore all models")
	}
	clickModelControl(t, tt, "分类")
	clickModelControl(t, tt, "免费模型")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	checkModelMatches(t, tt, 0)
	if !tt.Focused("模型查找") || tt.HasText("提供 one") || tt.HasText("提供 two") {
		t.Fatal("shortcut changed the active filter", tt.Texts())
	}
	clickModelControl(t, tt, "分类")
	clickModelControl(t, tt, "支持推理")
	clickModelControl(t, tt, "选择 beta")
	if !tt.HasText("提供 two") {
		t.Fatal("model filter crossed providers")
	}
}

func TestProviderAccountSearch(t *testing.T) {
	d, tt := connectionPage(t, "03-Providers")
	d.OpenProviderAccount("beta", "beta-7")
	tt.Frame()
	if row, ok := tt.Access("查看账号 beta-7"); !ok || row.Offscreen || d.accountJump != "" {
		t.Fatal("account navigation missed the requested row", row.Bounds)
	}
	clickModelControl(t, tt, "查找订阅账号")
	tt.Type("beta-0")
	tt.Frame()
	if row, ok := tt.Access("查看账号 beta-0"); !ok || row.Offscreen || tt.HasText("查看账号 beta-1") {
		t.Fatal("search did not bring the matching account into view", row.Bounds)
	}
	tt.Type("missing")
	tt.Frame()
	if !tt.HasText("没有匹配的订阅账号") {
		t.Fatal("missing account search empty state")
	}
	clickModelControl(t, tt, "清除账号搜索")
	if !tt.HasText("查看账号 beta-1") || tt.HasText("查看供应商额度") {
		t.Fatal("missing account after reset or duplicate quota action")
	}
	clickModelControl(t, tt, "账号额度")
	if d.Host.(*connectionPageHost).quota != "beta" {
		t.Fatal("quota action lost the current provider")
	}
	clickModelControl(t, tt, "查找订阅账号")
	tt.Type("beta-1")
	clickModelControl(t, tt, "搜索供应商")
	tt.Type("alpha")
	tt.Frame()
	if d.accountQuery != "" || !tt.HasText("查看账号 alpha-0") {
		t.Fatal("account query crossed providers")
	}
	clickModelControl(t, tt, "查找订阅账号")
	tt.Type("alpha-7")
	p := d.Providers.Data.Sources["alpha"]
	small := p
	small.accounts = p.accounts[:4]
	d.Providers.Data.Sources[p.ID] = small
	tt.Frame()
	if tt.HasText("查找订阅账号") || d.accountQuery != "" {
		t.Fatal("hidden account filter retained its query")
	}
	d.Providers.Data.Sources[p.ID] = p
	tt.Frame()
	if !tt.HasText("查看账号 alpha-0") {
		t.Fatal("previously hidden filter came back after a reload")
	}
}

func TestProviderKeySearch(t *testing.T) {
	d, tt := connectionPage(t, "03-Providers")
	p := ProviderInfo{
		ID: "alpha", Name: "Alpha", BalanceQuery: true,
		Keys: []provider.KeyInfo{{ID: "first", Masked: "••• test", On: true}, {ID: "second", Masked: "••• test", On: true}},
	}
	d.Providers.Data.Sources[p.ID] = p
	d.ContentWidth = 1360
	tt.SetSize(1360, 640)
	if _, duplicate := tt.Find("编辑密钥"); duplicate || !tt.HasText("编辑密钥 first") || !tt.HasText("查看供应商额度") {
		t.Fatal("unexpected wide key actions", tt.Texts())
	}
	d.ContentWidth = 536
	tt.SetSize(536, 420)
	clickModelControl(t, tt, "筛选密钥")
	tt.Type("密钥 02")
	tt.Frame()
	if tt.HasText("编辑密钥 first") || !tt.HasText("编辑密钥 second") {
		t.Fatal("search did not match the displayed label of the unnamed key")
	}
	if targets := d.activeKeys.testTargets(p, ""); !tt.HasText("测试匹配") || len(targets) != 1 || targets[0].ID != "second" {
		t.Fatal("key tests must only send requests for enabled matches")
	}
	clickModelControl(t, tt, "批量管理")
	clickModelControl(t, tt, "全选匹配")
	if row, ok := tt.Access("选择密钥 密钥 02"); !ok || !row.Checked || !tt.HasText("移除 1 把") {
		t.Fatal("selection did not match the filtered key")
	}
	clickModelControl(t, tt, "清除密钥筛选")
	if !tt.HasText("选择密钥 密钥 01") || !tt.HasText("移除 0 把") {
		t.Fatal("clearing the filter did not reset batch selection")
	}
}
