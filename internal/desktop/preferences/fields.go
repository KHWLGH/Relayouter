package preferences

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/fonts"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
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

var resourceSyncField = Preference{
	Key: "resourceSync", Category: "通用", Title: "资源库后台同步", local: true,
	aliases: "WSL 补同步 Git 工作树 记忆摘要 自动发布 worktree",
}

func localFields() []Preference {
	return []Preference{
		{Key: "windowZoom", Category: "通用", Title: "界面缩放", local: true, aliases: "窗口大小 放大 缩小 恢复默认窗口 本机偏好 字号 zoom font size"},
		{Key: "startAtLogin", Category: "通用", Title: "登录系统时启动 Relayouter", local: true, aliases: "开机自启 登录启动 启动项 本机偏好 autostart startup boot"},
		{Key: "closeToTray", Category: "托盘", Title: "关闭窗口后驻留托盘", local: true, aliases: "退出 隐藏窗口"},
		{Key: "autoGateway", Category: "网络与共享", Title: "启动时自动运行内置网关", local: true, aliases: "自动运行网关"},
		{Key: "autoPrices", Category: "隐私与安全", Title: "自动更新模型价格", local: true, aliases: "models.dev 外部网络访问"},
		{Key: "autoFX", Category: "隐私与安全", Title: "按需更新美元汇率", local: true, aliases: "open.er-api.com 人民币 汇率 外部网络访问"},
		{Key: "egress", Category: "隐私与安全", Title: "后台检测 Claude 出口地区", local: true, aliases: "Anthropic 代理 IP 外部网络访问"},
		{Key: "allowCodexRestart", Category: "网络与共享", Title: "允许内置网关重启 Codex 后台服务", local: true, aliases: "重启 Codex"},
		{Key: "refreshEvery", Category: "用量与通知", Title: "自动检查本机用量", local: true, aliases: "刷新间隔 同步账本"},
	}
}

func (f Preference) SearchTerms() string {
	if i18n.Lang() == "zh" {
		return f.aliases
	}
	return f.aliases + " " + i18n.T(f.Title) + " " + i18n.T(f.Category)
}

// SettingsFields builds a catalog or preview from one supplied snapshot.
// The live editor passes its independent display choices to settingsFields.
func SettingsFields(s settings.Settings) []Preference {
	return settingsFields(s, clientprefs.FromSettings(&s))
}

func settingsFields(s settings.Settings, display *clientprefs.Display) []Preference {
	fields := append(localFields(), displayFields(display)...)
	fields = append(fields,
		Preference{Key: "quotaReads", Category: "用量与通知", Title: "额度读取", Inline: s.QuotaReads},
		Preference{Key: "claudeReads", Category: "用量与通知", Title: "Claude 额度读取", Inline: s.ClaudeReads},
		Preference{Key: "quotaEvery", Category: "用量与通知", Title: "后台查询间隔", Inline: s.QuotaEvery, aliases: "额度 后台查询间隔（分钟）"},
		Preference{Key: "agentTelemetryOff", Category: "隐私与安全", Title: "统一停用 Agent 厂商遥测", Inline: s.AgentTelemetryOff, aliases: "隐私 telemetry 数据收集"},
		Preference{Key: "accountDiscovery", Category: "隐私与安全", Title: "发现订阅账号", Inline: !settings.AccountDiscoveryOffIn(&s),
			aliases: "订阅账户发现 订阅账号发现 登录状态 备份登录状态 noAccountDiscovery MAGPIE_NO_ACCOUNTS"},
	)
	// Only expose settings with a Relayouter control. Other clients can add
	// keys to settingsapi.Keys independently of this desktop.
	for _, key := range settingsapi.Keys {
		if _, local := displayKeys[key]; local {
			continue
		}
		meta, supported := SettingLabels[key]
		if !supported {
			continue
		}
		raw, ok := settingsapi.Value(s, key)
		if !ok {
			continue
		}
		f := Preference{Key: key, Category: meta.Category, Title: meta.Title}
		if f.Category == "模型与路由" {
			f.aliases = modelAliases[key]
			if prepareModelField(&f, &s, raw) {
				fields = append(fields, f)
				continue
			}
		}
		switch key {
		case "searcherThen":
			f.aliases = "备用模型 搜索引擎 联网搜索 备选 搜索顺序"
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
				prepareAdvancedField(&f, &s, raw)
			}
		}
		fields = append(fields, f)
	}
	// Keep the appearance controls together above the background task description.
	return append(fields, resourceSyncField)
}

// Read dependencies from the full snapshot, including when a search
// shows only the dependent row.
func (d *Editor) settingString(key string) string {
	if d.Settings.Data != nil {
		for _, field := range d.Settings.Data.Fields {
			if field.Key == key {
				value, _ := field.Inline.(string)
				return value
			}
		}
	}
	return ""
}

func (d *Editor) SettingsSearch(c *ui.Context) {
	width := min(float32(300), d.ContentWidth*.43)
	field := widgets.Tip(c, widgets.SearchField(c, "设置查找", &d.settingsFilter, "查找设置").Label(i18n.T("查找设置")).Width(width), "查找设置   Ctrl F")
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
	if _, local := displayKeys[key]; local {
		return // SetDisplay already refreshed every local control.
	}
	for i := range d.Settings.Data.Fields {
		field := &d.Settings.Data.Fields[i]
		if field.Key != key {
			continue
		}
		field.Inline, _ = settingsapi.Value(*s, key)
		return
	}
}

func (d *Editor) fontRow(c *ui.Context, field Preference, face *fonts.Face, width float32) {
	current := ""
	if face != nil {
		current = face.Family
	}
	widgets.SettingRow(c).Gap(8).Children(func() {
		title := i18n.T(field.Title)
		preview := i18n.T("Aa 用量 123")
		family := c.Theme().Font
		if field.Key == "codeFont" {
			preview, family = "0O 1l {} =>", widgets.Tokens.Font.Mo
		}
		tw, _ := c.MeasureText(0, ui.Span{Text: title, Font: c.Theme().Font, Size: 14})
		pw, _ := c.MeasureText(0, ui.Span{Text: preview, Font: family, Size: 12})
		pickerWidth := settingPickerWidth(width, tw)
		if width-2*widgets.SettingInset-pickerWidth >= tw+pw+18 {
			widgets.Label(c, field.Title, 14, widgets.Ink)
			widgets.Flex(widgets.RawLabel(c, preview, 12, widgets.Body)).Font(family)
		} else {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, field.Title, 14, widgets.Ink)), field.Title)
		}
		label := "选择界面字体"
		if field.Key == "codeFont" {
			label = "选择等宽字体"
		}
		widgets.SelectValue(c, field.Title, current, fontOptions()[field.Key], func(value string) {
			d.chooseSetting(field, value)
		}).Label(i18n.T(label)).Width(pickerWidth).Disabled(d.Saving || d.Settings.Busy)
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
	case string, settings.Warmup:
		data, _ = json.Marshal(value)
	default:
		data = []byte(value)
	}
	return data
}

func (d *Editor) chooseSetting(f Preference, value string) {
	apply := func() error { return saveSetting(f.Key, f.Inline, settingValue(f, value)) }
	message := "已更新" + f.Title
	if _, local := displayKeys[f.Key]; local {
		d.Host.ChangeDisplay(f.Key, message, apply)
		return
	}
	switch f.Key {
	case "agentTelemetryOff":
		d.Host.ChangeAfter(message, func() error {
			current, err := settings.LoadChecked()
			if err != nil {
				return err
			}
			if current.AgentTelemetryOff != f.Inline {
				return core.ErrChanged
			}
			return agent.SetTelemetryAll(value == "true")
		}, nil)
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
	case "currency", "totalCurrency", "chineseUnits",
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
	// Use the canonical values returned by settings.Load. The CLI accepts
	// aliases such as "off" and "model", but stores the defaults as "".
	switch key {
	case "lang":
		// Language names remain in their own writing system, even if a
		// user has accidentally chosen a language they cannot read.
		return []widgets.NamedValue{
			{Value: "system", Name: "跟随系统"},
			{Value: "zh", Name: "简体中文"},
			{Value: "zh-TW", Name: "繁體中文"},
			{Value: "en", Name: "English"},
			{Value: "ja", Name: "日本語"},
			{Value: "de", Name: "Deutsch"},
			{Value: "ko", Name: "한국어"},
		}
	case "codexWarmup", "claudeWarmup":
		return []widgets.NamedValue{{Name: "关闭"}, {Value: "week", Name: "每周"}, {Value: "all", Name: "全部"}}
	case "replyModel":
		return []widgets.NamedValue{{Name: "请求名称"}, {Value: settings.ReplyMember, Name: "成员 ID"}, {Value: settings.ReplyVendor, Name: "上游原名"}}
	case "searchFirst":
		return []widgets.NamedValue{{Name: "供应商优先"}, {Value: settings.SearchFirstAPI, Name: "搜索 API 优先"}}
	case "quotaReads":
		return []widgets.NamedValue{{Name: "按需读取"}, {Value: "asked", Name: "仅手动"}}
	case "claudeReads":
		return []widgets.NamedValue{{Name: "跟随全局"}, {Value: "asked", Name: "仅手动"}}
	case "quotaEvery", "trayUsageEvery":
		intervals := settings.QuotaEveries
		if key == "trayUsageEvery" {
			intervals = settings.TrayEvery
		}
		var options []widgets.NamedValue
		for _, n := range intervals {
			label := fmt.Sprintf("%d 分钟", n)
			if n == 0 {
				label = "关闭"
			}
			options = append(options, widgets.NamedValue{Value: fmt.Sprint(n), Name: label})
		}
		return options
	}
	choices := settingsapi.Choices[key]
	if key == "imageResolution" {
		choices = settings.ImageResolutions
	}
	options := make([]widgets.NamedValue, 0, len(choices)+1)
	if key == "trayCurrency" {
		options = append(options, widgets.NamedValue{Name: "跟随总费用"})
	}
	for _, value := range choices {
		label := widgets.Fallback(value, "默认")
		switch key {
		case "theme":
			label = map[string]string{"light": "浅色", "dark": "深色", "system": "跟随系统"}[value]
		case "tray":
			label = map[string]string{"panel": "快速面板", "window": "主窗口"}[value]
		case "currency", "totalCurrency", "trayCurrency":
			label = map[string]string{"usd": "美元", "cny": "人民币", settings.CurrencyByProvider: "跟随供应商"}[value]
		case "dayStart":
			label = fmt.Sprintf("%02s:00", value)
		case "contrast":
			label = map[string]string{"": "跟随系统", settings.ContrastMore: "高对比度", settings.ContrastNormal: "标准"}[value]
		}
		options = append(options, widgets.NamedValue{Value: value, Name: widgets.Fallback(label, value)})
	}
	return options
}
