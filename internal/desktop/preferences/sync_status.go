package preferences

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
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
	lastSuccess                  time.Time
	scope, extras, issues        []string
	synced, restoreScope         []string
	kind                         string
	signIns, providers           bool
	notice                       *davsync.Notice
	applied                      *davsync.Applied
	undo                         bool
}

func syncTarget(cfg davsync.Config) [32]byte {
	data, _ := json.Marshal(cfg)
	return sha256.Sum256(data)
}

// davsync.Status returns Error and Notice even for another destination.
// Match davsync's persisted stateKey when there is no target-specific
// success or undo record to identify a first attempt.
func syncStateMatches(cfg davsync.Config) bool {
	var state struct{ Key string }
	data, err := os.ReadFile(filepath.Join(settings.Dir(), "sync-state.json"))
	if err != nil || json.Unmarshal(data, &state) != nil {
		return false
	}
	fields := []string{cfg.URL}
	if cfg.Endpoint != "" {
		fields = append(fields, cfg.Endpoint)
	}
	if cfg.GitHub() {
		fields = append(fields, cfg.Branch)
	}
	fields = append(fields, cfg.User, cfg.Passphrase)
	return state.Key == fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(fields, "\x00"))))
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
	hasHistory := !v.Last.IsZero() || v.Undo || v.Applied != nil
	if !hasHistory && (v.Error != "" || v.Notice != nil) && !syncStateMatches(cfg) {
		v.Error, v.Notice = "", nil
	}
	s := syncStatus{
		target: syncTarget(cfg), server: widgets.NameOf(syncServices, cfg.Kind()), mode: "双向同步", last: "暂无成功记录", interval: "手动",
		lastSuccess: v.Last, applied: v.Applied, undo: v.Undo, kind: cfg.Kind(),
		synced: cfg.Synced(), signIns: v.SignIns, providers: v.Providers,
	}
	if s.kind == "WebDAV" {
		if u, err := url.Parse(v.URL); err == nil && u.Host != "" {
			s.server += " " + u.Host
		}
	}
	if !s.available() {
		s.issues = append(s.issues, "当前版本缺少 Google Drive 登录配置，可切换同步服务")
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
	// Restore handles the configuration parts and sign-ins. Memory and
	// the other sync streams only travel during a sync.
	for _, part := range s.synced {
		if part != "memory" {
			s.restoreScope = append(s.restoreScope, syncPartName(part))
		}
	}
	if v.Library && v.Skills {
		s.restoreScope = append(s.restoreScope, "技能")
	}
	if v.Library && v.MCP {
		s.restoreScope = append(s.restoreScope, "MCP 服务")
	}
	if v.SignIns {
		s.restoreScope = append(s.restoreScope, "登录状态")
	}
	s.scope = slices.Clone(s.restoreScope)
	if v.Memory {
		s.scope = append(s.scope, "记忆")
	}
	if v.Keys {
		s.scope = append(s.scope, "密钥")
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

func (s syncStatus) available() bool {
	return s.kind != "Drive" || davsync.GDriveAvailable()
}

func (s syncStatus) noticeTitle() string {
	if s.notice.Restored {
		return "远端恢复记录"
	}
	return "同步替换记录"
}

func (p *backupPage) syncRows(c *ui.Context, s syncStatus) {
	ui.Column(c.Key("远端同步")).FillWidth().Shrink(0).Disabled(p.Saving || p.status.Busy).Children(func() {
		p.syncControls(c, s)
	})
}

func (p *backupPage) syncControls(c *ui.Context, s syncStatus) {
	widgets.Row(c, 52).PaddingX(widgets.SettingInset).Gap(8).Children(func() {
		widgets.Heading(c, "远端同步")
		if s.server == "" {
			widgets.Flex(widgets.Label(c, "未配置", 13, widgets.Body))
			widgets.Button(c, "临时预览", false, func() { p.configureSync(s, true) })
			widgets.Button(c, "配置同步", false, func() { p.configureSync(s, false) })
			return
		}
		kind := widgets.NameOf(syncServices, s.kind)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, kind+" "+s.mode, 13, widgets.Body)), s.server)
		widgets.Button(c, "同步状态", false, func() { p.showSyncStatus(s) })
		widgets.Button(c, "同步预览", true, func() { p.previewSync(s) }).Disabled(!s.available())
	})
	if s.server == "" {
		widgets.Label(c, "支持 WebDAV、S3、GitHub 私有仓库和 Azure Blob", 13, widgets.Body).MarginLeft(widgets.SettingInset)
		return
	}
	widgets.Rule(c)
	name, detail := widgets.NameOf(syncServices, s.kind)+" 设置", "编辑或切换服务"
	if strings.HasPrefix(s.server, "WebDAV ") {
		detail = strings.TrimPrefix(s.server, "WebDAV ")
	}
	if !s.available() {
		name, detail = "切换同步服务", "Google Drive 暂不可用"
	}
	settingLink(c, name, detail, func() { p.configureSync(s, false) })
	if s.available() && len(s.restoreScope) > 0 {
		settingLink(c, "从远端恢复", "用服务器配置覆盖本机", func() { p.restoreRemote(s) })
	}
	settingStatus(c, "最近成功", s.last)
	if len(s.issues) > 0 {
		settingStatus(c, "同步提示", s.issues[0])
	}
	if s.notice != nil {
		settingLink(c, s.noticeTitle(), s.notice.At.Local().Format(time.DateTime), func() { p.syncNotice(s) })
	}
	if s.applied != nil {
		settingLink(c, "撤销上次同步", syncPartNames(s.applied.Parts), func() { p.undoSync(s) })
	}
	if s.undo {
		settingLink(c, "撤销远端恢复", "恢复原有本机配置", func() { p.undoRestore(s) })
	}
}

func (p *backupPage) showSyncStatus(s syncStatus) {
	p.Host.PromptSheet(&core.Sheet{Title: "本机同步状态", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "服务", s.server)
		widgets.KeyValue(c, "方向", s.mode)
		widgets.KeyValue(c, "保留的定时设置", s.interval)
		widgets.KeyValue(c, "最近成功", s.last)
		widgets.SectionLabel(c, "同步范围")
		widgets.Paragraph(c, strings.Join(slices.Concat(s.scope, s.extras), "、"))
		s.describeSettings(c)
		for _, message := range s.issues {
			widgets.Paragraph(c, message)
		}
		busy := p.Saving || p.status.Busy
		widgets.Row(c, 46).Gap(8).Justify(ui.End).Children(func() {
			widgets.Button(c, "刷新本机状态", false, func() {
				p.Host.PromptSheet(nil)
				p.refresh()
			}).Disabled(busy)
			widgets.Button(c, "同步预览", true, func() { p.previewSync(s) }).Disabled(busy || !s.available())
		})
	}})
}

func (s syncStatus) describeSettings(c *ui.Context) {
	if slices.Contains(s.scope, "偏好设置") {
		widgets.Paragraph(c, "偏好设置不含本机设置。")
	}
}

func (s syncStatus) checkHistory(ctx context.Context, undoParts []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	latest := localSyncStatus()
	if s.target != latest.target || !s.lastSuccess.Equal(latest.lastSuccess) || s.undo != latest.undo ||
		!reflect.DeepEqual(s.applied, latest.applied) || !reflect.DeepEqual(s.notice, latest.notice) {
		return core.ErrChanged
	}
	// Both undo operations skip disabled parts but consume the whole record.
	for _, part := range undoParts {
		if !slices.Contains(latest.synced, part) {
			return fmt.Errorf("请先在同步设置中重新勾选「%s」，再撤销", syncPartName(part))
		}
	}
	return ctx.Err()
}

func (p *backupPage) syncNotice(s syncStatus) {
	n := s.notice
	p.Host.PromptSheet(&core.Sheet{Title: s.noticeTitle(), Submit: "清除记录", Transient: true, Body: func(c *ui.Context) {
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
			widgets.Paragraph(c, "清除记录会同时移除「撤销远端恢复」入口。")
		}
		widgets.Button(c, "打开副本目录", false, func() { p.openFolder(filepath.Join(settings.Dir(), "sync")) })
	}, Apply: func(ctx context.Context) (string, error) {
		if err := s.checkHistory(ctx, nil); err != nil {
			return "", err
		}
		return "", syncFailure(davsync.Dismiss())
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
	}, Apply: func(ctx context.Context) (string, error) {
		if err := s.checkHistory(ctx, s.applied.Parts); err != nil {
			return "", err
		}
		parts, err := davsync.UndoSync(false)
		var since *davsync.ChangedSince
		if errors.As(err, &since) {
			if !overwrite || !slices.Equal(changed, since.Parts) {
				changed, overwrite = since.Parts, false
				return "", errors.New("本机有后续修改，请核对后再次确认")
			}
			if err := s.checkHistory(ctx, s.applied.Parts); err != nil {
				return "", err
			}
			parts, err = davsync.UndoSync(true)
		}
		return syncPartNames(parts), syncFailure(err)
	}, Success: p.syncFinished})
}

// Restore always reads the current server file. A bidirectional preview
// token cannot confirm a restore, which has its own direction and scope.
func (p *backupPage) restoreRemote(s syncStatus) {
	var confirm, allowPlugins bool
	p.Host.PromptSheet(&core.Sheet{Title: "从远端恢复", Submit: "确认恢复到本机", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "服务器", s.server)
		widgets.Paragraph(c, "确认时读取服务器最新版本，覆盖本机有差异的配置。这次操作只从服务器读取。")
		widgets.SectionLabel(c, "恢复范围")
		widgets.Paragraph(c, strings.Join(s.restoreScope, "、"))
		s.describeSettings(c)
		widgets.Paragraph(c, "远端文件中的密钥可能随配置写入本机。")
		if s.providers {
			widgets.Paragraph(c, "服务器上的供应商列表将替换本机同步列表，可能移除供应商。")
			widgets.Checked(c, "允许安装远端配置中本机缺少的插件", &allowPlugins)
		}
		widgets.Paragraph(c, "替换配置前会在本机保存加密副本。可在「远端同步」中撤销最近一次配置恢复。")
		if s.signIns {
			widgets.Paragraph(c, "可复制的登录状态也会导入。撤销范围不含登录状态。")
		}
		widgets.Checked(c, "确认用远端最新版本覆盖本机配置", &confirm)
	}, Apply: func(ctx context.Context) (string, error) {
		if !confirm {
			return "", errors.New("请先确认覆盖本机配置")
		}
		if s.providers && !allowPlugins {
			return "", errors.New("恢复供应商前请确认允许安装缺少的插件")
		}
		if !s.available() || len(s.restoreScope) == 0 {
			return "", core.ErrChanged
		}
		if err := s.checkHistory(ctx, nil); err != nil {
			return "", err
		}
		parts, err := davsync.Restore(ctx)
		if err != nil {
			if len(parts) > 0 {
				// A restore can stop midway through the configuration parts.
				return "远端恢复中断，请检查本机配置和同步目录中的副本。", nil
			}
			return "", syncFailure(err)
		}
		report := "本机配置无需替换。"
		if len(parts) > 0 {
			report = "已从远端恢复" + syncPartNames(parts) + "。"
			// Restore can succeed even if writing its undo record failed.
			latest := localSyncStatus()
			if latest.target == s.target && latest.undo && latest.notice != nil && latest.notice.Restored &&
				!reflect.DeepEqual(latest.notice, s.notice) && slices.Equal(latest.notice.Here, parts) {
				report += "可在「远端同步」中撤销。"
			} else {
				report += "未找到本次恢复的撤销记录，请检查本机同步目录中的副本。"
			}
		}
		if s.signIns {
			report += "登录状态请在本机核对。"
		}
		return report, nil
	}, Success: func(report string) {
		p.refresh()
		p.showRestoreReport(report)
	}})
}

func (p *backupPage) undoRestore(s syncStatus) {
	p.Host.PromptSheet(&core.Sheet{Title: "撤销远端恢复", Submit: "撤销恢复", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "本机将回到从服务器恢复之前的版本，后续修改可能会被覆盖。下次双向同步时会将回退视为本机更改。")
		if s.signIns {
			widgets.Paragraph(c, "撤销范围不含登录状态。")
		}
	}, Apply: func(ctx context.Context) (string, error) {
		var restored []string
		if s.notice != nil && s.notice.Restored {
			restored = s.notice.Here
		}
		if err := s.checkHistory(ctx, restored); err != nil {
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
