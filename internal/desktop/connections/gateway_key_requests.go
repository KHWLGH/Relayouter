package connections

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var gatewayTiers = []widgets.NamedValue{
	{Name: "跟随请求"}, {Value: settings.CodexTierStandard, Name: "标准"},
	{Value: "priority", Name: "快速"}, {Value: "ultrafast", Name: "极速"},
}

const gatewayPluginRoute = "plugin"

var gatewayRoutes = func() []widgets.NamedValue {
	options := []widgets.NamedValue{{Name: "跟随路由组"}, {Value: access.RoutingSmart, Name: "智能"}}
	for _, r := range widgets.Routes {
		if r.Value != "" && r.Value != provider.Manual {
			options = append(options, r)
		}
	}
	return append(options, widgets.NamedValue{Value: gatewayPluginRoute, Name: "插件策略…"})
}()

func (k Caller) sharedNote(c *ui.Context) {
	if group := k.sharedGroup(); group != "" {
		widgets.KeyValue(c, "同步到密钥组", group)
	}
}

func (d *Manager) gatewayRequestSettings(c *ui.Context, k Caller) {
	widgets.SectionLabel(c, "请求设置")
	k.sharedNote(c)
	requests := "不限"
	if k.MaxConcurrency > 0 {
		mode := "超出排队"
		if k.NoQueue {
			mode = "超出拒绝"
		}
		requests = i18n.F("%d 个，%s", k.MaxConcurrency, i18n.T(mode))
	}
	widgets.LinkRow(c, "并发限制", requests, func() {
		d.editKeyNumber(k, "concurrency-key", "同时进行的请求数", k.MaxConcurrency, access.MaxKeyConcurrency,
			"0 为不限。超过上限时默认排队等待，可改为直接返回 HTTP 429。")
	})
	sessions := "不限"
	if k.MaxSessions > 0 {
		sessions = fmt.Sprintf("%d 个活跃会话", k.MaxSessions)
	}
	widgets.LinkRow(c, "会话并发", sessions, func() {
		d.editKeyNumber(k, "sessions-key", "同时活跃的会话数", k.MaxSessions, access.MaxKeySessions,
			i18n.F("最近 %.0f 分钟有请求的会话计为活跃。达到上限时仅拒绝新会话，0 为不限。", access.SessionIdle.Minutes()))
	})
	effort := "跟随请求"
	if k.EffortMin != "" || k.EffortMax != "" {
		effort = widgets.Fallback(k.EffortMin, "不限") + " 至 " + widgets.Fallback(k.EffortMax, "不限")
	}
	widgets.LinkRow(c, "推理强度", effort, func() { d.editGatewayEffort(k) })
	d.keySetting(c, "服务等级", k.ServiceTier, gatewayTiers, "", func(value string) {
		d.setGatewaySetting(k, "tier-key", access.Change{ServiceTier: value})
	})
	d.keySetting(c, "路由策略", k.Routing, gatewayRoutes, "", func(value string) {
		if value == gatewayPluginRoute {
			current := ""
			if provider.PluginRouting(k.Routing) {
				current = k.Routing
			}
			d.Host.EditText("插件路由策略", "插件 ID/策略名", current, false, func(route string) error {
				if !provider.PluginRouting(route) {
					return errors.New("请填写有效的插件 ID/策略名")
				}
				_, err := k.update("routing-key", access.Change{Routing: route})
				return err
			})
			return
		}
		d.setGatewaySetting(k, "routing-key", access.Change{Routing: value})
	})
	d.gatewayRedaction(c, k)
	zero := "不限"
	if len(k.Limits()) > 0 {
		zero = "禁用"
	}
	skydive := zero
	if k.SkydiveMinutes > 0 {
		skydive = fmt.Sprintf("%d 分钟 / 天", k.SkydiveMinutes)
	}
	widgets.LinkRow(c, "Skydive 时长", skydive, func() {
		d.editKeyNumber(k, "skydive-key", "每日 Skydive 分钟数", k.SkydiveMinutes, access.MaxSkydiveMinutes,
			"所有会话共用每日时长。有其他限额时 0 表示禁用，否则表示不限。")
	})
}

func readGatewayRedaction(ctx context.Context) (*bool, error) {
	s := settings.RefWhole()
	if s == nil {
		return nil, errors.New("无法读取网关默认脱敏设置")
	}
	on := masking.WantedIn(s)
	return &on, ctx.Err()
}

func (d *Manager) gatewayRedaction(c *ui.Context, k Caller) {
	if d.Gate.Issue != "" {
		widgets.KeyValue(c, "请求脱敏", "网关设置读取失败，请刷新")
		return
	}
	// The gateway snapshot doesn't carry settings. Read only while this
	// pane is open and retire its picker as soon as the snapshot changes.
	panel := ui.Column(c.Key(d.Gate.Data)).FillWidth().Shrink(0)
	data := ui.Local(panel, "默认脱敏", func() core.Dataset[bool] { return core.Dataset[bool]{} })
	panel.OnUnmount(func() { core.DiscardData(data) })
	reload := func() { core.LoadData(d.Runtime, data, true, readGatewayRedaction) }
	if !data.Busy && data.Data == nil && data.Issue == "" && d.Win != nil {
		reload()
	}
	panel.Children(func() {
		switch {
		case data.Issue != "":
			widgets.LinkRow(c, "请求脱敏", "重试读取默认值", reload)
		case data.Busy:
			widgets.KeyValue(c, "请求脱敏", "正在读取…")
		default:
			d.gatewayRedactionChoice(c, k, data.Data)
		}
	})
}

func (d *Manager) gatewayRedactionChoice(c *ui.Context, k Caller, enabled *bool) {
	options := redactionOptions("跟随网关", enabled)
	hint := redactionPriority
	if k.Issuer != "" {
		if d.Gate.Data != nil && d.Gate.Data.Callers[k.Issuer].Redact == access.RedactOn {
			options[0].Name = "跟随（签发方开启）"
			hint = "签发密钥已开启脱敏，临时密钥关闭时仍受此约束。" + hint
		} else {
			hint += "签发密钥开启脱敏时，临时密钥也随之开启。"
		}
	}
	d.keySetting(c, "请求脱敏", k.Redact, options, hint, func(value string) {
		d.setGatewaySetting(k, "redact-key", access.Change{Redact: value})
	})
}

func (d *Manager) keySetting(c *ui.Context, title, value string, options []widgets.NamedValue, hint string, change func(string)) {
	widgets.Row(c, 46).PaddingX(6).Gap(12).Children(func() {
		widgets.Label(c, title, 14, widgets.Ink).Width(104)
		widgets.Flex(widgets.SelectValue(c, title, value, options, change)).Disabled(d.Saving || d.Gate.Busy)
	})
	if hint != "" {
		ui.Text(c, i18n.T(hint)).FillWidth().Font(c.Theme().Font).FontSize(13).LineHeight(1.45).TextColor(widgets.Body).PaddingX(6).MarginBottom(8)
	}
	widgets.Rule(c)
}

func (d *Manager) setGatewaySetting(k Caller, action string, in access.Change) {
	d.Host.Change("已更新请求设置", func() error {
		_, err := k.update(action, in)
		return err
	})
}

func (d *Manager) editKeyNumber(k Caller, action, title string, current, maximum int, help string) {
	initial := strconv.Itoa(current)
	count, skip := initial, k.NoQueue
	d.Host.PromptSheet(&core.Sheet{Title: title, Dirty: func() bool {
		return strings.TrimSpace(count) != initial || skip != k.NoQueue
	}, Body: func(c *ui.Context) {
		k.sharedNote(c)
		widgets.Paragraph(c, help)
		widgets.Input(c, title, fmt.Sprintf("0 至 %d", maximum), &count).Label(i18n.T("输入" + title))
		if action == "concurrency-key" {
			widgets.Checked(c, "超过限制时直接拒绝", &skip)
		}
	}, Apply: func(context.Context) (string, error) {
		n, err := strconv.Atoi(strings.TrimSpace(count))
		if err != nil || n < 0 || n > maximum {
			return "", fmt.Errorf("请输入 0 至 %d 的整数", maximum)
		}
		var in access.Change
		switch action {
		case "concurrency-key":
			in.MaxConcurrency, in.NoQueue = n, &skip
		case "sessions-key":
			in.MaxSessions = n
		case "skydive-key":
			in.SkydiveMinutes = n
		}
		return k.update(action, in)
	}})
}

func (d *Manager) editGatewayEffort(k Caller) {
	low, high := k.EffortMin, k.EffortMax
	levels := append([]widgets.NamedValue{{Name: "不限"}}, widgets.Values(catalog.EffortRank[1:])...)
	d.Host.PromptSheet(&core.Sheet{Title: "推理强度", Dirty: func() bool {
		return low != k.EffortMin || high != k.EffortMax
	}, Body: func(c *ui.Context) {
		k.sharedNote(c)
		widgets.Paragraph(c, "超出范围的请求会调整到最近的边界。上下限相同时使用固定强度。")
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.NamedChoice(c, "最低强度", &low, levels) })
			widgets.Flex(ui.Column(c)).Children(func() { widgets.NamedChoice(c, "最高强度", &high, levels) })
		})
	}, Apply: func(context.Context) (string, error) {
		r, err := catalog.CleanEffortRange(low, high)
		if err != nil {
			return "", errors.New("请选择有效的推理强度，最低强度不能高于最高强度")
		}
		return k.update("efforts-key", access.Change{EffortMin: r.Min, EffortMax: r.Max})
	}})
}
