package preferences

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func sessionTerminals(selected string) []widgets.NamedValue {
	options := []widgets.NamedValue{{Name: "自动选择"}, {Value: "system", Name: "系统默认"}}
	for _, app := range []widgets.NamedValue{
		{Value: "wt", Name: "Windows Terminal"},
		{Value: "pwsh", Name: "PowerShell 7"},
		{Value: "powershell", Name: "Windows PowerShell"},
	} {
		if _, err := exec.LookPath(app.Value + ".exe"); err == nil {
			options = append(options, app)
		} else if selected == app.Value {
			app.Name += "（未找到）"
			options = append(options, app)
		}
	}
	return options
}

func savePairedSetting(f Preference, value string) error {
	return settings.Edit(func(s *settings.Settings) error {
		switch f.Key {
		case "showRequestText":
			if f.pair != [2]bool{s.ShowRequestText, s.HideRequestText} {
				return core.ErrChanged
			}
			if value != "true" && value != "false" {
				return errors.New("请选择是否显示请求正文")
			}
			s.ShowRequestText, s.HideRequestText = value == "true", value == "false"
		case "keepAwake":
			if f.pair != [2]bool{s.KeepAwake, s.KeepAwakeDisplay} {
				return core.ErrChanged
			}
			if value != "off" && value != "awake" && value != "screen" {
				return errors.New("请选择休眠模式")
			}
			s.KeepAwake, s.KeepAwakeDisplay = value != "off", value == "screen"
		default:
			return errors.New("无效设置")
		}
		return nil
	})
}

// The dedicated editors participate in the same search as plain settings.
func (d *Editor) specialSettings(c *ui.Context, v *Configuration, group string) bool {
	shown := false
	show := func(category, name, extra string) bool {
		if d.settingsFilter == "" && category != group {
			return false
		}
		if !widgets.Matches(d.settingsFilter, category, name, extra) {
			return false
		}
		shown = true
		return true
	}
	const privacy, network = "隐私与安全", "网络与共享"
	if show(privacy, "自定义规则", "脱敏 隐私") {
		widgets.LinkRow(c, "自定义规则", fmt.Sprintf("%d 条", v.ruleCount), d.EditRules)
	}
	if show(privacy, "测试脱敏", "在本机预览") {
		widgets.LinkRow(c, "测试脱敏", "在本机预览", func() { d.Host.Visit("Advanced", "脱敏") })
	}
	if show(privacy, "会话读取权限", "Agent") {
		widgets.LinkRow(c, "会话读取权限", "按 Agent 设置", func() { d.Host.Visit("Advanced", "会话权限") })
	}
	if show(privacy, "请求归档", "archive 请求响应") {
		widgets.LinkRow(c, "请求归档", "保存位置与容量", d.archiveSettings)
	}
	if show(network, "监听地址", "端口") {
		widgets.LinkRow(c, "监听地址", v.address, func() { d.Host.Visit("Gateway", "") })
	}
	if show(network, "局域网共享", "LAN") {
		widgets.LinkRow(c, "局域网共享", widgets.EnabledText(v.lan), func() { d.Host.EditGatewayLAN() })
	}
	if show(network, "来源地址限制", "IP 白名单") {
		widgets.LinkRow(c, "来源地址限制", widgets.Fallback(strings.Join(v.allowed, "、"), "无限制"), func() { d.editAllowed(v.allowed) })
	}
	if show(network, "网关密钥", "管理接入授权 API key") {
		widgets.LinkRow(c, "网关密钥", "管理接入授权", func() { d.Host.Visit("Gateway", "网关密钥") })
	}
	if d.settingsFilter != "" {
		for _, item := range []struct{ name, terms, sub string }{
			{"界面缩放", "窗口大小 放大 缩小 恢复默认窗口", "本机偏好"},
			{"登录系统时启动 Relayouter", "开机自启 登录启动 启动项", "本机偏好"},
			{"关闭窗口后驻留托盘", "退出 隐藏窗口", "本机偏好"},
			{"自动运行内置网关", "启动时 本机网关", "本机偏好"},
			{"自动检查本机用量", "刷新间隔 同步账本", "本机偏好"},
			{"备份与恢复", "导入 导出 加密备份", "备份"},
			{"运行诊断", "检查网关 索引", "诊断"},
		} {
			if show(item.sub, item.name, item.terms) {
				widgets.LinkRow(c, item.name, item.sub, func() { d.Host.Visit("Advanced", item.sub) })
			}
		}
	}
	return shown
}

type archiveSettings struct {
	remote, enabled bool
	location        string
	capacity        int64
}

func readArchiveSettings() (archiveSettings, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return archiveSettings{}, err
	}
	if bucket, ok := davsync.SyncBucket(); ok {
		return archiveSettings{remote: true, enabled: s.RequestArchive, location: bucket.Where(), capacity: gateway.BucketArchiveCap()}, nil
	}
	return archiveSettings{enabled: s.RequestArchiveLocal, location: gateway.LocalArchive().Dir, capacity: gateway.LocalArchiveCap()}, nil
}

func (a archiveSettings) save(on bool) error {
	now, err := readArchiveSettings()
	if err != nil {
		return err
	}
	if a != now {
		return core.ErrChanged
	}
	return settings.Edit(func(s *settings.Settings) error {
		flag := &s.RequestArchiveLocal
		if a.remote {
			flag = &s.RequestArchive
		}
		if *flag != a.enabled {
			return core.ErrChanged
		}
		*flag = on
		return nil
	})
}

func (d *Editor) archiveSettings() {
	d.Host.Prepare("请求归档", func(context.Context) (*core.Sheet, error) {
		config, err := readArchiveSettings()
		if err != nil {
			return nil, err
		}
		enabled := config.enabled
		place := "本机目录"
		if config.remote {
			place = "同步存储桶"
		}
		issue, _ := gateway.ArchiveError()
		return &core.Sheet{Title: "请求归档", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "开启后，网关会将后续调用的请求、响应和 HTTP 头写入归档。正文显示和归档分别控制。")
			widgets.KeyValue(c, "保存位置", place)
			widgets.Paragraph(c, config.location)
			widgets.KeyValue(c, "容量上限", widgets.ByteLabel(config.capacity))
			widgets.Checked(c, "保存请求归档", &enabled)
			if config.enabled && issue != "" {
				widgets.Paragraph(c, issue)
			}
		}, Apply: func(context.Context) (string, error) {
			return "", config.save(enabled)
		}}, nil
	})
}
