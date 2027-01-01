package history

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type sessionManagement struct {
	Trash    core.Dataset[[]sessions.Trashed]
	removed  sessionTrash
	MoveUndo []sessions.CodexMove
}

func (d *Browser) codexSelected() bool {
	if book := d.Books.Data; book != nil {
		for id := range d.BookSelection {
			if canMoveCodex(book.ByID[id]) {
				return true
			}
		}
	}
	return false
}

func (d *Browser) BookActions(c *ui.Context) {
	if d.Sub == "回收站" {
		widgets.Tip(c, widgets.Button(c, "返回会话", false, d.LeaveTrash), "返回会话   Esc")
		if rows := d.Trash.Data; rows != nil && len(*rows) != 0 && d.removed.query == "" && d.removed.agent == "" && d.removed.sel.Count() == 0 {
			widgets.Button(c, "清空回收站", false, func() { d.AskPurge(*rows) }).Disabled(d.SessionWorking || d.Trash.Busy || d.Saving || d.Trash.Issue != "")
		}
		return
	}
	move := d.codexSelected()
	title := "网关记录"
	if move {
		title = "迁移 Codex 会话"
	} else if len(d.MoveUndo) > 0 {
		title = "撤销迁移"
	}
	fromUsage := d.FromUsage()
	usage := !fromUsage || d.Previous[len(d.Previous)-1].Tab != "会话"
	// Leave space for the page title, plugin actions and the refresh control.
	budget := d.ContentWidth - 142
	for _, name := range []string{title, "回收站", "读取权限", "返回用量", "会话用量"} {
		if name == "返回用量" && !fromUsage || name == "会话用量" && !usage {
			continue
		}
		w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(name), Font: c.Theme().Font, Size: 13})
		budget -= w + 30
	}
	if fromUsage {
		back := func() { d.Host.Back(false) }
		if budget < 0 {
			widgets.Quick(c, "prev", "返回用量", back)
		} else {
			widgets.Tip(c, widgets.Button(c, "返回用量", false, back), "返回刚才的位置   Esc")
		}
	}
	switch {
	case move:
		widgets.Button(c, title, false, func() {
			book := d.Books.Data
			d.planCodexMove(d.checkedSessions(book, d.BookRows(book)))
		}).Disabled(d.Saving)
	case len(d.MoveUndo) > 0:
		widgets.Button(c, title, false, d.UndoCodexMove).Disabled(d.Saving)
	default:
		widgets.Tip(c, widgets.Action(c, title, d.GatewayRecording).Height(32).PaddingX(7), "设置网关会话正文的本机记录").Children(func() {
			widgets.Label(c, title, 14, widgets.Body)
		})
	}
	trash := func() {
		d.BookSelection = nil
		d.Host.Visit("Sessions", "回收站")
	}
	permissions := func() { d.Host.Visit("Advanced", "会话权限") }
	if budget < 0 {
		widgets.Quick(c, "trash", "回收站", trash)
		widgets.Quick(c, "内容检查", "读取权限", permissions)
	} else {
		widgets.Button(c, "回收站", false, trash)
		widgets.Button(c, "读取权限", false, permissions)
	}
	if usage {
		widgets.Button(c, "会话用量", true, func() { d.Host.SelectTab("会话") })
	}
}

// File operations can change both the session catalog and Usage › Sessions.
// Keep the current project, query and statistical filters while reloading.
func (d *Browser) sessionsChanged() {
	d.Books.Stale, d.Activity.Stale = true, true
	d.LinkedSession = nil
	d.BookSelection = nil
	d.CloseTopSession()
	d.CloseRecentDetail()
	if d.Section == "Sessions" {
		d.Host.FetchSection(true)
	} else if d.Section == "01-Usage" && d.Tab == "会话" {
		d.LoadActivity(true)
	}
	if d.Index != nil {
		d.Host.Refresh()
	}
}

// Ask Magpie to classify just the selected rows. Its management view knows
// which files can move to trash, which can only be forgotten, and which
// need the installed agent's own permanent delete command.
type sessionRef struct{ agent, id string }

func ManagedSelection(ctx context.Context, list []sessions.Session) ([]sessions.Managed, error) {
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
	o.issues = append(o.issues, name+"  "+core.ErrorText(errors.New(reason)))
}

func (d *Browser) reportSessionOutcome(message string, out sessionOutcome) {
	if len(out.issues) == 0 {
		d.Tell(message)
		return
	}
	d.Host.PromptSheet(&core.Sheet{Title: "会话处理结果", Body: func(c *ui.Context) {
		widgets.Paragraph(c, message)
		widgets.SectionLabel(c, "未处理 "+widgets.Number(len(out.issues))+" 项")
		for _, reason := range out.issues[:min(len(out.issues), 30)] {
			widgets.Paragraph(c, reason)
		}
		if len(out.issues) > 30 {
			widgets.Label(c, "还有 "+widgets.Number(len(out.issues)-30)+" 项", 14, widgets.Body)
		}
	}})
}

func deleteManaged(ctx context.Context, rows []sessions.Managed) sessionOutcome {
	var out sessionOutcome
	groups := map[string][]string{}
	names := map[sessionRef]string{}
	var agents []string
	for _, s := range rows {
		name := widgets.SessionName(s.Session)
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
		reply, err := magpieapi.Local.DeleteSessions(ctx, agent, ids)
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

func (d *Browser) planSessionDelete(list []sessions.Session, pick smallSelection) {
	d.Host.Prepare("删除会话", func(ctx context.Context) (*core.Sheet, error) {
		rows, err := ManagedSelection(ctx, list)
		if err != nil {
			return nil, err
		}
		return d.deleteSheet(rows, nil, pick), nil
	})
}

func (d *Browser) DeleteSheet(rows []sessions.Managed) *core.Sheet {
	return d.deleteSheet(rows, nil, smallSelection{})
}

func (d *Browser) deleteSheet(rows []sessions.Managed, review *emptyReview, pick smallSelection) *core.Sheet {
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
	if review != nil {
		title = "清理空会话"
	} else if permanent != 0 {
		title, verb = "确认永久删除", "永久删除"
	} else if forget == len(rows)-readonly {
		verb = "从列表移除"
	}
	form := &core.Sheet{Title: title, Submit: verb, Transient: true, Body: func(c *ui.Context) {
		if pick.limit > 0 {
			widgets.Paragraph(c, fmt.Sprintf("按低于 %dk Token 选择，提交时将复核用量。", pick.limit/1000))
		}
		if permanent > 0 {
			widgets.Paragraph(c, fmt.Sprintf("将调用 OpenCode 永久删除 %d 个会话及其子会话。此操作无法撤销。", permanent))
		}
		if regular > 0 {
			widgets.Paragraph(c, fmt.Sprintf("%d 个会话的文件将移入 Magpie 回收站，可随时还原。", regular))
			widgets.KeyValue(c, "文件大小", widgets.ByteLabel(total))
		}
		if gateway > 0 {
			widgets.Paragraph(c, fmt.Sprintf("将移除 %d 个网关会话，已记录的对话正文移入回收站。用量统计保留。", gateway))
		}
		if forget > 0 {
			widgets.Paragraph(c, fmt.Sprintf("%d 个已卸载 Agent 的会话会从列表移除，可在回收站恢复显示。", forget))
		}
		if readonly > 0 {
			widgets.Paragraph(c, fmt.Sprintf("%d 个只读会话将跳过。", readonly))
		}
		if readonly < len(rows) {
			widgets.Paragraph(c, "最近一分钟仍在写入的会话会自动跳过。")
		}
		widgets.SectionLabel(c, "已选 "+widgets.Number(len(rows))+" 个会话")
		for _, s := range rows[:min(len(rows), 12)] {
			if review != nil {
				widgets.KeyValue(c, clientOf(&s.Session).name(), s.ID)
				widgets.Paragraph(c, s.Path)
				continue
			}
			widgets.KeyValue(c, clientOf(&s.Session).name(), widgets.SessionName(s.Session))
		}
		if len(rows) > 12 {
			widgets.Label(c, "还有 "+widgets.Number(len(rows)-12)+" 个会话", 14, widgets.Body)
		}
	}}
	if readonly == len(rows) {
		return form
	}
	var out sessionOutcome
	form.Apply = func(ctx context.Context) (string, error) {
		// Recheck the target type after confirmation. A newly installed
		// agent must never turn a reversible removal into a permanent one.
		selected := make([]sessions.Session, len(rows))
		for i, row := range rows {
			selected[i] = row.Session
		}
		fresh, err := ManagedSelection(ctx, selected)
		if err != nil {
			return "", err
		}
		now := time.Now()
		for i, s := range fresh {
			old := rows[i]
			if pick.limit > 0 && (s.Pending || !idleSince(s.Last, now) || tokenCount(s.Conversation().Tokens, pick.withCache) >= pick.limit) {
				return "", errors.New("所选会话的用量或活动状态已变化，请重新按 Token 选择")
			}
			if s.Deletable != old.Deletable || s.Permanent != old.Permanent || s.Forget != old.Forget || s.Path != old.Path {
				return "", errors.New("会话的文件或删除方式已变化，请重新选择")
			}
		}
		if review != nil {
			if _, err := review.check(ctx, fresh); err != nil {
				return "", err
			}
		}
		out = deleteManaged(ctx, fresh)
		return "", nil
	}
	form.Success = func(string) {
		if out.done > 0 {
			d.ClearReader()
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

func (d *Browser) LoadTrash() {
	core.LoadData(d.Runtime, &d.Trash, true, func(ctx context.Context) (*[]sessions.Trashed, error) {
		rows := sessions.Trash()
		return &rows, ctx.Err()
	})
}

func (d *Browser) LeaveTrash() {
	if n := len(d.Previous); n > 0 && d.Previous[n-1].Section == "Sessions" {
		d.Host.Back(false)
		return
	}
	d.Host.Visit("Sessions", "")
}

func (d *Browser) restoreSession(s sessions.Trashed) {
	d.runSessionAction(func(ctx context.Context) (string, error) {
		return "会话已还原", magpieapi.Local.Call(ctx, "sessions/restore", nil, map[string]string{"key": s.Key}, nil)
	}, d.sessionsChanged)
}

func (d *Browser) AskPurge(rows []sessions.Trashed) {
	if len(rows) == 0 {
		return
	}
	keys := make([]string, 0, len(rows))
	titles := make(map[string]string, len(rows))
	for _, row := range rows {
		keys = append(keys, row.Key)
		titles[row.Key] = widgets.Fallback(row.Title, row.ID)
	}
	var out sessionOutcome
	var review widgets.TrashReview
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "永久删除会话", Submit: "永久删除", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, fmt.Sprintf("将从回收站永久删除 %d 个会话及其文件。此操作无法撤销。", len(keys)))
		review.List(c, len(rows), func(i int) { trashSessionReview(c, rows[i]) })
	}, Apply: func(ctx context.Context) (string, error) {
		// Send the exact set the user reviewed, even for Empty Trash.
		var reply struct {
			Purged  []string
			Refused []struct{ Key, Error string }
		}
		if err := magpieapi.Local.Call(ctx, "sessions/purge", nil, map[string]any{"keys": keys}, &reply); err != nil {
			return "", err
		}
		out = sessionOutcome{done: len(reply.Purged)}
		for _, r := range reply.Refused {
			out.reject(titles[r.Key], r.Error)
		}
		return "", nil
	}, Success: func(string) {
		d.LoadTrash()
		d.reportSessionOutcome(fmt.Sprintf("已永久删除 %d 个会话", out.done), out)
	}})
}

func (d *Browser) GatewayRecording() {
	d.Host.Prepare("网关会话记录", func(ctx context.Context) (*core.Sheet, error) {
		cfg, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		available := sessions.HasGatewayConversations()
		keep, limit := "长期保留", "不限"
		if span, ok := cfg.GatewayKeep(); ok {
			keep = fmt.Sprintf("%d 天", int(span/(24*time.Hour)))
		}
		if n, ok := cfg.GatewayKeepBytes(); ok {
			limit = widgets.ByteLabel(n)
		}
		on := cfg.GatewayConversations
		return &core.Sheet{Title: "网关会话记录", Submit: widgets.SwitchText(on) + "记录", Transient: true, Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "Gateway", "在本机记录", "经本机网关转发的对话正文", widgets.EnabledText(on))
			widgets.LinkRow(c, "保留策略", keep+"  "+limit, func() {
				d.editGatewayRetention(cfg.GatewayKeepDays, cfg.GatewayKeepMB)
			})
			ui.Box(c).Height(16)
			widgets.Paragraph(c, "开启后，网关会在本机保存经它转发的对话正文，可能包含敏感信息。停用后，已记录的正文按保留期限清理。")
			if available {
				widgets.Button(c, "停用并清除记录…", false, d.clearGatewayRecording)
			}
		}, Apply: func(ctx context.Context) (string, error) {
			latest, err := settings.LoadChecked()
			if err != nil {
				return "", err
			}
			if latest.GatewayConversations != on {
				return "", core.ErrChanged
			}
			return "", magpieapi.Local.Call(ctx, "sessions/recording", nil, map[string]bool{"on": !on}, nil)
		}, Success: func(string) {
			d.Host.InvalidateSettings()
			d.Tell("本机网关会话记录" + widgets.EnabledText(!on))
		}}, ctx.Err()
	})
}

func retentionLimit(raw string, maximum int, name string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value < -1 || value > maximum {
		return 0, fmt.Errorf("%s应为 -1 到 %d 的整数", name, maximum)
	}
	return value, nil
}

type retentionField struct {
	title, unit         string
	limit, defaultValue int
	mode, custom        string
}

func newRetentionField(title, unit string, initial, defaultValue, limit int) retentionField {
	mode := "custom"
	if initial <= 0 {
		mode = strconv.Itoa(initial)
		initial = defaultValue
	}
	return retentionField{title, unit, limit, defaultValue, mode, strconv.Itoa(initial)}
}

func (f retentionField) value() (int, error) {
	if f.mode == "custom" {
		return retentionLimit(f.custom, f.limit, f.title)
	}
	return retentionLimit(f.mode, f.limit, f.title)
}

func (f *retentionField) view(c *ui.Context) {
	options := []widgets.NamedValue{{Value: "0", Name: i18n.F("默认 %d %s", f.defaultValue, i18n.T(f.unit))}, {Value: "-1", Name: "不限"}, {Value: "custom", Name: "自定义"}}
	widgets.FormSection(c, f.title, "")
	widgets.ChoiceTabs(c, f.title, f.mode, options, func(mode string) { f.mode = mode })
	if f.mode == "custom" {
		widgets.Row(c, 40).MarginTop(8).Gap(8).Children(func() {
			widgets.Flex(ui.TextInput(c.Key(f.title), &f.custom).Label(i18n.T("网关会话"+f.title)).Placeholder(i18n.F("1 至 %d", f.limit))).
				Height(36).PaddingX(10).Border(1, widgets.Line).Background(widgets.Soft).Radius(5)
			widgets.Label(c, f.unit, 14, widgets.Body)
		})
	}
}

func (d *Browser) editGatewayRetention(days, mb int) {
	duration := newRetentionField("保留天数", "天", days, settings.GatewayKeepDaysDefault, settings.GatewayKeepDaysMost)
	size := newRetentionField("空间上限", "MiB", mb, settings.GatewayKeepMBDefault, settings.GatewayKeepMBMost)
	initialDays, initialSize := duration, size
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "网关会话保留策略", Submit: "保存策略", Dirty: func() bool {
		return duration != initialDays || size != initialSize
	}, Validate: func() string {
		for _, f := range []retentionField{duration, size} {
			if _, err := f.value(); err != nil {
				return core.ErrorText(err)
			}
		}
		return ""
	}, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "超过任一限制，网关就会清理旧记录。缩短期限或降低上限可能删除已保存的对话正文。")
		duration.view(c)
		size.view(c)
		n, a := duration.value()
		m, b := size.value()
		if a == nil && b == nil {
			next := settings.Settings{GatewayKeepDays: n, GatewayKeepMB: m}
			keep, limit := "长期保留", "空间不限"
			if span, ok := next.GatewayKeep(); ok {
				keep = fmt.Sprintf("%d 天", int(span/(24*time.Hour)))
			}
			if bytes, ok := next.GatewayKeepBytes(); ok {
				limit = widgets.ByteLabel(bytes)
			}
			widgets.KeyValue(c, "保留期限", keep)
			widgets.KeyValue(c, "空间上限", limit)
		}
	}, Apply: func(context.Context) (string, error) {
		nextDays, err := duration.value()
		if err != nil {
			return "", err
		}
		nextSize, err := size.value()
		if err != nil {
			return "", err
		}
		return "", settings.Edit(func(s *settings.Settings) error {
			if s.GatewayKeepDays != days || s.GatewayKeepMB != mb {
				return core.ErrChanged
			}
			s.GatewayKeepDays, s.GatewayKeepMB = nextDays, nextSize
			return nil
		})
	}, Success: func(string) { d.GatewayRecording() }})
}

func (d *Browser) clearGatewayRecording() {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "清除网关会话记录", Submit: "停用并清除", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "将停用记录并永久清除本机保存的网关对话正文，包括回收站内的正文。用量统计与 Agent 自己的会话文件会保留。")
	}, Apply: func(ctx context.Context) (string, error) {
		return "", magpieapi.Local.Call(ctx, "sessions/recording", nil, map[string]bool{"clear": true}, nil)
	}, Success: func(string) {
		d.Host.InvalidateSettings()
		core.DiscardData(&d.Trash)
		d.Host.InvalidateUsage()
		d.Tell("已停用记录并清除网关正文")
	}})
}
