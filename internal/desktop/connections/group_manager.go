package connections

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// The disk image includes hidden records. The live list includes automatic
// groups and the current members of templates and patterns. Compare both
// before a write so a change to either cannot invalidate the review.
type groupRoster struct {
	stored, live []provider.Group
	order, skip  []string
	auto, single bool
	sources      []widgets.NamedValue
	refs         map[string]string
}

func readGroupRoster(ctx context.Context) (*groupRoster, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer filememo.Hold()()
	defer provider.Hold()()
	stored, err := provider.StoredGroups()
	if err != nil {
		return nil, errors.New("无法读取路由组配置，请检查供应商文件")
	}
	order, err := provider.StoredGroupOrder()
	if err != nil {
		return nil, err
	}
	v := &groupRoster{stored: stored, live: provider.Groups(), order: order, skip: provider.AutoGroupSkip(), auto: provider.AutoGroupsOn(), single: provider.AutoGroupsOfOneOn()}
	v.refs = make(map[string]string, len(v.live))
	for _, g := range v.live {
		v.refs[g.ID] = g.Ref()
	}
	seen := map[string]bool{}
	for _, p := range provider.All() {
		if seen[p.ID] || p.Forgot || p.Hidden {
			continue
		}
		v.sources = append(v.sources, widgets.NamedValue{Value: p.ID, Name: widgets.Fallback(p.Name, p.ID)})
		seen[p.ID] = true
	}
	for _, id := range v.skip {
		if !seen[id] {
			v.sources = append(v.sources, widgets.NamedValue{Value: id, Name: id + "（暂不可用）"})
		}
	}
	return v, ctx.Err()
}

func (v *groupRoster) verify(ctx context.Context) error {
	now, err := readGroupRoster(ctx)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(v, now) {
		return core.ErrChanged
	}
	return ctx.Err()
}

func (v *groupRoster) visible() []provider.Group {
	var out []provider.Group
	for _, g := range v.live {
		if !g.Hidden {
			out = append(out, g)
		}
	}
	return out
}

func (d *Manager) OpenGroupManager() {
	d.Host.Prepare("路由组管理", func(ctx context.Context) (*core.Sheet, error) {
		v, err := readGroupRoster(ctx)
		if err != nil {
			return nil, err
		}
		cfg, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		return d.groupManagerSheet(v, defaultsOf(&cfg)), ctx.Err()
	})
}

func (d *Manager) groupManagerSheet(v *groupRoster, defaults groupDefaults) *core.Sheet {
	var own, auto int
	visible := v.visible()
	for _, g := range visible {
		if g.Auto {
			auto++
		} else {
			own++
		}
	}
	var removed []string
	for _, g := range v.stored {
		if g.Hidden {
			removed = append(removed, g.ID)
		}
	}
	return &core.Sheet{Title: "路由组管理", Back: true, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "路由组", "分组与排序", i18n.F("自定义 %d 组，自动发现 %d 组", own, auto), i18n.F("共 %d 组", len(visible)))
		widgets.SheetLink(c, "调整组顺序", "影响客户端模型列表", func() {
			d.Host.PromptSheet(v.orderSheet())
		}).Disabled(len(visible) < 2)
		widgets.SheetLink(c, "批量移除", "选择并预览影响", func() {
			d.Host.PromptSheet(v.removeSheet(d))
		}).Disabled(len(visible) == 0)
		widgets.SheetLink(c, "已移除的自动组", i18n.F("%d 个", len(removed)), func() {
			d.Host.PromptSheet(v.removedSheet(d, removed))
		}).Disabled(len(removed) == 0)
		widgets.FormSection(c, "自动发现", "将不同供应商提供的同款模型合并为一组。手动创建或修改过的组保留各自设置。")
		widgets.SheetSwitch(c, "自动创建路由组", v.auto, false, func(on bool) {
			d.reviewGroupChange(v, groupChange{op: discoveryChange, on: on})
		})
		widgets.SheetSwitch(c, "也为单个来源创建组", v.single, !v.auto, func(on bool) {
			d.reviewGroupChange(v, groupChange{op: singleSourceChange, on: on})
		})
		widgets.SheetLink(c, "排除供应商", i18n.F("已排除 %d 家", len(v.skip)), func() {
			d.Host.PromptSheet(v.skipSheet(d))
		}).Disabled(len(v.sources) == 0)
		widgets.FormSection(c, "路由默认值", "适用于未单独设置这些选项的组。")
		widgets.SheetLink(c, "等待与限流", defaults.summary(), func() {
			d.Host.PromptSheet(defaults.sheet())
		})
	}}
}

func (v *groupRoster) removedSheet(d *Manager, ids []string) *core.Sheet {
	return &core.Sheet{Title: "已移除的自动组", Back: true, Body: func(c *ui.Context) {
		providerHint(c, "恢复后允许 Magpie 再次发现此组。只有开启自动发现且模型来源符合条件时，组才会重新出现。此操作不会找回已删除的自定义规则。")
		groupRows(c, "搜索已移除组", len(ids), func(i int) string { return ids[i] }, func(i int) {
			id := ids[i]
			widgets.SheetLink(c, id, "恢复发现", func() {
				d.Host.PromptSheet(&core.Sheet{Title: "恢复自动发现", Submit: "恢复发现", Back: true, Saved: "已允许重新发现 " + id, Body: func(c *ui.Context) {
					widgets.DetailHeader(c, "路由组", id, "保留其他组的设置", "")
					if !v.auto {
						providerHint(c, "目前未开启自动发现，恢复后仍需在路由组管理中开启。")
					}
				}, Apply: func(ctx context.Context) (string, error) {
					groupWriteMu.Lock()
					defer groupWriteMu.Unlock()
					if err := v.verify(ctx); err != nil {
						return "", err
					}
					return "", provider.ShowGroup(id)
				}})
			})
		})
	}}
}

type groupDefaults struct {
	first, wait int
	sink        bool
}

func defaultsOf(s *settings.Settings) groupDefaults {
	return groupDefaults{s.GroupFirstToken, s.GroupPatience, s.GroupSink}
}

func (v groupDefaults) summary() string {
	first, wait := i18n.T("首字不限时"), i18n.T("繁忙不等待")
	if v.first > 0 {
		first = i18n.F("首字 %d 秒", v.first)
	}
	if v.wait >= 0 {
		n := v.wait
		if n == 0 {
			n = provider.PatienceDefault
		}
		wait = i18n.F("繁忙 %d 秒", n)
	}
	return first + i18n.T("，") + wait
}

func (v groupDefaults) sheet() *core.Sheet {
	first, sink := strconv.Itoa(v.first), v.sink
	wait := waitFor(v.wait)
	if v.wait == 0 {
		wait.seconds = strconv.Itoa(provider.PatienceDefault)
	}
	dirty := func() bool {
		return first != strconv.Itoa(v.first) || wait.mode != waitFor(v.wait).mode || wait.mode == "custom" && wait.seconds != strconv.Itoa(v.wait) || sink != v.sink
	}
	parse := func() (groupDefaults, string) {
		n, err := strconv.Atoi(strings.TrimSpace(first))
		if err != nil || n < 0 {
			return v, "首个词元超时应为非负整数秒数，0 表示不限时"
		}
		sec := wait.value(provider.PatienceOff)
		if wait.mode == "custom" && (sec < 1 || sec > provider.PatienceLongest) {
			return v, i18n.F("请填写 1 至 %d 秒的等待时间", provider.PatienceLongest)
		}
		return groupDefaults{n, sec, sink}, ""
	}
	return &core.Sheet{Title: "等待与限流", Back: true, Saved: "已更新路由组默认值", Dirty: dirty, Validate: func() string { _, hint := parse(); return hint }, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "clock", "路由组默认值", v.summary(), "")
		providerHint(c, "已在「编辑路由组 → 高级设置」中单独指定的项目保持原值。")
		widgets.Input(c, "首个词元超时（秒）", "0 表示不限时", &first)
		providerHint(c, "流式请求超过时限仍未返回内容时，尝试下一位成员。")
		widgets.FormSection(c, "所有成员繁忙时", "")
		widgets.ChoiceTabs(c, "默认繁忙等待", wait.mode, []widgets.NamedValue{{Name: i18n.F("默认 %d 秒", provider.PatienceDefault)}, {Value: "off", Name: "不等待"}, {Value: "custom", Name: "自定义"}}, func(x string) { wait.mode = x })
		if wait.mode == "custom" {
			widgets.Input(c, "默认等待秒数", i18n.F("1 至 %d", provider.PatienceLongest), &wait.seconds)
		}
		widgets.SheetSwitch(c, "触发限流后将成员移至末尾", sink, false, func(on bool) { sink = on })
		if draft, hint := parse(); hint == "" && dirty() {
			widgets.KeyValue(c, "保存后", draft.summary())
		}
	}, Apply: func(ctx context.Context) (string, error) {
		next, hint := parse()
		if hint != "" {
			return "", errors.New(hint)
		}
		groupWriteMu.Lock()
		defer groupWriteMu.Unlock()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		s, err := settings.LoadChecked()
		if err != nil {
			return "", err
		}
		if defaultsOf(&s) != v {
			return "", core.ErrChanged
		}
		if next == v {
			return "", nil
		}
		return "", settings.SetGroupDefaults(next.sink, next.first, next.wait)
	}}
}
