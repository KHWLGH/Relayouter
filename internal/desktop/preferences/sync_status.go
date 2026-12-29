package preferences

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep the local view free of account names, server paths, credentials and
// raw transport errors. The plan token alone does not identify its target.
type syncStatus struct {
	target                       [32]byte
	server, mode, last, interval string
	scope, extras, issues        []string
	notice                       *davsync.Notice
	applied                      *davsync.Applied
	undo                         bool
}

func syncTarget(cfg davsync.Config) [32]byte {
	data, _ := json.Marshal(cfg)
	return sha256.Sum256(data)
}

func (s syncStatus) checkTarget() error {
	cfg, ok := davsync.Load()
	if !ok {
		return davsync.ErrOff
	}
	if s.target != syncTarget(cfg) {
		return davsync.ErrPlanChanged
	}
	return nil
}

func localSyncStatus() syncStatus {
	cfg, ok := davsync.Load()
	if !ok {
		return syncStatus{}
	}
	v := davsync.Status()
	s := syncStatus{
		target: syncTarget(cfg), server: cfg.Kind(), mode: "双向同步", last: "暂无成功记录", interval: "手动",
		applied: v.Applied, undo: v.Undo,
	}
	if v.Kind == "webdav" {
		if u, err := url.Parse(v.URL); err == nil && u.Host != "" {
			s.server += " · " + u.Host
		}
	}
	if v.FollowServer {
		s.mode = "跟随服务器"
	}
	if !v.Last.IsZero() {
		s.last = v.Last.Local().Format(time.DateTime)
	}
	if v.Auto > 0 {
		s.interval = fmt.Sprintf("每 %d 分钟", v.Auto)
	}
	if v.Notice != nil {
		n := *v.Notice
		n.Saved = ""
		s.notice = &n
	}
	for _, part := range cfg.Synced() {
		s.scope = append(s.scope, syncPartName(part))
	}
	if v.Library && v.Skills {
		s.scope = append(s.scope, "技能")
	}
	if v.Library && v.MCP {
		s.scope = append(s.scope, "MCP 服务")
	}
	if v.Keys {
		s.scope = append(s.scope, "密钥")
	}
	if v.SignIns {
		s.scope = append(s.scope, "登录状态")
	}
	if v.Usage {
		s.extras = append(s.extras, "用量历史")
	}
	if v.SessionTitles {
		s.extras = append(s.extras, "会话标题")
	}
	if v.Pages {
		s.extras = append(s.extras, "作品页面")
	}
	if v.Error != "" {
		s.issues = append(s.issues, "上次同步失败，可重新预览检查连接和备份口令")
	}
	if v.File != nil {
		s.issues = append(s.issues, "服务器文件无法识别为有效的 Magpie 备份")
	}
	if v.UsageError != "" {
		s.issues = append(s.issues, "上次用量或会话标题同步未完成")
	}
	if v.PagesSaid != nil || v.Plugins != nil {
		s.issues = append(s.issues, "作品或本地插件有待处理项")
	}
	if n := len(v.SignIn) + len(v.SignInsStay); n > 0 {
		s.issues = append(s.issues, fmt.Sprintf("需在本机登录 %d 项", n))
	}
	if n := len(v.LibraryProblems) + len(v.LibraryLeft); n > 0 {
		s.issues = append(s.issues, fmt.Sprintf("资源库待处理 %d 项", n))
	}
	if v.ProviderSettingsHere {
		s.issues = append(s.issues, "供应商设置保留在本机")
	}
	if len(v.Own) > 0 {
		s.issues = append(s.issues, fmt.Sprintf("Agent 本机独有字段 %d 项", len(v.Own)))
	}
	return s
}

func syncPartName(part string) string {
	switch part {
	case "providers":
		return "供应商与路由组"
	case "settings":
		return "偏好设置"
	case "profiles":
		return "配置方案"
	case "agents":
		return "Agent 配置"
	case "agentfiles":
		return "Agent 自有设置文件"
	case "library":
		return "资源库"
	case "memory":
		return "记忆"
	default:
		return "其他配置"
	}
}

func syncPartNames(parts []string) string {
	var labels []string
	for _, part := range parts {
		labels = append(labels, syncPartName(part))
	}
	return strings.Join(labels, "、")
}

func (p *backupPage) syncRows(c *ui.Context, s syncStatus) {
	widgets.Row(c, 52).Gap(8).Children(func() {
		widgets.Heading(c, "同步")
		if s.server == "" {
			widgets.Flex(widgets.Label(c, "本机未配置 · 可临时预览 WebDAV", 13, widgets.Body))
			widgets.Button(c, "同步预览", false, p.temporarySyncPreview).Disabled(p.Saving || p.status.Busy)
			return
		}
		kind, _, _ := strings.Cut(s.server, " · ")
		widgets.Tip(c, widgets.Flex(widgets.Label(c, kind+" · "+s.mode, 13, widgets.Body)), s.server)
		widgets.Button(c, "同步状态", false, func() { p.showSyncStatus(s) })
		widgets.Button(c, "同步预览", true, func() { p.previewSync(s) }).Disabled(p.Saving || p.status.Busy)
	})
	if s.server == "" {
		return
	}
	widgets.Rule(c)
	widgets.KeyValue(c, "最近成功", s.last)
	if len(s.issues) > 0 {
		widgets.KeyValue(c, "同步提示", s.issues[0])
	}
	if s.notice != nil {
		title := "同步替换记录"
		if s.notice.Restored {
			title = "服务器恢复记录"
		}
		widgets.LinkRow(c, title, s.notice.At.Local().Format(time.DateTime), func() { p.syncNotice(s) })
	}
	if s.applied != nil {
		widgets.LinkRow(c, "撤销上次同步", syncPartNames(s.applied.Parts), func() { p.undoSync(s) })
	}
	if s.undo {
		widgets.LinkRow(c, "撤销服务器恢复", "恢复原有本机配置", func() { p.undoRestore(s) })
	}
}

func (p *backupPage) showSyncStatus(s syncStatus) {
	p.Host.PromptSheet(&core.Sheet{Title: "本机同步状态", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "服务", s.server)
		widgets.KeyValue(c, "方向", s.mode)
		widgets.KeyValue(c, "Magpie 定时设置", s.interval)
		widgets.KeyValue(c, "最近成功", s.last)
		widgets.SectionLabel(c, "同步范围")
		widgets.Paragraph(c, strings.Join(slices.Concat(s.scope, s.extras), "、"))
		for _, message := range s.issues {
			widgets.Paragraph(c, message)
		}
		widgets.Button(c, "同步预览", true, func() { p.previewSync(s) })
	}})
}

func (s syncStatus) checkHistory() error {
	latest := localSyncStatus()
	if s.target != latest.target || s.undo != latest.undo || !reflect.DeepEqual(s.applied, latest.applied) || !reflect.DeepEqual(s.notice, latest.notice) {
		return core.ErrChanged
	}
	return nil
}

func (p *backupPage) syncNotice(s syncStatus) {
	n := s.notice
	p.Host.PromptSheet(&core.Sheet{Title: "同步替换记录", Submit: "清除记录", Transient: true, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "发生时间", n.At.Local().Format(time.DateTime))
		if n.Restored {
			widgets.Paragraph(c, "本机已从服务器恢复配置。")
		} else if n.Followed {
			widgets.Paragraph(c, "本机按跟随模式采用了服务器版本。")
		}
		if len(n.Here) > 0 {
			widgets.Paragraph(c, "服务器版本替换本机　"+syncPartNames(n.Here))
		}
		if len(n.There) > 0 {
			widgets.Paragraph(c, "本机版本替换服务器　"+syncPartNames(n.There))
		}
		if s.undo {
			widgets.Paragraph(c, "清除记录会同时移除「撤销服务器恢复」入口。")
		}
		widgets.Button(c, "打开副本目录", false, func() { p.openFolder(filepath.Join(settings.Dir(), "sync")) })
	}, Apply: func(context.Context) (string, error) {
		if err := s.checkHistory(); err != nil {
			return "", err
		}
		return "", davsync.Dismiss()
	}, Success: func(string) { p.refresh() }})
}

func (p *backupPage) undoSync(s syncStatus) {
	var changed []string
	var overwrite bool
	p.Host.PromptSheet(&core.Sheet{Title: "撤销上次同步", Submit: "确认撤销", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "同步时间", s.applied.At.Local().Format(time.DateTime))
		widgets.Paragraph(c, "仅回退本机这次带入的配置，回退前会保存副本。")
		widgets.Paragraph(c, syncPartNames(s.applied.Parts))
		if len(changed) > 0 {
			widgets.Paragraph(c, "同步后又在本机修改过　"+syncPartNames(changed))
			widgets.Checked(c, "确认覆盖这些本机改动", &overwrite)
		}
	}, Apply: func(context.Context) (string, error) {
		if err := s.checkHistory(); err != nil {
			return "", err
		}
		parts, err := davsync.UndoSync(false)
		var since *davsync.ChangedSince
		if errors.As(err, &since) {
			if !overwrite || !slices.Equal(changed, since.Parts) {
				changed, overwrite = since.Parts, false
				return "", errors.New("本机有后续修改，请核对后再次确认")
			}
			parts, err = davsync.UndoSync(true)
		}
		return syncPartNames(parts), syncFailure(err)
	}, Success: p.syncFinished})
}

func (p *backupPage) undoRestore(s syncStatus) {
	p.Host.PromptSheet(&core.Sheet{Title: "撤销服务器恢复", Submit: "撤销恢复", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "本机将回到从服务器恢复之前的版本，后续修改可能会被覆盖。下次双向同步时会将回退视为本机更改。")
	}, Apply: func(context.Context) (string, error) {
		if err := s.checkHistory(); err != nil {
			return "", err
		}
		parts, err := davsync.Undo()
		return syncPartNames(parts), syncFailure(err)
	}, Success: p.syncFinished})
}

func (p *backupPage) syncFinished(parts string) {
	p.refreshRestoredData()
	p.refresh()
	if parts == "" {
		p.Tell("操作完成")
	} else {
		p.Tell("已回退本机的" + parts)
	}
}
