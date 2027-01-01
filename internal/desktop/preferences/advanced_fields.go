package preferences

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Summaries are also visible to settings search. Keep addresses, credentials
// and the contents of the redaction lists out of this snapshot.
func prepareAdvancedField(f *Preference, s *settings.Settings, raw any) {
	switch f.Key {
	case "name":
		f.aliases = "Magpie 实例名称 网页标签 MAGPIE_NAME"
		f.Value = widgets.Fallback(s.Name, "跟随环境变量")
	case "timeZone":
		f.aliases = "用量 时区 UTC IANA 上海 北京时间"
		f.Value = widgets.Fallback(s.TimeZone, "跟随系统")
	case settings.ClockCheckin:
		f.aliases = "每日自动签到 时间 本机"
		f.Value = widgets.Fallback(s.CheckinAt, "每天开始时")
		if s.CheckinAt != "" {
			f.Value += "（" + widgets.Fallback(s.ClockZones[f.Key], "本机时间") + "）"
		}
	case "proxy", "pluginProxy", "syncProxy":
		f.aliases = "代理组 网络连接 HTTP HTTPS SOCKS5 SSH 直连 用户名 密码"
		if f.Key == "pluginProxy" {
			f.aliases += " 插件下载"
		}
		f.Value = proxySummary(f.Key, raw.(string), s.Proxies)
	case "claudeWaysOut":
		f.aliases = "Claude 允许的出口地区 IP 地址 网段 白名单 CIDR"
		f.Value = "跟随 Anthropic"
		if len(s.ClaudeWaysOut) != 0 {
			f.Value = fmt.Sprintf("允许 %d 项", len(s.ClaudeWaysOut))
		}
	case "retryCodes":
		f.aliases = "HTTP 错误码 重试规则 限流 429 5xx"
		f.Value = widgets.Fallback(s.RetryCodes, "由 Magpie 判断")
	case "passCodes":
		f.aliases = "HTTP 错误码 直返 跳过重试"
		f.Value = widgets.Fallback(s.PassCodes, "无额外规则")
	case "redactWords", "fallback", "searcherThen":
		f.Value = fmt.Sprintf("%d 项", len(raw.([]string)))
	default:
		f.blocked = "暂不支持"
	}
}

func (d *Editor) editAdvanced(f Preference) {
	d.Host.Prepare(f.Title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		var form *core.Sheet
		switch f.Key {
		case "name":
			form = instanceNameSheet(s.Name)
		case "timeZone":
			form = timeZoneSheet(s.TimeZone, s.DayStart)
			form.Success = func(string) {
				d.Host.InvalidateUsage()
				d.Tell("已保存" + f.Title)
			}
		case settings.ClockCheckin:
			form = checkinSheet(s.CheckinAt, s.ClockZones[f.Key], len(s.CheckinAtOf))
		case "proxy", "pluginProxy", "syncProxy":
			form = proxySheet(f.Key, &s)
		case "claudeWaysOut":
			form = waysOutSheet(s.ClaudeWaysOut, s.ClaudeRegionHold)
		case "retryCodes", "passCodes":
			form = statusCodesSheet(f.Key, s.RetryCodes, s.PassCodes)
		default:
			return nil, core.ErrChanged
		}
		form.Title = f.Title
		form.Saved = widgets.Fallback(form.Saved, "已保存"+f.Title)
		return form, ctx.Err()
	})
}

// Use the same validation when submitting directly (including via keyboard).
// Check all fields used by the preview and edit under Magpie's file lock.
func advancedSave(validate func() string, edit func(*settings.Settings) error) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if issue := validate(); issue != "" {
			return "", errors.New(issue)
		}
		return "", settings.Edit(edit)
	}
}

func instanceNameSheet(old string) *core.Sheet {
	text, fallback := old, settings.EnvName()
	count := func() int { return utf8.RuneCountInString(strings.Join(strings.Fields(text), " ")) }
	validate := func() string {
		if count() > settings.NameMost {
			return fmt.Sprintf("名称最多可填写 %d 个字符", settings.NameMost)
		}
		return ""
	}
	return &core.Sheet{Validate: validate, Dirty: func() bool { return old != text }, Body: func(c *ui.Context) {
		modelHint(c, "名称用于区分 Magpie 网页的浏览器标签。留空时使用环境变量 MAGPIE_NAME，不影响桌面窗口标题。")
		widgets.Input(c, "Magpie 实例名称", "例如 工作室", &text)
		widgets.Row(c, 46).Children(func() {
			widgets.Label(c, fmt.Sprintf("%d / %d", count(), settings.NameMost), 13, widgets.Body)
			ui.Spacer(c)
			widgets.Button(c, "恢复默认", false, func() { text = "" }).Disabled(text == "")
		})
		if preview := widgets.Fallback(settings.CleanName(text), fallback); preview != "" {
			modelHint(c, "网页标签将显示实例名称「"+preview+"」。")
		} else {
			modelHint(c, "网页标签将使用默认名称 magpie。")
		}
	}, Apply: advancedSave(validate, func(s *settings.Settings) error {
		if s.Name != old {
			return core.ErrChanged
		}
		s.Name = settings.CleanName(text)
		return nil
	})}
}

func timeZoneSheet(old string, start int) *core.Sheet {
	z := widgets.NewZoneField(old)
	value, validate := z.Value, z.Problem
	catalog := z.Locations()
	return &core.Sheet{Validate: validate, Dirty: func() bool { return value() != old }, Body: func(c *ui.Context) {
		modelHint(c, "时区会影响用量统计和网关密钥限额的日期边界。定时签到和预热沿用各自的时间。")
		z.Field(c, "统计时区")
		ui.Box(c).Height(14)
		if loc := catalog[value()]; loc != nil && validate() == "" {
			now := time.Now().In(loc)
			modelHint(c, widgets.Fallback(value(), "系统时区")+"（UTC"+now.Format("-07:00")+"）")
			modelHint(c, i18n.F("当前 %s，每天 %02d:00 开始统计。", now.Format("01-02 15:04"), start))
		} else {
			modelHint(c, "保存时将核对时区名称。")
		}
	}, Apply: advancedSave(validate, func(s *settings.Settings) error {
		if s.TimeZone != old || s.DayStart != start {
			return core.ErrChanged
		}
		s.TimeZone = value()
		return z.Check()
	})}
}

func checkinSheet(old, zone string, overrides int) *core.Sheet {
	z := widgets.NewZoneField(zone)
	enabled, text := old != "", widgets.Fallback(old, "09:00")
	value := func() string {
		if !enabled {
			return ""
		}
		h, m, ok := settings.Clock(strings.TrimSpace(text))
		if !ok {
			return ""
		}
		return fmt.Sprintf("%02d:%02d", h, m)
	}
	validate := func() string {
		if enabled && value() == "" {
			return "请填写 24 小时制时间，例如 09:00"
		}
		if enabled {
			return z.Problem()
		}
		return ""
	}
	return &core.Sheet{Validate: validate, Dirty: func() bool { return enabled != (old != "") || enabled && (text != old || z.Value() != zone) }, Body: func(c *ui.Context) {
		modelHint(c, "控制已开启自动签到的供应商每天首次尝试签到的时间。默认在新的一天开始时尝试，失败后的重试不受影响。")
		widgets.Checked(c, "指定每日签到时间", &enabled)
		if enabled {
			widgets.Input(c, "签到时间（24 小时制）", "09:00", &text)
			widgets.ChoiceBar(c, "常用时间", text, widgets.Values([]string{"08:00", "12:00", "18:00"}), false, func(v string) { text = v })
			z.Field(c, "签到时区")
			if at := value(); at != "" {
				modelHint(c, "每天 "+at+" 签到（"+widgets.Fallback(z.Value(), "本机时间")+"）")
			}
		}
		if overrides > 0 {
			modelHint(c, fmt.Sprintf("已有 %d 个供应商单独设置了签到时间，仍按各自的时间执行。", overrides))
		}
	}, Apply: advancedSave(validate, func(s *settings.Settings) error {
		if s.CheckinAt != old || s.ClockZones[settings.ClockCheckin] != zone {
			return core.ErrChanged
		}
		nextZone := ""
		if enabled {
			if err := z.Check(); err != nil {
				return err
			}
			nextZone = z.Value()
		}
		s.CheckinAt = value()
		s.SetClockZone(settings.ClockCheckin, nextZone)
		return nil
	})}
}
