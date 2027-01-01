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
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type groupListRow struct {
	id, ref, title, source, note string
}

func (v *groupRoster) rows() []groupListRow {
	var rows []groupListRow
	for _, g := range v.live {
		if g.Hidden {
			continue
		}
		source, note := "own", "自定义"
		if g.Auto {
			source, note = "auto", "自动发现"
		} else if g.Template != "" {
			note = "模板"
		}
		if g.Disabled {
			note += "（已停用）"
		}
		rows = append(rows, groupListRow{g.ID, v.refs[g.ID], widgets.Fallback(g.Name, g.ID), source, i18n.F("%s，共 %d 个成员", note, len(g.Members))})
	}
	return rows
}

func (r groupListRow) label(c *ui.Context) {
	widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
		widgets.Tip(c, widgets.Label(c, r.title, 14, widgets.Ink).FillWidth().FontWeight(600), r.title)
		note := r.note + "    " + r.ref
		widgets.Tip(c, widgets.Label(c, note, 12, widgets.Body).FillWidth(), note)
	})
}

func (v *groupRoster) orderSheet() *core.Sheet {
	rows := v.rows()
	before := slices.Clone(rows)
	var list ui.ListState
	var reset bool
	list.Key = func(i int) any { return rows[i].id }
	list.KeepOffset = true
	move := func(from, to int) {
		if moveRow(rows, from, to) {
			if to > from {
				to--
			}
			list.ScrollIntoView(to)
		}
	}
	list.Reorder = func(ids []int, before int) {
		if len(ids) == 1 {
			move(ids[0], before)
		}
	}
	dirty := func() bool { return reset || !slices.Equal(before, rows) }
	return &core.Sheet{Title: "调整组顺序", Back: true, Width: 566, Dirty: dirty, Saved: "已更新路由组顺序", Body: func(c *ui.Context) {
		providerHint(c, "拖动或用箭头调整顺序。保存后，网关和客户端模型列表会使用新顺序，组内成员优先级保持不变。")
		widgets.Row(c, 46).Gap(8).Children(func() {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("共 %d 组", len(rows)), 13, widgets.Body))
			widgets.Button(c, "撤销调整", false, func() { rows = slices.Clone(before); reset = false; list.ScrollTo(0, ui.Start) }).Disabled(!dirty())
			widgets.Button(c, "恢复默认顺序", false, func() { reset = true }).Disabled(reset || len(v.order) == 0)
		})
		widgets.Rule(c)
		if reset {
			widgets.FormSection(c, "保存后恢复默认顺序", "取消已保存的自定义排序。Magpie 会先列出手动创建或修改的组，再列出自动发现的组。")
			return
		}
		_, h := c.Size()
		ui.List(c.Key("路由组排序"), &list, len(rows), func(i int) {
			row := rows[i]
			widgets.Row(c.Key(row.id), 54).Gap(6).Children(func() {
				dragHandle(c, row.id)
				widgets.Label(c, fmt.Sprintf("%02d", i+1), 12, widgets.Body).Font(widgets.Tokens.Font.Mo)
				row.label(c)
				widgets.Tip(c, widgets.IconAction(c, "moveUp", "上移路由组 "+row.id, func() { move(i, i-1) }).Disabled(i == 0), "上移")
				widgets.Tip(c, widgets.IconAction(c, "moveDown", "下移路由组 "+row.id, func() { move(i, i+2) }).Disabled(i+1 == len(rows)), "下移")
			})
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(54*float32(len(rows)), max(125, h-292)))
	}, Apply: func(ctx context.Context) (string, error) {
		groupWriteMu.Lock()
		defer groupWriteMu.Unlock()
		if !dirty() {
			return "", nil
		}
		if err := v.verify(ctx); err != nil {
			return "", err
		}
		if reset {
			return "", provider.PutBackGroupOrder(nil)
		}
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.id
		}
		return "", provider.SetGroupOrder(ids)
	}}
}

func (v *groupRoster) removeSheet(d *Manager) *core.Sheet {
	rows := v.rows()
	var query, source string
	var selected widgets.FilteredSelection
	var visible []groupListRow
	var list ui.ListState
	list.Key = func(i int) any { return visible[i].id }
	filter := func() {
		visible = visible[:0]
		for _, row := range rows {
			if (source == "" || row.source == source) && widgets.Matches(strings.TrimSpace(query), row.title, row.id, row.ref, row.note) {
				visible = append(visible, row)
			}
		}
		selected.Bind(v, query, source, len(visible), func(i int) string { return visible[i].id })
		list.ScrollTo(0, ui.Start)
	}
	filter()
	s := &core.Sheet{Title: "批量移除路由组", Back: true, Width: 566, Submit: "预览影响", Validate: func() string {
		if selected.Count() == 0 {
			return "请选择要移除的组"
		}
		return ""
	}}
	s.SubmitLocal = func() {
		var ids []string
		for _, r := range visible {
			if selected.Has(r.id) {
				ids = append(ids, r.id)
			}
		}
		if len(ids) > 0 {
			d.reviewGroupChange(v, groupChange{op: removeGroups, ids: ids})
		}
	}
	s.Body = func(c *ui.Context) {
		widgets.ChoiceTabs(c, "路由组来源", source, []widgets.NamedValue{{Name: "全部"}, {Value: "own", Name: "自定义"}, {Value: "auto", Name: "自动发现"}}, func(id string) { source = id; filter() })
		widgets.Row(c, 48).Gap(6).Children(func() {
			widgets.Flex(widgets.SearchField(c, "筛选要移除的组", &query, "搜索名称或 ID").Label(i18n.T("筛选要移除的组"))).OnChange(filter)
			if query != "" {
				widgets.Quick(c, "close", "清除路由组筛选", func() { query = ""; filter() })
			}
			widgets.Button(c, "全选", false, selected.All).Disabled(len(visible) == 0 || selected.Count() == len(visible))
			widgets.Button(c, "清空", false, func() { selected.Clear() }).Disabled(selected.Count() == 0)
		})
		widgets.Row(c, 29).Gap(8).Children(func() {
			widgets.Label(c, fmt.Sprintf("已选 %d / %d", selected.Count(), len(visible)), 13, widgets.Ink)
			widgets.Flex(widgets.Label(c, "按住 Shift 连选，更改筛选会清空选择", 12, widgets.Body)).TextAlign(ui.End)
		})
		widgets.Rule(c)
		if len(visible) == 0 {
			widgets.Empty(c, "没有符合条件的组")
			return
		}
		_, h := c.Size()
		ui.List(c.Key("待移除组"), &list, len(visible), func(i int) {
			r := visible[i]
			checked := selected.Has(r.id)
			widgets.Row(c.Key(r.id), 54).Gap(8).Children(func() {
				box := ui.Checkbox(c.Key("select"), &checked, "").Label(i18n.T("选择路由组") + " " + r.id)
				box.OnChange(func() { selected.Pick(r.id, checked, box.ClickModifiers()&ui.Shift != 0) })
				var line ui.Element
				line = widgets.Flex(widgets.Action(c, "切换路由组选择 "+r.id, func() { selected.Pick(r.id, !selected.Has(r.id), line.ClickModifiers()&ui.Shift != 0) })).Height(50).PaddingX(6)
				if checked {
					line.Background(widgets.Soft)
				}
				line.Children(func() { r.label(c) })
			})
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(54*float32(len(visible)), max(115, h-290)))
	}
	return s
}

func (v *groupRoster) skipSheet(d *Manager) *core.Sheet {
	skip := slices.Clone(v.skip)
	changed := func() bool {
		return len(skip) != len(v.skip) || slices.ContainsFunc(skip, func(id string) bool { return !slices.Contains(v.skip, id) })
	}
	return &core.Sheet{Title: "排除供应商", Back: true, Submit: "预览影响", Dirty: changed, Validate: func() string {
		if !changed() {
			return "请选择要排除或重新纳入的供应商"
		}
		return ""
	}, SubmitLocal: func() { d.reviewGroupChange(v, groupChange{op: sourceChange, ids: slices.Clone(skip)}) }, Body: func(c *ui.Context) {
		providerHint(c, "勾选的供应商将不再参与自动分组。已有自定义组以及直接调用该供应商的请求保持不变。")
		widgets.Row(c, 42).Children(func() {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("已排除 %d / %d", len(skip), len(v.sources)), 13, widgets.Body))
			widgets.Button(c, "全部纳入", false, func() { skip = nil }).Disabled(len(skip) == 0)
		})
		groupRows(c, "搜索供应商", len(v.sources), func(i int) string { p := v.sources[i]; return p.Name + " " + p.Value }, func(i int) {
			p := v.sources[i]
			on := slices.Contains(skip, p.Value)
			widgets.Row(c.Key(p.Value), 42).Gap(8).Children(func() {
				ui.Checkbox(c, &on, "").Label(i18n.T("排除") + " " + p.Value).OnChange(func() { skip = toggleRef(skip, p.Value) })
				widgets.Tip(c, widgets.Flex(widgets.Label(c, p.Name, 14, widgets.Ink)), p.Name)
				widgets.Tip(c, widgets.Label(c, p.Value, 12, widgets.Body).MaxWidthPercent(42), p.Value)
			})
			widgets.Rule(c)
		})
	}}
}
