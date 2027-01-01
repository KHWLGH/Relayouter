package resources

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var trashSortOptions = []widgets.NamedValue{{Name: "按类型"}, {Name: "最近删除", Value: "new"}, {Name: "最早删除", Value: "old"}, {Name: "按名称", Value: "name"}}

type resourceTrash struct {
	widgets.TrashSelection
	source             *ResourceLibrary
	query, kind, order string
	counts             map[string]int
	kinds              []string
	shown              []Resource
	interrupted        bool
}

func (d *Library) ResetResourceTrash() { d.trashSelection = resourceTrash{} }

func (d *Library) ResourceTrashKeys(c *ui.Context) bool {
	if !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyA) {
		d.trashSelection.All()
		return true
	}
	if d.trashSelection.Count() > 0 && c.Shortcut(0, ui.KeyEscape) {
		return d.trashSelection.Clear()
	}
	return false
}

// Materialize a new ordering only when the catalog or filter changes. A
// selection is retained across sort changes, never across snapshots.
func (v *resourceTrash) update(lib *ResourceLibrary, query, filter, order string) {
	if v.source == lib && v.query == query && v.kind == filter && v.order == order {
		return
	}
	v.source, v.query, v.kind, v.order = lib, query, filter, order
	v.counts = map[string]int{}
	v.kinds, v.shown, v.interrupted = nil, nil, false
	groups := map[string][]int{}
	rows := lib.Categories[trashKind]
	for i, r := range rows {
		if r.trash == nil {
			continue
		}
		kind := r.kindLabel(r.trash.Kind)
		v.counts[kind]++
		if (filter == "" || filter == kind) && lib.matches(r, query) {
			groups[kind] = append(groups[kind], i)
			v.interrupted = v.interrupted || r.trash.Pending || r.trash.Purging
		}
	}
	for _, kind := range libraryKinds {
		if v.counts[kind] > 0 || filter == kind {
			v.kinds = append(v.kinds, kind)
		}
		for _, i := range groups[kind] {
			v.shown = append(v.shown, rows[i])
		}
	}
	if order != "" {
		slices.SortStableFunc(v.shown, func(a, b Resource) int {
			switch order {
			case "old":
				return a.trash.Removed.Compare(b.trash.Removed)
			case "name":
				return cmp.Compare(a.Name, b.Name)
			default:
				return b.trash.Removed.Compare(a.trash.Removed)
			}
		})
	}
	v.Bind(lib, query, filter, len(v.shown), func(i int) string { return v.shown[i].trash.ID })
}

func (d *Library) resourceTrashView(c *ui.Context, lib *ResourceLibrary) {
	rows := lib.Categories[trashKind]
	v := &d.trashSelection
	v.update(lib, d.ResourceQuery, d.resourceFilter, d.trashOrder)
	kinds, shown := v.kinds, v.shown
	ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(widgets.PaneGap(d.ContentWidth)).Children(func() {
		ui.Column(c).Width(min(190, max(148, d.ContentWidth*.25))).FillHeight().PaddingTop(10).Children(func() {
			widgets.List(c.Key("回收分类"), nil, 1+len(kinds), func(i int) {
				kind, name, n := "", "全部", len(rows)
				if i > 0 {
					kind = kinds[i-1]
					name = kind
					n = v.counts[kind]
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
		widgets.Flex(ui.Column(c)).FillHeight().Children(func() {
			widgets.Row(c, 54).Gap(8).Children(func() {
				search := widgets.Flex(widgets.SearchField(c, "搜索资源回收站", &d.ResourceQuery, "搜索名称、类型、Agent 或项目")).Label(i18n.T("搜索资源回收站"))
				if d.FocusResource {
					d.FocusResource = false
					search.Focus()
				}
				if d.ResourceQuery != "" {
					widgets.Quick(c, "close", "清空搜索", func() { d.ResourceQuery = "" })
				}
				widgets.SelectValue(c, "资源回收站排序", d.trashOrder, trashSortOptions, func(value string) { d.trashOrder = value }).Width(106)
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
					widgets.Button(c, "清除筛选", false, func() { d.ResourceQuery, d.resourceFilter = "", "" })
				}
				return
			}
			d.trashBar(c, lib, shown)
			widgets.List(c.Key(d.listKey(trashKind)).Key(d.trashOrder), nil, len(shown), func(i int) {
				r := shown[i]
				if d.trashOrder == "" && d.resourceFilter == "" && (i == 0 || shown[i-1].kindLabel(shown[i-1].trash.Kind) != r.kindLabel(r.trash.Kind)) {
					widgets.Row(c, 34).Children(func() { widgets.Label(c, r.kindLabel(r.trash.Kind), 13, widgets.Ink).FontWeight(650) })
				}
				d.trashRow(c, lib, r)
			})
		})
	})
}

func (d *Library) ResourceTrashActions(c *ui.Context) {
	lib := d.Shelf.Data
	if lib == nil || len(lib.Categories[trashKind]) == 0 || d.resourceFilter != "" || d.ResourceQuery != "" || d.trashSelection.Count() > 0 {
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
				return i18n.F("已清理 %d / %d 项，%s", i, len(rows), core.ErrorText(err)), nil
			}
		}
		return fmt.Sprintf("已永久删除 %d 项", len(rows)), nil
	}, Success: d.Tell})
}
