package connections

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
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
	width := v.d.ContentWidth
	withKinds := len(l.kinds) > 2
	mediaOnly := l.kind != "" && l.kind != gatewayChat || len(l.models) > 0 && l.models[0].kind != ""
	narrow := width < 535 || withKinds && width < 685
	if mediaOnly {
		narrow = withKinds && width < 460
	}
	count := func() {
		if l.kind != "" || l.query != "" || l.mode != "" || mediaOnly {
			widgets.RawLabel(c, i18n.F("匹配 %d 个", len(l.copyIDs)), 12, widgets.Body)
			return
		}
		text := i18n.F("显示 %d / %d", l.shown, l.total)
		widgets.Tip(c, widgets.RawLabel(c, text, 12, widgets.Body), "隐藏后仍可按模型 ID 请求")
	}
	filters := func(room float32) {
		if withKinds {
			kindWidth := min(148, width*.37)
			widgets.SelectValue(c, "网关模型类型", l.kind, l.kinds, func(kind string) {
				l.kind, l.exact = kind, false
				if kind != "" && kind != gatewayChat {
					l.mode = ""
				}
				l.filter()
			}).Width(kindWidth)
			room -= kindWidth + 6
		}
		if mediaOnly {
			return
		}
		choose := func(mode string) { l.mode = mode; l.filter() }
		if widgets.FitsChoices(c, gatewayListModes, room) {
			widgets.ChoiceBar(c, "全局操作", l.mode, gatewayListModes, false, choose)
		} else {
			widgets.SelectValue(c, "全局操作", l.mode, gatewayListModes, choose).Width(min(128, width*.29))
		}
	}
	widgets.Row(c, 42).Gap(6).Children(func() {
		reset := func() { l.exact = false; l.filter() }
		visibilityField(c, "搜索全局模型", "清除全局模型搜索", "搜索模型、供应商或 Agent", &l.query, &l.focus, reset)
		if !narrow {
			filters(width - 372)
			count()
		}
		widgets.Quick(c, "copy", "复制匹配的模型 ID", func() {
			v.d.CopyText(strings.Join(l.copyIDs, "\n"))
			v.d.Tell(i18n.F("已复制 %d 个模型 ID", len(l.copyIDs)))
		}).Disabled(len(l.copyIDs) == 0)
		if !mediaOnly {
			widgets.Button(c, "批量", false, nil).Label(i18n.T("模型批量操作")).PopoverMenuButton(v.batchMenu).Disabled(v.busy || len(l.filtered) == 0 || l.models[l.filtered[0]].kind != "")
		}
	})
	if narrow {
		widgets.Row(c, 36).Gap(5).Children(func() {
			filters(width - 103)
			widgets.Flex(ui.Row(c))
			count()
		})
	}
	widgets.Rule(c)
	if len(l.filtered) == 0 {
		widgets.Empty(c, "没有匹配的网关模型")
		return
	}
	l.rows.Key = func(i int) any {
		id := l.display[i]
		if id < 0 {
			return "section:" + l.models[l.sections[-id-1].first].sectionKey()
		}
		m := l.models[id]
		return m.kind + ":" + m.ID
	}
	l.rows.KeepOffset = true
	widgets.List(c.Key("gateway-models"), &l.rows, len(l.display), func(index int) {
		i := l.display[index]
		if i < 0 {
			v.section(c, l.sections[-i-1])
			return
		}
		v.row(c, i, l.models[i])
	})
}

func (v gatewayModelView) section(c *ui.Context, g gatewayModelSection) {
	l := v.globalAgentModels
	m := l.models[g.first]
	name := m.Note
	if m.group != "" {
		name = "路由组"
	}
	if m.kind != "" {
		name = m.title
	}
	key := m.sectionKey()
	c = c.Key(key)
	widgets.Row(c, 30).PaddingX(7).Gap(6).Background(widgets.Soft).Children(func() {
		var row ui.Element
		if l.canFold(m) {
			row = widgets.Action(c, i18n.T("展开或折叠")+" "+name, func() {
				l.folded[key] = !l.folded[key]
				l.rebuild()
			}).Height(29)
		} else {
			row = ui.Row(c).Height(29).AlignItems(ui.Center)
		}
		widgets.Flex(row).Gap(6).Children(func() {
			if l.canFold(m) {
				icon := widgets.DownIcon
				if l.folded[key] {
					icon = foldedModelIcon
				}
				ui.Icon(c, icon).Size(13, 13).TextColor(widgets.Body)
			}
			if m.kind != "" {
				widgets.Flex(widgets.RawLabel(c, i18n.T(name)+" ("+widgets.Number(g.size)+")", 13, widgets.Ink)).FontWeight(600).TruncateMiddle()
				return
			}
			if m.group != "" {
				widgets.Icon(c, "路由组", 16, widgets.Body)
			} else {
				widgets.Brand(c, m.provider, m.icon, 16)
			}
			widgets.Flex(widgets.Label(c, name, 13, widgets.Ink)).FontWeight(600).TruncateMiddle()
			widgets.RawLabel(c, fmt.Sprintf("%d / %d", g.shown, g.size), 12, widgets.Body)
		})
		if m.kind != "" {
			path := gateway.MediaPaths[m.kind]
			label := "POST " + path
			if v.d.ContentWidth < 400 {
				label = path
			}
			widgets.RawTip(c, widgets.RawLabel(c, label, 12, widgets.Body).MaxWidthPercent(58).TruncateMiddle(), "POST "+path)
			widgets.Quick(c, "copy", "复制接口路径", func() { v.d.CopyText(path) }).Label(i18n.T("复制接口路径") + " " + path)
		}
	})
}

func (m globalAgentModel) media() string {
	var names []string
	if m.images {
		names = append(names, i18n.T("图片"))
	}
	if m.video {
		names = append(names, i18n.T("视频"))
	}
	if m.audio {
		names = append(names, i18n.T("音频"))
	}
	return strings.Join(names, " / ")
}

func (m globalAgentModel) details() string {
	lines := []string{m.Name}
	if m.Name != m.ID {
		lines = append(lines, m.ID)
	}
	lines = append(lines, i18n.T(m.Note))
	for _, item := range []struct{ name, value string }{
		{"上下文", widgets.ContextWindow(m.window)}, {"最大输出", widgets.ContextWindow(m.output)}, {"推理强度", m.efforts}, {"输入", m.media()},
	} {
		if item.value != "" {
			lines = append(lines, i18n.T(item.name)+"  "+item.value)
		}
	}
	if m.members != "" {
		ids := strings.Split(m.members, "\n")
		lines = append(lines, ids[:min(len(ids), 8)]...)
		if len(ids) > 8 {
			lines = append(lines, fmt.Sprintf("… +%d", len(ids)-8))
		}
	}
	return strings.Join(lines, "\n")
}

func (v gatewayModelView) row(c *ui.Context, i int, m globalAgentModel) {
	d := v.d
	open := func() {
		if m.group != "" {
			d.OpenRouteGroup(m.group)
		} else {
			if m.kind != "" {
				d.OpenProviderModel(m.provider, "")
				d.mediaQuery = m.model
			} else {
				d.OpenProviderModel(m.provider, m.model)
			}
		}
	}
	width := d.ContentWidth
	compact := width < 480
	h := float32(35)
	if compact {
		h = 44
	}
	widgets.Row(c.Key(m.kind+":"+m.ID), h).Gap(6).PaddingRight(5).Children(func() {
		label := "查看模型 " + m.ID
		if m.group != "" {
			label = "查看路由组 " + m.ID
		}
		widgets.RawTip(c, widgets.Flex(widgets.TextAction(c, label, open)).Height(h-2).Gap(8).Disabled(m.group != "" && d.DisabledPages.Groups), m.details()).Children(func() {
			color := widgets.Ink
			if m.kind != "" {
				if m.group != "" {
					widgets.Icon(c, "路由组", 16, widgets.Body)
				} else {
					widgets.Brand(c, m.provider, m.icon, 16)
				}
				note := i18n.T(m.Note)
				if m.Name != m.model && m.Name != m.ID {
					note = m.Name + " · " + note
				}
				if compact {
					widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
						widgets.RawLabel(c, m.ID, 13, color).FontWeight(600).TruncateMiddle()
						widgets.RawLabel(c, note, 12, widgets.Body).TruncateMiddle()
					})
				} else {
					widgets.Flex(widgets.RawLabel(c, m.ID, 13, color)).FontWeight(600).TruncateMiddle()
					widgets.RawLabel(c, note, 12, widgets.Body).MaxWidthPercent(38).TruncateMiddle()
				}
				return
			}
			if !m.listed() {
				color = widgets.Body
			}
			if compact {
				widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
					widgets.RawLabel(c, m.Name, 13, color).FontWeight(600).TruncateMiddle()
					if m.Name != m.ID {
						widgets.RawLabel(c, m.ID, 12, widgets.Body).TruncateMiddle()
					}
				})
			} else {
				// Reserve a consistent starting position for full gateway IDs,
				// even if a status or a capability is present in another row.
				line := widgets.RawLabel(c, m.Name, 13, color).FontWeight(600).TruncateMiddle()
				if m.Name != m.ID {
					line.Width(min(262, width*.28))
					widgets.Flex(widgets.RawLabel(c, m.ID, 12, widgets.Body)).TruncateMiddle()
				} else {
					widgets.Flex(line)
				}
			}
			switch {
			case m.usedBy != "":
				status := i18n.F("%s 在用", widgets.MagpieCaption(m.usedBy))
				widgets.RawTip(c, widgets.RawLabel(c, status, 12, widgets.Body).MaxWidthPercent(32).TruncateMiddle(), status)
			case m.unlisted:
				widgets.Tip(c, widgets.Label(c, "仅通过路由组", 12, widgets.Body).MaxWidthPercent(32), "由供应商或路由组的显示设置决定")
			case m.group != "" && strings.HasPrefix(m.ID, provider.AutoPrefix):
				widgets.Label(c, m.Note, 12, widgets.Body).MaxWidthPercent(32)
			}
			if width >= 680 {
				media := m.media()
				if media != "" {
					widgets.RawLabel(c, media, 12, widgets.Body).MaxWidthPercent(11).TruncateMiddle()
				}
				if m.efforts != "" {
					a, _, _ := strings.Cut(m.efforts, " / ")
					a = i18n.T(widgets.NameOf(effortLevels, a))
					if i := strings.LastIndex(m.efforts, " / "); i >= 0 {
						a += "–" + i18n.T(widgets.NameOf(effortLevels, m.efforts[i+3:]))
					}
					widgets.RawLabel(c, a, 12, widgets.Body).MaxWidthPercent(12).TruncateMiddle()
				}
			}
			if width >= 460 && m.window > 0 {
				window := widgets.ShortNum(m.window)
				if width >= 700 && m.output > 0 {
					window += " / " + widgets.ShortNum(m.output)
				}
				widgets.RawLabel(c, window, 12, widgets.Body)
			}
		})
		widgets.Quick(c, "copy", "复制网关模型 ID", func() { d.CopyText(m.ID) }).Label(i18n.T("复制网关模型 ID") + " " + m.ID)
		if m.group != "" {
			widgets.Quick(c, "next", "编辑路由组", open).Width(36).Disabled(d.DisabledPages.Groups)
			return
		}
		if m.kind != "" {
			return
		}
		on := m.listed()
		hint := "从所有 Agent 的模型列表中隐藏，保留按 ID 调用和路由组转发。正在使用的模型会保留。"
		if m.hidden {
			hint = "解除全局隐藏后，各 Agent 仍按自己的模型列表和供应商授权显示。"
		} else if m.unlisted {
			hint = "由供应商或路由组的显示设置决定"
		}
		widgets.Tip(c, widgets.Switch(c.Key("listed"), &on).Label(i18n.T("切换全局模型")+" "+m.ID).
			Disabled(v.busy || !m.writable()).OnChange(func() { v.apply(v.batch([]int{i}, m.hidden, false)) }), hint)
	})
}
