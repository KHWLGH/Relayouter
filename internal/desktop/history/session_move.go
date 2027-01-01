package history

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func canRelocateClaude(s sessions.Session) bool {
	return s.Agent == "claude" && !s.Gateway && !s.ReadOnly && s.App != "claude-desktop" && s.Cwd != ""
}

// Magpie fingerprints the whole project at preview time. Changing the
// destination invalidates the preview, and changing any file invalidates
// the token on the server side.
func (d *Browser) PlanClaudeMove(s sessions.Session) {
	move := sessions.ClaudeRelocation{From: s.Cwd, WSL: s.WSL}
	var preview sessions.ClaudeRelocationResult
	form := &core.Sheet{Title: "迁移 Claude 项目", Transient: true}
	reset := func() {
		form.Submit = "预览迁移"
		form.Issue = ""
		preview = sessions.ClaudeRelocationResult{}
	}
	reset()
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, "请先关闭 Claude Code 和编辑器中的相关会话。迁移范围为整个项目的 Claude Code 会话，包含筛选后看不到的会话。")
		if move.WSL != "" {
			widgets.KeyValue(c, "WSL", move.WSL)
		}
		widgets.KeyValue(c, "原项目", move.From)
		widgets.Input(c, "新项目路径", "输入已有目录的绝对路径", &move.To).Label(i18n.T("迁入项目路径")).OnChange(reset)
		if move.WSL == "" {
			widgets.Button(c, "选择文件夹…", false, func() {
				folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.Win, Title: "选择新项目路径", Directory: true})
				if err != nil {
					form.Issue = core.ErrorText(err)
				} else if len(folders) > 0 {
					move.To = folders[0]
					reset()
				}
			}).MarginTop(10)
		}
		if preview.Token != "" {
			widgets.SectionLabel(c, "迁移预览")
			widgets.KeyValue(c, "会话", widgets.Number(preview.Sessions))
			widgets.KeyValue(c, "文件", widgets.Number(preview.Files))
			widgets.KeyValue(c, "大小", widgets.ByteLabel(preview.Bytes))
			widgets.KeyValue(c, "目标", preview.To)
			widgets.Paragraph(c, "Magpie 将备份原文件，并在目标目录已有会话时停止迁移。")
		}
	}
	var result sessions.ClaudeRelocationResult
	form.Apply = func(ctx context.Context) (string, error) {
		in := move
		in.To = strings.TrimSpace(in.To)
		if in.To == "" {
			return "", errors.New("请选择新项目路径")
		}
		if in.WSL == "" {
			in.To = filepath.Clean(in.To)
		}
		in.Token = preview.Token
		result = sessions.ClaudeRelocationResult{}
		if err := magpieapi.Local.Call(ctx, "sessions/relocate-claude", nil, in, &result); err != nil {
			return "", err
		}
		if result.Token == "" && result.Backup == "" {
			return "", errors.New("未获得迁移预览，请重新选择目标")
		}
		return "", nil
	}
	form.Success = func(string) {
		if result.Backup == "" {
			preview = result
			form.Submit = "迁移整个项目"
			d.Host.PromptSheet(form)
			return
		}
		if d.sessionFolder == move.From {
			d.sessionFolder = result.To
		}
		delete(d.ClosedProjects, result.To)
		d.sessionsChanged()
		d.Host.PromptSheet(&core.Sheet{Title: "项目会话已迁移", Body: func(c *ui.Context) {
			widgets.KeyValue(c, "新项目", result.To)
			widgets.KeyValue(c, "会话", widgets.Number(result.Sessions))
			widgets.SectionLabel(c, "原文件与恢复清单")
			widgets.Paragraph(c, result.Backup)
			widgets.Button(c, "复制备份路径", false, func() { d.CopyText(result.Backup) })
		}})
	}
	d.Host.PromptSheet(form)
}

type CodexChange struct {
	ID, Title, From, To string
}

func canMoveCodex(s sessions.Session) bool {
	return s.Agent == "codex" && s.ID != "" && !s.Gateway && s.Role != "subagent" && s.ParentSession == "" && !s.ReadOnly
}

func needsCodexMove(row sessions.Managed) bool {
	return canMoveCodex(row.Session) && !row.Pending && row.Provider != "" &&
		row.UsesProvider != "" && row.Provider != row.UsesProvider
}

func codexChange(row sessions.Managed) CodexChange {
	return CodexChange{row.ID, widgets.SessionName(row.Session), row.Provider, row.UsesProvider}
}

func (d *Browser) planCodexMove(list []sessions.Session) {
	d.Host.Prepare("迁移 Codex 会话", func(ctx context.Context) (*core.Sheet, error) {
		var eligible []sessions.Session
		for _, s := range list {
			if canMoveCodex(s) {
				eligible = append(eligible, s)
			}
		}
		if len(eligible) == 0 {
			return nil, errors.New("请选择可写的 Codex 主会话")
		}
		rows, err := ManagedSelection(ctx, eligible)
		if err != nil {
			return nil, err
		}
		var changes []CodexChange
		for _, row := range rows {
			if needsCodexMove(row) {
				changes = append(changes, codexChange(row))
			}
		}
		if len(changes) == 0 {
			return nil, errors.New("所选会话中没有需要迁移到当前供应商的 Codex 主会话")
		}
		return d.CodexMoveSheet(changes, false), nil
	})
}

func (d *Browser) UndoCodexMove() {
	var changes []CodexChange
	for _, mv := range d.MoveUndo {
		changes = append(changes, CodexChange{mv.ID, mv.ID, mv.To, mv.From})
	}
	d.Host.PromptSheet(d.CodexMoveSheet(changes, true))
}

func (d *Browser) CodexMoveSheet(changes []CodexChange, undo bool) *core.Sheet {
	title, submit := "迁移 Codex 会话", "迁移"
	if undo {
		title, submit = "撤销 Codex 会话迁移", "撤销迁移"
	}
	var list ui.ListState
	selected := make([]bool, len(changes))
	for i := range selected {
		selected[i] = true
	}
	count := len(changes)
	var moved []sessions.CodexMove
	var outcome sessionOutcome
	return &core.Sheet{Title: title, Submit: submit, Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "Codex 只列出当前供应商的历史。迁移会更新会话文件和本机数据库中的供应商，并先备份原文件。最近一分钟仍在写入的会话会跳过。")
		widgets.Row(c, 48).Gap(10).Children(func() {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("已选 %d / %d", count, len(changes)), 14, widgets.Ink))
			if len(changes) > 1 {
				all := count == len(changes)
				name := "全选"
				if all {
					name = "取消全选"
				}
				widgets.Button(c, name, false, func() {
					count = 0
					for i := range selected {
						selected[i] = !all
					}
					if !all {
						count = len(selected)
					}
				})
				widgets.Button(c, "反选", false, func() {
					for i, on := range selected {
						selected[i] = !on
					}
					count = len(selected) - count
				})
			}
		})
		widgets.Rule(c)
		ui.List(c.Key("待迁移会话"), &list, len(changes), func(i int) {
			mv := changes[i]
			widgets.Row(c, 62).Gap(10).Children(func() {
				ui.Checkbox(c.Key(mv.ID), &selected[i], "").Label(i18n.T("选择迁移") + " " + mv.ID).OnChange(func() {
					if selected[i] {
						count++
					} else {
						count--
					}
				})
				widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
					widgets.RawTip(c, widgets.RawLabel(c, mv.Title, 15, widgets.Ink), mv.Title)
					widgets.Label(c, mv.From+" → "+mv.To, 14, widgets.Body)
				})
			})
		}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(float32(min(5, len(changes)) * 62))
	}, Apply: func(ctx context.Context) (string, error) {
		var chosen []CodexChange
		for i, mv := range changes {
			if selected[i] {
				chosen = append(chosen, mv)
			}
		}
		if len(chosen) == 0 {
			return "", errors.New("请至少选择一个会话")
		}
		var err error
		moved, outcome, err = moveCodex(ctx, chosen, undo)
		return "", err
	}, Success: func(string) {
		if len(moved) > 0 {
			if undo {
				done := map[string]bool{}
				for _, m := range moved {
					done[m.ID] = true
				}
				d.MoveUndo = slices.DeleteFunc(d.MoveUndo, func(m sessions.CodexMove) bool { return done[m.ID] })
			} else {
				d.MoveUndo = moved
			}
			d.sessionsChanged()
		}
		d.reportSessionOutcome(i18n.F("已%s %d 个会话", i18n.T(submit), outcome.done), outcome)
	}}
}

func moveCodex(ctx context.Context, chosen []CodexChange, undo bool) ([]sessions.CodexMove, sessionOutcome, error) {
	list := make([]sessions.Session, len(chosen))
	for i, mv := range chosen {
		list[i] = sessions.Session{Agent: "codex", ID: mv.ID}
	}
	rows, err := ManagedSelection(ctx, list)
	if err != nil {
		return nil, sessionOutcome{}, err
	}
	moves := make([]map[string]string, 0, len(chosen))
	names := map[string]string{}
	for i, row := range rows {
		mv := chosen[i]
		if !canMoveCodex(row.Session) || row.Pending || row.Provider != mv.From || !undo && row.UsesProvider != mv.To {
			return nil, sessionOutcome{}, errors.New("会话的供应商已变化，请刷新后重试")
		}
		names[mv.ID] = mv.Title
		moves = append(moves, map[string]string{"id": mv.ID, "to": mv.To})
	}
	var reply struct {
		Moved   []sessions.CodexMove
		Refused []struct {
			ID, Error, From string
			Active, Stuck   bool
		}
	}
	if err := magpieapi.Local.Call(ctx, "sessions/codex-provider", nil, map[string]any{"moves": moves}, &reply); err != nil {
		return nil, sessionOutcome{}, err
	}
	out := sessionOutcome{done: len(reply.Moved)}
	for _, ref := range reply.Refused {
		reason := ref.Error
		if ref.Active {
			reason = "最近一分钟仍在写入，请稍后重试"
		} else if ref.Stuck {
			reason = "Codex 数据库中缺少此记录，会话仍归属 " + ref.From
		}
		out.reject(names[ref.ID], reason)
	}
	return reply.Moved, out, nil
}
