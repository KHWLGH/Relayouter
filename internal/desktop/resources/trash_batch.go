package resources

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Library) trashBar(c *ui.Context, lib *ResourceLibrary, shown []Resource) {
	sel := &d.trashSelection
	apply := func(restore bool) {
		selected := make([]Resource, 0, sel.Count())
		for _, r := range shown {
			if sel.Has(r.trash.ID) {
				selected = append(selected, r)
			}
		}
		d.confirmTrashSelection(lib, selected, restore)
	}
	restore, purge := func() { apply(true) }, func() { apply(false) }
	if sel.interrupted && sel.Count() > 0 {
		for _, r := range shown {
			if !sel.Has(r.trash.ID) {
				continue
			}
			if r.trash.Purging {
				restore = nil
			}
			if r.trash.Pending {
				purge = nil
			}
		}
	}
	sel.Bar(c, d.Saving || d.Shelf.Busy || d.Shelf.Issue != "", restore, purge)
}

type trashOutcome struct {
	done   int
	issues []string
}

func (o *trashOutcome) issue(r Resource, err error) {
	o.issues = append(o.issues, r.kindLabel(r.trash.Kind)+"「"+r.Name+"」  "+core.ErrorText(err))
}

func (lib *ResourceLibrary) processTrash(ctx context.Context, rows []Resource, restore, withProjects bool, review *widgets.TrashReview) (trashOutcome, error) {
	var out trashOutcome
	if _, err := lib.current(); err != nil {
		return out, err
	}
	if !restore {
		for _, r := range rows {
			if ctx.Err() != nil {
				break
			}
			if err := lib.purge(r); err != nil {
				out.issue(r, err)
			} else {
				out.done++
			}
			review.Step()
		}
		return out, nil
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	cursor := &ResourceLibrary{dir: lib.dir, revision: lib.revision}
	type restored struct {
		row   Resource
		entry *trashRecord
	}
	var commits []restored
	regular, instructions := false, false
	// Interrupted removals may still depend on the exact starting revision.
	for _, pending := range []bool{true, false} {
		for _, r := range rows {
			if ctx.Err() != nil {
				break
			}
			if r.trash.Pending != pending {
				continue
			}
			e, err := cursor.restoreOne(r, withProjects)
			review.Step()
			if err != nil {
				out.issue(r, err)
				continue
			}
			if e.Parts[0].Kind == "指令集" {
				instructions = true
			} else {
				regular = true
			}
			commits = append(commits, restored{r, e})
		}
	}
	sync := func(kind string) {
		if err := syncCommitted(kind, "已恢复"); err != nil {
			out.issues = append(out.issues, core.ErrorText(err))
		}
	}
	if regular {
		sync("")
	}
	if instructions {
		sync("指令集")
	}
	for _, item := range commits {
		if err := cursor.finishRestore(item.row, item.entry); err != nil {
			out.issue(item.row, err)
		} else {
			out.done++
		}
	}
	return out, nil
}

func (d *Library) confirmTrashSelection(lib *ResourceLibrary, rows []Resource, restore bool) {
	if len(rows) == 0 {
		return
	}
	verb := "永久删除"
	if restore {
		verb = "恢复"
	}
	withProjects := true
	var out trashOutcome
	var review widgets.TrashReview
	d.Host.PromptSheet(&core.Sheet{Title: verb + "所选资源", Submit: verb, Body: func(c *ui.Context) {
		if restore {
			widgets.Paragraph(c, fmt.Sprintf("按列表顺序恢复 %d 项及其启用状态和 Agent 分配。遇到同名资源或文件时会跳过该项，保留回收记录。", len(rows)))
			widgets.Paragraph(c, "恢复后将同步相关分配，包括筛选范围外的 Agent 和项目。")
			if slices.ContainsFunc(rows, func(r Resource) bool { return len(r.projects) > 0 && !r.trash.Pending }) {
				widgets.Checked(c, "恢复项目分配及项目内禁用设置", &withProjects)
				if !withProjects {
					widgets.Paragraph(c, "本次仅恢复全局分配，原项目例外也将放弃。")
				}
			}
		} else {
			widgets.Paragraph(c, fmt.Sprintf("将永久删除所选的 %d 条记录及其回收文件，包括关联的插件组件和子规则。此操作无法撤销。外部文件与 Magpie 原有备份保留。", len(rows)))
		}
		review.List(c, len(rows), func(i int) {
			r := rows[i]
			widgets.KeyValue(c, r.kindLabel(r.trash.Kind), r.Name+"（"+r.trash.Removed.Local().Format("01/02 15:04")+"）")
		})
	}, Progress: review.Progress("正在"+verb+"资源", len(rows)), Apply: func(ctx context.Context) (string, error) {
		var err error
		out, err = lib.processTrash(ctx, rows, restore, withProjects, &review)
		return i18n.F("已%s %d / %d 项", i18n.T(verb), out.done, len(rows)), err
	}, Success: func(message string) {
		if len(out.issues) == 0 {
			d.Tell(message)
			return
		}
		d.Host.PromptSheet(&core.Sheet{Title: "资源处理结果", Body: func(c *ui.Context) {
			widgets.Paragraph(c, message)
			widgets.SectionLabel(c, fmt.Sprintf("需要检查的事项  %d", len(out.issues)))
			for _, issue := range out.issues[:min(30, len(out.issues))] {
				widgets.Paragraph(c, issue)
			}
			if len(out.issues) > 30 {
				widgets.Paragraph(c, fmt.Sprintf("另有 %d 项", len(out.issues)-30))
			}
		}})
	}})
}
