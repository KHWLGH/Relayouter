package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func catalogItem(e provider.Entry) widgets.Item {
	source := "路由组"
	if e.Group == "" {
		source = e.Provider.Shown()
	}
	return widgets.Item{ID: e.ID, Name: widgets.Fallback(e.Name, e.ID), Note: source}
}

func catalogLabel(c *ui.Context, item widgets.Item) {
	widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
		widgets.Tip(c, widgets.Label(c, item.Name, 14, widgets.Ink).FontWeight(600), item.Name)
		widgets.Tip(c, widgets.Label(c, item.Note, 12, widgets.Body), item.Note)
	})
}

// Build picker labels once on the worker. The ID is the value sent to
// Magpie, even when several providers use the same display name.
func modelTargets(ctx context.Context, allowed func(string) bool) ([]widgets.NamedValue, map[string]widgets.Item, error) {
	var choices []widgets.NamedValue
	items := make(map[string]widgets.Item)
	for _, entry := range provider.Catalog() {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if allowed != nil && !allowed(entry.ID) {
			continue
		}
		item := catalogItem(entry)
		items[item.ID] = item
		name := item.ID + "   ·   " + item.Note
		if item.Name != item.ID && item.Name != entry.Model {
			name += "   " + item.Name
		}
		choices = append(choices, widgets.NamedValue{Value: item.ID, Name: name})
	}
	return choices, items, ctx.Err()
}

func providerMode(p *provider.Provider) string {
	switch {
	case p.ServesNone():
		return "none"
	case p.Picking():
		return "selected"
	case p.BestInFamily:
		return "best"
	case p.FreeOnly:
		return "free"
	default:
		return "listed"
	}
}

// An explicitly empty selection must not silently restore all models.
func saveSelection(p ProviderInfo, mode string, ids, patterns []string) error {
	current, err := provider.Find(p.ID)
	if err != nil {
		return err
	}
	if current.ID != p.ID || providerMode(current) != p.Mode || !slices.Equal(current.Picks(), p.picks) || !slices.Equal(current.Match, p.patterns) {
		return core.ErrChanged
	}
	if mode == "selected" && len(ids)+len(patterns) == 0 {
		mode = "none"
	}
	if mode != "selected" {
		ids = nil
		patterns = nil
	}
	current.Models, current.Match = ids, patterns
	current.NoModels, current.BestInFamily, current.FreeOnly = mode == "none", mode == "best", mode == "free"
	if len(ids) == 0 {
		current.DropAway()
	}
	return provider.SavePicks(*current)
}

func (d *Manager) OpenProviderModel(id, model string) {
	d.selectAccount(id, "")
	d.ProviderTab, d.modelQuery = "可用模型", model
	d.Host.Visit("03-Providers", "")
}

func (d *Manager) setModelEnabled(p ProviderInfo, id string, enabled bool) {
	ids := make([]string, 0, len(p.Models)+1)
	for _, v := range p.Models {
		if v.ID != id {
			ids = append(ids, v.ID)
		}
	}
	if enabled {
		ids = append(ids, id)
	}
	save := func() error { return saveSelection(p, "selected", ids, nil) }
	if len(p.patterns) != 0 {
		d.Host.Confirm("更改模型选择", "将当前匹配结果保存为固定列表，并移除自动匹配条件。", "保存", save)
	} else {
		d.Host.Change("已更新可用模型", save)
	}
}

func (d *Manager) providerModels(c *ui.Context, p ProviderInfo) {
	width := d.DetailWidth()
	if width >= parallelModelsWidth {
		width -= d.credentialWidth() + 33
	}
	models := p.AllModels
	widgets.Row(c, 56).Gap(8).Children(func() {
		search := widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "模型查找", &d.modelQuery, fmt.Sprintf("搜索 %d 个模型", len(models)))).Label("模型查找"), "搜索模型   Ctrl F")
		if d.focusModels {
			search.Focus()
			d.focusModels = false
		}
		if d.modelQuery != "" {
			widgets.Quick(c, "close", "清除模型搜索", func() { d.modelQuery = "" })
		}
		widgets.IconButton(c, "refresh", "拉取模型", false, func() { d.refetchModels(p) }).Disabled(p.login != "")
		widgets.IconButton(c, "edit", "批量编辑", true, func() { d.editModels(p) })
	})
	widgets.Row(c, 43).Gap(8).Children(func() {
		modes := []widgets.NamedValue{{Value: "listed", Name: "全部"}, {Value: "selected", Name: "自选"}, {Value: "best", Name: "系列最新"}, {Value: "free", Name: "免费"}, {Value: "none", Name: "仅统计"}}
		widgets.Tip(c, widgets.ChoiceBar(c, "模型范围", p.Mode, modes, d.Saving || d.Providers.Busy, func(mode string) {
			var ids []string
			if mode == "selected" {
				for _, v := range p.Models {
					ids = append(ids, v.ID)
				}
				if len(ids) == 0 {
					d.editModels(p)
					return
				}
			}
			d.Host.Change("已更新模型范围", func() error { return saveSelection(p, mode, ids, nil) })
		}), "选择供 Agent 使用的模型范围，选「仅统计」会停用所有模型")
		if d.DetailWidth() < parallelModelsWidth && width > 390 {
			ui.Spacer(c)
			widgets.Label(c, fmt.Sprintf("%d / %d", len(p.Models), len(models)), 13, widgets.Body)
		}
	})
	widgets.Rule(c)
	shown := models
	if d.modelQuery != "" {
		shown = nil
		for _, m := range models {
			if widgets.Matches(d.modelQuery, m.ID, m.Name, m.Note) {
				shown = append(shown, m)
				if m.ID == d.modelQuery && len(shown) > 1 {
					copy(shown[1:], shown)
					shown[0] = m
				}
			}
		}
	}
	if len(shown) == 0 {
		widgets.Empty(c, "没有匹配的模型")
		return
	}
	ui.List(c.Key(d.modelQuery), nil, len(shown), func(i int) {
		m := shown[i]
		widgets.Row(c.Key(m.ID), 49).Gap(5).PaddingX(3).Children(func() {
			on := p.Allowed[m.ID]
			ui.Checkbox(c.Key(m.ID), &on, "").Label("提供 " + m.ID).Disabled(d.Saving || d.Providers.Busy).OnChange(func() {
				d.setModelEnabled(p, m.ID, on)
			})
			widgets.Tip(c, widgets.Flex(widgets.Action(c, "复制模型 "+m.ID, func() { d.CopyText(m.ID) })).PopoverMenu(func(menu *ui.Menu) {
				if menu.Item("复制模型 ID").Chosen() {
					d.CopyText(m.ID)
				}
				if menu.Item("复制网关模型 ID").Chosen() {
					d.CopyText(p.ID + "/" + m.ID)
				}
				if menu.Item("复制显示名称").Chosen() {
					d.CopyText(m.Name)
				}
				if p.Mode == "selected" && p.Allowed[m.ID] {
					menu.Separator()
					if menu.Item("从自选模型中移除").Disabled(d.Saving || d.Providers.Busy).Chosen() {
						d.setModelEnabled(p, m.ID, false)
					}
				}
			}).Height(45), "复制 "+m.ID).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Tip(c, widgets.Label(c, m.Name, 14, widgets.Ink).FontWeight(600), m.ID)
					if m.Name != m.ID {
						widgets.Label(c, m.ID, 12, widgets.Body)
					} else if m.Note != "" && m.Note != m.ID {
						widgets.Label(c, m.Note, 12, widgets.Body)
					}
				})
			})
			if width >= 420 {
				widgets.Quick(c, "copy", "复制网关模型 ID", func() { d.CopyText(p.ID + "/" + m.ID) })
			}
			if p.Ready && p.Allowed[m.ID] {
				d.assignModel(c, p.ID+"/"+m.ID)
			}
			widgets.Quick(c, "02-Requests", "查看模型请求", func() {
				q := d.Base()
				q.Provider, q.Model = p.ID, m.ID
				d.Host.Requests(q)
			})
			widgets.Quick(c, "edit", "设置模型别名", func() { d.modelAlias(p, m) }).Disabled(!p.Allowed[m.ID])
			widgets.Quick(c, "test", "测试此模型", func() {
				one := p
				one.Models = []widgets.Item{m}
				d.testModel(one)
			}).Disabled(!p.Ready || !p.Allowed[m.ID])
		})
		widgets.Rule(c)
	}).FillWidth().Grow(1).Basis(0).MinHeight(0)
}

func (d *Manager) editModels(p ProviderInfo) {
	list := slices.Clone(p.picks)
	if p.Mode != "selected" {
		for _, m := range p.Models {
			list = append(list, m.ID)
		}
	}
	ids, patterns := strings.Join(list, "\n"), strings.Join(p.patterns, "\n")
	d.Host.PromptSheet(&core.Sheet{Title: "批量编辑模型", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "每行填写一个模型 ID 或匹配条件。全部清空后仅保留用量监控。")
		widgets.Row(c, 38).Gap(8).Children(func() {
			widgets.Button(c, "填入全部", false, func() {
				names := make([]string, len(p.AllModels))
				for i, v := range p.AllModels {
					names[i] = v.ID
				}
				ids = strings.Join(names, "\n")
			})
			widgets.Button(c, "清空", false, func() { ids, patterns = "", "" })
		})
		widgets.Area(c, "模型 ID", &ids, 210)
		widgets.Area(c, "自动匹配条件", &patterns, 110)
	}, Apply: func(context.Context) (string, error) {
		return "", saveSelection(p, "selected", widgets.SplitList(ids), widgets.SplitList(patterns))
	}})
}

func (d *Manager) modelAlias(p ProviderInfo, m widgets.Item) {
	name := ""
	if m.Name != m.ID {
		name = m.Name
	}
	d.Host.EditText("模型别名   /   "+m.ID, "显示名称，留空恢复默认", name, false, func(v string) error {
		old, _ := provider.ModelName(p.ID, m.ID)
		if widgets.Fallback(old, m.ID) != m.Name {
			return core.ErrChanged
		}
		return provider.SetModelName(p.ID+"/"+m.ID, v)
	})
}
