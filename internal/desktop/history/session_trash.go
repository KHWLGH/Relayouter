package history

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

type sessionTrash struct {
	sel                widgets.TrashSelection
	query, agent, sort string
	focus              bool
	snapshot           *[]sessions.Trashed
	agents             []widgets.NamedValue
	filter             [3]string
	shown              []int
	list               ui.ListState
	gateway            bool
}

func (d *Browser) ResetSessionTrash() { d.removed = sessionTrash{} }

func (d *Browser) TrashKeys(c *ui.Context) bool {
	t := &d.removed
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyF):
		t.focus = true
	case !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyA):
		t.sel.All()
	case c.Shortcut(0, ui.KeyEscape):
		switch {
		case t.sel.Clear():
		case t.query != "":
			t.query = ""
		case t.agent != "":
			t.agent = ""
		default:
			d.LeaveTrash()
		}
	default:
		return false
	}
	return true
}

func trashSource(s sessions.Trashed) string {
	if s.Gateway {
		return i18n.T("网关记录")
	}
	if s.Forgot {
		return i18n.T("已从列表移除")
	}
	if s.Cwd != "" {
		return sessionstats.PlaceName(s.Cwd)
	}
	return ""
}

var sessionTrashSort = []widgets.NamedValue{{Name: "最近删除"}, {Name: "最早删除", Value: "old"}, {Name: "按大小", Value: "size"}, {Name: "按来源", Value: "source"}}

func (t *sessionTrash) update(rows *[]sessions.Trashed) {
	filter := [3]string{t.query, t.agent, t.sort}
	if t.snapshot == rows && t.filter == filter {
		return
	}
	if t.snapshot != rows {
		t.agents = []widgets.NamedValue{{Name: "全部客户端"}}
		seen := map[string]bool{"": true}
		for _, s := range *rows {
			if !seen[s.Agent] {
				seen[s.Agent] = true
				t.agents = append(t.agents, widgets.NamedValue{Name: widgets.ContextAgentName(s.Agent), Value: s.Agent})
			}
		}
		slices.SortFunc(t.agents[1:], func(a, b widgets.NamedValue) int { return cmp.Compare(a.Name, b.Name) })
		if !seen[t.agent] {
			t.agent = ""
			filter[1] = ""
		}
	}
	t.snapshot, t.filter = rows, filter
	t.shown = t.shown[:0]
	t.gateway = false
	for i, s := range *rows {
		if t.agent != "" && t.agent != s.Agent {
			continue
		}
		if t.query != "" && !widgets.Matches(t.query, s.ID, s.Title, s.Cwd, s.Agent, widgets.ContextAgentName(s.Agent), trashSource(s)) {
			continue
		}
		t.shown = append(t.shown, i)
		t.gateway = t.gateway || s.Gateway
	}
	if t.sort != "" {
		slices.SortStableFunc(t.shown, func(i, j int) int {
			a, b := (*rows)[i], (*rows)[j]
			switch t.sort {
			case "size":
				return cmp.Compare(b.Size, a.Size)
			case "source":
				return cmp.Compare(a.Agent, b.Agent)
			default:
				return a.Deleted.Compare(b.Deleted)
			}
		})
	}
	key := func(i int) string { return (*rows)[t.shown[i]].Key }
	t.sel.Bind(rows, t.query, t.agent, len(t.shown), key)
	t.list = ui.ListState{Key: func(i int) any { return key(i) }}
}

func (t *sessionTrash) selected() []sessions.Trashed {
	out := make([]sessions.Trashed, 0, t.sel.Count())
	for _, i := range t.shown {
		if s := (*t.snapshot)[i]; t.sel.Has(s.Key) {
			out = append(out, s)
		}
	}
	return out
}

func (d *Browser) TrashView(c *ui.Context, rows *[]sessions.Trashed) {
	t := &d.removed
	t.update(rows)
	if len(*rows) == 0 {
		widgets.Empty(c, "回收站为空")
		return
	}
	compact := d.ContentWidth > 0 && d.ContentWidth < 530
	search := func() {
		field := widgets.Flex(widgets.SearchField(c, "搜索已删除会话", &t.query, "搜索标题、项目或会话 ID")).Label(i18n.T("搜索已删除会话"))
		if t.focus {
			t.focus = false
			field.Focus()
		}
		if t.query != "" {
			widgets.Quick(c, "close", "清除回收站搜索", func() { t.query = "" })
		}
	}
	if compact {
		widgets.Row(c, 42).Gap(8).Children(search)
	}
	widgets.Row(c, 48).Gap(8).Children(func() {
		if !compact {
			search()
		}
		widgets.SelectValue(c, "回收站客户端", t.agent, t.agents, func(id string) { t.agent = id }).Width(124)
		widgets.SelectValue(c, "会话回收站排序", t.sort, sessionTrashSort, func(id string) { t.sort = id }).Width(106)
		if compact {
			widgets.Flex(ui.Box(c))
		}
		widgets.Quick(c, "folder", "复制回收站路径", func() { d.CopyText(sessions.TrashDir()) })
	})
	if len(t.shown) == 0 {
		widgets.Empty(c, "没有匹配的已删除会话")
		widgets.Button(c, "清除筛选", false, func() { t.query, t.agent = "", "" })
		return
	}
	busy := d.SessionWorking || d.Trash.Busy || d.Saving || d.Trash.Issue != ""
	t.sel.Bar(c, busy, func() { d.askRestoreSessions(t.selected()) }, func() { d.AskPurge(t.selected()) })
	widgets.List(c.Key("已删除的会话"), &t.list, len(t.shown), func(i int) {
		s := (*rows)[t.shown[i]]
		name := widgets.Fallback(s.Title, s.ID)
		info := widgets.ContextAgentName(s.Agent)
		if source := trashSource(s); source != "" {
			info += "（" + source + "）"
		}
		deleted := ""
		if !s.Deleted.IsZero() {
			deleted = s.Deleted.In(widgets.DisplayZone()).Format("2006/01/02 15:04")
		}
		c := c.Key(s.Key)
		row := widgets.Row(c, 68).Gap(9)
		if t.sel.Has(s.Key) {
			row.Background(widgets.Shade)
		}
		row.Children(func() {
			t.sel.Checkbox(c, s.Key, name)
			item := widgets.Flex(widgets.Action(c, "选择已删除会话 "+s.Key, nil))
			item.OnClick(func() {
				t.sel.Pick(s.Key, !t.sel.Has(s.Key), item.ClickModifiers()&ui.Shift != 0)
			}).Height(58).PaddingX(4).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(6).Children(func() {
					widgets.RawTip(c, widgets.RawLabel(c, name, 15, widgets.Ink).FontWeight(640), name)
					widgets.Row(c, 18).Gap(8).Children(func() {
						widgets.Tip(c, widgets.Flex(widgets.Label(c, info, 13, widgets.Body)), strings.TrimSpace(info+"\n"+deleted+"\n"+s.Cwd))
						if deleted != "" {
							if compact {
								widgets.Tip(c, widgets.Label(c, widgets.SessionLast(s.Deleted), 12, widgets.Body), "删除时间 "+deleted)
							} else {
								widgets.Label(c, deleted, 12, widgets.Body)
							}
						}
					})
				})
			})
			if s.Size > 0 {
				widgets.Label(c, widgets.ByteLabel(s.Size), 13, widgets.Body)
			}
			if t.sel.Count() == 0 {
				widgets.Tip(c, widgets.Button(c, "还原", false, func() { d.restoreSession(s) }).Disabled(busy), "还原到原位置")
				widgets.Quick(c, "trash", "永久删除 "+s.Key, func() { d.AskPurge([]sessions.Trashed{s}) }).Disabled(busy)
			}
		})
		widgets.Rule(c)
	})
	if t.gateway {
		widgets.Row(c, 36).Children(func() { widgets.Label(c, "网关对话正文仍按记录保留期限清理。", 13, widgets.Body) })
	}
}

func trashSessionReview(c *ui.Context, s sessions.Trashed) {
	name := widgets.Fallback(s.Title, s.ID)
	if !s.Deleted.IsZero() {
		name = i18n.F("%s（%s 删除）", name, s.Deleted.In(widgets.DisplayZone()).Format("01/02 15:04"))
	}
	widgets.RawKeyValue(c, i18n.T(widgets.ContextAgentName(s.Agent)), name)
}

func (d *Browser) askRestoreSessions(rows []sessions.Trashed) {
	if len(rows) == 0 {
		return
	}
	var out sessionOutcome
	var review widgets.TrashReview
	d.Host.PromptSheet(&core.Sheet{Title: "恢复所选会话", Submit: "恢复", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, fmt.Sprintf("将 %d 个会话还原到原位置。原位置已被占用的会话会留在回收站。", len(rows)))
		review.List(c, len(rows), func(i int) { trashSessionReview(c, rows[i]) })
	}, Progress: review.Progress("正在恢复会话", len(rows)), Apply: func(ctx context.Context) (string, error) {
		out = restoreSessions(ctx, rows, magpieapi.Local, &review)
		return "", nil
	}, Success: func(string) {
		if out.done > 0 {
			d.sessionsChanged()
		} else {
			d.LoadTrash()
		}
		d.reportSessionOutcome(fmt.Sprintf("已恢复 %d / %d 个会话", out.done, len(rows)), out)
	}})
}

// Magpie serializes restores under its own lock and checks every destination
// before moving any file in a session. Do not abort unrelated restores.
func restoreSessions(ctx context.Context, rows []sessions.Trashed, client magpieapi.Client, review *widgets.TrashReview) sessionOutcome {
	var out sessionOutcome
	for _, s := range rows {
		if ctx.Err() != nil {
			break
		}
		if err := client.Call(ctx, "sessions/restore", nil, map[string]string{"key": s.Key}, nil); err != nil {
			reason := err.Error()
			if strings.Contains(reason, "is there again; nothing was restored") {
				reason = "原位置已被占用，已保留回收记录"
			}
			out.reject(widgets.Fallback(s.Title, s.ID), reason)
		} else {
			out.done++
		}
		review.Step()
	}
	return out
}
