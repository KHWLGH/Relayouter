package connections

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type agentSetting struct {
	name, value string
	hint        string
	confirm     string
	warning     func(string) string
	options     []widgets.NamedValue
	model       *agent.Option
	write       func(string) error
}

// Resolve values on the reader, then check again just before writing.
// The field pickers have their own checks in saveAgentChoice.
func agentPreference(name string, options []widgets.NamedValue, read func() string, write func(string) error) agentSetting {
	value := read()
	return agentSetting{name: name, value: value, options: options, write: func(next string) error {
		if _, err := settings.RefChecked(); err != nil {
			return err
		}
		if read() != value {
			return core.ErrChanged
		}
		return write(next)
	}}
}

func (d *Manager) agentSetting(c *ui.Context, a AgentInfo, field agentSetting) {
	if field.confirm != "" {
		busy := d.Saving || d.Agents.Busy || field.write == nil
		widgets.SheetSwitch(c, field.name, field.value == "true", busy, func(on bool) {
			if busy {
				return
			}
			if on {
				d.Host.Confirm("开启"+field.name, field.confirm, "确认开启", func() error { return field.write("true") })
			} else {
				d.Host.Change("已关闭"+field.name, func() error { return field.write("false") })
			}
		})
		providerHint(c, field.hint)
		return
	}
	if field.write != nil && field.options == nil {
		agentLink(c, field.name, widgets.Fallback(field.value, field.hint), func() {
			d.Host.EditText(a.Name+" 的"+field.name, field.name, field.value, false, field.write)
		})
		return
	}
	widgets.Row(c, 39).Gap(8).Children(func() {
		widgets.Tip(c, widgets.Label(c, field.name, 13, widgets.Body).Width(112).MaxWidthPercent(40), field.name)
		if field.write == nil {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, field.value, 13, widgets.Ink)), field.value)
			return
		}
		choose := func(next string) {
			apply := func() error { return field.write(next) }
			if field.warning != nil {
				if text := field.warning(next); text != "" {
					d.Host.PromptSheet(core.Confirmation(field.name, text, "确认开启", apply))
					return
				}
			}
			d.Host.Change("已更新 "+a.Name+" 的"+field.name, apply)
		}
		if field.model != nil || slices.ContainsFunc(field.options, func(o widgets.NamedValue) bool {
			return provider.IsGroupRef(o.Value) || strings.Contains(o.Value, "/") && strings.Contains(field.name, "模型")
		}) {
			title := widgets.Fallback(widgets.NameOf(field.options, field.value), "默认")
			widgets.Flex(widgets.PickModel(c, field.name, "model", title, field.value, field.options, choose)).Disabled(d.Saving || d.Agents.Busy)
		} else {
			widgets.Flex(d.agentSelect(c, field.name, field.value, field.options, field.model, choose)).Disabled(d.Saving || d.Agents.Busy)
		}
	})
	if field.hint != "" {
		providerHint(c, field.hint)
	}
}

func (d *Manager) agentSpeed(c *ui.Context, a AgentInfo) {
	f, o := a.configuredModel()
	if f.ID != "model" || o == nil || o.FastFor == "" || o.Ref == "" {
		return
	}
	speeds := []widgets.NamedValue{{Value: "", Name: "跟随默认"}, {Value: "priority", Name: "快速"}}
	if o.UltraOK {
		speeds = append(speeds, widgets.NamedValue{Value: "ultrafast", Name: "极速"})
	}
	current := ""
	if o.Ultra {
		current = "ultrafast"
	} else if o.Fast {
		current = "priority"
	}
	d.agentSetting(c, a, agentSetting{name: "主模型加速", value: current, options: speeds, hint: a.speedCaption(*o),
		warning: func(next string) string {
			if notice := a.modelTier(*o).Notice(next); notice != "" {
				return a.Name + " · " + o.Ref + " · " + i18n.T(widgets.NameOf(speeds, next)) + "\n" + notice
			}
			return ""
		},
		write: func(next string) error { return a.SaveModelTier(f, *o, next) },
	})
}

type agentAdvancedView struct {
	source *AgentCatalog
	data   core.Dataset[[]agentSetting]
}

func (d *Manager) agentAdvanced(c *ui.Context, a AgentInfo, width float32) {
	_, fields := a.SettingsFields()
	d.agentFields(c, a, fields, width)
	if len(fields) != 0 {
		widgets.Rule(c)
	}
	// Delay the native settings reads until this pane opens. The tray,
	// command palette and provider pages also load the Agent catalog.
	panel := ui.Column(c).FillWidth()
	view := ui.Local(panel, a.ID, func() agentAdvancedView { return agentAdvancedView{} })
	if view.source != d.Agents.Data {
		view.source = d.Agents.Data
		core.DiscardData(&view.data)
		core.LoadData(d.Runtime, &view.data, false, a.readAdvanced)
	}
	panel.Children(func() {
		core.ShowData(d.Host.Reload, c, &view.data, func(c *ui.Context, extra *[]agentSetting) {
			for _, row := range *extra {
				group := ui.Column(c.Key(row.name)).FillWidth().Shrink(0)
				d.agentTarget.reveal(c, row.name, group)
				group.Children(func() { d.agentSetting(c, a, row) })
			}
		})
	})
}

var agentOnOff = []widgets.NamedValue{{Value: "true", Name: "开启"}, {Value: "false", Name: "关闭"}}

const redactionPriority = "整条路由允许原文时直发。否则 Agent 或密钥任一开启就按规则处理，即使全局关闭。"

func redactionOptions(follow string, enabled *bool) []widgets.NamedValue {
	if enabled != nil {
		if *enabled {
			follow += "（开启）"
		} else {
			follow += "（关闭）"
		}
	}
	return []widgets.NamedValue{{Name: follow}, {Value: access.RedactOn, Name: "开启"}, {Value: access.RedactOff, Name: "关闭"}}
}

func agentRedactionSetting(kind string, s *settings.Settings) agentSetting {
	enabled := masking.WantedIn(s)
	field := agentPreference("请求脱敏", redactionOptions("跟随全局", &enabled),
		func() string { return access.AgentRedact(kind) },
		func(v string) error { return access.SetAgentRedact(kind, v) })
	field.hint = redactionPriority + "Agent 关闭仅限本机直连（无密钥或默认共享密钥）。"
	return field
}

func (a AgentInfo) readAdvanced(ctx context.Context) (*[]agentSetting, error) {
	s, err := settings.RefChecked()
	if err != nil {
		return nil, err
	}
	live, err := a.liveAgent()
	if err != nil {
		return nil, err
	}
	kind := a.listID
	var rows []agentSetting
	for _, f := range live.Fields {
		if !f.Own || f.CLI || f.Wire || f.Setting == nil || f.Setting.Type != "text" || f.Get == nil || f.Set == nil {
			continue
		}
		name := widgets.MagpieCaption(pluginText(f.Setting.Labels, widgets.Fallback(f.Label, f.Key)))
		hint := pluginText(f.Setting.Hints, widgets.Fallback(f.Setting.Hint, f.Setting.DefaultText()))
		value := f.Get()
		rows = append(rows, agentSetting{name: name, value: value, hint: widgets.Fallback(hint, "默认"), write: func(v string) error {
			current, err := a.liveAgent()
			if err != nil {
				return err
			}
			field := current.Field(f.Key)
			if field == nil || !field.Own || field.Setting == nil || field.Setting.Type != "text" || field.Get() != value {
				return core.ErrChanged
			}
			return current.Pick(f.Key, v)
		}})
	}
	switch kind {
	case "codex":
		rows = append(rows, codexSettings()...)
	case "claude":
		if config, err := live.ClaudeSettings(); err == nil {
			rows = append(rows, a.claudeSettings(config)...)
		}
	}

	if !a.noNames && (a.listsModels || len(a.Options) != 0) {
		current := widgets.NameOf(widgets.ModelNameFormats, provider.SuffixMode())
		modes := append([]widgets.NamedValue{{Name: "跟随全局（" + current + "）"}}, widgets.ModelNameFormats...)
		rows = append(rows, agentPreference("模型名称格式", modes, func() string { return provider.AgentSuffix(kind) },
			func(v string) error { return provider.SetAgentSuffix(kind, v) }))
	}
	if m := a.maintenance(); m.task != nil {
		rows = append(rows, m.setting(a))
	}
	rows = append(rows, agentRedactionSetting(kind, s))
	if live.Telemetry != nil {
		rows = append(rows, a.telemetrySetting(live.Telemetry, s.AgentTelemetryOff))
	}
	return &rows, ctx.Err()
}

func (a AgentInfo) telemetrySetting(t *agent.Telemetry, all bool) agentSetting {
	field := agentSetting{name: "停用厂商遥测"}
	state, err := t.Get()
	switch {
	case err != nil || state.Error != "":
		field.value = "无法读取本机配置"
	case all && !state.Off:
		field.value = "全局停用尚未生效，请检查本机配置"
	case state.All:
		field.value = "已由全局设置停用"
	case all:
		field.value = "已在本机配置中停用"
	case state.Off && len(state.Own) == len(state.Keys):
		field.value = "已在本机配置中停用"
	default:
		field.options, field.value = agentOnOff, strconv.FormatBool(state.Off)
		field.write = func(v string) error {
			live, err := a.liveAgent()
			if err != nil {
				return err
			}
			if live.Telemetry == nil {
				return core.ErrChanged
			}
			now, err := live.Telemetry.Get()
			if err != nil {
				return err
			}
			if now.Off != state.Off || now.File != state.File || !slices.Equal(now.Own, state.Own) {
				return core.ErrChanged
			}
			return live.SetTelemetry(v == "true")
		}
	}
	return field
}

func (a AgentInfo) claudeSettings(config *agent.ClaudeSettings) []agentSetting {
	var rows []agentSetting
	for _, cache := range []struct{ key, label string }{{agent.TuneCache, "主会话提示缓存"}, {agent.TuneSubCache, "子 Agent 提示缓存"}} {
		value, err := config.Cache(cache.key)
		row := agentSetting{name: cache.label}
		switch {
		case err != nil:
			row.value = "无法读取缓存设置"
		case value.Locked != "":
			row.value = "由环境变量 " + value.Locked + " 控制"
		default:
			row.value = value.Value
			row.options = []widgets.NamedValue{{Value: "", Name: "Claude Code 默认"}, {Value: "5m", Name: "5 分钟"}, {Value: "1h", Name: "1 小时"}}
			row.write = func(v string) error {
				current, err := a.liveClaude()
				if err != nil {
					return err
				}
				now, err := current.Cache(cache.key)
				if err != nil {
					return err
				}
				if now != value {
					return core.ErrChanged
				}
				return current.SetCache(cache.key, v)
			}
		}
		rows = append(rows, row)
	}
	trailer := agentSetting{name: "提交共同署名", value: config.Attribution()}
	if trailer.value == agent.AttributionCustom {
		trailer.value = "已在本机自定义"
	} else {
		trailer.options = []widgets.NamedValue{{Value: agent.AttributionOn, Name: "开启"}, {Value: agent.AttributionOff, Name: "关闭"}}
		trailer.write = func(v string) error {
			current, err := a.liveClaude()
			if err != nil {
				return err
			}
			if current.Attribution() != trailer.value {
				return core.ErrChanged
			}
			return current.SetAttribution(v == agent.AttributionOn)
		}
	}
	return append(rows, trailer)
}

func (a AgentInfo) liveClaude() (*agent.ClaudeSettings, error) {
	live, err := a.liveAgent()
	if err != nil {
		return nil, err
	}
	return live.ClaudeSettings()
}
