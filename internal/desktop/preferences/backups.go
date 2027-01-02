package preferences

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/modelbackup"
)

var backupTypes = []mygo.FileFilter{{Name: "Magpie 加密备份", Extensions: []string{backup.Ext}}}

type backupStatus struct {
	auto backup.AutoView
	sync syncStatus
}

type backupPage struct {
	*Editor
	width    float32
	source   *Configuration
	status   core.Dataset[backupStatus]
	expanded bool
}

func (p *backupPage) refresh() {
	p.source = p.Settings.Data
	core.LoadData(p.Runtime, &p.status, true, func(ctx context.Context) (*backupStatus, error) {
		v := &backupStatus{auto: backup.AutoStatus()}
		if v.auto.Error != "" || v.auto.On && autoBackupFailed.Load() {
			v.auto.Error = "备份失败，请检查本机配置和目录权限后重试。"
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v.sync = localSyncStatus()
		return v, nil
	})
}

func (d *Editor) backups(c *ui.Context, width float32) {
	panel := ui.Column(c.Key("备份与恢复")).FillWidth().Shrink(0)
	p := ui.Local(panel, "备份", func() backupPage { return backupPage{Editor: d} })
	p.width = width
	panel.OnUnmount(func() { core.DiscardData(&p.status) })
	if p.source != d.Settings.Data || !p.status.Busy && p.status.Data == nil && p.status.Issue == "" {
		p.refresh()
	}
	panel.Children(func() { p.rows(c) })
}

func (p *backupPage) rows(c *ui.Context) {
	scope := "不含密钥"
	if p.status.Data != nil && p.status.Data.auto.SignIns {
		scope = "不含密钥，登录状态加密"
	}
	buttons := widgets.LabelWidth(c, "备份设置") + widgets.LabelWidth(c, "立即备份") + 52
	title, _ := c.MeasureText(0, ui.Span{Text: i18n.T("本机快照"), Size: widgets.Tokens.Type.Heading, Font: c.Theme().Font, Weight: 700})
	available := p.width - 2*widgets.SettingInset
	inline := title+widgets.LabelWidth(c, scope)+buttons+24 <= available
	if !inline {
		ui.Column(c).FillWidth().PaddingX(widgets.SettingInset).PaddingTop(10).Gap(4).Children(func() {
			widgets.Heading(c, "本机快照")
			ui.Text(c, i18n.T(scope)).FillWidth().FontSize(13).TextColor(widgets.Body).LineHeight(1.35)
		})
	}
	row := widgets.Row(c, 52).PaddingX(widgets.SettingInset).Gap(8)
	if !inline && buttons > available {
		row = ui.Column(c).FillWidth().PaddingX(widgets.SettingInset).PaddingY(9).Gap(6)
	}
	row.Children(func() {
		if inline {
			widgets.Heading(c, "本机快照")
			widgets.Flex(widgets.Label(c, scope, 13, widgets.Body))
		}
		widgets.Button(c, "备份设置", false, p.editAutoBackup).Disabled(p.Saving)
		widgets.Button(c, "立即备份", true, p.backupNow).Disabled(p.Saving || p.status.Busy)
	})
	widgets.Rule(c)
	core.ShowData(p.refresh, c, &p.status, func(c *ui.Context, v *backupStatus) {
		p.autoRows(c, v.auto)
	})
	settingHeading(c, "本机数据")
	mode := "共用 Magpie 目录"
	if datadir.Portable() {
		mode = "便携目录"
	} else if datadir.Independent() {
		mode = "独立目录"
	}
	settingLink(c, "数据目录与迁移", mode, p.OpenStorage)
	settingHeading(c, "加密备份文件")
	settingLink(c, "导出加密备份", "选择内容并保存到文件", p.exportBackup)
	settingLink(c, "导入加密备份", "解密预览，按需恢复", p.importBackup)
	if v := p.status.Data; v != nil {
		p.syncRows(c, v.sync)
	}
}

type backupOptions struct {
	library, skills, mcp, memory     bool
	keys, usage, signIns, agentFiles bool
}

func (o backupOptions) collect() (backup.Bundle, error) {
	b, err := backup.Collect(o.keys, "Relayouter")
	if err != nil {
		return b, err
	}
	if !o.library {
		b.Library = nil
	} else {
		b.Library = b.Library.Leaving(backup.LibraryOff(&o.skills, &o.mcp)...)
	}
	if !o.memory {
		b.Memory = nil
	}
	if o.usage {
		if err := backup.WithUsage(&b); err != nil {
			return b, err
		}
	}
	if o.signIns {
		if err := backup.WithSignIns(&b); err != nil {
			return b, err
		}
	}
	if o.agentFiles {
		backup.WithAgentFiles(&b)
	}
	backup.WithPluginsLeft(&b)
	return b, nil
}

func (d *Editor) exportBackup() {
	accountsOff := settings.AccountDiscoveryOff()
	var password, repeat string
	opt := backupOptions{library: true, skills: true, mcp: true, memory: true}
	d.Host.PromptSheet(&core.Sheet{Title: "导出加密备份", Submit: "选择保存位置", Transient: true, Body: func(c *ui.Context) {
		backupNote(c, "导出供应商、路由组、偏好设置、配置方案和 Agent 配置。本机设置留在当前设备。请妥善保管文件口令。").MarginBottom(0)
		widgets.Input(c, "备份口令", "输入备份口令", &password).Password()
		widgets.Input(c, "再次输入", "确认口令", &repeat).Password()
		widgets.Checked(c, "包含资源库", &opt.library)
		if opt.library {
			backupLibraryChecks(c, &opt.skills, &opt.mcp)
		}
		widgets.Checked(c, "包含记忆", &opt.memory)
		widgets.Checked(c, "包含 Agent 自有设置文件", &opt.agentFiles)
		widgets.Checked(c, "包含用量历史", &opt.usage)
		widgets.Checked(c, "包含供应商、网关等密钥", &opt.keys)
		backupNote(c, "仅在包含密钥时导出单模型请求头和自定义代理地址。请勿分享含私密信息的备份。").MarginBottom(0)
		widgets.Checked(c, "包含可复制的登录状态", &opt.signIns).Disabled(accountsOff)
		if accountsOff {
			loginBackupHint(c)
		}
	}, Dismiss: func() {
		password, repeat = "", ""
	}, Apply: func(ctx context.Context) (string, error) {
		if password == "" || repeat != password {
			return "", errors.New("请输入两次相同的备份口令")
		}
		if opt.signIns && settings.AccountDiscoveryOff() {
			return "", errors.New("订阅账号发现已关闭，请取消勾选登录状态后重试")
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.Win, Title: "保存加密备份", DefaultPath: "Relayouter-" + time.Now().Format("20060102-1504") + backup.Ext, Filters: backupTypes})
		if err != nil {
			return "", err
		}
		if path == "" {
			return "", core.ErrPickerCanceled
		}
		b, err := opt.collect()
		if err != nil {
			return "", errors.New("无法完整读取所选内容，请检查配置后重试")
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		data, err := modelbackup.Seal(b, password)
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return path, edit.WritePrivate(path, data)
	}, Success: func(path string) {
		if path != "" {
			d.Tell("已保存 " + filepath.Base(path))
		}
	}})
}

func (d *Editor) importBackup() {
	var pass string
	var preview *core.Sheet
	d.Host.PromptSheet(&core.Sheet{Title: "导入加密备份", Submit: "选择文件并预览", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "读取加密文件后，可预览内容并勾选要恢复的项目。")
		widgets.Input(c, "备份口令", "输入创建备份时的口令", &pass).Password()
	}, Dismiss: func() {
		pass = ""
	}, Apply: func(ctx context.Context) (string, error) {
		if pass == "" {
			return "", errors.New("请输入备份口令")
		}
		// A native Save dialog may have been given a name with no extension.
		filters := append(backupTypes, mygo.FileFilter{Name: "所有文件", Extensions: []string{"*"}})
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.Win, Title: "选择备份文件", Filters: filters})
		if err != nil {
			return "", err
		}
		if len(paths) == 0 {
			return "", core.ErrPickerCanceled
		}
		file, err := os.ReadFile(paths[0])
		if err != nil {
			return "", err
		}
		bundle, records, err := modelbackup.Open(file, pass)
		if errors.Is(err, backup.ErrPassphrase) {
			return "", errors.New("口令不匹配或备份文件已被修改")
		}
		if err != nil {
			return "", errors.New("无法读取备份，请检查文件完整性和版本")
		}
		preview = d.modelBackupImportSheet(filepath.Base(paths[0]), bundle, records)
		return "", ctx.Err()
	}, Success: func(string) {
		if preview != nil {
			d.Host.PromptSheet(preview)
		}
	}})
}
