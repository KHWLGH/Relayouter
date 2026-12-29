package resources

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// The trash owns its type selection and search. Keep searchable rows and
// deletion snapshots separate so a filtered page never purges hidden items.
func (d *Library) resourceTrashView(c *ui.Context, lib *ResourceLibrary) {
	rows := lib.Categories[trashKind]
	groups := map[string][]Resource{}
	for _, r := range rows {
		if r.trash == nil {
			continue
		}
		kind := r.kindLabel(r.trash.Kind)
		groups[kind] = append(groups[kind], r)
	}
	var kinds []string
	for _, kind := range libraryKinds {
		if len(groups[kind]) > 0 || d.resourceFilter == kind {
			kinds = append(kinds, kind)
		}
	}
	ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).Width(min(190, max(148, d.ContentWidth*.25))).FillHeight().PaddingTop(10).Children(func() {
			widgets.List(c.Key("回收分类"), nil, 1+len(kinds), func(i int) {
				kind, name, n := "", "全部", len(rows)
				if i > 0 {
					kind = kinds[i-1]
					name = kind
					n = len(groups[kind])
				}
				active := d.resourceFilter == kind
				b := widgets.Action(c, "回收站类型 "+name, func() { d.resourceFilter = kind }).FillWidth().Height(38).PaddingX(9).Gap(6)
				if active {
					b.Background(widgets.Shade)
				}
				b.Children(func() {
					if active {
						widgets.SelectionMark(c, 38)
					}
					widgets.Icon(c, widgets.Fallback(kind, "trash"), 15, widgets.Body)
					widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 13, widgets.Ink)).FontWeight(600), name)
					widgets.Label(c, widgets.Number(n), 12, widgets.Body)
				})
				widgets.Rule(c)
			})
		})
		ui.Box(c).Width(1).FillHeight().Background(widgets.Line).MarginLeft(11).MarginRight(12)
		widgets.Flex(ui.Column(c)).FillHeight().Children(func() {
			var shown []Resource
			for _, kind := range kinds {
				if d.resourceFilter != "" && d.resourceFilter != kind {
					continue
				}
				for _, r := range groups[kind] {
					if lib.matches(r, d.ResourceQuery) {
						shown = append(shown, r)
					}
				}
			}
			widgets.Row(c, 54).Gap(8).Children(func() {
				search := widgets.Flex(widgets.SearchField(c, "搜索资源回收站", &d.ResourceQuery, "搜索名称、类型、Agent 或项目")).Label("搜索资源回收站")
				if d.FocusResource {
					d.FocusResource = false
					search.Focus()
				}
				if d.ResourceQuery != "" {
					widgets.Quick(c, "close", "清空搜索", func() { d.ResourceQuery = "" })
				}
				widgets.Label(c, fmt.Sprintf("%d 项", len(shown)), 13, widgets.Body)
			})
			widgets.Rule(c)
			if lib.trashError != "" {
				widgets.Paragraph(c, lib.trashError)
			}
			if len(shown) == 0 {
				switch {
				case len(rows) == 0 && lib.trashError == "":
					widgets.Empty(c, "回收站为空")
				case len(rows) > 0:
					widgets.Empty(c, "没有匹配的回收记录")
				}
				return
			}
			widgets.List(c.Key(trashKind).Key(d.resourceFilter).Key(d.ResourceQuery), nil, len(shown), func(i int) {
				r := shown[i]
				if d.resourceFilter == "" && (i == 0 || shown[i-1].kindLabel(shown[i-1].trash.Kind) != r.kindLabel(r.trash.Kind)) {
					widgets.Row(c, 34).Children(func() { widgets.Label(c, r.kindLabel(r.trash.Kind), 13, widgets.Ink).FontWeight(650) })
				}
				d.trashRow(c, lib, r)
			})
		})
	})
}

func (d *Library) ResourceTrashActions(c *ui.Context) {
	lib := d.Shelf.Data
	if lib == nil || len(lib.Categories[trashKind]) == 0 || d.resourceFilter != "" || d.ResourceQuery != "" {
		return
	}
	rows := lib.Categories[trashKind]
	pending := slices.ContainsFunc(rows, func(r Resource) bool { return r.trash == nil || r.trash.Pending })
	button := widgets.Button(c, "清空回收站", false, func() { d.confirmEmptyTrash(lib, rows) })
	button.Disabled(d.Saving || d.Shelf.Busy || d.Shelf.Issue != "" || pending || lib.trashError != "")
	if pending {
		widgets.Tip(c, button, "请先恢复移入中断的记录")
	}
}

func (d *Library) confirmEmptyTrash(lib *ResourceLibrary, rows []Resource) {
	d.Host.PromptSheet(&core.Sheet{Title: "清空资源回收站", Submit: "永久删除", Body: func(c *ui.Context) {
		widgets.Paragraph(c, fmt.Sprintf("将永久删除当前回收站中的 %d 条记录及其回收文件。此操作无法撤销。", len(rows)))
	}, Apply: func(ctx context.Context) (string, error) {
		if _, err := lib.current(); err != nil {
			return "", err
		}
		// Only delete the records displayed at confirmation. Each purge checks
		// the original record digest and file identities under the trash lock.
		for i, r := range rows {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if err := lib.purge(r); err != nil {
				return fmt.Sprintf("已清理 %d / %d 项，%s", i, len(rows), core.ErrorText(err)), nil
			}
		}
		return fmt.Sprintf("已永久删除 %d 项", len(rows)), nil
	}, Success: d.Tell})
}
