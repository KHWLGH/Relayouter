package preferences

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var backupTypes = []mygo.FileFilter{{Name: "Magpie 加密备份", Extensions: []string{backup.Ext}}}

func (d *Editor) backups(c *ui.Context) {
	widgets.SectionLabel(c, "备份与恢复")
	widgets.LinkRow(c, "创建加密备份", "保存配置，可选密钥和用量历史", d.exportBackup)
	widgets.LinkRow(c, "从本机备份恢复", "选择 Magpie 备份文件和所需内容", d.importBackup)
}

func (d *Editor) exportBackup() {
	var password, repeat string
	var keys, usage bool
	d.Host.PromptSheet(&core.Sheet{Title: "创建加密备份", Submit: "选择保存位置", Body: func(c *ui.Context) {
		widgets.Input(c, "备份口令", "输入备份口令", &password).Password()
		widgets.Input(c, "再次输入", "确认口令", &repeat).Password()
		widgets.Checked(c, "包含密钥", &keys)
		widgets.Checked(c, "包含用量历史", &usage)
	}, Apply: func(ctx context.Context) (string, error) {
		if password == "" || repeat != password {
			return "", fmt.Errorf("请输入两次相同的备份口令")
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.Win, Title: "保存加密备份", DefaultPath: "Relayouter-" + time.Now().Format("20060102-1504") + backup.Ext, Filters: backupTypes})
		if err != nil || path == "" {
			return "", err
		}
		b, err := backup.Collect(keys, "Relayouter")
		if err != nil {
			return "", err
		}
		if usage {
			if err := backup.WithUsage(&b); err != nil {
				return "", err
			}
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		data, err := backup.Seal(b, password)
		if err != nil {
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
	var bundle backup.Bundle
	d.Host.PromptSheet(&core.Sheet{Title: "从本机备份恢复", Submit: "选择备份并读取", Body: func(c *ui.Context) {
		widgets.Input(c, "备份口令", "输入创建备份时的口令", &pass).Password()
	}, Apply: func(ctx context.Context) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.Win, Title: "选择备份文件", Filters: backupTypes})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		file, err := os.ReadFile(paths[0])
		if err != nil {
			return "", err
		}
		bundle, err = backup.Open(file, pass)
		return paths[0], err
	}, Success: func(path string) {
		if path == "" {
			return
		}
		parts := backup.Parts{KeepKeysHere: true}
		d.Host.PromptSheet(&core.Sheet{Title: "选择要恢复的内容", Submit: "确认恢复", Body: func(c *ui.Context) {
			widgets.KeyValue(c, "文件", filepath.Base(path))
			widgets.KeyValue(c, "创建时间", bundle.Created.Local().Format(time.DateTime))
			widgets.Paragraph(c, "所选内容将写入本机 Magpie 配置，并可能覆盖已有的同名项目。")
			widgets.Checked(c, "供应商与路由组", &parts.Providers)
			if parts.Providers && bundle.Keys {
				widgets.Checked(c, "保留本机密钥", &parts.KeepKeysHere)
			}
			widgets.Checked(c, "偏好设置", &parts.Settings)
			widgets.Checked(c, "配置方案", &parts.Profiles)
			widgets.Checked(c, "Agent 配置", &parts.Agents)
			widgets.Checked(c, "资源库", &parts.Library)
			widgets.Checked(c, "用量历史", &parts.Usage)
		}, Apply: func(context.Context) (string, error) {
			if !parts.Providers && !parts.Settings && !parts.Profiles && !parts.Agents && !parts.Library && !parts.Usage {
				return "", fmt.Errorf("请至少选择一项")
			}
			r, err := backup.Restore(bundle, parts)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("新增供应商 %d，替换 %d，待补充密钥 %d，跳过 %d，资源问题 %d", r.Added, r.Replaced, len(r.NeedKey), len(r.Skipped), len(r.LibraryProblems)), nil
		}, Success: func(info string) {
			d.Host.InvalidateUsage()
			d.Host.PromptSheet(&core.Sheet{Title: "恢复结果", Body: func(c *ui.Context) { widgets.Paragraph(c, info) }})
		}})
	}})
}
