package resources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type resourceSelection struct {
	key     [5]string
	catalog *ResourceLibrary
	checked map[string]bool
}

func batchSupported(kind string) bool {
	return kind != "指令集" && assignResource[kind] != nil || isBundleKind(kind)
}

func (d *Library) resourceActions(c *ui.Context, lib *ResourceLibrary, kind string, r Resource) {
	widgets.MoreMenu(c, "资源操作 "+r.Name, func(m *ui.Menu) {
		if managedScanner(kind).one != nil && m.Item(i18n.T("内容检查")).Chosen() {
			d.scanResource(lib, kind, r.Name)
		}
		if kind == "技能" || kind == "MCP 服务" || kind == "指令集" {
			if m.Item(i18n.T(widgets.SwitchText(!r.disabled))).Subtitle(i18n.T("整个资源库")).Chosen() {
				d.confirmEnabled(lib, kind, r)
			}
		}
		if kind == "技能" && r.returnable && m.Item(i18n.T("解除托管")).Chosen() {
			d.returnSkill(lib, r)
		}
		if kind == "指令集" && r.Note == "default" {
			return
		}
		if m.Item(i18n.T("移入回收站")).Subtitle(i18n.T("整个资源库")).Danger().Chosen() {
			d.confirmRemove(lib, kind, r)
		}
	}).Disabled(d.Saving || d.Shelf.Busy)
}

func (d *Library) selectionRow(c *ui.Context, kind string, r Resource) {
	sel := d.selection
	checked := sel.checked[r.Name]
	button := widgets.Flex(ui.Checkbox(c, &checked, r.Name).Label(i18n.T("选择" + kind + " " + r.Name)))
	widgets.Tip(c, button, r.Name+"\n"+impact(r))
	sel.checked[r.Name] = checked
	note := d.rowNote(kind, r, nil)
	if r.bundle != "" {
		note = r.bundle + "  " + note
	}
	widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body).MaxWidth(d.DetailWidth()*.48), note)
}

func (d *Library) selectionBar(c *ui.Context, lib *ResourceLibrary, kind string, shown []Resource) {
	sel := d.selection
	var rows []Resource
	for _, r := range shown {
		if sel.checked[r.Name] {
			rows = append(rows, r)
		}
	}
	busy := d.Saving || d.Shelf.Busy || len(rows) == 0
	widgets.Row(c, 36).Gap(6).Children(func() {
		all := len(rows) == len(shown)
		ui.Checkbox(c, &all, fmt.Sprintf("已选 %d", len(rows))).Label(i18n.T("全选匹配"))
		if all != (len(rows) == len(shown)) {
			for _, r := range shown {
				sel.checked[r.Name] = all
			}
		}
		ui.Spacer(c)
		widgets.Button(c, "分配", true, func() { d.pickBatchTargets(lib, kind, rows, true) }).Disabled(busy)
		widgets.Button(c, "撤下", false, func() { d.pickBatchTargets(lib, kind, rows, false) }).Disabled(busy)
		if d.projectFilter == "" {
			widgets.MoreMenu(c, "批量操作", func(m *ui.Menu) {
				if kind == "技能" || kind == "MCP 服务" || isBundleKind(kind) {
					if m.Item(i18n.T("启用")).Chosen() {
						d.previewBatch(lib, kind, rows, batchEnable, nil)
					}
					if m.Item(i18n.T("禁用")).Chosen() {
						d.previewBatch(lib, kind, rows, batchDisable, nil)
					}
				}
				if m.Item(i18n.T("移入回收站")).Danger().Chosen() {
					d.previewBatch(lib, kind, rows, batchRecycle, nil)
				}
			}).Disabled(busy)
		}
		widgets.Quick(c, "close", "结束多选", func() { d.selection = nil })
	})
	widgets.Rule(c)
}

func batchKind(kind string) string {
	if isBundleKind(kind) {
		return "插件"
	}
	return kind
}

func (d *Library) pickBatchTargets(lib *ResourceLibrary, kind string, rows []Resource, add bool) {
	action := batchAssign
	var existing []string
	if !add {
		action = batchWithdraw
		for _, r := range rows {
			existing = append(existing, directAgents(r, d.projectFilter)...)
		}
	}
	k := batchKind(kind)
	options := lib.resourceAssignments(k, existing, false)
	if d.projectFilter != "" {
		options = lib.projectChoices(k, d.projectFilter, existing)
	}
	if !add {
		options = slices.DeleteFunc(options, func(a assignment) bool { return !a.on })
	}
	for i := range options {
		a := &options[i]
		a.on = d.AgentFilter != "" && (a.agent.ID == d.AgentFilter || slices.Contains(a.shared, d.AgentFilter))
	}
	form := &core.Sheet{Title: action, Submit: "核对分配", Transient: true}
	form.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "范围", widgets.Fallback(d.projectFilter, "全局分配"))
		widgets.KeyValue(c, kind, fmt.Sprintf("已选 %d 项", len(rows)))
		if len(options) == 0 {
			widgets.Empty(c, "当前范围没有可操作的 Agent")
			return
		}
		agentChoices(c, options)
	}
	form.SubmitLocal = func() {
		ids := chosenAgents(options)
		if len(ids) == 0 {
			form.Issue = "请至少选择一个 Agent"
			return
		}
		form.Issue = ""
		d.previewBatch(lib, kind, rows, action, ids)
	}
	d.Host.PromptSheet(form)
}

func (d *Library) previewBatch(lib *ResourceLibrary, kind string, rows []Resource, action string, ids []string) {
	dir := d.projectFilter
	d.Host.Prepare("核对批量操作", func(ctx context.Context) (*core.Sheet, error) {
		plan, err := lib.planBatch(ctx, kind, dir, rows, action, ids)
		if err != nil {
			return nil, err
		}
		form := &core.Sheet{Title: action, Back: len(ids) > 0}
		form.Body = func(c *ui.Context) {
			widgets.KeyValue(c, "范围", widgets.Fallback(dir, "整个资源库"))
			if len(ids) > 0 {
				widgets.KeyValue(c, "所选 Agent", strings.Join(ids, "、"))
			}
			if dir != "" {
				widgets.Paragraph(c, "只调整项目的直接分配。全局分配和随插件获得的权限仍会生效。")
			} else if plan.kind == "插件" && len(ids) > 0 {
				widgets.Paragraph(c, "插件的全局分配将覆盖其组件的单独分配。")
			}
			if action == batchRecycle {
				widgets.Paragraph(c, "将逐项撤下全局和项目分配，可在本机回收站分别恢复。服务登录和自定义图标随记录加密保存。")
			} else if action == batchEnable || action == batchDisable {
				widgets.Paragraph(c, "保留原分配。技能的启停仅对本机生效。")
			}
			if len(plan.changes) > 0 {
				widgets.SectionLabel(c, i18n.F("%s  %d 项", i18n.T(kind), len(plan.changes)))
				for _, item := range plan.changes {
					if len(ids) > 0 {
						before := directAgents(item.row, dir)
						widgets.KeyValue(c, item.row.Name, widgets.Fallback(strings.Join(before, "、"), "未分配")+" → "+widgets.Fallback(strings.Join(item.after, "、"), "未分配"))
					} else {
						widgets.SectionLabel(c, item.row.Name)
						widgets.Paragraph(c, lib.removalImpact(plan.kind, item.row))
					}
				}
				widgets.Paragraph(c, syncScope(plan.kind))
			}
			if len(plan.skipped) > 0 {
				widgets.SectionLabel(c, fmt.Sprintf("跳过 %d 项", len(plan.skipped)))
				widgets.Paragraph(c, strings.Join(plan.skipped, "\n"))
			}
		}
		if len(plan.changes) > 0 {
			form.Submit = "确认" + action
			form.Apply = func(ctx context.Context) (string, error) { return lib.applyBatch(ctx, plan) }
			form.Success = func(msg string) {
				d.selection = nil
				if kind == "技能" {
					d.skillChecks = nil
				}
				d.Host.PromptSheet(&core.Sheet{Title: "批量操作结果", Body: func(c *ui.Context) { widgets.Paragraph(c, msg) }})
			}
		}
		return form, nil
	})
}
