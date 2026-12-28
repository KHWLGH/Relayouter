package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

type sessionManagement struct {
	trash     dataset[[]sessions.Trashed]
	trashList ui.ListState
	moveUndo  []sessions.CodexMove
}

func (d *desktop) codexSelected() bool {
	if book := d.books.data; book != nil {
		for id := range d.bookSelection {
			if canMoveCodex(book.byID[id]) {
				return true
			}
		}
	}
	return false
}

func (d *desktop) bookActions(c *ui.Context) {
	if d.sub == "回收站" {
		button(c, "返回会话", false, d.leaveTrash).Tooltip("返回会话   Esc")
		if rows := d.trash.data; rows != nil && len(*rows) != 0 {
			button(c, "清空回收站", false, func() { d.askPurge(*rows) }).Disabled(d.sessionWorking || d.trash.busy)
		}
		return
	}
	if d.fromUsage() {
		button(c, "返回用量", false, func() { d.back(false) }).Tooltip("返回刚才的位置   Esc")
	}
	switch {
	case d.codexSelected():
		button(c, "迁移 Codex 会话", false, func() {
			book := d.books.data
			d.planCodexMove(d.checkedSessions(book, d.bookRows(book)))
		}).Disabled(d.saving)
	case len(d.moveUndo) > 0:
		button(c, "撤销迁移", false, d.undoCodexMove).Disabled(d.saving)
	default:
		action(c, "网关记录", d.gatewayRecording).Height(32).PaddingX(7).Tooltip("设置网关会话正文的本机记录").Children(func() {
			label(c, "网关记录", 14, body)
		})
	}
	button(c, "回收站", false, func() {
		d.bookSelection = nil
		d.visit("Sessions", "回收站")
	})
	button(c, "读取权限", false, func() { d.visit("Advanced", "会话权限") })
	if !d.fromUsage() || d.previous[len(d.previous)-1].tab != "会话" {
		button(c, "会话用量", true, func() { d.selectTab("会话") })
	}
}

// File operations can change both the session catalog and Usage › Sessions.
// Keep the current project, query and statistical filters while reloading.
func (d *desktop) sessionsChanged() {
	d.books.stale, d.activity.stale = true, true
	d.linkedSession = nil
	d.bookSelection = nil
	d.closeTopSession()
	d.closeRecentDetail()
	if d.section == "Sessions" {
		d.fetchSection(true)
	} else if d.section == "01-Usage" && d.tab == "会话" {
		d.loadActivity(true)
	}
	if d.index != nil {
		d.refresh()
	}
}

// Ask Magpie to classify just the selected rows. Its management view knows
// which files can move to trash, which can only be forgotten, and which
// need the installed agent's own permanent delete command.
type sessionRef struct{ agent, id string }

func managedSelection(ctx context.Context, list []sessions.Session) ([]sessions.Managed, error) {
	if len(list) == 0 {
		return nil, errors.New("请先选择会话")
	}
	native := make(map[sessionRef]sessions.Managed, len(list))
	gateway := map[sessionRef]bool{}
	for _, s := range list {
		ref := sessionRef{s.Agent, s.ID}
		if s.Gateway {
			gateway[ref] = false
		} else {
			native[ref] = sessions.Managed{}
		}
	}
	if len(native) != 0 {
		view := sessions.Manage(sessions.ManageAsk{
			Pick: func([]sessions.AgentCount) string { return sessions.EveryAgent },
			Page: func(rows sessions.ManagedRows) []int {
				var selected []int
				for i := range rows.Len() {
					if _, ok := native[sessionRef{rows.Agent(i), rows.ID(i)}]; ok {
						selected = append(selected, i)
					}
				}
				return selected
			},
		})
		for _, row := range view.Sessions {
			native[sessionRef{row.Agent, row.ID}] = row
		}
	}
	if len(gateway) > 0 {
		agents := map[string]bool{}
		for k := range gateway {
			agents[k.agent] = true
		}
		kept := sessions.NativeIDs(agents)
		hidden := sessions.GatewayHidden()
		for _, g := range usage.GatewayLasts() {
			ref := sessionRef{g.Agent, g.ID}
			if _, ok := gateway[ref]; ok && !kept[g.Agent][g.ID] && !hidden(g.Agent, g.ID, g.Last) {
				gateway[ref] = true
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	out := make([]sessions.Managed, 0, len(list))
	for _, s := range list {
		ref := sessionRef{s.Agent, s.ID}
		if s.Gateway && gateway[ref] {
			out = append(out, sessions.Managed{Session: s, Deletable: true})
		} else if row, ok := native[ref]; !s.Gateway && ok && row.ID != "" {
			out = append(out, row)
		} else {
			return nil, errors.New("会话来源已变化，请刷新后重新选择")
		}
	}
	return out, nil
}

type sessionOutcome struct {
	done   int
	issues []string
}

func (o *sessionOutcome) reject(name, reason string) {
	o.issues = append(o.issues, name+" · "+errorText(errors.New(reason)))
}

func (d *desktop) reportSessionOutcome(message string, out sessionOutcome) {
	if len(out.issues) == 0 {
		d.tell(message)
		return
	}
	d.promptSheet(&sheet{title: "会话处理结果", body: func(c *ui.Context) {
		paragraph(c, message)
		sectionLabel(c, "未处理 "+number(len(out.issues))+" 项")
		for _, reason := range out.issues[:min(len(out.issues), 30)] {
			paragraph(c, reason)
		}
		if len(out.issues) > 30 {
			label(c, "还有 "+number(len(out.issues)-30)+" 项", 14, body)
		}
	}})
}

func deleteManaged(ctx context.Context, rows []sessions.Managed) sessionOutcome {
	var out sessionOutcome
	groups := map[string][]string{}
	names := map[sessionRef]string{}
	var agents []string
	for _, s := range rows {
		name := sessionName(s.Session)
		if !s.Deletable {
			reason := "此会话只读"
			if s.Undeletable == "cursor-editor" {
				reason = "请在 Cursor 编辑器中删除此对话"
			}
			out.reject(name, reason)
			continue
		}
		if groups[s.Agent] == nil {
			agents = append(agents, s.Agent)
		}
		groups[s.Agent] = append(groups[s.Agent], s.ID)
		names[sessionRef{s.Agent, s.ID}] = name
	}
	for _, agent := range agents {
		ids := groups[agent]
		var reply gui.DeletedSessions
		err := usageAPI(ctx, "sessions/delete", nil, map[string]any{"agent": agent, "ids": ids}, &reply)
		if err != nil {
			for _, id := range ids {
				out.reject(names[sessionRef{agent, id}], err.Error())
			}
			continue
		}
		out.done += len(reply.Deleted)
		for _, item := range reply.Refused {
			reason := item.Error
			if item.Active {
				reason = "最近一分钟仍在写入，请稍后再试"
			}
			out.reject(names[sessionRef{agent, item.ID}], reason)
		}
	}
	return out
}

func (d *desktop) planSessionDelete(list []sessions.Session) {
	d.prepare("删除会话", func(ctx context.Context) (*sheet, error) {
		rows, err := managedSelection(ctx, list)
		if err != nil {
			return nil, err
		}
		return d.deleteSheet(rows), nil
	})
}

func (d *desktop) deleteSheet(rows []sessions.Managed) *sheet {
	var regular, permanent, gateway, forget, readonly int
	var total int64
	for _, s := range rows {
		switch {
		case !s.Deletable:
			readonly++
		case s.Permanent:
			permanent++
		case s.Gateway:
			gateway++
		case s.Forget:
			forget++
		default:
			total += s.Size
			regular++
		}
	}
	title, verb := "删除会话", "移入回收站"
	if permanent != 0 {
		title, verb = "确认永久删除", "永久删除"
	} else if forget == len(rows)-readonly {
		verb = "从列表移除"
	}
	form := &sheet{title: title, submit: verb, transient: true, body: func(c *ui.Context) {
		if permanent > 0 {
			paragraph(c, fmt.Sprintf("将调用 OpenCode 永久删除 %d 个会话及其子会话。此操作无法撤销。", permanent))
		}
		if regular > 0 {
			paragraph(c, fmt.Sprintf("%d 个会话的文件将移入 Magpie 回收站，可随时还原。", regular))
			keyValue(c, "文件大小", byteLabel(total))
		}
		if gateway > 0 {
			paragraph(c, fmt.Sprintf("将移除 %d 个网关会话，已记录的对话正文移入回收站。用量统计保留。", gateway))
		}
		if forget > 0 {
			paragraph(c, fmt.Sprintf("%d 个已卸载 Agent 的会话会从列表移除，可在回收站恢复显示。", forget))
		}
		if readonly > 0 {
			paragraph(c, fmt.Sprintf("%d 个只读会话将跳过。", readonly))
		}
		if readonly < len(rows) {
			paragraph(c, "最近一分钟仍在写入的会话会自动跳过。")
		}
		sectionLabel(c, "已选 "+number(len(rows))+" 个会话")
		for _, s := range rows[:min(len(rows), 12)] {
			keyValue(c, contextAgentName(s.Agent), sessionName(s.Session))
		}
		if len(rows) > 12 {
			label(c, "还有 "+number(len(rows)-12)+" 个会话", 14, body)
		}
	}}
	if readonly == len(rows) {
		return form
	}
	var out sessionOutcome
	form.apply = func(ctx context.Context) (string, error) {
		// Recheck the target type after confirmation. A newly installed
		// agent must never turn a reversible removal into a permanent one.
		selected := make([]sessions.Session, len(rows))
		for i, row := range rows {
			selected[i] = row.Session
		}
		fresh, err := managedSelection(ctx, selected)
		if err != nil {
			return "", err
		}
		for i, s := range fresh {
			old := rows[i]
			if s.Deletable != old.Deletable || s.Permanent != old.Permanent || s.Forget != old.Forget || s.Path != old.Path {
				return "", errors.New("会话的文件或删除方式已变化，请重新选择")
			}
		}
		out = deleteManaged(ctx, fresh)
		return "", nil
	}
	form.success = func(string) {
		if out.done > 0 {
			d.clearReader()
			d.sessionsChanged()
		}
		message := fmt.Sprintf("已处理 %d 个会话", out.done)
		if permanent == 0 && forget == 0 {
			message = fmt.Sprintf("%d 个会话已移入回收站", out.done)
		}
		d.reportSessionOutcome(message, out)
	}
	return form
}

func (d *desktop) loadTrash() {
	loadData(d, &d.trash, true, func(ctx context.Context) (*[]sessions.Trashed, error) {
		rows := sessions.Trash()
		return &rows, ctx.Err()
	})
}

func (d *desktop) leaveTrash() {
	if n := len(d.previous); n > 0 && d.previous[n-1].section == "Sessions" {
		d.back(false)
		return
	}
	d.visit("Sessions", "")
}

func (d *desktop) trashView(c *ui.Context, rows *[]sessions.Trashed) {
	items := *rows
	if len(items) == 0 {
		empty(c, "回收站为空")
		return
	}
	row(c, 56).Gap(14).Children(func() {
		heading(c, number(len(items))+" 个会话")
		ui.Spacer(c)
		action(c, "复制回收站路径", func() { d.copyText(sessions.TrashDir()) }).Height(32).Gap(7).Tooltip(sessions.TrashDir()).Children(func() {
			icon(c, "folder", 16, body)
			label(c, "复制回收站路径", 14, body)
		})
	})
	rule(c)
	d.trashList.Key = func(i int) any { return items[i].Key }
	ui.List(c.Key("已删除的会话"), &d.trashList, len(items), func(i int) {
		s := items[i]
		name := fallback(s.Title, s.ID)
		info := []string{contextAgentName(s.Agent), s.Deleted.Local().Format("2006/01/02 15:04")}
		if s.Gateway {
			info = append(info, "网关记录")
		} else if s.Forgot {
			info = append(info, "已从列表移除")
		} else if s.Cwd != "" {
			info = append(info, placeName(s.Cwd))
		}
		row(c, 78).Gap(16).Children(func() {
			flex(ui.Column(c)).Gap(7).Children(func() {
				label(c, name, 15, ink).FontWeight(640).Tooltip(name)
				label(c, strings.Join(info, "   ·   "), 13, body).Tooltip(s.Cwd)
			})
			if s.Size > 0 {
				label(c, byteLabel(s.Size), 13, body)
			}
			busy := d.sessionWorking || d.trash.busy || d.saving
			button(c, "还原", false, func() { d.restoreSession(s) }).Disabled(busy).Tooltip("还原到原位置")
			action(c, "永久删除 "+s.Key, func() { d.askPurge([]sessions.Trashed{s}) }).Disabled(busy).Height(32).PaddingX(6).Children(func() { label(c, "永久删除", 14, body) })
		})
		rule(c)
	}).FillWidth().MinHeight(0).Grow(1).Basis(0)
	if slices.ContainsFunc(items, func(s sessions.Trashed) bool { return s.Gateway }) {
		row(c, 42).Children(func() { label(c, "网关对话正文仍按记录保留期限清理。", 13, body) })
	}
}

func (d *desktop) restoreSession(s sessions.Trashed) {
	d.runSessionAction(func(ctx context.Context) (string, error) {
		return "会话已还原", usageAPI(ctx, "sessions/restore", nil, map[string]string{"key": s.Key}, nil)
	}, d.sessionsChanged)
}

func (d *desktop) askPurge(rows []sessions.Trashed) {
	if len(rows) == 0 {
		return
	}
	keys := make([]string, 0, len(rows))
	titles := make(map[string]string, len(rows))
	for _, row := range rows {
		keys = append(keys, row.Key)
		titles[row.Key] = fallback(row.Title, row.ID)
	}
	var out sessionOutcome
	d.promptSheet(&sheet{title: "永久删除会话", submit: "永久删除", transient: true, body: func(c *ui.Context) {
		paragraph(c, fmt.Sprintf("将从回收站永久删除 %d 个会话及其文件。此操作无法撤销。", len(keys)))
		for _, key := range keys[:min(8, len(keys))] {
			keyValue(c, "会话", titles[key])
		}
	}, apply: func(ctx context.Context) (string, error) {
		// Send the exact set the user reviewed, even for Empty Trash.
		var reply struct {
			Purged  []string
			Refused []struct{ Key, Error string }
		}
		if err := usageAPI(ctx, "sessions/purge", nil, map[string]any{"keys": keys}, &reply); err != nil {
			return "", err
		}
		out = sessionOutcome{done: len(reply.Purged)}
		for _, r := range reply.Refused {
			out.reject(titles[r.Key], r.Error)
		}
		return "", nil
	}, success: func(string) {
		d.loadTrash()
		d.reportSessionOutcome(fmt.Sprintf("已永久删除 %d 个会话", out.done), out)
	}})
}

func (d *desktop) gatewayRecording() {
	d.prepare("网关会话记录", func(ctx context.Context) (*sheet, error) {
		cfg := settings.Load()
		available := sessions.HasGatewayConversations()
		keep, limit := "长期保留", "不限"
		if span, ok := cfg.GatewayKeep(); ok {
			keep = fmt.Sprintf("%d 天", int(span/(24*time.Hour)))
		}
		if n, ok := cfg.GatewayKeepBytes(); ok {
			limit = byteLabel(n)
		}
		on := cfg.GatewayConversations
		return &sheet{title: "网关会话记录", submit: switchText(on) + "记录", transient: true, body: func(c *ui.Context) {
			keyValue(c, "在本机记录", enabledText(on))
			keyValue(c, "保留时间", keep)
			keyValue(c, "空间上限", limit)
			rule(c)
			ui.Box(c).Height(16)
			paragraph(c, "开启后，网关会在本机保存经它转发的对话正文，可能包含敏感信息。停用后，已记录的正文按保留期限清理。")
			if available {
				button(c, "停用并清除记录…", false, d.clearGatewayRecording)
			}
		}, apply: func(ctx context.Context) (string, error) {
			if settings.Load().GatewayConversations != on {
				return "", errChanged
			}
			return "", usageAPI(ctx, "sessions/recording", nil, map[string]bool{"on": !on}, nil)
		}, success: func(string) {
			d.settings.stale = true
			d.tell("本机网关会话记录" + enabledText(!on))
		}}, ctx.Err()
	})
}

func (d *desktop) clearGatewayRecording() {
	d.promptSheet(&sheet{title: "清除网关会话记录", submit: "停用并清除", transient: true, body: func(c *ui.Context) {
		paragraph(c, "将停用记录并永久清除本机保存的网关对话正文，包括回收站内的正文。用量统计与 Agent 自己的会话文件会保留。")
	}, apply: func(ctx context.Context) (string, error) {
		return "", usageAPI(ctx, "sessions/recording", nil, map[string]bool{"clear": true}, nil)
	}, success: func(string) {
		d.settings.stale = true
		discardData(&d.trash)
		d.invalidateUsage()
		d.tell("已停用记录并清除网关正文")
	}})
}
