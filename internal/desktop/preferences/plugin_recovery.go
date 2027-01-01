package preferences

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type pluginPermissions struct {
	editor       *Editor
	query, scope string
	items        core.Dataset[[]*pluginInfo]
}

func readPluginPermissions(ctx context.Context) (*[]*pluginInfo, error) {
	list, err := plugin.LoadChecked()
	if err != nil {
		return nil, err
	}
	snapshot := inspectInstalledPlugins()
	items := make([]*pluginInfo, 0, len(list.Plugins))
	for _, entry := range list.Plugins {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items = append(items, snapshot.info(entry))
	}
	return &items, ctx.Err()
}

func (d *Editor) openPluginPermissions(query string) {
	const title = "权限与恢复"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		items, err := readPluginPermissions(ctx)
		if err != nil {
			return nil, err
		}
		m := &pluginPermissions{editor: d, query: query}
		m.items.Data = items
		return &core.Sheet{
			Title: title, Width: 620, Back: true, FullBody: m.body,
			Dismiss: func() { core.DiscardData(&m.items) },
		}, nil
	})
}

func (m *pluginPermissions) reload() {
	if m.items.Data != nil {
		core.LoadData(m.editor.Runtime, &m.items, true, readPluginPermissions)
	}
}

func (i *pluginInfo) problem() string {
	p := i.installed
	switch {
	case p.advisory != "":
		return p.advisory
	case p.issue != "":
		return p.issue
	case i.permissionIssue != "":
		return i.permissionIssue + "，页面读取和外链已阻止"
	case p.lastError != "":
		return "上次" + p.lastError
	case len(i.clashes) > 0:
		return "上次加载发现供应商冲突，可在插件详情中选择服务插件"
	case p.enabled && i.hosted:
		return i.bunIssue
	}
	return ""
}

func (m *pluginPermissions) body(c *ui.Context) {
	widgets.Row(c, 54).Gap(6).Children(func() {
		pluginSearch(c, "搜索已安装插件", &m.query, "搜索已安装插件", nil)
		for _, tab := range []string{"", "异常", "已停用"} {
			widgets.TabButton(c, widgets.Fallback(tab, "全部"), m.scope == tab, func() {
				m.scope = tab
			})
		}
		widgets.Quick(c, "内容检查", "离线检查全部已安装插件", m.editor.scanAllPlugins).Disabled(m.items.Busy || m.editor.Saving)
		widgets.Quick(c, "refresh", "刷新权限与状态", m.reload).Disabled(m.items.Busy || m.editor.Saving)
	})
	if m.items.Issue != "" {
		widgets.LinkRow(c, "重新读取", m.items.Issue, m.reload)
		return
	}
	if m.items.Busy || m.items.Data == nil {
		widgets.Empty(c, "正在读取插件…")
		return
	}
	ui.Text(c, i18n.T("页面权限仅在本机 Relayouter 生效。宿主联网和运行时钩子无法单独关闭。")).
		FillWidth().Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).MarginBottom(10)
	widgets.Rule(c)
	query := strings.TrimSpace(m.query)
	widgets.ScrollPage(c, "插件权限 "+m.scope+"/"+query, func() {
		count := 0
		for _, item := range *m.items.Data {
			p := item.installed
			if m.scope == "异常" && item.problem() == "" || m.scope == "已停用" && p.enabled {
				continue
			}
			listing := pluginListing{extension: *p}
			if !listing.matches(query) {
				continue
			}
			m.row(c.Key(p.id), item)
			widgets.Rule(c)
			count++
		}
		if count == 0 {
			switch {
			case len(*m.items.Data) == 0:
				pluginEmpty(c, "尚未安装第三方插件", "浏览插件市场", m.editor.OpenPluginMarket)
			case query != "":
				pluginEmpty(c, "没有匹配的插件", "清空搜索", func() { m.query = "" })
			case m.scope == "异常":
				widgets.Empty(c, "暂无异常记录")
			default:
				widgets.Empty(c, "暂无已停用的插件")
			}
		}
	})
}

func (m *pluginPermissions) row(c *ui.Context, i *pluginInfo) {
	d := m.editor
	p := i.installed
	title := p.title()
	widgets.Row(c, 54).Gap(10).Children(func() {
		pluginMark(c, p.icon, "插件")
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			widgets.Tip(c, widgets.Label(c, title, 14, widgets.Ink).FillWidth().FontWeight(650), title)
			spec := plugin.WithoutUser(p.id)
			if spec != title {
				widgets.Tip(c, widgets.Label(c, spec, 12, widgets.Body).FillWidth(), spec)
			}
		})
		widgets.Label(c, widgets.EnabledText(p.enabled), 12, widgets.Body).Shrink(0)
		widgets.Button(c, "管理", false, func() {
			d.openPluginInfo(*p, m.reload)
		}).Label(i18n.T("管理权限 ") + title).Shrink(0).Disabled(d.Saving)
		verb := "停用"
		if !p.enabled {
			verb = "恢复"
		}
		widgets.Button(c, verb, false, func() {
			d.changePluginState(*p, title, m.reload)
		}).Label(i18n.T(verb) + " " + title).Shrink(0).Disabled(d.Saving || p.flagged && !p.enabled)
	})
	fact := func(label, value string) {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(10).PaddingY(3).Children(func() {
			widgets.Label(c, label, 13, widgets.Body).Width(76).Shrink(0)
			widgets.Flex(ui.Text(c, i18n.T(value))).Font(c.Theme().Font).FontSize(13).TextColor(widgets.Ink)
		})
	}
	if issue := i.problem(); issue != "" {
		fact("异常", issue)
	}
	fact("数据读取", i.dataAccess())
	fact("网络相关", i.networkAccess())
	fact("运行时钩子", i.runtimeHooks())
	fact("自动更新", i.updateStatus())
	ui.Box(c).Height(10)
}
