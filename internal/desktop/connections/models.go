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

func (d *Manager) providerModels(c *ui.Context, p ProviderInfo) {
	models := p.AllModels
	widgets.Row(c, 56).Gap(8).Children(func() {
		widgets.Flex(widgets.SearchField(c, "模型查找", &d.modelQuery, fmt.Sprintf("搜索 %d 个模型", len(models))))
		widgets.Button(c, "拉取模型", false, func() { d.refetchModels(p) }).Disabled(p.login != "")
		widgets.Button(c, "批量编辑", true, func() { d.editModels(p) })
	})
	widgets.Row(c, 43).Gap(8).Children(func() {
		modes := []widgets.NamedValue{{Value: "listed", Name: "供应商列表"}, {Value: "selected", Name: "仅已选"}, {Value: "none", Name: "仅看用量"}, {Value: "best", Name: "每系列最新"}, {Value: "free", Name: "仅免费"}}
		widgets.SelectValue(c, "模型范围", p.Mode, modes, func(mode string) {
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
		}).Width(160).Disabled(d.Saving || d.Providers.Busy)
		ui.Spacer(c)
		widgets.Label(c, fmt.Sprintf("可用 %d / %d", len(p.Models), len(models)), 13, widgets.Body)
		for _, v := range []widgets.NamedValue{{Value: "listed", Name: "全选"}, {Value: "none", Name: "全不选"}} {
			widgets.Action(c, v.Name, func() {
				d.Host.Change("已更新模型范围", func() error { return saveSelection(p, v.Value, nil, nil) })
			}).PaddingX(6).Height(31).Disabled(d.Saving || d.Providers.Busy || p.Mode == v.Value).Children(func() { widgets.Label(c, v.Name, 13, widgets.Ink) })
		}
	})
	widgets.Rule(c)
	shown := models
	if d.modelQuery != "" {
		shown = nil
		for _, m := range models {
			if widgets.Matches(d.modelQuery, m.ID, m.Name, m.Note) {
				shown = append(shown, m)
			}
		}
	}
	if len(shown) == 0 {
		widgets.Empty(c, "没有匹配的模型")
		return
	}
	ui.List(c.Key(d.modelQuery), nil, len(shown), func(i int) {
		m := shown[i]
		widgets.Row(c, 52).Gap(9).PaddingX(4).Children(func() {
			on := p.Allowed[m.ID]
			ui.Checkbox(c.Key(m.ID), &on, "").Label("提供 " + m.ID).Disabled(d.Saving || d.Providers.Busy).OnChange(func() {
				ids := make([]string, 0, len(p.Models)+1)
				for _, v := range p.Models {
					if v.ID != m.ID {
						ids = append(ids, v.ID)
					}
				}
				if on {
					ids = append(ids, m.ID)
				}
				save := func() error { return saveSelection(p, "selected", ids, nil) }
				if len(p.patterns) != 0 {
					d.Host.Confirm("更改模型选择", "将当前匹配结果保存为固定列表，并移除自动匹配条件。", "保存", save)
				} else {
					d.Host.Change("已更新可用模型", save)
				}
			})
			widgets.Flex(widgets.Action(c, "复制模型 "+m.ID, func() { d.CopyText(m.ID) })).Height(45).Tooltip("复制 " + m.ID).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Label(c, m.Name, 14, widgets.Ink).FontWeight(600).Tooltip(m.ID)
					if m.Name != m.ID {
						widgets.Label(c, m.ID, 12, widgets.Body)
					} else if m.Note != "" && m.Note != m.ID {
						widgets.Label(c, m.Note, 12, widgets.Body)
					}
				})
			})
			if p.Ready && p.Allowed[m.ID] {
				d.assignModel(c, p.ID+"/"+m.ID)
			}
			widgets.Button(c.Key(i), "别名", false, func() { d.modelAlias(p, m) }).Disabled(!p.Allowed[m.ID])
			widgets.Button(c.Key(i), "测试", false, func() {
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
