package history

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
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

// The native client sends identifiers. Magpie reopens the listed session
// and builds the terminal command from the current installation.
func LaunchSession(ctx context.Context, agent, id, into string) error {
	return magpieapi.Local.Call(ctx, "sessions/terminal", nil, map[string]string{"agent": agent, "id": id, "in": into}, nil)
}

func (d *Browser) sessionAction(work func(context.Context) (string, error)) {
	d.runSessionAction(work, nil)
}

func (d *Browser) runSessionAction(work func(context.Context) (string, error), after func()) {
	if d.SessionWorking || d.Win == nil {
		return
	}
	d.SessionWorking = true
	go func() {
		result, err := work(d.Ctx)
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			d.SessionWorking = false
			if err != nil {
				d.ReportError(err)
				return
			}
			if result != "" {
				d.Tell(result)
			}
			if after != nil {
				after()
			}
		})
	}()
}

func (d *Browser) resumeSession(s sessions.Session, into string) {
	d.sessionAction(func(ctx context.Context) (string, error) {
		return "已打开终端", LaunchSession(ctx, s.Agent, s.ID, into)
	})
}

func (d *Browser) resumeButton(c *ui.Context, s sessions.Session, primary bool) {
	if s.Gateway || s.Resume == "" {
		return
	}
	copyCommand := func() { d.CopyText(s.Resume) }
	if d.ContentWidth < 655 {
		widgets.Tip(c, widgets.Action(c, "复制续聊命令", copyCommand).Size(32, 32), "复制续聊命令   "+s.Resume).Children(func() { widgets.Icon(c, "copy", 17, widgets.Ink) })
	} else {
		widgets.Tip(c, widgets.Button(c, "复制续聊命令", primary, copyCommand), s.Resume)
	}
	widgets.Tip(c, widgets.Action(c, "终端续聊", func() { d.resumeSession(s, "") }).Disabled(d.SessionWorking).Size(30, 32), "在终端中续聊").Children(func() {
		widgets.Icon(c, "Agents", 18, widgets.Ink)
	})
}

func (d *Browser) conversationMenu(m *ui.Menu, s sessions.Session, tags []string) {
	if m.Item(i18n.T("会话详情")).Chosen() {
		d.sessionDetails(s, tags)
	}
	if m.Item(i18n.T("缓存诊断")).Chosen() {
		d.Host.OpenSessionCache(d.SessionHashes(sessionstats.SessionHashes(&s)), widgets.SessionName(s))
	}
	if m.Item(i18n.T("添加标签…")).Chosen() {
		d.EditLabels([]sessions.Session{s}, "")
	}
	for _, tag := range tags {
		if m.Item(i18n.T("移除标签 " + tag)).Chosen() {
			d.EditLabels([]sessions.Session{s}, tag)
		}
	}
	m.Separator()
	d.sessionMenuItems(m, s)
	m.Separator()
	if s.Cwd != "" && m.Item(i18n.T("复制项目路径")).Chosen() {
		d.CopyText(s.Cwd)
	}
	if s.Path != "" && m.Item(i18n.T("复制会话文件路径")).Chosen() {
		d.CopyText(s.Path)
	}
	if canMoveCodex(s) && m.Item(i18n.T("迁移到当前 Codex 供应商…")).Disabled(d.Saving).Chosen() {
		d.planCodexMove([]sessions.Session{s})
	}
	if canRelocateClaude(s) && m.Item(i18n.T("迁移 Claude 项目…")).Disabled(d.Saving).Chosen() {
		d.PlanClaudeMove(s)
	}
	if m.Item(i18n.T("删除会话…")).Disabled(d.Saving).Chosen() {
		d.planSessionDelete([]sessions.Session{s}, smallSelection{})
	}
}

func (d *Browser) sessionMenuItems(m *ui.Menu, s sessions.Session) {
	if !s.Gateway && s.Resume != "" {
		if m.Item(i18n.T("终端续聊")).Disabled(d.SessionWorking).Chosen() {
			d.resumeSession(s, "")
		}
		if m.Item(i18n.T("复制续聊命令")).Chosen() {
			d.CopyText(s.Resume)
		}
	}
	if !s.Gateway && len(s.Carry) > 0 {
		d.carryMenu(m, s, true)
		m.Submenu(i18n.T("复制其他 Agent 续聊命令"), func(menu *ui.Menu) {
			d.carryMenu(menu, s, false)
		})
	}
	if m.Item(i18n.T("复制会话 ID")).Chosen() {
		d.CopyText(s.ID)
	}
	m.Separator()
	if m.Item(i18n.T("导出完整 Markdown…")).Disabled(d.SessionWorking).Chosen() {
		d.exportSession(s, false)
	}
	if m.Item(i18n.T("仅导出对话消息…")).Disabled(d.SessionWorking).Chosen() {
		d.exportSession(s, true)
	}
}

func (d *Browser) carryMenu(m *ui.Menu, s sessions.Session, open bool) {
	for _, target := range s.Carry {
		if target.Agent == "" || target.Command == "" && !target.Convert {
			continue
		}
		name := widgets.ContextAgentName(target.Agent)
		if target.Agent == "claude" && s.Agent == "claude" {
			name = "claude"
		}
		title := "复制 " + name + " 续聊命令"
		if open {
			title = "在 " + name + " 中继续"
		}
		if target.Convert {
			title = "转换后" + title + "…"
		}
		if !m.Item(i18n.T(title)).Disabled((open || target.Convert) && (d.SessionWorking || d.Saving)).Chosen() {
			continue
		}
		switch {
		case target.Convert:
			d.convertSession(s, target.Agent, open)
		case open:
			d.resumeSession(s, target.Agent)
		default:
			d.CopyText(target.Command)
		}
	}
}

// Some targets need their own copy. The original file is read by Magpie;
// if opening a terminal fails the new copy already exists and can be used.
func (d *Browser) convertSession(s sessions.Session, to string, open bool) {
	target := widgets.ContextAgentName(to)
	submit, action := "创建并复制命令", "复制新会话的续聊命令"
	if open {
		submit, action = "创建并续聊", "在终端中打开"
	}
	var carried sessions.CarryResult
	d.Host.PromptSheet(&core.Sheet{
		Title: "在 " + target + " 中继续", Submit: submit, Transient: true,
		Body: func(c *ui.Context) {
			widgets.Paragraph(c, "将在 "+target+" 的会话目录中创建副本，并"+action+"。")
			widgets.KeyValue(c, "会话", widgets.SessionName(s))
			widgets.KeyValue(c, "来源", clientOf(&s).name())
			if s.Cwd != "" {
				widgets.KeyValue(c, "项目", s.Cwd)
			}
		},
		Apply: func(ctx context.Context) (string, error) {
			source, ok := sessions.Find(s.Agent, s.ID)
			if !ok {
				return "", errors.New("原会话已不可用")
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			result, err := sessions.CarryOver(source, to)
			if errors.Is(err, sessions.ErrCarryFolder) {
				dirs, chooseErr := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.Win, Title: "选择续聊项目", Directory: true})
				if chooseErr != nil {
					return "", chooseErr
				}
				if len(dirs) == 0 {
					return "", core.ErrPickerCanceled
				}
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				result, err = sessions.CarryOverInFolder(source, to, dirs[0])
			}
			if err != nil {
				return "", err
			}
			carried = result
			if !open {
				return result.Command, nil
			}
			if err := LaunchSession(ctx, result.Agent, result.ID, ""); err != nil {
				return core.ErrorText(err), nil
			}
			return "", nil
		},
		Success: func(value string) {
			if carried.ID == "" {
				return
			}
			d.Books.Stale, d.Activity.Stale = true, true
			if d.Section == "Sessions" {
				d.LoadConversations(true)
			} else if d.Tab == "会话" {
				d.LoadActivity(true)
			}
			if !open {
				if value == "" {
					d.Tell("已创建 " + target + " 会话，未生成续聊命令")
				} else {
					d.CopyText(value)
				}
				return
			}
			if value == "" {
				d.Tell("已在 " + target + " 中继续")
				return
			}
			d.Host.PromptSheet(&core.Sheet{Title: "已创建 " + target + " 会话", Body: func(c *ui.Context) {
				widgets.Paragraph(c, "终端打开失败。"+value)
				widgets.KeyValue(c, "新会话 ID", carried.ID)
				widgets.Button(c, "复制续聊命令", true, func() { d.CopyText(carried.Command) }).Disabled(carried.Command == "")
			}})
		},
	})
}

func sessionMarkdown(ctx context.Context, s sessions.Session, said bool) ([]byte, error) {
	q := url.Values{"agent": {s.Agent}, "id": {s.ID}}
	if said {
		q.Set("only", "said")
	}
	response, err := magpieapi.Local.Get(ctx, "sessions/markdown", q, "")
	if err != nil {
		return nil, err
	}
	return response.Body, ctx.Err()
}

func WriteSessionMarkdown(ctx context.Context, s sessions.Session, said bool, path string) error {
	data, err := sessionMarkdown(ctx, s, said)
	if err != nil {
		return err
	}
	return edit.WritePrivate(path, data)
}

func (d *Browser) saveSessionMarkdown(ctx context.Context, s sessions.Session, said bool) (string, error) {
	name := "Relayouter-" + time.Now().Format("20060102-150405") + ".md"
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.Win, Title: "导出会话", DefaultPath: name, Filters: []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}}})
	if err != nil || path == "" {
		return "", err
	}
	return "已导出 " + filepath.Base(path), WriteSessionMarkdown(ctx, s, said, path)
}

func (d *Browser) exportSession(s sessions.Session, said bool) {
	d.sessionAction(func(ctx context.Context) (string, error) {
		return d.saveSessionMarkdown(ctx, s, said)
	})
}
