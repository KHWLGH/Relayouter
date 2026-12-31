package preferences

import (
	"context"
	"errors"
	"os/exec"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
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

func setAccountDiscovery(was, next bool) error {
	err := settings.Edit(func(s *settings.Settings) error {
		if settings.AccountDiscoveryOffIn(&settings.Settings{}) || !s.NoAccountDiscovery != was {
			return core.ErrChanged
		}
		s.NoAccountDiscovery = !next
		return nil
	})
	if err == nil {
		provider.ForgetAccounts()
	}
	return err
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
	// Match the active gateway. A backup bucket alone does not enable remote request archives.
	if gateway.ArchiveBucket != nil {
		if bucket, ok := davsync.SyncBucket(); ok {
			return archiveSettings{remote: true, enabled: s.RequestArchive, location: bucket.Where(), capacity: gateway.BucketArchiveCap()}, nil
		}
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
