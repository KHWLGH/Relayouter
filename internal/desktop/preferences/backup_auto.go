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
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/modelbackup"
)

// Register this loop with gateway.WhileServing so only the process holding
// the profile's gateway lock runs it, including after a gateway handover.
func RunAutoBackup(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	// Import the schedule on first startup, even if the session ends
	// before the first tick. AutoStatus and AutoTick retry read errors.
	_, _ = backup.LoadAuto()
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if ctx.Err() != nil {
				return
			}
			timer.Reset(10 * time.Minute)
			_, err := modelbackup.AutoTick(time.Now(), "Relayouter")
			autoBackupFailed.Store(err != nil)
		}
	}
}

// AutoStatus only records errors from Magpie's own timer. Keep a flag,
// since the underlying error can contain private paths and settings.
var autoBackupFailed atomic.Bool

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
	return "本机快照"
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
	widgets.Row(c, 40).PaddingX(widgets.SettingInset).Gap(7).Children(func() {
		widgets.Icon(c, "clock", 16, widgets.Body)
		widgets.Flex(widgets.Label(c, "自动备份", 14, widgets.Ink))
		widgets.Label(c, i18n.F("%s，每类保留 %d 份", schedule, v.Keep), 13, widgets.Body)
	})
	widgets.Row(c, 32).PaddingX(widgets.SettingInset).Gap(7).Children(func() {
		widgets.Icon(c, "folder", 16, widgets.Body)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, v.Dir, 13, widgets.Body)), v.Dir)
		widgets.Quick(c, "next", "打开备份目录", func() { p.openFolder(v.Dir) })
	})
	if v.Error != "" {
		widgets.Paragraph(c, v.Error)
	}
	size := len(v.Backups)
	if v.Unread > 0 {
		widgets.Paragraph(c, fmt.Sprintf("%d 份快照暂时无法读取，请检查目录中的文件。", v.Unread))
	}
	if size == 0 {
		if v.Unread == 0 && v.Error == "" {
			widgets.Row(c, 40).PaddingX(widgets.SettingInset).Children(func() {
				widgets.Label(c, "暂无快照。创建后可在这里预览和恢复。", 13, widgets.Body)
			})
		}
		return
	}
	widgets.Row(c, 39).PaddingX(widgets.SettingInset).Gap(8).Children(func() {
		widgets.Label(c, "快照记录", 14, widgets.Ink).FontWeight(650)
		widgets.Flex(widgets.Label(c, fmt.Sprintf("共 %d 份", size), 13, widgets.Body))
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
	if p.width >= 480 {
		stamp = "2006-01-02 15:04:05"
	}
	for _, b := range v.Backups[:size] {
		widgets.Action(c, "预览 "+b.Name, func() { p.previewAuto(v.Dir, b) }).FillWidth().Height(32).MarginY(2).Gap(7).PaddingX(widgets.SettingInset).Children(func() {
			widgets.Tip(c, widgets.Label(c, b.Made.Local().Format(stamp), 13, widgets.Ink), b.Name)
			widgets.Flex(widgets.Label(c, backupKind(b), 13, widgets.Ink))
			if p.width >= 440 {
				widgets.Label(c, fmt.Sprintf("%d 个供应商", b.Providers), 13, widgets.Body).Width(86).TextAlign(ui.End)
			}
			widgets.Label(c, backupSize(b.Size), 13, widgets.Body).Width(70).TextAlign(ui.End)
			widgets.Label(c, "预览与恢复", 13, widgets.Ink).MarginLeft(5)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
		widgets.Rule(c)
	}
}

func (p *Editor) openFolder(dir string) {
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
	p.Host.ChangeAfter("已创建本机快照", func() error {
		if _, err := modelbackup.AutoNow("Relayouter"); err != nil {
			if cfg, loadErr := backup.LoadAuto(); loadErr == nil && cfg.SignIns && settings.AccountDiscoveryOff() {
				return errors.New("订阅账号发现已关闭，请开启该功能或在备份设置中关闭登录状态备份")
			}
			return errors.New("备份失败，请检查本机配置和目录权限")
		}
		autoBackupFailed.Store(false)
		return nil
	}, p.refresh)
}

func backupNote(c *ui.Context, text string) ui.Element {
	return ui.Text(c, i18n.T(text)).FillWidth().Font(c.Theme().Font).FontSize(13).LineHeight(1.55).
		TextColor(widgets.Body).MarginBottom(12).Selectable()
}

func loginBackupHint(c *ui.Context) {
	if settings.AccountDiscoveryOffIn(&settings.Settings{}) {
		backupNote(c, "MAGPIE_NO_ACCOUNTS 已关闭订阅账户发现，无法读取或恢复登录状态。")
		return
	}
	backupNote(c, "如需读取或恢复登录状态，请在「设置 → 隐私与安全」开启「发现订阅账号」。")
}

func backupLibraryChecks(c *ui.Context, skills, mcp *bool) {
	if skills == nil && mcp == nil {
		return
	}
	widgets.Row(c, 34).PaddingLeft(backupChildInset).Children(func() {
		libraryOptions(c, skills, mcp)
	})
}

// Match the text offset of the parent checkbox.
const backupChildInset = 24

func libraryOptions(c *ui.Context, skills, mcp *bool) {
	ui.Row(c).AlignItems(ui.Center).Gap(24).Children(func() {
		if skills != nil {
			ui.Checkbox(c.Key("技能"), skills, i18n.T("技能"))
		}
		if mcp != nil {
			ui.Checkbox(c.Key("MCP 服务"), mcp, i18n.T("MCP 服务"))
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

func (f autoForm) save(old autoForm, clearLogin bool, pass, repeat string) error {
	cfg, err := loadAutoConfig()
	if err != nil {
		return err
	}
	if autoFormFrom(cfg) != old {
		return core.ErrChanged
	}
	cfg.Off, cfg.Hours, cfg.Keep, cfg.Dir = !f.on, f.hours, f.keep, f.dir
	cfg.NoSkills, cfg.NoMCP = !f.skills, !f.mcp
	cfg.SignIns = f.signIns
	if clearLogin {
		cfg.SignIns, cfg.Passphrase = false, ""
	} else if f.signIns && !old.signIns && settings.AccountDiscoveryOff() {
		return errors.New("本机已关闭订阅账户发现，无法备份登录状态")
	} else if f.signIns && !old.hasPassphrase {
		if pass == "" || pass != repeat {
			return errors.New("请为登录状态输入两次相同的快照口令")
		}
		cfg.Passphrase = pass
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
		var pass, repeat string
		accountsOff := settings.AccountDiscoveryOff()
		defaultDir := backup.AutoDefaultDir()
		keeps := slices.Clone(backup.AutoKeeps)
		if old.keep != 0 && !slices.Contains(keeps, old.keep) {
			keeps = append(keeps, old.keep)
		}
		return &core.Sheet{Title: "备份设置", Transient: true, Dirty: func() bool {
			return form != old || clearLogin || pass != "" || repeat != ""
		}, Body: func(c *ui.Context) {
			widgets.SheetSwitch(c, "自动备份", form.on, false, func(next bool) { form.on = next })
			widgets.Rule(c)
			backupChoices(c, "备份间隔", &form.hours, backup.DefaultHours, backup.AutoHours, backupInterval)
			backupChoices(c, "每类保留", &form.keep, backup.DefaultKeep, keeps, func(n int) string { return strconv.Itoa(n) + " 份" })
			backupNote(c, "网关定期检查配置，有变化才备份。快照和恢复前副本分别保留。")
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
			backupNote(c, dir)
			widgets.Rule(c)
			widgets.Row(c, 46).Children(func() {
				widgets.Flex(widgets.Label(c, "随资源库备份", 14, widgets.Ink))
				libraryOptions(c, &form.skills, &form.mcp)
			})
			backupNote(c, "恢复时，未选类别沿用本机内容。迁移密钥请使用「导出加密备份」。")
			widgets.Rule(c)
			widgets.SheetSwitch(c, "备份登录状态", form.signIns && !clearLogin, clearLogin || accountsOff && !old.signIns, func(next bool) {
				form.signIns = next
				if !next {
					pass, repeat = "", ""
				}
			})
			if accountsOff {
				loginBackupHint(c)
			} else if form.signIns && !clearLogin {
				backupNote(c, "仅备份可复制的登录状态。快照口令保存在本机，用于加密和恢复。").MarginBottom(0)
				if !old.hasPassphrase {
					widgets.Input(c, "快照口令", "输入登录状态的加密口令", &pass).Password()
					widgets.Input(c, "确认快照口令", "再次输入口令", &repeat).Password()
				}
			}
			if old.hasPassphrase {
				backupNote(c, "已保存快照口令。移除后，旧快照中的登录状态可能无法恢复。").MarginBottom(0)
				widgets.Checked(c, "停用登录状态备份并移除旧口令", &clearLogin)
			}
		}, Dismiss: func() {
			pass, repeat = "", ""
		}, Apply: func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", form.save(old, clearLogin, pass, repeat)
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
		widgets.SheetChoices(c, title, strconv.Itoa(selected), values, func(s string) { *value, _ = strconv.Atoi(s) })
	})
}
