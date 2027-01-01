package preferences

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Use the same passive inspection for the overview, installed details and
// market. Only the installed detail may explicitly start a host.
type pluginInspection struct {
	pluginRuntimeSnapshot
	restrictions magpieapi.PluginRestrictions
	issue        string
}

func inspectInstalledPlugins() pluginInspection {
	rules, err := magpieapi.ReadPluginRestrictions()
	return pluginInspection{
		pluginRuntimeSnapshot: cachedPluginRuntime(), restrictions: rules, issue: core.ErrorText(err),
	}
}

func (s pluginInspection) info(e plugin.Entry) *pluginInfo {
	p := s.installedExtension(e)
	dir := plugin.Target(e.Spec)
	window, _ := plugin.Window(dir)
	middleware, _ := plugin.Middleware(dir)
	agent, _ := plugin.Agent(dir)
	privacy, _ := plugin.PrivacyDeclared(dir)
	i := &pluginInfo{
		installed: &p, version: plugin.Installed(e.Spec), window: window,
		hosted: !plugin.InMagpieOnly(dir), hookFile: plugin.Gateway(dir),
		middleware: middleware != "", agent: agent != "", privacy: privacy,
		autoUpdate: e.AutoUpdate, restrictions: s.restrictions,
	}
	if window != nil {
		i.permissionIssue = s.issue
	}
	if i.hosted {
		i.bunIssue = pluginBunIssue()
		if p.enabled {
			i.clashes = s.clashes[p.id]
		}
	}
	i.readPermissions(dir)
	return i
}

var pageReadLabels = map[string]string{
	"usage:summary":  "用量汇总",
	"usage:day":      "每日用量",
	"providers:list": "供应商列表",
}

func (i *pluginInfo) blocked(name string) bool {
	return i.permissionIssue != "" || i.restrictions.Blocks(i.installed.id, name)
}

func (i *pluginInfo) pageReads(localized bool) string {
	if i.window == nil || len(i.window.Reads) == 0 {
		return "无"
	}
	var allowed, denied []string
	for _, read := range i.window.Reads {
		label := read
		if localized {
			label = widgets.Fallback(pageReadLabels[read], read)
		}
		if i.blocked(read) {
			denied = append(denied, label)
		} else {
			allowed = append(allowed, label)
		}
	}
	var parts []string
	if len(allowed) > 0 {
		parts = append(parts, strings.Join(allowed, "、"))
	}
	if len(denied) > 0 {
		parts = append(parts, "已阻止 "+strings.Join(denied, "、"))
	}
	text := strings.Join(parts, "，")
	if !i.installed.enabled || i.installed.flagged {
		return "页面已停用，预设 " + text
	}
	return text
}

func (i *pluginInfo) dataAccess() string {
	var parts []string
	if i.window != nil {
		parts = append(parts, "插件选项")
		if len(i.window.Reads) > 0 {
			parts = append(parts, i.pageReads(true))
		}
	}
	if i.requestsSkills {
		parts = append(parts, "工具申请读取技能")
	}
	if i.hookFile != "" || i.middleware {
		parts = append(parts, "网关请求与响应")
	}
	if i.hosted || i.privacy {
		parts = append(parts, "本机文件")
	}
	if i.agent {
		parts = append(parts, "Agent 配置")
	}
	return widgets.Fallback(strings.Join(parts, "，"), "未发现读取声明")
}

func (i *pluginInfo) networkAccess() string {
	var parts []string
	if w := i.window; w != nil {
		if w.Page != nil && w.Page.Service != nil {
			parts = append(parts, "声明本机 HTTP 服务")
		} else {
			parts = append(parts, "静态页面直连受限")
		}
		links := "浏览器外链开启"
		if i.blocked(magpieapi.PageOpenURL) {
			links = "浏览器外链关闭"
		}
		parts = append(parts, links)
	}
	if i.hosted {
		parts = append(parts, "Bun 宿主可联网")
	}
	if i.privacy {
		parts = append(parts, "本机命令可能联网")
	}
	return widgets.Fallback(strings.Join(parts, "，"), "上游未提供独立联网开关")
}

func (i *pluginInfo) runtimeHooks() string {
	var parts []string
	if i.hookFile != "" {
		parts = append(parts, "请求钩子（Bun）")
	}
	if i.middleware {
		parts = append(parts, "网关中间件")
	}
	if i.agent {
		parts = append(parts, "Agent 接入")
	}
	if i.privacy {
		parts = append(parts, "隐私处理程序")
	}
	if i.window != nil && i.window.Page != nil && i.window.Page.KeepAlive {
		parts = append(parts, "页面常驻")
	}
	return widgets.Fallback(strings.Join(parts, "、"), "无显式声明")
}

func (i *pluginInfo) updateEntry() plugin.Entry {
	return plugin.Entry{Spec: i.installed.id, Off: !i.installed.enabled, AutoUpdate: i.autoUpdate}
}

func (i *pluginInfo) updateStatus() string {
	e := i.updateEntry()
	switch {
	case plugin.IsPath(e.Spec):
		return "本机来源，手动维护"
	case plugin.Pinned(e.Spec):
		return "版本已固定"
	}
	wanted := plugin.AutoUpdateWanted(e)
	status := "关闭"
	if wanted {
		status = "开启"
	}
	if e.AutoUpdate == "" {
		status = "默认" + status
	}
	if e.Off && wanted {
		status += "（停用期间已暂停）"
	}
	if plugin.IsGit(e.Spec) && plugin.GitPin(e.Spec) != "" {
		status += "，跟随固定提交"
	}
	return status
}

func (i *pluginInfo) setAutoUpdate(value string) error {
	e, err := i.installed.entry()
	if err != nil {
		return err
	}
	if e.AutoUpdate != i.autoUpdate || plugin.Installed(e.Spec) != i.version {
		return core.ErrChanged
	}
	return plugin.SetAutoUpdate(e.Spec, value)
}

func (i *pluginInfo) changePageAccess(d *Editor, name string, allow bool, changed func()) {
	p := i.installed
	var rules magpieapi.PluginRestrictions
	d.Host.ChangeAfter("已更新页面权限", func() error {
		if _, err := p.entry(); err != nil {
			return err
		}
		if plugin.Installed(p.id) != i.version {
			return core.ErrChanged
		}
		var err error
		rules, err = magpieapi.SetPluginPageAccess(p.id, name, allow)
		return err
	}, func() {
		i.restrictions = rules
		d.pluginChanged(p.id)
		changed()
	})
}

func (i *pluginInfo) permissionControls(c *ui.Context, d *Editor, refresh func()) {
	p := i.installed
	changed := func() {
		if refresh != nil {
			refresh()
		}
	}
	if i.window != nil {
		heading := "页面与面板权限"
		if !p.enabled || p.flagged {
			heading += "（已停用）"
		}
		widgets.SectionLabel(c, heading)
		if i.permissionIssue != "" {
			widgets.Paragraph(c, i.permissionIssue+"，已阻止页面读取和打开外链。")
		} else {
			for _, name := range i.window.Reads {
				title := "读取" + widgets.Fallback(pageReadLabels[name], name)
				widgets.SheetSwitch(c, title, !i.blocked(name), d.Saving || p.flagged, func(allow bool) {
					i.changePageAccess(d, name, allow, changed)
				})
				widgets.Rule(c)
			}
			widgets.SheetSwitch(c, "用浏览器打开外部链接", !i.blocked(magpieapi.PageOpenURL), d.Saving || p.flagged, func(allow bool) {
				i.changePageAccess(d, magpieapi.PageOpenURL, allow, changed)
			})
			widgets.Rule(c)
		}
		ui.Text(c, i18n.T("仅控制本机页面和面板的读取接口与浏览器外链。插件仍可访问自身选项，宿主与本机服务可自行联网。")).
			FillWidth().Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).MarginY(8)
	}
	e := i.updateEntry()
	if plugin.IsPath(p.id) || plugin.Pinned(p.id) {
		return
	}
	save := func(value string) {
		d.Host.ChangeAfter("已保存自动更新设置", func() error { return i.setAutoUpdate(value) }, func() {
			i.autoUpdate = value
			changed()
		})
	}
	widgets.SheetSwitch(c, "自动更新插件", plugin.AutoUpdateWanted(e), d.Saving, func(on bool) {
		value := plugin.AutoUpdateOff
		if on {
			value = plugin.AutoUpdateOn
		}
		save(value)
	})
	widgets.Rule(c)
	widgets.Row(c, 38).PaddingX(10).Children(func() {
		widgets.Flex(widgets.Label(c, i.updateStatus(), 13, widgets.Body))
		if e.AutoUpdate != "" {
			widgets.Button(c, "恢复默认", false, func() { save("") }).Disabled(d.Saving)
		}
	})
	if len(p.moved) > 0 {
		widgets.Paragraph(c, "接管的订阅仍可能要求更新到最低兼容版本。")
	}
}
