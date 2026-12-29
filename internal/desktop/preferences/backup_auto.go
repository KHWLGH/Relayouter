package preferences

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func backupInterval(hours int) string {
	switch hours {
	case 1:
		return "每小时"
	case 24:
		return "每天"
	case 168:
		return "每周"
	default:
		return fmt.Sprintf("每 %d 小时", hours)
	}
}

func backupKind(b backup.AutoBackup) string {
	if b.Reason == backup.ReasonRestore {
		return "恢复前副本"
	}
	return "本机备份"
}

func backupSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	if size < 1<<20 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(size)/(1<<20))
}

func (p *backupPage) autoRows(c *ui.Context, v backup.AutoView) {
	schedule := "已关闭"
	if v.On {
		schedule = backupInterval(v.Hours)
	}
	widgets.Row(c, 40).Gap(7).Children(func() {
		widgets.Icon(c, "clock", 16, widgets.Body)
		widgets.Flex(widgets.Label(c, "自动备份", 14, widgets.Ink))
		widgets.Label(c, fmt.Sprintf("%s  ·  每类保留 %d 份", schedule, v.Keep), 13, widgets.Body)
	})
	widgets.Row(c, 32).Gap(7).Children(func() {
		widgets.Icon(c, "folder", 16, widgets.Body)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, v.Dir, 13, widgets.Body)), v.Dir)
		widgets.Quick(c, "next", "打开备份目录", func() { p.openFolder(v.Dir) })
	})
	if v.Error != "" {
		widgets.Paragraph(c, v.Error)
	}
	size := len(v.Backups)
	widgets.Row(c, 39).Gap(8).Children(func() {
		widgets.Label(c, "最近备份", 14, widgets.Ink).FontWeight(650)
		count := fmt.Sprintf("%d 份", size)
		if v.Unread > 0 {
			count += fmt.Sprintf("  ·  %d 份暂时无法读取", v.Unread)
		}
		widgets.Flex(widgets.Label(c, count, 13, widgets.Body))
		if size > 3 {
			title := "查看全部"
			if p.expanded {
				title = "收起"
			}
			widgets.Button(c, title, false, func() { p.expanded = !p.expanded })
		}
	})
	widgets.Rule(c)
	if !p.expanded {
		size = min(size, 3)
	}
	stamp := "01-02 15:04:05"
	if p.ContentWidth >= 480 {
		stamp = "2006-01-02 15:04:05"
	}
	for _, b := range v.Backups[:size] {
		widgets.Action(c, "预览 "+b.Name, func() { p.previewAuto(v.Dir, b) }).FillWidth().Height(36).Gap(10).PaddingX(6).Children(func() {
			widgets.Label(c, b.Made.Local().Format(stamp), 13, widgets.Ink)
			widgets.Flex(widgets.Label(c, backupKind(b), 13, widgets.Ink))
			if p.ContentWidth >= 440 {
				widgets.Label(c, fmt.Sprintf("%d 个供应商", b.Providers), 13, widgets.Body)
			}
			widgets.Label(c, backupSize(b.Size), 13, widgets.Body)
			widgets.Icon(c, "next", 15, widgets.Body)
		})
		widgets.Rule(c)
	}
}

func (p *backupPage) openFolder(dir string) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
		p.Tell("目录尚未创建或无法访问")
		return
	}
	if err := mygo.Shell.OpenPath(dir); err != nil {
		p.Tell("无法打开目录")
	}
}

func (p *backupPage) backupNow() {
	p.Host.ChangeAfter("已创建本机备份", func() error {
		if _, err := backup.AutoNow("Relayouter"); err != nil {
			return errors.New("备份失败，请检查本机配置和目录权限")
		}
		return nil
	}, p.refresh)
}

func backupLibraryChecks(c *ui.Context, skills, mcp *bool) {
	if skills == nil && mcp == nil {
		return
	}
	widgets.Row(c, 40).PaddingX(22).Gap(24).Children(func() {
		if skills != nil {
			ui.Checkbox(c.Key("技能"), skills, "技能")
		}
		if mcp != nil {
			ui.Checkbox(c.Key("MCP 服务"), mcp, "MCP 服务")
		}
	})
}

// The sheet needs to detect a replaced passphrase without retaining its text.
type autoForm struct {
	on, skills, mcp        bool
	hours, keep            int
	dir                    string
	signIns, hasPassphrase bool
	passphraseHash         [sha256.Size]byte
}

func loadAutoConfig() (backup.AutoConfig, error) {
	cfg, err := backup.LoadAuto()
	if err != nil {
		return backup.AutoConfig{}, errors.New("无法读取自动备份设置，请检查配置文件")
	}
	return cfg, nil
}

func autoFormFrom(cfg backup.AutoConfig) autoForm {
	return autoForm{
		on: !cfg.Off, hours: cfg.Hours, keep: cfg.Keep, dir: cfg.Dir,
		skills: !cfg.NoSkills, mcp: !cfg.NoMCP,
		signIns: cfg.SignIns, hasPassphrase: cfg.Passphrase != "",
		passphraseHash: sha256.Sum256([]byte(cfg.Passphrase)),
	}
}

func (f autoForm) save(old autoForm, clearLogin bool) error {
	cfg, err := loadAutoConfig()
	if err != nil {
		return err
	}
	if autoFormFrom(cfg) != old {
		return core.ErrChanged
	}
	cfg.Off, cfg.Hours, cfg.Keep, cfg.Dir = !f.on, f.hours, f.keep, f.dir
	cfg.NoSkills, cfg.NoMCP = !f.skills, !f.mcp
	if clearLogin {
		cfg.SignIns, cfg.Passphrase = false, ""
	}
	if err := backup.SaveAuto(cfg); err != nil {
		return errors.New("无法保存自动备份设置，请检查配置和目录权限")
	}
	return nil
}

func (p *backupPage) editAutoBackup() {
	p.Host.Prepare("备份设置", func(context.Context) (*core.Sheet, error) {
		cfg, err := loadAutoConfig()
		if err != nil {
			return nil, err
		}
		old := autoFormFrom(cfg)
		form := old
		var clearLogin bool
		defaultDir := backup.AutoDefaultDir()
		keeps := slices.Clone(backup.AutoKeeps)
		if old.keep != 0 && !slices.Contains(keeps, old.keep) {
			keeps = append(keeps, old.keep)
		}
		return &core.Sheet{Title: "备份设置", Transient: true, Body: func(c *ui.Context) {
			widgets.SwitchRow(c, "自动备份", form.on, false, func(next bool) { form.on = next })
			backupChoices(c, "备份间隔", &form.hours, backup.DefaultHours, backup.AutoHours, backupInterval)
			backupChoices(c, "每类保留", &form.keep, backup.DefaultKeep, keeps, func(n int) string { return strconv.Itoa(n) + " 份" })
			widgets.Paragraph(c, "定时检查时，配置有变化才创建备份。本机备份和恢复前副本分别保留。")
			widgets.Rule(c)
			dir := widgets.Fallback(form.dir, defaultDir)
			widgets.Row(c, 46).Gap(8).Children(func() {
				widgets.Flex(widgets.Label(c, "备份目录", 14, widgets.Ink))
				widgets.Button(c, "默认目录", false, func() { form.dir = "" }).Disabled(form.dir == "")
				widgets.Button(c, "选择目录", false, func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: p.Win, Title: "选择备份目录", DefaultPath: dir, Directory: true})
					if err != nil {
						p.Tell("无法选择备份目录")
					} else if len(paths) > 0 {
						form.dir = paths[0]
					}
				})
			})
			widgets.Paragraph(c, dir)
			widgets.Rule(c)
			widgets.Label(c, "随资源库备份", 14, widgets.Ink).MarginTop(12)
			backupLibraryChecks(c, &form.skills, &form.mcp)
			widgets.Paragraph(c, "恢复时，未勾选的类别沿用本机内容。密钥和登录状态可通过「创建加密备份」导出。")
			if old.signIns || old.hasPassphrase {
				widgets.Paragraph(c, "默认保留登录状态备份设置和已有口令。移除口令后，旧备份中的登录状态可能无法恢复。")
				widgets.Checked(c, "停用登录状态备份并移除旧口令", &clearLogin)
			}
		}, Apply: func(context.Context) (string, error) {
			return "", form.save(old, clearLogin)
		}, Success: func(string) {
			p.refresh()
			p.Tell("已保存备份设置")
		}}, nil
	})
}

func backupChoices(c *ui.Context, title string, value *int, fallback int, choices []int, label func(int) string) {
	selected := *value
	if selected == 0 {
		selected = fallback
	}
	values := make([]widgets.NamedValue, len(choices))
	for i, n := range choices {
		values[i] = widgets.NamedValue{Value: strconv.Itoa(n), Name: label(n)}
	}
	widgets.Row(c, 46).Children(func() {
		widgets.Flex(widgets.Label(c, title, 14, widgets.Ink))
		widgets.ChoiceBar(c, title, strconv.Itoa(selected), values, false, func(s string) { *value, _ = strconv.Atoi(s) })
	})
}
