package history

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type subagentMenu struct {
	choices []widgets.NamedValue
	index   map[string]subagentEntry
}

func (book *Conversations) branches(id string) *subagentMenu {
	if menu := book.menus[id]; menu != nil {
		return menu
	}
	if len(book.ByID[id].Subagents) == 0 {
		return nil
	}
	if book.menus == nil {
		book.menus = map[string]*subagentMenu{}
	}
	menu := &subagentMenu{choices: []widgets.NamedValue{{Name: "主会话"}}, index: map[string]subagentEntry{}}
	for _, entry := range book.inner(id) {
		name := subagentTitle(entry.Sub)
		if entry.Depth > 0 {
			name = strings.Repeat("　", min(entry.Depth-1, 3)) + "↳ " + name
		}
		menu.choices = append(menu.choices, widgets.NamedValue{Value: entry.Sub.ID, Name: name})
		menu.index[entry.Sub.ID] = entry
	}
	book.menus[id] = menu
	return menu
}

func (book *Conversations) locationName(p sessionLocation) string {
	if p.sub != "" {
		if menu := book.branches(p.id); menu != nil {
			if entry, ok := menu.index[p.sub]; ok {
				return subagentTitle(entry.Sub)
			}
		}
	}
	return widgets.SessionName(book.ByID[p.id])
}

func (book *Conversations) parentOf(p sessionLocation) sessionLocation {
	if p.sub == "" {
		return sessionLocation{id: book.family().Parent[p.id]}
	}
	if menu := book.branches(p.id); menu != nil {
		return sessionLocation{p.id, menu.index[p.sub].Parent}
	}
	return sessionLocation{id: p.id}
}

func (book *Conversations) related(id string) bool {
	f := book.family()
	return f.Kind[id] != "" || len(f.Children[id]) > 0 || len(book.ByID[id].Subagents) > 0
}

// A relative can be outside the title, body, tag or directory filter. Keep
// that filter intact and leave its selection and bulk actions strictly scoped.
func (d *Browser) followThread(book *Conversations, target sessionLocation) {
	if d.Books.Data != nil {
		book = d.Books.Data
	}
	s, ok := book.ByID[target.id]
	if !ok {
		d.Tell("该会话已不可用，请刷新会话列表")
		return
	}
	if target.sub != "" {
		menu := book.branches(target.id)
		if menu == nil || menu.index[target.sub].Sub.ID == "" {
			d.Tell("该子 Agent 已不可用，请刷新会话列表")
			return
		}
	}
	if target == d.relationOrigin {
		d.relationOrigin = sessionLocation{}
	} else if d.relationOrigin.id == "" {
		rows := d.BookRows(book)
		if book.position(rows, target.id) < 0 && d.SessionMenu.Selected != "" {
			d.relationOrigin = d.location(d.SessionMenu.Selected)
		}
	}
	d.SessionMenu.Selected = target.id
	d.revealThread(book, target)
	if target.id != d.ReadingID || target.sub != d.SessionSub {
		d.SessionSub = target.sub
		d.readTranscript(target.id, s)
	}
}

func (d *Browser) browseRelations(book *Conversations, id string) {
	d.showSessionRelations(book, id, func(next, sub string) { d.followThread(book, sessionLocation{next, sub}) })
}

func (d *Browser) threadBar(c *ui.Context, book *Conversations, id string) {
	if !book.related(id) && d.relationOrigin.id == "" {
		return
	}
	current := d.location(id)
	parent := book.parentOf(current)
	menu := book.branches(id)
	tiny := d.ContentWidth < 500
	widgets.Row(c, 42).Gap(5).Children(func() {
		if origin := d.relationOrigin; origin.id != "" {
			widgets.Tip(c, widgets.IconAction(c, "prev", "返回筛选结果", func() { d.followThread(book, origin) }), "返回筛选结果中的「"+book.locationName(origin)+"」")
		}
		if parent.id != "" {
			widgets.Tip(c, widgets.IconAction(c, "moveUp", "返回上级会话", func() { d.followThread(book, parent) }), "返回上级会话「"+book.locationName(parent)+"」")
		}
		if menu != nil {
			name := "主会话"
			if current.sub != "" {
				name = book.locationName(current)
			}
			widgets.Flex(widgets.PickValue(c, "会话分支", "Agents", name, current.sub, menu.choices, func(sub string) { d.followThread(book, sessionLocation{id, sub}) }))
		} else {
			label := widgets.Fallback(book.family().Kind[id], "主会话")
			if parent.id != "" {
				label = "「" + book.locationName(parent) + "」的" + label
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, label, 13, widgets.Body)), label)
		}
		if tiny && menu != nil {
			widgets.Quick(c, "路由组", "会话关系", func() { d.browseRelations(book, id) })
		} else {
			widgets.IconButton(c, "路由组", "会话关系", false, func() { d.browseRelations(book, id) })
		}
	})
	widgets.Rule(c)
}
