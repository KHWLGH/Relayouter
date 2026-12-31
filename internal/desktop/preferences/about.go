package preferences

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/assets"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

const AboutGroup = "关于与更新"

func AboutTerms() string {
	terms := "关于 Relayouter 版本号 版本历史 更新日志 开源许可 MyGo Magpie about version update"
	if appupdate.Feed != "" {
		terms += " 检查更新 自动检查更新 自动下载并安装 更新通道 稳定版 预览版 更新代理"
	} else {
		terms += " 手动更新"
	}
	if appupdate.Repository != "" {
		terms += " 反馈问题 项目主页"
	}
	return terms
}

var appIcon = sync.OnceValue(func() ui.ImageSource {
	icon, _ := ui.DecodeImage(assets.Icon)
	return icon
})

var mygoVersion = sync.OnceValue(func() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/egoist/mygo" {
				return dep.Version
			}
		}
	}
	return "开发版"
})

func (d *Editor) about(c *ui.Context, v *Configuration, width float32) {
	u := &d.Updates
	inset := float32(widgets.SettingInset)
	widgets.Row(c, 76).PaddingX(inset).Gap(12).Children(func() {
		ui.Image(c, appIcon()).Size(44, 44).Shrink(0)
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			widgets.Label(c, "Relayouter", 20, widgets.Ink).FontWeight(700)
			widgets.Label(c, clientVersion, 13, widgets.Body)
		})
		if appupdate.Feed != "" {
			d.updateAction(c)
		}
	})
	widgets.Rule(c)
	if appupdate.Feed == "" {
		aboutText(c, "此版本需手动更新。请按 Ctrl+Q 退出，再替换 Relayouter.exe。")
	} else {
		d.updateDetails(c)
		settingHeading(c, "更新设置")
		widgets.SwitchRow(c, "自动检查更新", !u.Options.Manual, u.checking || u.Installing, func(enabled bool) {
			u.Options.Manual = !enabled
			if !enabled {
				u.Options.AutoInstall = false
				if u.Options.RemindAt != 0 {
					u.Options.RemindAt, u.status = 0, ""
				}
			}
			d.Host.SavePreferences()
			d.StartUpdates()
		})
		widgets.SwitchRow(c, "自动下载并安装", u.Options.AutoInstall && !u.Options.Manual, u.Options.Manual || u.Installing || u.checking, func(on bool) {
			u.Options.AutoInstall = on
			d.Host.SavePreferences()
		})
		widgets.SettingRow(c).Gap(10).Children(func() {
			widgets.Flex(widgets.Label(c, "更新通道", 14, widgets.Ink))
			choices := []widgets.NamedValue{{Name: "稳定版", Value: "stable"}, {Name: "预览版", Value: "preview"}}
			widgets.SettingChoice(c, "更新通道", u.channel(), choices, u.checking || u.Installing || u.installed, width-2*inset-75, d.chooseChannel)
		})
		widgets.Rule(c)
		if !v.localOnly {
			settingLink(c, "更新代理", widgets.Fallback(v.updateProxy, "跟随全局设置"), d.Host.EditUpdateProxy)
		}
	}
	settingHeading(c, "版本与支持")
	settingLink(c, "版本历史", "", func() { d.showNotes("版本历史", assets.Releases) })
	if appupdate.Repository != "" {
		base := "https://github.com/" + appupdate.Repository
		settingLink(c, "项目主页", appupdate.Repository, func() { d.openProject(base) })
		settingLink(c, "反馈问题", "GitHub Issues", func() { d.openProject(base + "/issues") })
	}
	settingLink(c, "开源许可", "", d.showLicenses)
	settingHeading(c, "技术信息")
	settingStatus(c, "内置 Magpie", gateway.Version)
	settingStatus(c, "MyGo", mygoVersion())
	settingStatus(c, "运行环境", runtime.GOOS+"/"+runtime.GOARCH+"   "+runtime.Version())
}

func (d *Editor) openProject(address string) {
	if err := mygo.Shell.OpenExternal(address); err != nil {
		d.Tell("无法打开浏览器")
	}
}

func aboutText(c *ui.Context, text string) {
	ui.Text(c, text).Font(c.Theme().Font).FontSize(13).LineHeight(1.55).TextColor(widgets.Body).FillWidth().PaddingX(widgets.SettingInset).MarginY(10)
}

func (d *Editor) updateAction(c *ui.Context) {
	u := &d.Updates
	switch {
	case u.installed:
		widgets.Button(c, "立即重启", true, d.Host.RestartUpdated).Disabled(d.Saving)
	case u.Installing:
		widgets.Button(c, "取消更新", false, func() {
			if u.cancel != nil {
				u.cancel()
			}
		})
	case u.checking:
		widgets.Button(c, "正在检查", false, func() {}).Disabled(true)
	case u.offer != nil:
		widgets.Button(c, "立即更新", true, d.installUpdate).Disabled(d.Saving)
	default:
		widgets.Button(c, "检查更新", true, func() { d.checkUpdate(true) })
	}
}

func (d *Editor) updateDetails(c *ui.Context) {
	u := &d.Updates
	switch {
	case u.installed:
		aboutText(c, "已安装 "+u.offer.Version+"，下次启动生效。")
	case u.Installing:
		if u.waiting {
			aboutText(c, "正在等待本机用量索引完成…")
		} else if u.total <= 0 {
			aboutText(c, "正在创建本机快照并准备更新…")
		} else {
			progress := min(1, float64(u.received)/float64(u.total))
			label := fmt.Sprintf("正在下载   %.0f%%     %s  /  %s", 100*progress, backupSize(u.received), backupSize(u.total))
			if progress == 1 {
				label = "正在校验并安装更新…"
			}
			aboutText(c, label)
			ui.Progress(c, progress).FillWidth().Height(5)
		}
	case u.checking:
		aboutText(c, "正在查找可用版本…")
	case u.offer != nil:
		// Choosing a menu action can clear the offer during this frame.
		offer := u.offer
		widgets.SettingRow(c).Gap(8).Children(func() {
			widgets.Flex(widgets.Heading(c, "新版本 "+offer.Version))
			widgets.MoreMenu(c, "更新选项", func(m *ui.Menu) {
				if m.Item("重新检查更新").Chosen() {
					d.checkUpdate(true)
				}
				if !u.Options.Manual && m.Item("24 小时后提醒").Chosen() {
					d.remindLater()
				}
				if m.Item("跳过此版本").Chosen() {
					d.skipUpdate()
				}
			})
		})
		if offer.Notes != "" {
			notes := offer.Notes
			summary, _, _ := strings.Cut(notes, "\n")
			settingLink(c, "更新日志", strings.TrimPrefix(strings.TrimSpace(summary), "- "), func() { d.showNotes("更新日志", notes) })
		}
		aboutText(c, "安装前会创建本机快照，重启后使用新版本。")
	case u.status != "" && u.issue == "":
		aboutText(c, u.status)
	}
	if u.issue != "" {
		aboutText(c, u.issue)
	}
	if !u.installed && !u.Installing && !u.checking {
		last := "尚未检查"
		if u.Options.LastCheck > 0 {
			last = time.Unix(u.Options.LastCheck, 0).Local().Format("2006-01-02 15:04")
		}
		settingStatus(c, "上次检查", last)
	}
}

func (d *Editor) showNotes(title, notes string) {
	d.Host.PromptSheet(&core.Sheet{Title: title, Body: func(c *ui.Context) {
		for _, line := range strings.Split(strings.TrimSpace(notes), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if name, ok := strings.CutPrefix(line, "## "); ok {
				widgets.Heading(c, name).MarginBottom(12)
			} else {
				widgets.Paragraph(c, strings.TrimPrefix(line, "- "))
			}
		}
	}})
}

func (d *Editor) showLicenses() {
	dir := ""
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	d.Host.PromptSheet(&core.Sheet{Title: "开源许可", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "Magpie 和 MyGo 使用 MIT 许可。Inter 和 DM Mono 使用 SIL 开放字体许可。")
		widgets.Paragraph(c, "分发包中包含各组件的许可文件和第三方声明。")
		widgets.Button(c, "打开程序目录", false, func() {
			if dir == "" || mygo.Shell.OpenPath(dir) != nil {
				d.Tell("无法打开程序目录")
			}
		})
	}})
}
