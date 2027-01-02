package connections

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Magpie distinguishes nil (inherit the plugin/provider) from zero (no cap).
// Keep these separate even when the inherited limit happens to be zero.
type concurrencyChoice struct{ mode, amount string }

func concurrencyOf(n *int) concurrencyChoice {
	if n == nil {
		return concurrencyChoice{}
	}
	if *n == 0 {
		return concurrencyChoice{mode: "off"}
	}
	return concurrencyChoice{mode: "custom", amount: strconv.Itoa(*n)}
}

func (v concurrencyChoice) changed(initial concurrencyChoice) bool {
	return v.mode != initial.mode || v.mode == "custom" && strings.TrimSpace(v.amount) != initial.amount
}

func (v concurrencyChoice) value() (*int, error) {
	switch v.mode {
	case "":
		return nil, nil
	case "off":
		return new(int), nil
	}
	n, err := provider.ParseLimit(v.amount)
	if err != nil || n == nil || *n < 1 {
		return nil, errors.New(i18n.F("请输入 1 到 %d 之间的整数，或选择「不限」", provider.MaxLimit))
	}
	return n, nil
}

func concurrencyText(n int) string {
	if n == 0 {
		return "不限"
	}
	return i18n.F("%d 个", n)
}

func (v *concurrencyChoice) row(c *ui.Context, title, inherit string, base int) {
	widgets.Row(c, 36).Gap(6).MarginTop(10).Children(func() {
		widgets.Flex(widgets.Label(c, title, 14, widgets.Ink)).FontWeight(600)
		widgets.Label(c, i18n.F("%s（%s）", i18n.T(inherit), i18n.T(concurrencyText(base))), 13, widgets.Body)
	})
	options := []widgets.NamedValue{{Name: inherit}, {Value: "off", Name: "不限"}, {Value: "custom", Name: "指定数量"}}
	widgets.ChoiceBar(c, title, v.mode, options, false, func(mode string) {
		v.mode = mode
		if mode == "custom" && v.amount == "" && base > 0 {
			v.amount = strconv.Itoa(base)
		}
	})
	if v.mode == "custom" {
		providerInput(c, title+"数量", i18n.F("1 到 %d", provider.MaxLimit), &v.amount).FillWidth().MarginTop(6)
	}
}

// This snapshot contains no credentials. Resolve plugin defaults on the
// provider reader, never from the render loop.
type providerTraffic struct {
	requests, accounts                                            concurrencyChoice
	queue, wait, rpm, sessions, first, windowCount, windowMinutes string
	noQueue                                                       bool
	inheritedRequests, inheritedAccounts, overrides               int
}

func trafficOf(p *provider.Provider) providerTraffic {
	return providerTraffic{
		requests: concurrencyOf(p.MaxConcurrency), accounts: concurrencyOf(p.MaxAccounts),
		queue: strconv.Itoa(p.QueueLimit), wait: strconv.Itoa(p.QueueWait), noQueue: p.NoQueue,
		windowCount: strconv.Itoa(p.WindowRequests), windowMinutes: strconv.Itoa(p.WindowMinutes),
		rpm: strconv.Itoa(p.MaxRPM), sessions: strconv.Itoa(p.MaxSessions), first: strconv.Itoa(p.FirstToken),
		inheritedRequests: p.PluginConcurrency(), inheritedAccounts: p.PluginAtOnce(), overrides: len(p.AccountConcurrency),
	}
}

func trafficSummary(p *provider.Provider) string {
	var parts []string
	kind := "每把密钥"
	if p.Account != nil {
		kind = "每个账号"
	}
	if count := p.Concurrency(); count > 0 {
		parts = append(parts, i18n.F("%s并发 %d", i18n.T(kind), count))
	}
	if count := p.AtOnce(); count > 0 {
		parts = append(parts, i18n.F("同时使用 %d 个", count))
	}
	if p.MaxRPM > 0 {
		parts = append(parts, i18n.F("每分钟 %d 次", p.MaxRPM))
	}
	if p.WindowRequests > 0 && p.WindowMinutes > 0 {
		parts = append(parts, i18n.F("%d 分钟内 %d 次", p.WindowMinutes, p.WindowRequests))
	}
	if p.MaxSessions > 0 {
		parts = append(parts, i18n.F("同时 %d 个会话", p.MaxSessions))
	}
	if p.FirstToken > 0 {
		parts = append(parts, i18n.F("首字 %d 秒", p.FirstToken))
	}
	if p.NoQueue {
		parts = append(parts, i18n.T("不排队"))
	} else if p.QueueLimit != 0 || p.QueueWait != 0 {
		parts = append(parts, i18n.T("限量排队"))
	}
	if n := len(p.AccountConcurrency); n > 0 {
		parts = append(parts, i18n.F("%d 项例外", n))
	}
	return widgets.Fallback(strings.Join(parts, i18n.T("，")), "不限并发")
}

func (v providerTraffic) changed(initial providerTraffic) bool {
	return v.requests.changed(initial.requests) || v.accounts.changed(initial.accounts) ||
		v.noQueue != initial.noQueue || !v.noQueue && (v.queue != initial.queue || v.wait != initial.wait) ||
		v.windowCount != initial.windowCount || v.windowMinutes != initial.windowMinutes ||
		v.rpm != initial.rpm || v.sessions != initial.sessions || v.first != initial.first
}

// Pass nil for validation only. The native provider is changed only after
// all visible fields have passed Magpie's bounds checks.
func (v providerTraffic) limits(p *provider.Provider) string {
	requests, err := v.requests.value()
	if err != nil {
		return i18n.F("单个并发上限无效，%s", err.Error())
	}
	accounts, err := v.accounts.value()
	if err != nil {
		return i18n.F("同时使用数量无效，%s", err.Error())
	}
	rpm, err := strconv.Atoi(strings.TrimSpace(v.rpm))
	if err != nil || provider.CheckRPM(rpm) != nil {
		return i18n.F("每分钟请求数应为 0 到 %d 之间的整数", provider.MaxRPMLimit)
	}
	count, countErr := strconv.Atoi(strings.TrimSpace(v.windowCount))
	minutes, minutesErr := strconv.Atoi(strings.TrimSpace(v.windowMinutes))
	if countErr != nil || minutesErr != nil || provider.CheckWindow(count, minutes) != nil {
		return i18n.F("请求数应为 1 至 %d，窗口应为 1 至 %d 分钟。两项都填 0 可关闭限制。", provider.MaxWindowRequests, provider.MaxWindowMinutes)
	}
	sessions, err := strconv.Atoi(strings.TrimSpace(v.sessions))
	if err != nil || provider.CheckSessions(sessions) != nil {
		return i18n.F("活跃会话数应为 0 到 %d 之间的整数", provider.MaxSessionsLimit)
	}
	first, err := strconv.Atoi(strings.TrimSpace(v.first))
	if err != nil || first < 0 || first > provider.FirstTokenLongest {
		return i18n.F("首字等待时间应为 0 到 %d 秒", provider.FirstTokenLongest)
	}
	if !v.noQueue {
		length, err := strconv.Atoi(strings.TrimSpace(v.queue))
		if err != nil || length < 0 || length > provider.MaxQueueLimit {
			return i18n.F("排队数量应为 0 到 %d 之间的整数", provider.MaxQueueLimit)
		}
		seconds, err := strconv.Atoi(strings.TrimSpace(v.wait))
		if err != nil || provider.CheckQueue(length, seconds) != nil {
			return i18n.F("等待时间应为 0 到 %d 秒", provider.MaxQueueWait)
		}
		if p != nil {
			p.QueueLimit, p.QueueWait = length, seconds
		}
	}
	// Disabling the queue leaves its saved bounds intact, just like SetNoQueue.
	if p != nil {
		p.MaxConcurrency, p.MaxAccounts, p.NoQueue = requests, accounts, v.noQueue
		p.WindowRequests, p.WindowMinutes = count, minutes
		p.MaxRPM, p.MaxSessions, p.FirstToken = rpm, sessions, first
	}
	return ""
}

func (d *Manager) editTraffic(info ProviderInfo) {
	const title = "并发与排队"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := info.requestTarget()
		if err != nil {
			return nil, err
		}
		initial := trafficOf(live)
		draft := initial
		more := live.WindowRequests != 0 || live.WindowMinutes != 0 || live.MaxRPM != 0 || live.MaxSessions != 0 || live.FirstToken != 0
		kind, unit := "密钥", "把"
		if live.Account != nil {
			kind, unit = "账号", "个"
		}
		base := "默认"
		if live.IsPlugin() {
			base = "插件默认"
		}
		validate := func() string { return draft.limits(nil) }
		return &core.Sheet{Title: title, Saved: "已更新供应商并发与排队", Validate: validate, Dirty: func() bool { return draft.changed(initial) }, Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("供应商"), info.Name)
			widgets.Rule(c)
			draft.requests.row(c, "每"+unit+kind+"的并发请求", base, initial.inheritedRequests)
			note := i18n.T("不同模型和客户端共用此上限。")
			if initial.overrides > 0 {
				note += "\n" + i18n.F("已有 %d "+unit+kind+"使用独立上限，仍按各自设置执行。", initial.overrides)
			}
			providerHint(c, note)
			draft.accounts.row(c, "同时使用的"+kind, base, initial.inheritedAccounts)
			providerHint(c, "按路由顺序选取，其余"+kind+"留作备用。")
			widgets.SheetSwitch(c, "并发已满时排队", !draft.noQueue, false, func(v bool) { draft.noQueue = !v })
			if draft.noQueue {
				providerHint(c, "不等待空位，尝试其它可用成员。没有其它可用成员时返回 429。原排队上限会保留。")
			} else {
				ui.Row(c).FillWidth().Gap(14).Children(func() {
					widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "最多排队（个）", "0", &draft.queue) })
					widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "最长等待（秒）", "0", &draft.wait) })
				})
				providerHint(c, "每"+unit+kind+"单独排队。填 0 表示不限制对应的数量或时间。")
			}
			widgets.Action(c, "速率、会话与首字等待", func() { more = !more }).FillWidth().Height(40).MarginTop(9).PaddingX(8).Gap(8).Children(func() {
				widgets.Flex(widgets.Label(c, "速率、会话与首字等待", 14, widgets.Ink)).FontWeight(600)
				if more {
					widgets.Icon(c, "up", 15, widgets.Body)
				} else {
					widgets.Icon(c, "down", 15, widgets.Body)
				}
			})
			if more {
				ui.Row(c).FillWidth().Gap(14).Children(func() {
					widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "每分钟请求数", "0", &draft.rpm) })
					widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "活跃会话数", "0", &draft.sessions) })
				})
				providerHint(c, "每"+unit+kind+"分别计算。填 0 表示不限。")
				ui.Row(c).FillWidth().Gap(14).Children(func() {
					widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "窗口请求上限", "0", &draft.windowCount) })
					widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "滑动窗口（分钟）", "0", &draft.windowMinutes) })
				})
				providerHint(c, "每个账号或密钥独立计数，达到上限后改用其他可用成员。两项都填 0 可关闭限制。")
				providerField(c, "等待首字（秒）", "0", &draft.first)
				providerHint(c, "等待超过指定时间仍未收到流式回复时，网关会尝试其它可用"+kind+"。填 0 表示供应商不另设超时。")
			}
			widgets.Button(c, "恢复供应商默认值", false, func() {
				draft.requests, draft.accounts = concurrencyChoice{}, concurrencyChoice{}
				draft.queue, draft.wait, draft.noQueue = "0", "0", false
				draft.windowCount, draft.windowMinutes = "0", "0"
				draft.rpm, draft.sessions, draft.first = "0", "0", "0"
			}).MarginTop(14)
		}, Apply: func(ctx context.Context) (string, error) {
			keySettingsMu.Lock()
			defer keySettingsMu.Unlock()
			if err := ctx.Err(); err != nil {
				return "", err
			}
			current, err := info.requestTarget()
			if err != nil || trafficOf(current) != initial {
				return "", core.ErrChanged
			}
			if issue := draft.limits(current); issue != "" {
				return "", errors.New(issue)
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			// Apply the related settings in one Magpie write. Calling SetQueue
			// after SetAtOnce would allow a partially applied form.
			return "", providerSaveError(provider.Save(*current))
		}}, ctx.Err()
	})
}

func laneValue(p *provider.Provider, ref string) concurrencyChoice {
	if n, ok := p.AccountConcurrencyOf(ref); ok {
		return concurrencyOf(&n)
	}
	return concurrencyChoice{}
}

func laneLabel(p *provider.Provider, ref string, inherited int) string {
	if n, ok := p.AccountConcurrencyOf(ref); ok {
		return concurrencyText(n)
	}
	return i18n.F("%s（%s）", i18n.T("跟随供应商"), i18n.T(concurrencyText(inherited)))
}

func (d *Manager) editLane(target keyTarget, name string) {
	const title = "并发上限"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		p, err := target.prepareRouting(ctx)
		if err != nil {
			return nil, err
		}
		initial, base := laneValue(p, target.ref), p.Concurrency()
		draft := initial
		validate := func() string {
			if _, err := draft.value(); err != nil {
				return err.Error()
			}
			return ""
		}
		return &core.Sheet{Title: title, Back: true, Saved: "已更新并发上限", Validate: validate, Dirty: func() bool { return draft.changed(initial) }, Body: func(c *ui.Context) {
			target.heading(c, name)
			widgets.Rule(c)
			draft.row(c, "并发请求", "跟随供应商", base)
			providerHint(c, "来自不同模型、路由组和客户端的请求合并计算。选择「跟随供应商」会清除单独设置，排队方式始终跟随供应商。")
		}, Apply: func(ctx context.Context) (string, error) {
			next, err := draft.value()
			if err != nil {
				return "", err
			}
			keySettingsMu.Lock()
			defer keySettingsMu.Unlock()
			current, err := target.current(ctx)
			if err != nil {
				return "", err
			}
			if laneValue(current, target.ref) != initial || current.Concurrency() != base {
				return "", core.ErrChanged
			}
			return "", providerSaveError(provider.SetAccountConcurrency(current.ID, target.ref, next))
		}}, ctx.Err()
	})
}
