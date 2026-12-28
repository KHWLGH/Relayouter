package main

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
)

var backupTypes = []mygo.FileFilter{{Name: "Magpie 加密备份", Extensions: []string{backup.Ext}}}

func (d *desktop) backups(c *ui.Context) {
	sectionLabel(c, "备份与恢复")
	linkRow(c, "创建加密备份", "保存配置，可选密钥和用量历史", d.exportBackup)
	linkRow(c, "从本机备份恢复", "选择 Magpie 备份文件和所需内容", d.importBackup)
}
func (d *desktop) exportBackup() {
	var password, repeat string
	var keys, usage bool
	d.promptSheet(&sheet{title: "创建加密备份", submit: "选择保存位置", body: func(c *ui.Context) {
		input(c, "备份口令", "输入备份口令", &password).Password()
		input(c, "再次输入", "确认口令", &repeat).Password()
		checked(c, "包含密钥", &keys)
		checked(c, "包含用量历史", &usage)
	}, apply: func(ctx context.Context) (string, error) {
		if password == "" || repeat != password {
			return "", fmt.Errorf("请输入两次相同的备份口令")
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.win, Title: "保存加密备份", DefaultPath: "Relayouter-" + time.Now().Format("20060102-1504") + backup.Ext, Filters: backupTypes})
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
	}, success: func(path string) {
		if path != "" {
			d.tell("已保存 " + filepath.Base(path))
		}
	}})
}
func (d *desktop) importBackup() {
	var pass string
	var bundle backup.Bundle
	d.promptSheet(&sheet{title: "从本机备份恢复", submit: "选择备份并读取", body: func(c *ui.Context) {
		input(c, "备份口令", "输入创建备份时的口令", &pass).Password()
	}, apply: func(ctx context.Context) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: "选择备份文件", Filters: backupTypes})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		file, err := os.ReadFile(paths[0])
		if err != nil {
			return "", err
		}
		bundle, err = backup.Open(file, pass)
		return paths[0], err
	}, success: func(path string) {
		if path == "" {
			return
		}
		parts := backup.Parts{KeepKeysHere: true}
		d.promptSheet(&sheet{title: "选择要恢复的内容", submit: "确认恢复", body: func(c *ui.Context) {
			keyValue(c, "文件", filepath.Base(path))
			keyValue(c, "创建时间", bundle.Created.Local().Format(time.DateTime))
			paragraph(c, "所选内容将写入本机 Magpie 配置，并可能覆盖已有的同名项目。")
			checked(c, "供应商与路由组", &parts.Providers)
			if parts.Providers && bundle.Keys {
				checked(c, "保留本机密钥", &parts.KeepKeysHere)
			}
			checked(c, "偏好设置", &parts.Settings)
			checked(c, "配置方案", &parts.Profiles)
			checked(c, "Agent 配置", &parts.Agents)
			checked(c, "资源库", &parts.Library)
			checked(c, "用量历史", &parts.Usage)
		}, apply: func(context.Context) (string, error) {
			if !parts.Providers && !parts.Settings && !parts.Profiles && !parts.Agents && !parts.Library && !parts.Usage {
				return "", fmt.Errorf("请至少选择一项")
			}
			r, err := backup.Restore(bundle, parts)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("新增供应商 %d，替换 %d，待补充密钥 %d，跳过 %d，资源问题 %d", r.Added, r.Replaced, len(r.NeedKey), len(r.Skipped), len(r.LibraryProblems)), nil
		}, success: func(info string) {
			d.invalidateUsage()
			d.promptSheet(&sheet{title: "恢复结果", body: func(c *ui.Context) { paragraph(c, info) }})
		}})
	}})
}
