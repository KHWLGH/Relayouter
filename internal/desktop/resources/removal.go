package resources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type committedIssue string

func (e committedIssue) Error() string { return string(e) }

// Close the form and reload the catalog after a committed change even if
// Magpie reported a write problem. Resubmitting removal would be unsafe.
func changeResult(message string, err error) (string, error) {
	var issue committedIssue
	if errors.As(err, &issue) {
		return issue.Error(), nil
	}
	return message, err
}

func syncCommitted(kind, action string) error {
	var res *library.Result
	var err error
	if kind == "指令集" {
		res, err = library.SaveInstructions(library.InstructionsChange{})
	} else {
		res, err = library.Sync()
	}
	if err != nil {
		return committedIssue(action + "，同步中断，请重试「同步分配」")
	}
	if len(res.Problems) > 0 {
		return committedIssue(i18n.F("%s，%d 个同步问题，详见「同步分配」", i18n.T(action), len(res.Problems)))
	}
	return nil
}

func impact(r Resource) string {
	var lines []string
	if r.bundle != "" {
		lines = append(lines, i18n.T("所属插件")+"　"+r.bundle)
	}
	if len(r.Agents) > 0 {
		lines = append(lines, i18n.T("全局 Agent")+"　"+strings.Join(r.Agents, "、"))
	}
	for _, p := range r.projects {
		lines = append(lines, i18n.T("项目")+"　"+p.Dir+"  "+p.note())
	}
	if r.subRules > 0 {
		lines = append(lines, i18n.F("包含 %d 条子规则及其锁定状态。", r.subRules))
	}
	if r.external {
		lines = append(lines, i18n.T("外部链接，原文件保留在原位置。"))
	}
	if r.disabled {
		lines = append(lines, i18n.T("当前已禁用。"))
	}
	if len(lines) == 0 {
		return i18n.T("没有 Agent 或项目分配。")
	}
	return strings.Join(lines, "\n")
}

func (lib *ResourceLibrary) removalImpact(kind string, r Resource) string {
	var lines []string
	if kind == "插件" {
		for _, k := range []string{"技能", "MCP 服务", "子 Agent", "Hooks"} {
			for _, part := range lib.Categories[k] {
				if part.bundle == r.Name {
					lines = append(lines, k+"「"+part.Name+"」\n"+impact(part))
				}
			}
		}
	}
	return strings.Join(append([]string{impact(r)}, lines...), "\n")
}

func (d *Library) confirmRemove(lib *ResourceLibrary, kind string, r Resource) {
	if kind == "项目" {
		d.Host.PromptSheet(&core.Sheet{Title: "从列表移除项目", Submit: "移除项目", Body: func(c *ui.Context) {
			widgets.Paragraph(c, r.Note+"\n"+i18n.T("仅移出项目列表。项目目录、已写入的配置和文件均保留。"))
		}, Apply: func(context.Context) (string, error) {
			return changeResult("已从列表移除项目", lib.remove(kind, r))
		}, Success: func(msg string) {
			if d.projectFilter == r.Note {
				d.projectFilter = ""
			}
			d.Tell(msg)
		}})
		return
	}
	text := lib.removalImpact(kind, r)
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "移入回收站", Submit: "移入回收站", Body: func(c *ui.Context) {
		if kind == "插件" {
			widgets.Paragraph(c, i18n.F("将移除%s「%s」及其组件。可在「资源库 → 回收站」一起恢复。", i18n.T(r.kindLabel(kind)), r.Name))
		} else {
			widgets.Paragraph(c, i18n.F("%s「%s」将从整个资源库移除，可在本机回收站恢复。", i18n.T(kind), r.Name))
		}
		widgets.Paragraph(c, syncScope(kind))
		widgets.Paragraph(c, text)
		if kind == "MCP 服务" || kind == "插件" {
			widgets.Paragraph(c, "相关服务的本机登录和自定义图标随记录加密保存，恢复时一并还原。")
		} else if kind == "环境变量" {
			widgets.Paragraph(c, "配置值随记录由当前 Windows 用户加密保存。")
		}
	}, Apply: func(context.Context) (string, error) {
		return changeResult("已移入回收站，可恢复", lib.remove(kind, r))
	}, Success: d.Tell})
}

func syncScope(kind string) string {
	if kind == "指令集" {
		return "将同步所有接收指令的 Agent。"
	}
	return "将同步整个资源库的分配，包括筛选范围外的 Agent 和项目。"
}

func (d *Library) trashRow(c *ui.Context, lib *ResourceLibrary, r Resource) {
	if r.trash == nil {
		return
	}
	c = c.Key(r.trash.ID)
	restore := func() { d.confirmRestore(lib, r) }
	note := r.trash.Removed.Local().Format("2006-01-02 15:04")
	if r.trash.Parts > 1 {
		note += i18n.F("  %d 个组件", r.trash.Parts-1)
	}
	if r.trash.Purging {
		note = "清理中断，请继续彻底删除"
	} else if r.trash.Pending {
		note = "移入中断，请恢复原文件"
	}
	if d.trashOrder != "" && d.resourceFilter == "" {
		note = i18n.T(r.kindLabel(r.trash.Kind)) + "  " + i18n.T(note)
	}
	sel := &d.trashSelection
	row := widgets.Row(c, 56).Gap(5)
	if sel.Has(r.trash.ID) {
		row.Background(widgets.Shade)
	}
	row.Children(func() {
		sel.Checkbox(c, r.trash.ID, r.Name)
		item := widgets.Flex(widgets.Action(c, "查看回收记录 "+r.Name, nil))
		item.OnClick(func() {
			mods := item.ClickModifiers()
			if sel.Count() > 0 || mods&(ui.Shift|ui.Cmd) != 0 || r.trash.Purging {
				sel.Pick(r.trash.ID, !sel.Has(r.trash.ID), mods&ui.Shift != 0)
			} else {
				restore()
			}
		}).Disabled(d.Saving || d.Shelf.Busy).Height(49).PaddingX(5).Justify(ui.Start).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.RawTip(c, widgets.RawLabel(c, r.Name, 15, widgets.Ink).FontWeight(600), r.Name)
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
			})
		})
		if sel.Count() > 0 {
			return
		}
		widgets.Button(c, "恢复", false, restore).Disabled(r.trash.Purging || d.Saving || d.Shelf.Busy)
		widgets.IconButton(c, "trash", "彻底删除", false, func() {
			text := i18n.F("永久删除本机回收站中的%s「%s」及其回收文件。", i18n.T(r.kindLabel(r.trash.Kind)), r.Name)
			if r.trash.Parts > 1 {
				text += "\n" + i18n.F("包括 %d 个插件组件。", r.trash.Parts-1)
			}
			if r.subRules > 0 {
				text += "\n" + i18n.F("包括 %d 条子规则。", r.subRules)
			}
			text += "\n" + i18n.T("此操作无法撤销。外部文件与 Magpie 原有备份保留。")
			d.Host.Confirm("彻底删除", text, "彻底删除", func() error { return lib.purge(r) })
		}).Label(i18n.T("彻底删除") + " " + r.Name).Disabled(r.trash.Pending || d.Saving || d.Shelf.Busy)
	})
	widgets.Rule(c)
}

func (d *Library) confirmRestore(lib *ResourceLibrary, r Resource) {
	withProjects := true
	d.Host.PromptSheet(&core.Sheet{Title: "恢复" + r.kindLabel(r.trash.Kind), Submit: "恢复", Body: func(c *ui.Context) {
		widgets.Paragraph(c, i18n.F("恢复「%s」及原有启用状态和 Agent 分配。遇到同名资源或文件会停止。", r.Name))
		widgets.Paragraph(c, syncScope(r.trash.Kind))
		widgets.Paragraph(c, impact(r))
		if r.trash.Parts > 1 {
			widgets.KeyValue(c, "随插件恢复", fmt.Sprintf("%d 个组件", r.trash.Parts-1))
		}
		if len(r.projects) > 0 && !r.trash.Pending {
			widgets.Checked(c, "恢复项目分配及项目内禁用设置", &withProjects)
			if !withProjects {
				widgets.Paragraph(c, "本次仅恢复全局分配，原项目例外也将放弃。")
			}
			var missing []string
			for _, p := range r.projects {
				if !slices.ContainsFunc(lib.Categories["项目"], func(row Resource) bool { return row.Note == p.Dir }) {
					missing = append(missing, filepath.Base(p.Dir))
				}
			}
			if len(missing) > 0 {
				widgets.Paragraph(c, i18n.T("项目已移出列表，请重新添加或取消勾选。")+"\n"+strings.Join(missing, i18n.T("、")))
			}
		}
	}, Apply: func(context.Context) (string, error) {
		return changeResult("已恢复"+r.kindLabel(r.trash.Kind), lib.restore(r, withProjects))
	}, Success: d.Tell})
}
