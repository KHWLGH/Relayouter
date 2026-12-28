package main

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/sessions"
)

// The native client sends identifiers. Magpie reopens the listed session
// and builds the terminal command from the current installation.
func launchSession(ctx context.Context, agent, id, into string) error {
	return management.Call(ctx, "sessions/terminal", nil, map[string]string{"agent": agent, "id": id, "in": into}, nil)
}

func (d *desktop) sessionAction(work func(context.Context) (string, error)) {
	d.runSessionAction(work, nil)
}

func (d *desktop) runSessionAction(work func(context.Context) (string, error), after func()) {
	if d.sessionWorking || d.win == nil {
		return
	}
	d.sessionWorking = true
	go func() {
		result, err := work(d.ctx)
		if d.ctx.Err() != nil {
			return
		}
		d.win.Update(func() {
			d.sessionWorking = false
			if err != nil {
				d.tell(errorText(err))
				return
			}
			if result != "" {
				d.tell(result)
			}
			if after != nil {
				after()
			}
		})
	}()
}

func (d *desktop) resumeSession(s sessions.Session, into string) {
	d.sessionAction(func(ctx context.Context) (string, error) {
		return "已打开终端", launchSession(ctx, s.Agent, s.ID, into)
	})
}

func (d *desktop) resumeButton(c *ui.Context, s sessions.Session, primary bool) {
	if s.Gateway || s.Resume == "" {
		return
	}
	copyCommand := func() { d.copyText(s.Resume) }
	if d.contentWidth < 655 {
		action(c, "复制续聊命令", copyCommand).Size(32, 32).Tooltip("复制续聊命令   " + s.Resume).Children(func() { icon(c, "copy", 17, ink) })
	} else {
		button(c, "复制续聊命令", primary, copyCommand).Tooltip(s.Resume)
	}
	action(c, "终端续聊", func() { d.resumeSession(s, "") }).Disabled(d.sessionWorking).Size(30, 32).Tooltip("在终端中续聊").Children(func() {
		icon(c, "Agents", 18, ink)
	})
}

func (d *desktop) conversationMenu(m *ui.Menu, s sessions.Session, tags []string) {
	if m.Item("会话详情").Chosen() {
		d.sessionDetails(s, tags)
	}
	if m.Item("添加标签…").Chosen() {
		d.editLabels([]sessions.Session{s}, "")
	}
	for _, tag := range tags {
		if m.Item("移除标签 · " + tag).Chosen() {
			d.editLabels([]sessions.Session{s}, tag)
		}
	}
	m.Separator()
	d.sessionMenuItems(m, s)
	m.Separator()
	if s.Cwd != "" && m.Item("复制项目路径").Chosen() {
		d.copyText(s.Cwd)
	}
	if s.Path != "" && m.Item("复制会话文件路径").Chosen() {
		d.copyText(s.Path)
	}
	if s.Agent == "codex" && !s.Gateway && !s.ReadOnly && m.Item("迁移到当前 Codex 供应商…").Disabled(d.saving).Chosen() {
		d.planCodexMove([]sessions.Session{s})
	}
	if canRelocateClaude(s) && m.Item("迁移 Claude 项目…").Disabled(d.saving).Chosen() {
		d.planClaudeMove(s)
	}
	if m.Item("删除会话…").Disabled(d.saving).Chosen() {
		d.planSessionDelete([]sessions.Session{s})
	}
}

func (d *desktop) sessionMenuItems(m *ui.Menu, s sessions.Session) {
	if !s.Gateway && s.Resume != "" {
		if m.Item("终端续聊").Disabled(d.sessionWorking).Chosen() {
			d.resumeSession(s, "")
		}
		if m.Item("复制续聊命令").Chosen() {
			d.copyText(s.Resume)
		}
	}
	for _, target := range s.Carry {
		if s.Gateway || target.Agent == "" || target.Command == "" && !target.Convert {
			continue
		}
		title := "在 " + contextAgentName(target.Agent) + " 中继续"
		if target.Convert {
			title = "转换后" + title + "…"
		}
		if m.Item(title).Disabled(d.sessionWorking || d.saving).Chosen() {
			if target.Convert {
				d.convertSession(s, target.Agent)
			} else {
				d.resumeSession(s, target.Agent)
			}
		}
	}
	if m.Item("复制会话 ID").Chosen() {
		d.copyText(s.ID)
	}
	m.Separator()
	if m.Item("导出完整 Markdown…").Disabled(d.sessionWorking).Chosen() {
		d.exportSession(s, false)
	}
	if m.Item("仅导出对话消息…").Disabled(d.sessionWorking).Chosen() {
		d.exportSession(s, true)
	}
}

// Some targets need their own copy. The original file is read by Magpie;
// if opening a terminal fails the new copy already exists and can be used.
func (d *desktop) convertSession(s sessions.Session, to string) {
	target := contextAgentName(to)
	var carried sessions.CarryResult
	d.promptSheet(&sheet{
		title: "在 " + target + " 中继续", submit: "创建并续聊", transient: true,
		body: func(c *ui.Context) {
			paragraph(c, "将在 "+target+" 的会话目录中创建副本，并在终端中打开。")
			keyValue(c, "会话", sessionName(s))
			keyValue(c, "来源", contextAgentName(s.Agent))
			if s.Cwd != "" {
				keyValue(c, "项目", s.Cwd)
			}
		},
		apply: func(ctx context.Context) (string, error) {
			source, ok := sessions.Find(s.Agent, s.ID)
			if !ok {
				return "", errors.New("原会话已不可用")
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			result, err := sessions.CarryOver(source, to)
			if errors.Is(err, sessions.ErrCarryFolder) {
				dirs, chooseErr := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: "选择续聊项目", Directory: true})
				if chooseErr != nil || len(dirs) == 0 {
					return "", chooseErr
				}
				result, err = sessions.CarryOverInFolder(source, to, dirs[0])
			}
			if err != nil {
				return "", err
			}
			carried = result
			if err := launchSession(ctx, result.Agent, result.ID, ""); err != nil {
				return errorText(err), nil
			}
			return "", nil
		},
		success: func(issue string) {
			if carried.ID == "" {
				return
			}
			d.books.stale, d.activity.stale = true, true
			if d.section == "Sessions" {
				d.loadConversations(true)
			} else if d.tab == "会话" {
				d.loadActivity(true)
			}
			if issue == "" {
				d.tell("已在 " + target + " 中继续")
				return
			}
			d.promptSheet(&sheet{title: "已创建 " + target + " 会话", body: func(c *ui.Context) {
				paragraph(c, "终端打开失败。"+issue)
				keyValue(c, "新会话 ID", carried.ID)
				button(c, "复制续聊命令", true, func() { d.copyText(carried.Command) }).Disabled(carried.Command == "")
			}})
		},
	})
}

func writeSessionMarkdown(ctx context.Context, s sessions.Session, said bool, path string) error {
	q := url.Values{"agent": {s.Agent}, "id": {s.ID}}
	if said {
		q.Set("only", "said")
	}
	response, err := management.Get(ctx, "sessions/markdown", q, "")
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return edit.WritePrivate(path, response.Body)
}

func (d *desktop) exportSession(s sessions.Session, said bool) {
	d.sessionAction(func(ctx context.Context) (string, error) {
		name := "Relayouter-" + time.Now().Format("20060102-150405") + ".md"
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.win, Title: "导出会话", DefaultPath: name, Filters: []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}}})
		if err != nil || path == "" {
			return "", err
		}
		return "已导出 " + filepath.Base(path), writeSessionMarkdown(ctx, s, said, path)
	})
}
