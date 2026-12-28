package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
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
func saveSelection(p providerInfo, mode string, ids, patterns []string) error {
	current, err := provider.Find(p.id)
	if err != nil {
		return err
	}
	if current.ID != p.id || providerMode(current) != p.mode || !slices.Equal(current.Picks(), p.picks) || !slices.Equal(current.Match, p.patterns) {
		return errChanged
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

func (d *desktop) providerModels(c *ui.Context, p providerInfo) {
	models := p.allModels
	row(c, 56).Gap(8).Children(func() {
		flex(searchField(c, "模型查找", &d.modelQuery, fmt.Sprintf("搜索 %d 个模型", len(models))))
		button(c, "拉取模型", false, func() { d.refetchModels(p) }).Disabled(p.login != "")
		button(c, "批量编辑", true, func() { d.editModels(p) })
	})
	row(c, 43).Gap(8).Children(func() {
		modes := []namedValue{{"listed", "供应商列表"}, {"selected", "仅已选"}, {"none", "仅看用量"}, {"best", "每系列最新"}, {"free", "仅免费"}}
		selectValue(c, "模型范围", p.mode, modes, func(mode string) {
			var ids []string
			if mode == "selected" {
				for _, v := range p.models {
					ids = append(ids, v.id)
				}
				if len(ids) == 0 {
					d.editModels(p)
					return
				}
			}
			d.change("已更新模型范围", func() error { return saveSelection(p, mode, ids, nil) })
		}).Width(160).Disabled(d.saving || d.providers.busy)
		ui.Spacer(c)
		label(c, fmt.Sprintf("可用 %d / %d", len(p.models), len(models)), 13, body)
		for _, v := range []namedValue{{"listed", "全选"}, {"none", "全不选"}} {
			action(c, v.name, func() {
				d.change("已更新模型范围", func() error { return saveSelection(p, v.value, nil, nil) })
			}).PaddingX(6).Height(31).Disabled(d.saving || d.providers.busy || p.mode == v.value).Children(func() { label(c, v.name, 13, ink) })
		}
	})
	rule(c)
	shown := models
	if d.modelQuery != "" {
		shown = nil
		for _, m := range models {
			if matches(d.modelQuery, m.id, m.name, m.note) {
				shown = append(shown, m)
			}
		}
	}
	if len(shown) == 0 {
		empty(c, "没有匹配的模型")
		return
	}
	ui.List(c.Key(d.modelQuery), nil, len(shown), func(i int) {
		m := shown[i]
		row(c, 52).Gap(9).PaddingX(4).Children(func() {
			on := p.allowed[m.id]
			ui.Checkbox(c.Key(m.id), &on, "").Label("提供 " + m.id).Disabled(d.saving || d.providers.busy).OnChange(func() {
				ids := make([]string, 0, len(p.models)+1)
				for _, v := range p.models {
					if v.id != m.id {
						ids = append(ids, v.id)
					}
				}
				if on {
					ids = append(ids, m.id)
				}
				save := func() error { return saveSelection(p, "selected", ids, nil) }
				if len(p.patterns) != 0 {
					d.confirm("更改模型选择", "将当前匹配结果保存为固定列表，并移除自动匹配条件。", "保存", save)
				} else {
					d.change("已更新可用模型", save)
				}
			})
			flex(action(c, "复制模型 "+m.id, func() { d.copyText(m.id) })).Height(45).Tooltip("复制 " + m.id).Children(func() {
				flex(ui.Column(c)).Gap(3).Children(func() {
					label(c, m.name, 14, ink).FontWeight(600).Tooltip(m.id)
					if m.name != m.id {
						label(c, m.id, 12, body)
					} else if m.note != "" && m.note != m.id {
						label(c, m.note, 12, body)
					}
				})
			})
			if p.ready && p.allowed[m.id] {
				d.assignModel(c, p.id+"/"+m.id)
			}
			button(c.Key(i), "别名", false, func() { d.modelAlias(p, m) }).Disabled(!p.allowed[m.id])
			button(c.Key(i), "测试", false, func() {
				one := p
				one.models = []item{m}
				d.testModel(one)
			}).Disabled(!p.ready || !p.allowed[m.id])
		})
		rule(c)
	}).FillWidth().Grow(1).Basis(0).MinHeight(0)
}

func (d *desktop) editModels(p providerInfo) {
	list := slices.Clone(p.picks)
	if p.mode != "selected" {
		for _, m := range p.models {
			list = append(list, m.id)
		}
	}
	ids, patterns := strings.Join(list, "\n"), strings.Join(p.patterns, "\n")
	d.promptSheet(&sheet{title: "批量编辑模型", body: func(c *ui.Context) {
		paragraph(c, "每行填写一个模型 ID 或匹配条件。全部清空后仅保留用量监控。")
		row(c, 38).Gap(8).Children(func() {
			button(c, "填入全部", false, func() {
				names := make([]string, len(p.allModels))
				for i, v := range p.allModels {
					names[i] = v.id
				}
				ids = strings.Join(names, "\n")
			})
			button(c, "清空", false, func() { ids, patterns = "", "" })
		})
		area(c, "模型 ID", &ids, 210)
		area(c, "自动匹配条件", &patterns, 110)
	}, apply: func(context.Context) (string, error) {
		return "", saveSelection(p, "selected", splitList(ids), splitList(patterns))
	}})
}

func (d *desktop) modelAlias(p providerInfo, m item) {
	name := ""
	if m.name != m.id {
		name = m.name
	}
	d.editText("模型别名   /   "+m.id, "显示名称，留空恢复默认", name, false, func(v string) error {
		old, _ := provider.ModelName(p.id, m.id)
		if fallback(old, m.id) != m.name {
			return errChanged
		}
		return provider.SetModelName(p.id+"/"+m.id, v)
	})
}
