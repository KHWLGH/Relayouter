package main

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
)

func canRelocateClaude(s sessions.Session) bool {
	return s.Agent == "claude" && !s.Gateway && !s.ReadOnly && s.App != "claude-desktop" && s.Cwd != ""
}

// Magpie fingerprints the whole project at preview time. Changing the
// destination invalidates the preview, and changing any file invalidates
// the token on the server side.
func (d *desktop) planClaudeMove(s sessions.Session) {
	move := sessions.ClaudeRelocation{From: s.Cwd, WSL: s.WSL}
	var preview sessions.ClaudeRelocationResult
	form := &sheet{title: "迁移 Claude 项目", transient: true}
	reset := func() {
		form.submit = "预览迁移"
		form.issue = ""
		preview = sessions.ClaudeRelocationResult{}
	}
	reset()
	form.body = func(c *ui.Context) {
		paragraph(c, "请先关闭 Claude Code 和编辑器中的相关会话。迁移范围为整个项目的 Claude Code 会话，包含筛选后看不到的会话。")
		if move.WSL != "" {
			keyValue(c, "WSL", move.WSL)
		}
		keyValue(c, "原项目", move.From)
		input(c, "新项目路径", "输入已有目录的绝对路径", &move.To).Label("迁入项目路径").OnChange(reset)
		if move.WSL == "" {
			button(c, "选择文件夹…", false, func() {
				folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: "选择新项目路径", Directory: true})
				if err != nil {
					form.issue = errorText(err)
				} else if len(folders) > 0 {
					move.To = folders[0]
					reset()
				}
			}).MarginTop(10)
		}
		if preview.Token != "" {
			sectionLabel(c, "迁移预览")
			keyValue(c, "会话", number(preview.Sessions))
			keyValue(c, "文件", number(preview.Files))
			keyValue(c, "大小", byteLabel(preview.Bytes))
			keyValue(c, "目标", preview.To)
			paragraph(c, "Magpie 将备份原文件，并在目标目录已有会话时停止迁移。")
		}
	}
	var result sessions.ClaudeRelocationResult
	form.apply = func(ctx context.Context) (string, error) {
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
		if err := management.Call(ctx, "sessions/relocate-claude", nil, in, &result); err != nil {
			return "", err
		}
		if result.Token == "" && result.Backup == "" {
			return "", errors.New("未获得迁移预览，请重新选择目标")
		}
		return "", nil
	}
	form.success = func(string) {
		if result.Backup == "" {
			preview = result
			form.submit = "迁移整个项目"
			d.promptSheet(form)
			return
		}
		if d.sessionFolder == move.From {
			d.sessionFolder = result.To
		}
		delete(d.closedProjects, result.To)
		d.sessionsChanged()
		d.promptSheet(&sheet{title: "项目会话已迁移", body: func(c *ui.Context) {
			keyValue(c, "新项目", result.To)
			keyValue(c, "会话", number(result.Sessions))
			sectionLabel(c, "原文件与恢复清单")
			paragraph(c, result.Backup)
			button(c, "复制备份路径", false, func() { d.copyText(result.Backup) })
		}})
	}
	d.promptSheet(form)
}

type codexChange struct {
	id, title, from, to string
}

func canMoveCodex(s sessions.Session) bool {
	return s.Agent == "codex" && !s.Gateway && s.Role != "subagent" && !s.ReadOnly
}

func (d *desktop) planCodexMove(list []sessions.Session) {
	d.prepare("迁移 Codex 会话", func(ctx context.Context) (*sheet, error) {
		var eligible []sessions.Session
		for _, s := range list {
			if canMoveCodex(s) {
				eligible = append(eligible, s)
			}
		}
		if len(eligible) == 0 {
			return nil, errors.New("请选择可写的 Codex 主会话")
		}
		rows, err := managedSelection(ctx, eligible)
		if err != nil {
			return nil, err
		}
		var changes []codexChange
		for _, row := range rows {
			if row.ReadOnly || row.Provider == "" || row.UsesProvider == "" || row.Provider == row.UsesProvider || row.Role == "subagent" {
				continue
			}
			changes = append(changes, codexChange{row.ID, sessionName(row.Session), row.Provider, row.UsesProvider})
		}
		if len(changes) == 0 {
			return nil, errors.New("所选会话中没有需要迁移到当前供应商的 Codex 主会话")
		}
		return d.codexMoveSheet(changes, false), nil
	})
}

func (d *desktop) undoCodexMove() {
	var changes []codexChange
	for _, mv := range d.moveUndo {
		changes = append(changes, codexChange{mv.ID, mv.ID, mv.To, mv.From})
	}
	d.promptSheet(d.codexMoveSheet(changes, true))
}

func (d *desktop) codexMoveSheet(changes []codexChange, undo bool) *sheet {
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
	return &sheet{title: title, submit: submit, transient: true, body: func(c *ui.Context) {
		paragraph(c, "Codex 只列出当前供应商的历史。迁移会更新会话文件和本机数据库中的供应商，并先备份原文件。最近一分钟仍在写入的会话会跳过。")
		row(c, 48).Gap(10).Children(func() {
			flex(label(c, fmt.Sprintf("已选 %d / %d", count, len(changes)), 14, ink))
			if len(changes) > 1 {
				all := count == len(changes)
				name := "全选"
				if all {
					name = "取消全选"
				}
				button(c, name, false, func() {
					count = 0
					for i := range selected {
						selected[i] = !all
					}
					if !all {
						count = len(selected)
					}
				})
				button(c, "反选", false, func() {
					for i, on := range selected {
						selected[i] = !on
					}
					count = len(selected) - count
				})
			}
		})
		rule(c)
		ui.List(c.Key("待迁移会话"), &list, len(changes), func(i int) {
			mv := changes[i]
			row(c, 62).Gap(10).Children(func() {
				ui.Checkbox(c.Key(mv.id), &selected[i], "").Label("选择迁移 " + mv.id).OnChange(func() {
					if selected[i] {
						count++
					} else {
						count--
					}
				})
				flex(ui.Column(c)).Gap(5).Children(func() {
					label(c, mv.title, 15, ink).Tooltip(mv.title)
					label(c, mv.from+" → "+mv.to, 14, body)
				})
			})
		}).FillWidth().Height(float32(min(5, len(changes)) * 62))
	}, apply: func(ctx context.Context) (string, error) {
		var chosen []codexChange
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
	}, success: func(string) {
		if len(moved) > 0 {
			if undo {
				done := map[string]bool{}
				for _, m := range moved {
					done[m.ID] = true
				}
				d.moveUndo = slices.DeleteFunc(d.moveUndo, func(m sessions.CodexMove) bool { return done[m.ID] })
			} else {
				d.moveUndo = moved
			}
			d.sessionsChanged()
		}
		d.reportSessionOutcome(fmt.Sprintf("已%s %d 个会话", submit, outcome.done), outcome)
	}}
}

func moveCodex(ctx context.Context, chosen []codexChange, undo bool) ([]sessions.CodexMove, sessionOutcome, error) {
	list := make([]sessions.Session, len(chosen))
	for i, mv := range chosen {
		list[i] = sessions.Session{Agent: "codex", ID: mv.id}
	}
	rows, err := managedSelection(ctx, list)
	if err != nil {
		return nil, sessionOutcome{}, err
	}
	moves := make([]map[string]string, 0, len(chosen))
	names := map[string]string{}
	for i, row := range rows {
		mv := chosen[i]
		if row.ReadOnly || row.Role == "subagent" || row.Provider != mv.from || !undo && row.UsesProvider != mv.to {
			return nil, sessionOutcome{}, errors.New("会话的供应商已变化，请刷新后重试")
		}
		names[mv.id] = mv.title
		moves = append(moves, map[string]string{"id": mv.id, "to": mv.to})
	}
	var reply struct {
		Moved   []sessions.CodexMove
		Refused []struct {
			ID, Error, From string
			Active, Stuck   bool
		}
	}
	if err := management.Call(ctx, "sessions/codex-provider", nil, map[string]any{"moves": moves}, &reply); err != nil {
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
