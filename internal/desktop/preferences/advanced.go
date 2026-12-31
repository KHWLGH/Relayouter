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
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type Configuration struct {
	Fields        []Preference
	localOnly     bool
	permissions   []permission
	future        bool
	plugins       []extension
	pluginIssue   string
	address       string
	nameFormat    string
	allowed       []string
	allowEnv      bool
	ruleCount     int
	allowCount    int
	actionCount   int
	providerIssue string
	updateProxy   string
}

type permission struct {
	name string
	on   bool
}

type extension struct {
	name, id                    string
	parts                       []pluginrt.Part
	settings, opens             string
	pageTitle, issue            string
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
	// Only simple inline choices are kept, never proxy addresses or telemetry secrets.
	Inline  any
	pair    [2]bool
	options []widgets.NamedValue
}

func ReadSettings(ctx context.Context) (*Configuration, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	v := &Configuration{address: gateway.Addr(), nameFormat: provider.SuffixMode(), ruleCount: len(s.RedactRules),
		allowCount: len(s.RedactAllow), actionCount: len(s.RedactActions)}
	v.allowed, v.allowEnv = gateway.AllowIPs()
	v.Fields = SettingsFields(s)
	switch {
	case s.UpdateProxy == "":
		v.updateProxy = "跟随全局设置"
	case s.UpdateProxy == "direct":
		v.updateProxy = "直连"
	case settings.IsProxyRef(s.UpdateProxy):
		v.updateProxy = "已保存代理"
	default:
		v.updateProxy = "自定义地址"
	}
	fontOptions()
	if s.SessionReads != nil {
		v.future = s.SessionReads.All
	}
	for _, id := range sessions.Found() {
		v.permissions = append(v.permissions, permission{id, s.SessionReads.Reads(id)})
	}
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

func proxyKey(k string) bool { return strings.HasSuffix(strings.ToLower(k), "proxy") }

func preferenceValue(key string, v any) string {
	if proxyKey(key) {
		if v == "" {
			return "默认"
		}
		return "已配置"
	}
	switch raw := v.(type) {
	case settings.OTel:
		return widgets.EnabledText(raw.Enabled)
	case bool:
		return widgets.EnabledText(raw)
	case []string:
		return fmt.Sprintf("%d 项", len(raw))
	case string:
		return widgets.Fallback(raw, "默认")
	}
	data, _ := json.Marshal(v)
	if string(data) == "null" || len(data) == 0 {
		return "默认"
	}
	return string(data)
}

func (d *Editor) settingRow(c *ui.Context, field Preference, width float32) {
	if field.Key == "accountDiscovery" && settings.AccountDiscoveryOffIn(&settings.Settings{}) {
		settingStatus(c, field.Title, "由 MAGPIE_NO_ACCOUNTS 关闭")
		widgets.Rule(c)
		return
	}
	if field.local {
		d.Host.LocalSetting(c, field)
		return
	}
	if face, ok := field.Inline.(*fonts.Face); ok {
		d.fontRow(c.Key(field.Key), field, face)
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
	// Magpie's general settings merge preserves these machine-local
	// fields. Change just the requested value under the file lock.
	switch key {
	case "openInTray", "quotaReads", "claudeReads", "quotaEvery", "sessionTerminal", "panelUsageHidden":
		return settings.Edit(func(s *settings.Settings) error {
			current, ok := settingsapi.Value(*s, key)
			if !ok || !reflect.DeepEqual(current, old) {
				return core.ErrChanged
			}
			switch key {
			case "panelUsageHidden":
				return json.Unmarshal(value, &s.PanelUsageHidden)
			case "openInTray":
				return json.Unmarshal(value, &s.OpenInTray)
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
	if key == "whatsNew" {
		was = latest.WhatsNewWhen()
	}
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
		}
		widgets.Tip(c, widgets.Flex(widgets.Label(c, f.Title, 14, widgets.Ink)), tip)
		if (f.Key == "quotaEvery" || f.Key == "claudeReads") && d.manualQuota() {
			widgets.Label(c, "全局仅手动", 13, widgets.Body)
			return
		}
		options := f.options
		if len(options) == 0 {
			options = settingOptions(f.Key)
		}
		choose := func(value string) { d.chooseSetting(f, value) }
		current := fmt.Sprint(f.Inline)
		if f.Key == "theme" && d.LegacyNight && current == "system" {
			current = "dark"
		}
		busy := d.Saving || d.Settings.Busy
		labelWidth, _ := c.MeasureText(0, ui.Span{Text: f.Title, Size: 14, Font: c.Theme().Font})
		available := width - 2*widgets.SettingInset - labelWidth - 10
		widgets.SettingChoice(c, f.Title, current, options, busy, available, choose)
	})
	widgets.Rule(c)
}

func (d *Editor) editPreference(field Preference) {
	key := field.Key
	if key == "fallback" {
		d.Host.EditGlobalFallbacks()
		return
	}
	if key == "searcherThen" {
		d.editSearchModels(field)
		return
	}
	if key == settings.ClockCodexWarm || key == settings.ClockClaudeWarm {
		d.editWarmupTimes(field)
		return
	}
	d.Host.Prepare(field.Title, func(context.Context) (*core.Sheet, error) {
		current, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		orig, ok := settingsapi.Value(current, key)
		if !ok {
			return nil, core.ErrChanged
		}
		data, err := json.Marshal(orig)
		if err != nil {
			return nil, err
		}
		text := string(data)
		var telemetry settings.OTel
		switch x := orig.(type) {
		case string:
			text = x
		case []string:
			text = strings.Join(x, "\n")
		case settings.OTel:
			telemetry = x
		}
		initial, initialTelemetry := text, telemetry
		return &core.Sheet{Title: field.Title, Dirty: func() bool {
			return initial != text || !reflect.DeepEqual(initialTelemetry, telemetry)
		}, Body: func(c *ui.Context) {
			if key == "timeZone" {
				widgets.Paragraph(c, "填写时区名称，如 Asia/Shanghai、America/New_York 或 UTC。留空跟随系统。")
			}
			switch orig.(type) {
			case []string:
				widgets.Area(c, "每行一项", &text, 250)
			case settings.OTel:
				widgets.Checked(c, "启用 OpenTelemetry", &telemetry.Enabled)
				widgets.Input(c, "采集地址", "", &telemetry.Endpoint).Password()
				widgets.Checked(c, "指标", &telemetry.Metrics)
				widgets.Checked(c, "会话", &telemetry.Sessions)
				widgets.Checked(c, "请求内容", &telemetry.Bodies)
				widgets.Checked(c, "记录完整内容", &telemetry.BodiesWhole)
			case string:
				e := widgets.Input(c, "设置值", "留空恢复默认", &text)
				if proxyKey(key) {
					e.Password()
				}
			default:
				widgets.Area(c, "设置值   /   JSON", &text, 155)
			}
		}, Apply: func(context.Context) (string, error) {
			value := json.RawMessage(text)
			switch orig.(type) {
			case string:
				input := text
				if key == "timeZone" {
					input = strings.TrimSpace(input)
					if input != "" && !settings.ValidTimeZone(input) {
						return "", errors.New("无法识别该时区，请检查名称或留空跟随系统")
					}
				}
				value, _ = json.Marshal(input)
			case []string:
				// Settings merge treats null as "keep the previous list".
				lines := make([]string, 0)
				for _, v := range strings.Split(text, "\n") {
					if strings.TrimSpace(v) != "" {
						lines = append(lines, strings.TrimSpace(v))
					}
				}
				value, _ = json.Marshal(lines)
			case settings.OTel:
				value, _ = json.Marshal(telemetry)
			}
			return "", saveSetting(key, orig, value)
		}, Success: func(string) {
			d.Tell("已保存" + field.Title)
			if key == "timeZone" {
				d.Host.InvalidateUsage()
			}
		}}, nil
	})
}

func (d *Editor) editAllowed(old []string) {
	value := strings.Join(old, "\n")
	initial := value
	d.Host.PromptSheet(&core.Sheet{Title: "来源地址限制", Dirty: func() bool { return value != initial }, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "每行一个 IP 地址或 CIDR 网段。清空将允许所有来源地址通过此项检查。")
		widgets.Area(c, "允许的来源", &value, 220)
	}, Apply: func(context.Context) (string, error) {
		allowed, err := settings.CleanAllowIPs(widgets.SplitList(value))
		if err != nil {
			return "", err
		}
		return "", settings.Edit(func(current *settings.Settings) error {
			if !slices.Equal(current.AllowIPs, old) || strings.TrimSpace(os.Getenv(gateway.AllowIPsEnv)) != "" {
				return core.ErrChanged
			}
			current.AllowIPs = allowed
			return nil
		})
	}})
}

func (d *Editor) permissions(c *ui.Context, v *Configuration) {
	settingHeading(c, "会话读取权限")
	toggle := func(p permission, all bool) {
		name := p.name
		if all {
			name = "以后发现的 Agent"
		}
		widgets.SettingRow(c).Gap(12).Children(func() {
			widgets.Flex(widgets.Label(c, name, 15, widgets.Ink))
			on := p.on
			widgets.Switch(c.Key(name), &on).Label("允许读取 " + name).Disabled(d.Saving || d.Settings.Busy).OnChange(func() {
				d.Host.ChangeAfter("已更新会话权限", func() error {
					next := !p.on
					s, err := settings.LoadChecked()
					if err != nil {
						return err
					}
					if all {
						if (s.SessionReads != nil && s.SessionReads.All) != p.on {
							return core.ErrChanged
						}
						return sessions.SetReads(&next, nil)
					}
					if s.SessionReads.Reads(p.name) != p.on {
						return core.ErrChanged
					}
					return sessions.SetReads(nil, map[string]bool{p.name: next})
				}, d.Host.InvalidateUsage)
			})
		})
		widgets.Rule(c)
	}
	toggle(permission{on: v.future}, true)
	for _, p := range v.permissions {
		toggle(p, false)
	}
}

func (d *Editor) InvalidateSettings() { d.Settings.Stale = true }
