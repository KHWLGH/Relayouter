package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fonts"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type Configuration struct {
	Fields        []Preference
	displayIssue  string
	localOnly     bool
	reads         sessionPermissions
	plugins       []extension
	pluginIssue   string
	address       string
	nameFormat    string
	allowed       []string
	allowEnv      bool
	ruleCount     int
	allowCount    int
	unmaskedCount int
	actionCount   int
	providerIssue string
	updateProxy   string
}

type extension struct {
	name, id                    string
	icon                        string
	parts                       []pluginrt.Part
	settings, opens             string
	pageTitle, issue            string
	pageTitles                  map[string]string
	searchTitles, moved         []string
	advisory, lastError         string
	flagged                     bool
	enabled, builtin, essential bool
	inUse                       bool
}

type Preference struct {
	Key, Category, Title, Value string
	local                       bool
	aliases                     string
	// Only simple inline choices are kept, never proxy addresses.
	Inline  any
	pair    [2]bool
	options []widgets.NamedValue
	blocked string
}

func ReadSettings(ctx context.Context) (*Configuration, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	v := &Configuration{address: gateway.Addr(), nameFormat: provider.SuffixMode(), ruleCount: len(s.RedactRules),
		allowCount: len(s.RedactAllow), unmaskedCount: len(s.UnmaskedProjects), actionCount: len(s.RedactActions)}
	v.allowed, v.allowEnv = gateway.AllowIPs()
	display, displayErr := clientprefs.Load()
	v.displayIssue = core.ErrorText(displayErr)
	v.Fields = settingsFields(s, display)
	v.updateProxy = appupdate.ProxyLabel()
	fontOptions()
	v.reads = sessionPermissionList(s.SessionReads, sessions.Found())
	v.providerIssue = core.ErrorText(provider.FileError())
	_, _, builtinErr := pluginrt.Load()
	_, installedErr := plugin.LoadChecked()
	v.pluginIssue = core.ErrorText(errors.Join(builtinErr, installedErr))
	return v, ctx.Err()
}

func (d *Editor) LoadPlugins() {
	core.LoadData(d.Runtime, &d.Plugins, true, readPlugins)
}

// Keep the two plugin lists usable independently, even when settings.json
// cannot be loaded. Resolve manifests and usage locks only in the catalog.
func readPlugins(ctx context.Context) (*Configuration, error) {
	v := &Configuration{}
	f, _, builtinErr := pluginrt.Load()
	if builtinErr == nil {
		manifests := pluginrt.Registered()
		for i, state := range pluginrt.Compose(manifests, f) {
			m := manifests[i]
			v.plugins = append(v.plugins, extension{
				name: widgets.Fallback(m.Name, m.ID), id: m.ID, enabled: state.Enabled,
				builtin: true, essential: m.Essential, inUse: state.InUse > 0 && !state.Optional,
				parts: m.Parts, settings: m.SetAt, opens: m.Opens,
			})
		}
	}
	installed, installedErr := plugin.LoadChecked()
	v.pluginIssue = core.ErrorText(errors.Join(builtinErr, installedErr))
	snapshot := cachedPluginRuntime()
	for _, p := range installed.Plugins {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v.plugins = append(v.plugins, snapshot.installedExtension(p))
	}
	return v, ctx.Err()
}

func (d *Editor) settingRow(c *ui.Context, field Preference, width float32) {
	if field.blocked != "" {
		settingStatus(c, field.Title, field.blocked)
		widgets.Rule(c)
		return
	}
	if field.Key == "accountDiscovery" && settings.AccountDiscoveryOffIn(&settings.Settings{}) {
		settingStatus(c, field.Title, "由 MAGPIE_NO_ACCOUNTS 关闭")
		widgets.Rule(c)
		return
	}
	if field.local {
		d.Host.LocalSetting(c, field, width)
		return
	}
	if face, ok := field.Inline.(*fonts.Face); ok {
		d.fontRow(c.Key(field.Key), field, face, width)
		return
	}
	if limit, ok := alertLimits[field.Key]; ok {
		d.alertRow(c, field, limit)
		return
	}
	if field.Inline != nil {
		d.inlineSetting(c.Key(field.Key), field, width)
		return
	}
	settingDetail(c, "设置 "+field.Key, field.Title, field.Value, func() { d.editPreference(field) })
}

func saveSetting(key string, old any, value json.RawMessage) error {
	if !json.Valid(value) {
		return fmt.Errorf("请检查设置值格式")
	}
	switch key {
	case "noStats", "noUsageStats", "otel", "whatsNew", "noWhatsNew":
		return core.ErrChanged
	}
	if _, ok := displayKeys[key]; ok {
		return saveDisplaySetting(key, old, value)
	}
	// Magpie's general settings merge preserves these machine-local
	// fields. Change just the requested value under the file lock.
	switch key {
	case "quotaReads", "claudeReads", "quotaEvery", "sessionTerminal":
		return settings.Edit(func(s *settings.Settings) error {
			current, ok := settingsapi.Value(*s, key)
			if !ok || !reflect.DeepEqual(current, old) {
				return core.ErrChanged
			}
			switch key {
			case "sessionTerminal":
				return json.Unmarshal(value, &s.SessionTerminal)
			case "quotaEvery":
				return json.Unmarshal(value, &s.QuotaEvery)
			case "quotaReads":
				return json.Unmarshal(value, &s.QuotaReads)
			default:
				return json.Unmarshal(value, &s.ClaudeReads)
			}
		})
	}
	latest, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if key == "modelNameFormat" {
		if provider.SuffixMode() != old {
			return core.ErrChanged
		}
		var mode string
		if err := json.Unmarshal(value, &mode); err != nil {
			return err
		}
		return provider.SetSuffixMode(mode)
	}
	was, ok := settingsapi.Value(latest, key)
	if !ok || !reflect.DeepEqual(was, old) {
		return core.ErrChanged
	}
	data, err := settingsapi.Body(latest, key, value)
	if err != nil {
		return err
	}
	_, _, err = settingsapi.Apply(data, false)
	return err
}

// The same Chinese label means "Off" for a value and "Close" for a
// command. Keep the stored options independent of the current language.
func settingDisplayValue(value string) string {
	if value == "关闭" && i18n.Lang() != "zh" {
		return i18n.T("关")
	}
	return value
}

// Leave a common label column for font and option pickers in narrow
// translated settings panes. Account for the scroll gutter and the gap.
func settingPickerWidth(width, labelWidth float32) float32 {
	space := width - 2*widgets.SettingInset
	available := space - labelWidth - 10
	if i18n.Lang() != "zh" && i18n.Lang() != "zh-TW" {
		available = min(available-14, space*.56)
	}
	return max(112, min(widgets.SettingControlWidth, available))
}

func (f Preference) PickerWidth(c *ui.Context, width float32) float32 {
	labelWidth, _ := c.MeasureText(0, ui.Span{Text: i18n.T(f.Title), Size: 14, Font: c.Theme().Font})
	return settingPickerWidth(width, labelWidth)
}

func (d *Editor) inlineSetting(c *ui.Context, f Preference, width float32) {
	if enabled, ok := f.Inline.(bool); ok {
		widgets.SwitchRow(c, f.Title, enabled, d.Saving || d.Settings.Busy, func(next bool) {
			d.chooseSetting(f, fmt.Sprint(next))
		})
		return
	}
	widgets.SettingRow(c).Gap(10).Children(func() {
		tip := f.Key
		if f.Key == "quotaEvery" {
			tip = "按间隔向供应商查询额度，托盘与提醒共用读数"
		} else if f.Key == "lang" {
			tip = "界面语言仅在 Relayouter 中生效。"
		} else if i18n.Lang() != "zh" {
			tip = i18n.T(f.Title)
		}
		widgets.Tip(c, widgets.Flex(widgets.Label(c, f.Title, 14, widgets.Ink)), tip)
		if (f.Key == "quotaEvery" || f.Key == "claudeReads") && d.settingString("quotaReads") == "asked" {
			widgets.Label(c, "全局仅手动", 13, widgets.Body)
			return
		}
		options := f.options
		if len(options) == 0 {
			options = settingOptions(f.Key)
		}
		if i18n.Lang() != "zh" {
			for i, option := range options {
				if option.Name == "关闭" {
					options = slices.Clone(options)
					options[i].Name = settingDisplayValue(option.Name)
					break
				}
			}
		}
		choose := func(value string) { d.chooseSetting(f, value) }
		current := fmt.Sprint(f.Inline)
		if f.Key == "totalCurrency" {
			// Keep the stored value for stale-write checks and display the
			// same effective currency as the usage totals.
			cost := settings.Settings{Currency: d.settingString("currency"), TotalCurrency: current}
			current = cost.TotalCostIn()
			if cost.Currency != settings.CurrencyByProvider {
				text := i18n.F("跟随费用货币（%s）", i18n.T(widgets.NameOf(options, current)))
				hint := i18n.T("将「费用货币」设为「跟随供应商」后可单独选择")
				widgets.Tip(c, widgets.Label(c, text, 13, widgets.Body).MaxWidthPercent(55), text+"\n"+hint)
				return
			}
		}
		busy := d.Saving || d.Settings.Busy
		widgets.SettingChoice(c, f.Title, current, options, busy, f.PickerWidth(c, width), choose)
	})
	widgets.Rule(c)
}

func (d *Editor) editPreference(field Preference) {
	if d.editModelField(field) {
		return
	}
	switch field.Key {
	case "fallback":
		d.Host.EditGlobalFallbacks()
	case "searcherThen":
		d.editSearchModels(field)
	case settings.ClockCodexWarm, settings.ClockClaudeWarm:
		d.editWarmupTimes(field)
	case "redactKinds":
		d.editMaskCategories()
	case "redactWords":
		d.maskWords(false)
	default:
		d.editAdvanced(field)
	}
}

func (d *Editor) editAllowed(old []string) {
	initial := strings.Join(old, "\n")
	value, restricted := initial, len(old) > 0
	var previous, issue string
	var cleaned []string
	validate := func() string {
		if !restricted {
			return ""
		}
		if previous == value && (cleaned != nil || issue != "") {
			return issue
		}
		previous, issue, cleaned = value, "", nil
		inputs := settings.SplitAllowIPs(strings.NewReplacer("，", ",", "；", ";", "\r", "\n").Replace(value))
		var err error
		cleaned, err = settings.CleanAllowIPs(inputs)
		if err != nil {
			issue = "请检查来源地址和 CIDR 网段"
			for i, input := range inputs {
				if _, err := settings.ParseAllowIP(input); err != nil {
					issue = fmt.Sprintf("第 %d 项不是有效的 IP 地址或 CIDR 网段", i+1)
					break
				}
			}
			return issue
		}
		if len(cleaned) == 0 {
			issue = "请填写至少一个来源地址，或关闭来源限制"
		}
		return issue
	}
	d.Host.PromptSheet(&core.Sheet{Title: "来源地址限制", Saved: "已更新网关来源地址限制", Validate: validate, Dirty: func() bool {
		return restricted != (len(old) > 0) || value != initial
	}, Body: func(c *ui.Context) {
		widgets.SheetSwitch(c, "限制远程来源", restricted, false, func(on bool) { restricted = on })
		widgets.Rule(c)
		if !restricted {
			widgets.FormSection(c, "不限制来源地址", "所有来源都可以通过这项检查。网关监听范围和密钥授权仍然生效。")
			if len(old) > 0 {
				modelHint(c, "保存后将清除已有的来源列表。")
			}
			return
		}
		widgets.FormSection(c, "远程来源列表", "本机仍可访问。远程设备的 IP 需要与列表匹配。支持 IPv4、IPv6 和 CIDR 网段，每行一项。")
		widgets.Area(c, "允许的来源", &value, 120)
		modelHint(c, "例如 192.0.2.10 或 2001:db8::/32。")
		if validate() == "" {
			widgets.FormSection(c, fmt.Sprintf("保存后允许的来源（%d）", len(cleaned)), "已合并重复项，并按网络地址显示网段。")
			widgets.Paragraph(c, strings.Join(cleaned, "\n"))
		}
	}, Apply: advancedSave(validate, func(current *settings.Settings) error {
		if !slices.Equal(current.AllowIPs, old) || strings.TrimSpace(os.Getenv(gateway.AllowIPsEnv)) != "" {
			return core.ErrChanged
		}
		current.AllowIPs = nil
		if restricted {
			current.AllowIPs = slices.Clone(cleaned)
		}
		return nil
	})})
}

func (d *Editor) InvalidateSettings() { d.Settings.Stale = true }
