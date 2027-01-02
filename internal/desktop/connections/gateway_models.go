package connections

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var gatewayListModes = []widgets.NamedValue{{Name: "全部"}, {Name: "已显示", Value: "shown"}, {Name: "已隐藏", Value: "hidden"}}

type gatewayModelView struct {
	*globalAgentModels
	d      *Manager
	detect detectAgents
	busy   bool
}

func (v gatewayModelView) apply(next *globalAgentModels) {
	if v.busy || len(next.selected) == 0 {
		return
	}
	message := "已对所有 Agent 隐藏所选模型"
	if next.restore {
		message = "已解除所选模型的全局隐藏"
	}
	ctx, detect := v.d.Ctx, v.detect
	v.d.Host.Change(message, func() error { _, err := next.save(ctx, detect); return err })
}

func (v gatewayModelView) batchMenu(menu *ui.Menu) {
	for _, opt := range []struct {
		name             string
		restore, grouped bool
	}{
		{"隐藏匹配的路由组成员", false, true},
		{"隐藏匹配的模型", false, false},
		{"恢复匹配的模型", true, false},
	} {
		next := v.batch(v.filtered, opt.restore, opt.grouped)
		if menu.Item(i18n.T(opt.name)).Trailing(widgets.Number(len(next.selected))).Disabled(len(next.selected) == 0).Chosen() {
			v.apply(next)
		}
	}
}

func (v gatewayModelView) view(c *ui.Context) {
	l := v.globalAgentModels
	d := v.d
	widgets.Row(c, 42).Gap(6).Children(func() {
		visibilityField(c, "搜索全局模型", "清除全局模型搜索", "搜索模型、供应商或 Agent", &l.query, &l.focus, l.filter)
		choose := func(mode string) { l.mode = mode; l.filter() }
		if widgets.FitsChoices(c, gatewayListModes, d.ContentWidth-245) {
			widgets.ChoiceBar(c, "全局操作", l.mode, gatewayListModes, false, choose)
		} else {
			widgets.SelectValue(c, "全局操作", l.mode, gatewayListModes, choose).MaxWidthPercent(33)
		}
		widgets.Button(c, "批量", false, nil).Label(i18n.T("模型批量操作")).PopoverMenuButton(v.batchMenu).Disabled(v.busy || len(l.filtered) == 0)
	})
	widgets.Row(c, 30).Gap(8).Children(func() {
		widgets.Label(c, i18n.F("显示 %d / %d", len(l.models)-l.hidden, len(l.models)), 13, widgets.Ink).FontWeight(600)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, "隐藏后仍可按模型 ID 请求", 13, widgets.Body)).TextAlign(ui.End), "解除全局隐藏后，各 Agent 仍按自己的模型列表和供应商授权显示。")
	})
	widgets.Rule(c)
	if len(l.filtered) == 0 {
		widgets.Empty(c, "没有匹配的网关模型")
		return
	}
	l.rows.Key = func(i int) any { return l.models[l.filtered[i]].ID }
	l.rows.KeepOffset = true
	widgets.List(c.Key("gateway-models"), &l.rows, len(l.filtered), func(index int) {
		i := l.filtered[index]
		m := l.models[i]
		if index == 0 || m.provider != l.models[l.filtered[index-1]].provider {
			widgets.Row(c, 30).Gap(7).PaddingX(5).Background(widgets.Soft).Children(func() {
				name := m.Note
				if m.group != "" {
					name = "路由组"
					widgets.Icon(c, "路由组", 16, widgets.Ink)
				} else {
					widgets.Brand(c, m.provider, m.icon, 17)
				}
				widgets.Flex(widgets.Label(c, name, 13, widgets.Ink)).FontWeight(600).TruncateMiddle()
			})
		}
		v.row(c, i, m)
		widgets.Rule(c)
	})
}

func (v gatewayModelView) row(c *ui.Context, i int, m globalAgentModel) {
	d := v.d
	open := func() {
		if m.group != "" {
			d.OpenRouteGroup(m.group)
		} else {
			d.OpenProviderModel(m.provider, m.model)
		}
	}
	widgets.Row(c.Key(m.ID), 51).Gap(6).Children(func() {
		label := "查看模型 " + m.ID
		if m.group != "" {
			label = "查看路由组 " + m.ID
		}
		widgets.RawTip(c, widgets.Flex(widgets.TextAction(c, label, open)).Height(47).Gap(5).Disabled(m.group != "" && d.DisabledPages.Groups), m.Name+"\n"+m.ID+"\n"+m.Note).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.RawLabel(c, m.Name, 14, widgets.Ink).FontWeight(600).TruncateMiddle()
				widgets.RawLabel(c, m.ID, 12, widgets.Body).TruncateMiddle()
			})
			if d.ContentWidth >= 505 && m.window != "" {
				widgets.RawLabel(c, m.window, 12, widgets.Body)
			}
		})
		switch {
		case m.usedBy != "":
			status := i18n.F("%s 在用", widgets.MagpieCaption(m.usedBy))
			widgets.RawTip(c, widgets.RawLabel(c, status, 13, widgets.Body).MaxWidthPercent(30).TruncateMiddle(), status)
		case m.group != "":
			widgets.Label(c, m.Note, 13, widgets.Body).MaxWidthPercent(30)
		case m.unlisted && !m.hidden:
			widgets.Tip(c, widgets.Label(c, "仅通过路由组", 13, widgets.Body).MaxWidthPercent(30), "由供应商或路由组的显示设置决定")
		}
		widgets.Quick(c, "copy", "复制网关模型 ID", func() { d.CopyText(m.ID) }).Label(i18n.T("复制网关模型 ID") + " " + m.ID)
		if m.group != "" {
			widgets.Quick(c, "next", "编辑路由组", open).Disabled(d.DisabledPages.Groups)
			return
		}
		on := m.listed()
		hint := "从所有 Agent 的模型列表中隐藏，保留按 ID 调用和路由组转发。正在使用的模型会保留。"
		if m.hidden {
			hint = "解除全局隐藏后，各 Agent 仍按自己的模型列表和供应商授权显示。"
		}
		if m.unlisted {
			hint = "由供应商或路由组的显示设置决定"
		}
		widgets.Tip(c, widgets.Switch(c.Key("listed"), &on).Label(i18n.T("切换全局模型")+" "+m.ID).
			Disabled(v.busy || !m.writable()).OnChange(func() { v.apply(v.batch([]int{i}, m.hidden, false)) }), hint)
	})
}
