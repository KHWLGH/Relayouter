package history

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var (
	sessionClosed = widgets.Symbol("M9 5l7 7-7 7")
	sessionBranch = widgets.Symbol("M6 4v9a4 4 0 0 0 4 4h9m-5-5 5 5-5 5")
	collapseTree  = widgets.Symbol("M5 4l7 6 7-6M5 20l7-6 7 6")
	expandTree    = widgets.Symbol("M5 9l7-6 7 6M5 15l7 6 7-6")
)

func (d *Browser) projectToggle(c *ui.Context, book *Conversations) {
	t := book.tree
	label, icon := "折叠所有项目", collapseTree
	if t.allClosed {
		label, icon = "展开所有项目", expandTree
	}
	widgets.Tip(c, widgets.Action(c, label, func() {
		folds := d.projectFolds(t)
		for key := range t.dirs {
			if t.allClosed {
				delete(folds, key)
			} else {
				folds[key] = true
			}
		}
		book.Grouped, book.catalog = nil, nil
		d.SessionMenu.Lists.ScrollTo(0, ui.Start)
		d.SessionMenu.Revealed = ""
	}).Size(25, 31), label).Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(widgets.Body)
	})
}

func treeGuides(c *ui.Context, depth int, height float32) {
	for level := range min(depth, 4) {
		ui.Box(c).Absolute().Top(0).Left(float32(level)*9+5).Size(1, height).Background(widgets.Line).IgnoreInput(true)
	}
}

func treeIndent(depth int) float32 { return float32(min(depth, 4)) * 9 }

func treeIcon(c *ui.Context, open bool) {
	icon := sessionClosed
	if open {
		icon = widgets.DownIcon
	}
	ui.Icon(c, icon).Size(14, 14).TextColor(widgets.Body).Shrink(0)
}

func (d *Browser) bookProject(c *ui.Context, book *Conversations, e widgets.Item, key string) {
	t := book.tree
	node := t.dirs[key]
	if node == nil {
		return
	}
	folds := d.projectFolds(t)
	closed := folds[key]
	title := "折叠项目 "
	if closed {
		title = "展开项目 "
	}
	name := key
	if strings.Contains(name, "\x00") {
		name = node.Name
	}
	hint := widgets.Fallback(node.Path, node.Name) + "\n" + e.Note + " 个顶层会话"
	if len(node.Children) > 0 {
		hint += fmt.Sprintf("，%d 个子项目", len(node.Children))
	}
	widgets.Tip(c, widgets.Action(c, title+name, func() {
		if closed {
			delete(folds, key)
		} else {
			folds[key] = true
		}
		book.Grouped, book.catalog = nil, nil
	}).FillWidth().Height(32).Gap(5).PaddingLeft(4+treeIndent(t.depth[e.ID])).PaddingRight(6), hint).PopoverMenu(func(m *ui.Menu) {
		if len(node.Items) > 0 && m.Item(i18n.T("选择项目中的会话")).Chosen() {
			d.selectProject(t, node, false)
		}
		if len(node.Children) > 0 {
			if m.Item(i18n.T("选择此项目和子项目的会话")).Chosen() {
				d.selectProject(t, node, true)
			}
			if m.Item(i18n.T("展开所有子项目")).Chosen() {
				var expand func(*projectNode)
				expand = func(p *projectNode) {
					delete(folds, p.Key)
					for _, child := range p.Children {
						expand(child)
					}
				}
				expand(node)
				book.Grouped, book.catalog = nil, nil
			}
		}
		if node.Path != "" && m.Item(i18n.T("复制项目路径")).Chosen() {
			d.CopyText(node.Path)
		}
	}).Children(func() {
		treeGuides(c, t.depth[e.ID], 32)
		treeIcon(c, !closed)
		widgets.Icon(c, "folder", 15, widgets.Body)
		widgets.Flex(widgets.RawLabel(c, e.Name, 14, widgets.Ink)).FontWeight(650)
		widgets.Label(c, e.Note, 12, widgets.Body)
	})
}

func (d *Browser) threadToggle(c *ui.Context, book *Conversations, e widgets.Item, count int) {
	open := d.familyOpen(book.tree, e.ID)
	label := "展开关联会话 "
	if open {
		label = "折叠关联会话 "
	}
	widgets.Tip(c, widgets.Action(c, label+e.ID, func() {
		d.setFamilyOpen(book.tree, e.ID, !open)
		book.Grouped, book.catalog = nil, nil
	}).Size(21, 36).Shrink(0), i18n.F("%s（%d 条）", i18n.T(strings.TrimSpace(label)), count)).Children(func() { treeIcon(c, open) })
}

func (d *Browser) embeddedRow(c *ui.Context, book *Conversations, e widgets.Item, active bool, open func()) {
	widgets.Row(c, 48).PaddingLeft(treeIndent(book.tree.depth[e.ID])).Children(func() {
		treeGuides(c, book.tree.depth[e.ID], 48)
		b := widgets.Flex(widgets.Action(c, "打开子 Agent "+e.ID, open)).Height(45).PaddingX(6).Gap(7)
		if active {
			b.Background(widgets.Shade)
		}
		widgets.RawTip(c, b, e.Name+"\n"+i18n.T(e.Note)).Children(func() {
			if active {
				widgets.SelectionMark(c, 45)
			}
			ui.Icon(c, sessionBranch).Size(14, 14).TextColor(widgets.Body)
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.RawLabel(c, e.Name, 13, widgets.Ink).FontWeight(590).FillWidth()
				widgets.Label(c, e.Note, 12, widgets.Body).FillWidth()
			})
		})
	})
	widgets.Rule(c)
}
