package preferences

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fonts"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// MyGo enumerates the families its renderer can use. Build the menu once
// on the settings reader, keeping font discovery off the startup path.
var fontOptions = sync.OnceValue(func() map[string][]widgets.NamedValue {
	uiFonts := []widgets.NamedValue{{Name: "默认字体"}}
	codeFonts := []widgets.NamedValue{{Name: "默认字体"}}
	for _, family := range ui.FontFamilies() {
		if family.Registered || family.Name == "" || fonts.ValidateFamily(family.Name) != nil {
			continue
		}
		item := widgets.NamedValue{Value: family.Name, Name: family.Name}
		uiFonts = append(uiFonts, item)
		if family.Monospaced {
			codeFonts = append(codeFonts, item)
		}
	}
	return map[string][]widgets.NamedValue{"uiFont": uiFonts, "codeFont": codeFonts}
})

func localFields() []Preference {
	return []Preference{
		{Key: "windowZoom", Category: "通用", Title: "界面缩放", local: true, aliases: "窗口大小 放大 缩小 恢复默认窗口 本机偏好 字号 zoom font size"},
		{Key: "startAtLogin", Category: "通用", Title: "登录系统时启动 Relayouter", local: true, aliases: "开机自启 登录启动 启动项 本机偏好 autostart startup boot"},
		{Key: "closeToTray", Category: "托盘", Title: "关闭窗口后驻留托盘", local: true, aliases: "退出 隐藏窗口"},
		{Key: "autoGateway", Category: "网络与共享", Title: "启动时自动运行内置网关", local: true, aliases: "自动运行网关"},
		{Key: "allowCodexRestart", Category: "网络与共享", Title: "允许内置网关重启 Codex 后台服务", local: true, aliases: "重启 Codex"},
		{Key: "refreshEvery", Category: "用量与通知", Title: "自动检查本机用量", local: true, aliases: "刷新间隔 同步账本"},
	}
}

func (f Preference) SearchTerms() string { return f.aliases }

func SettingsFields(s settings.Settings) []Preference {
	fields := append(localFields(),
		Preference{Key: "openInTray", Category: "托盘", Title: "启动时仅显示托盘图标", Inline: s.OpenInTray},
		Preference{Key: "quotaReads", Category: "用量与通知", Title: "额度读取", Inline: s.QuotaReads},
		Preference{Key: "claudeReads", Category: "用量与通知", Title: "Claude 额度读取", Inline: s.ClaudeReads},
		Preference{Key: "quotaEvery", Category: "用量与通知", Title: "后台查询间隔（分钟）", Inline: s.QuotaEvery},
		Preference{Key: "accountDiscovery", Category: "隐私与安全", Title: "发现订阅账号", Inline: !settings.AccountDiscoveryOffIn(&s),
			aliases: "订阅账户发现 订阅账号发现 登录状态 备份登录状态 noAccountDiscovery MAGPIE_NO_ACCOUNTS"},
	)
	var original []Preference
	for _, key := range settingsapi.Keys {
		switch key {
		case "trayUsage", "trayUsages", "trayWindows", "hideRequestText", "keepAwakeDisplay",
			"codexWarmAt", "claudeWarmAt", "gatewayKeepDays", "gatewayKeepMB", "noWhatsNew":
			continue
		}
		raw, ok := settingsapi.Value(s, key)
		if !ok {
			continue
		}
		meta := SettingLabels[key]
		f := Preference{Key: key, Category: meta.Category, Title: widgets.Fallback(meta.Title, key)}
		switch key {
		case "theme":
			f.aliases = "深色模式 暗色模式 夜间模式 浅色模式 黑暗模式 外观 皮肤 dark light darkmode"
		case "reduceMotion":
			f.aliases = "动画 动效 animation"
		case "searcherThen":
			f.aliases = "备用模型 搜索引擎 联网搜索 备选 搜索顺序"
		case "contrast":
			f.aliases = "高对比度 标准对比度 无障碍 看不清"
		case "whatsNew":
			raw = s.WhatsNewWhen()
			f.aliases = "隐藏版本说明 noWhatsNew"
		case settings.ClockCodexWarm, settings.ClockClaudeWarm:
			f.aliases = "多次预热时间 定时预热"
			f.Value = warmupLabel(raw.([]string))
			fields = append(fields, f)
			continue
		case "maskingOff":
			raw = masking.Wanted(s)
			f.aliases = "关闭全部脱敏 脱敏开关"
		case "redactImagesOff":
			raw = !s.RedactImagesOff
		case "redactKinds":
			f.aliases = "脱敏类别"
			f.Value = categoryCount(s.RedactKinds)
			fields = append(fields, f)
			continue
		case "showRequestText":
			f.pair = [2]bool{s.ShowRequestText, s.HideRequestText}
			mode := gateway.InGatewayMode.Load()
			raw = !s.HideRequestText && (s.ShowRequestText || mode == nil || !(*mode)())
		case "keepAwake":
			f.aliases = "阻止休眠 屏幕常亮 防止睡眠 待机 sleep keepAwakeDisplay"
			f.pair = [2]bool{s.KeepAwake, s.KeepAwakeDisplay}
			raw = "off"
			if s.KeepAwake && s.KeepAwakeDisplay {
				raw = "screen"
			} else if s.KeepAwake {
				raw = "awake"
			}
			f.options = []widgets.NamedValue{{Value: "off", Name: "关闭"}, {Value: "awake", Name: "阻止休眠"}, {Value: "screen", Name: "屏幕常亮"}}
		case "sessionTerminal":
			f.options = sessionTerminals(s.SessionTerminal)
		}
		switch raw.(type) {
		case bool, *fonts.Face:
			f.Inline = raw
		default:
			if _, limit := alertLimits[key]; limit || len(settingsapi.Choices[key]) > 0 || len(f.options) > 0 {
				f.Inline = raw
			} else {
				f.Value = preferenceValue(key, raw)
			}
		}
		if f.Category == "Magpie" || f.Category == "" {
			f.Category = "Magpie"
			original = append(original, f)
			continue
		}
		fields = append(fields, f)
	}
	return append(fields, original...)
}

func (d *Editor) SettingsSearch(c *ui.Context) {
	width := min(float32(300), d.ContentWidth*.43)
	field := widgets.Tip(c, widgets.SearchField(c, "设置查找", &d.settingsFilter, "查找设置").Label("查找设置").Width(width), "查找设置   Ctrl F")
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		field.Focus()
	}
	if d.settingsFilter != "" {
		widgets.Quick(c, "close", "清除设置搜索", d.ClearSettingsSearch)
	}
}

// A successful display edit changes one control. Keep the loaded session
// and permission lists and the scroll position of the editor.
func (d *Editor) UpdateDisplayField(s *settings.Settings, key string) {
	for i := range d.Settings.Data.Fields {
		field := &d.Settings.Data.Fields[i]
		if field.Key != key {
			continue
		}
		field.Inline, _ = settingsapi.Value(*s, key)
		return
	}
}

func (d *Editor) SelectedTheme() string {
	if d.LegacyNight && d.ThemeMode == "system" {
		return "dark"
	}
	return widgets.Fallback(d.ThemeMode, "system")
}

func (d *Editor) fontRow(c *ui.Context, field Preference, face *fonts.Face) {
	current := ""
	if face != nil {
		current = face.Family
	}
	widgets.SettingRow(c).Gap(8).Children(func() {
		widgets.Label(c, field.Title, 14, widgets.Ink)
		preview := "Aa 用量 123"
		family := c.Theme().Font
		if field.Key == "codeFont" {
			preview, family = "0O 1l {} =>", widgets.Tokens.Font.Mo
		}
		widgets.Flex(widgets.Label(c, preview, 12, widgets.Body)).Font(family)
		widgets.SelectValue(c, field.Title, current, fontOptions()[field.Key], func(value string) {
			d.chooseSetting(field, value)
		}).Label("选择" + field.Title).Width(widgets.SettingControlWidth).Disabled(d.Saving || d.Settings.Busy)
	})
	widgets.Rule(c)
}

func settingValue(f Preference, value string) json.RawMessage {
	var data []byte
	switch f.Inline.(type) {
	case *fonts.Face:
		if value == "" {
			return json.RawMessage("null")
		}
		data, _ = json.Marshal(fonts.Face{Family: value, Name: "Regular", Weight: 400, Style: "normal", Stretch: 100})
	case string:
		data, _ = json.Marshal(value)
	default:
		data = []byte(value)
	}
	return data
}

func (d *Editor) chooseSetting(f Preference, value string) {
	apply := func() error { return saveSetting(f.Key, f.Inline, settingValue(f, value)) }
	message := "已更新" + f.Title
	switch f.Key {
	case "accountDiscovery":
		d.Host.ChangeAfter(message, func() error {
			return setAccountDiscovery(f.Inline.(bool), value == "true")
		}, d.Host.AccountDiscoveryChanged)
	case "redactPersonal":
		d.Host.ChangeAfter(message, apply, func() {
			if value == "true" {
				d.Host.SetAccountVisibility(false)
			}
		})
	case "redactImagesOff":
		d.Host.ChangeAfter(message, func() error {
			return saveSetting(f.Key, !f.Inline.(bool), json.RawMessage(fmt.Sprint(value != "true")))
		}, nil)
	case "showRequestText", "keepAwake":
		run := d.Running
		d.Host.ChangeAfter(message, func() error {
			if err := savePairedSetting(f, value); err != nil {
				return err
			}
			if f.Key == "showRequestText" && value == "false" && run != nil && run.Server != nil {
				// The server drops both in-memory rings on the first read
				// after this privacy setting is switched off.
				run.Server.PromptText(0, "", false)
			}
			return nil
		}, func() {
			if f.Key == "showRequestText" {
				d.Host.ClearContext()
			}
		})
	case "theme", "contrast", "reduceMotion", "uiFont", "codeFont", "currency", "totalCurrency", "chineseUnits",
		"openInTray", "tray", "trayNoNumber", "trayNoCost", "trayPace", "trayUsageEvery", "trayCurrency",
		"quotaReads", "claudeReads", "quotaEvery", "usageAlert", "resetReminder", "balanceAlert", "turnDoneAlert", "maskAlert", "checkinAlertOff":
		d.Host.ChangeDisplay(f.Key, message, apply)
	case "dayStart":
		d.Host.ChangeAfter(message, apply, d.Host.InvalidateUsage)
	default:
		d.Host.ChangeAfter(message, apply, nil)
	}
}

func (d *Editor) SaveTray(key string, old, value any) {
	d.Host.ChangeDisplay(key, "已更新托盘额度", func() error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return saveSetting(key, old, data)
	})
}

func settingOptions(key string) []widgets.NamedValue {
	switch key {
	case "quotaReads":
		return []widgets.NamedValue{{Name: "按需读取"}, {Value: "asked", Name: "仅手动"}}
	case "claudeReads":
		return []widgets.NamedValue{{Name: "跟随全局"}, {Value: "asked", Name: "仅手动"}}
	case "quotaEvery":
		var options []widgets.NamedValue
		for _, n := range settings.QuotaEveries {
			label := fmt.Sprint(n)
			if n == 0 {
				label = "关闭"
			}
			options = append(options, widgets.NamedValue{Value: fmt.Sprint(n), Name: label})
		}
		return options
	}
	choices := settingsapi.Choices[key]
	options := make([]widgets.NamedValue, 0, len(choices)+1)
	if key == "trayCurrency" {
		options = append(options, widgets.NamedValue{Name: "跟随总费用"})
	}
	for _, value := range choices {
		label := widgets.Fallback(value, "默认")
		switch key {
		case "theme":
			label = map[string]string{"light": "浅色", "dark": "深色", "system": "跟随系统"}[value]
		case "lang":
			label = map[string]string{"system": "跟随系统", "en": "English", "zh": "简体中文", "zh-TW": "繁體中文", "ja": "日本語", "de": "Deutsch", "ko": "한국어"}[value]
		case "tray":
			label = map[string]string{"panel": "快速面板", "window": "主窗口"}[value]
		case "whatsNew":
			label = map[string]string{settings.WhatsNewOff: "关闭", settings.WhatsNewBefore: "更新前", settings.WhatsNewAfter: "更新后"}[value]
		case "currency", "totalCurrency", "trayCurrency":
			label = map[string]string{"usd": "美元", "cny": "人民币", settings.CurrencyByProvider: "跟随供应商"}[value]
		case "dayStart":
			label = fmt.Sprintf("%02s:00", value)
		case "contrast":
			label = map[string]string{"": "跟随系统", settings.ContrastMore: "高对比度", settings.ContrastNormal: "标准"}[value]
		case "codexWarmup", "claudeWarmup":
			label = map[string]string{"off": "关闭", "week": "每周", "all": "全部"}[value]
		}
		options = append(options, widgets.NamedValue{Value: value, Name: widgets.Fallback(label, value)})
	}
	return options
}
