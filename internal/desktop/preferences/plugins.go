package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

var builtinViews = map[string]struct{ title, section, sub string }{
	"usage":     {"用量", "01-Usage", ""},
	"gateway":   {"网关", "Gateway", ""},
	"library":   {"资源库", "Library", ""},
	"artifacts": {"作品", "Artifacts", ""},
	"sessions":  {"会话", "Sessions", ""},
	"masking":   {"脱敏记录", "02-Requests", "脱敏记录"},
	"routing":   {"请求路由", "02-Requests", "请求路由"},
	"providers": {"供应商", "03-Providers", ""},
	"groups":    {"路由组", "03-Providers", "路由组"},
}

var builtinLabels = map[string]string{
	"budget": "网关密钥限额", "gateway": "网关管理", "groups": "模型路由组", "library": "资源库与作品",
	"middleware": "网关脚本扩展", "otel": "可观测性", "redact": "请求脱敏", "rotation": "路由策略",
	"routing": "路由追踪", "search": "联网搜索", "sessions": "会话管理", "tools": "插件工具",
	"usage": "用量与额度", "warmups": "预热与签到",
}

var panelSlots = map[string]string{
	"usage": "用量面板", "agents": "Agent 面板", "settings": "设置面板", "provider": "供应商面板",
}

func installedExtension(entry plugin.Entry) extension {
	name := widgets.Fallback(plugin.InstalledName(entry.Spec), plugin.PackageName(entry.Spec))
	p := extension{name: widgets.Fallback(name, plugin.Name(entry.Spec)), id: entry.Spec, enabled: !entry.Off}
	dir := plugin.Target(entry.Spec)
	win, _ := plugin.Window(dir)
	if win != nil && win.Page != nil {
		p.pageTitle = widgets.Fallback(win.Page.Titles["zh"], widgets.Fallback(win.Page.Title, p.name))
		return p
	}
	// A declared page with a missing entry is absent from the runtime list.
	// A provider or middleware plugin can legitimately have no UI at all.
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	var pkg struct {
		Magpie struct{ Page *json.RawMessage }
	}
	switch {
	case err != nil:
		if info, statErr := os.Stat(dir); statErr != nil || info.IsDir() {
			p.issue = "找不到插件清单，请重新安装"
		}
	case json.Unmarshal(data, &pkg) != nil:
		p.issue = "插件清单格式错误"
	case pkg.Magpie.Page != nil:
		p.issue = "页面入口无效，请检查插件目录中的 HTML 文件"
	}
	return p
}

func (d *Editor) uninstallPlugin(p extension, title string) {
	s := core.Confirmation("卸载插件", "卸载「"+title+"」及其提供的扩展功能，保留登录记录。", "卸载", func() error {
		_, err := p.entry()
		if err == nil {
			err = provider.RemovePlugin(d.Ctx, p.id)
		}
		// Magpie may have removed the plugin before a provider migration
		// failed. A failed sheet stays open and gets no automatic refresh.
		if err != nil {
			d.refreshPluginState()
		}
		return err
	})
	s.Success = func(string) { d.pluginChanged(p.id) }
	d.Host.PromptSheet(s)
}

func (d *Editor) refreshPluginState() {
	if d.Win != nil {
		d.Win.Update(func() {
			if d.Ctx.Err() == nil {
				d.LoadPluginPages(true)
				core.LoadData(d.Runtime, &d.Settings, true, ReadSettings)
			}
		})
	}
}

// Revoke old origins immediately, including keepAlive pages. Refresh the
// catalog here too when a linked install completes outside Plugins.
func (d *Editor) pluginChanged(spec string) {
	for _, v := range d.pluginViews {
		if v.frame.Page().Spec == spec {
			d.releasePlugin(v)
		}
	}
	if d.PluginPages.Data != nil {
		pages := slices.DeleteFunc(slices.Clone(*d.PluginPages.Data), func(p magpieapi.PluginPage) bool { return p.Spec == spec })
		d.PluginPages.Data = &pages
	}
	if d.Section != "Advanced" || d.Sub != "插件" {
		d.LoadPluginPages(true)
	}
}

func (p extension) toggle(ctx context.Context) error {
	if !p.builtin {
		if _, err := p.entry(); err != nil {
			return err
		}
		return provider.SetPluginOff(ctx, p.id, p.enabled)
	}
	if p.inUse {
		return errors.New("插件仍在使用中，请先停用关联功能")
	}
	// The local handler rechecks usage before writing even if the row is stale.
	return magpieapi.Local.Call(ctx, "plugins/builtin", nil, map[string]any{"id": p.id, "on": !p.enabled}, nil)
}

func (d *Editor) plugins(c *ui.Context, v *Configuration) {
	widgets.Row(c, 52).Gap(8).Children(func() {
		widgets.Flex(widgets.SearchField(c, "搜索插件", &d.pluginFilter, "搜索插件或页面"))
		widgets.Button(c, "插件市场", false, d.OpenPluginMarket).Disabled(d.Saving)
		widgets.IconButton(c, "plus", "安装插件", true, d.installPlugin).Disabled(d.Saving)
	})
	if v.pluginIssue != "" {
		widgets.Paragraph(c, v.pluginIssue)
	}
	if d.PluginPages.Issue != "" {
		widgets.LinkRow(c, "重新读取插件页面", d.PluginPages.Issue, func() { d.LoadPluginPages(true) })
	}
	shown := 0
	pages := make(map[string]magpieapi.PluginPage)
	panels := make(map[string][]magpieapi.PluginPage)
	if d.PluginPages.Data != nil {
		for _, page := range *d.PluginPages.Data {
			if page.Slot == "" {
				pages[page.Spec] = page
			} else {
				panels[page.Spec] = append(panels[page.Spec], page)
			}
		}
	}
	for _, builtin := range []bool{false, true} {
		header := "已安装的扩展"
		if builtin {
			header = "内置功能"
		}
		for _, p := range v.plugins {
			if p.builtin != builtin {
				continue
			}
			page := pages[p.id]
			if !widgets.Matches(d.pluginFilter, p.name, p.id, builtinLabels[p.id], p.pageTitle, page.Label(), page.Title, page.Key) &&
				!slices.ContainsFunc(panels[p.id], func(panel magpieapi.PluginPage) bool {
					return widgets.Matches(d.pluginFilter, panel.Label(), panel.Title, panel.Key)
				}) {
				continue
			}
			if header != "" {
				widgets.SectionLabel(c, header)
				header = ""
			}
			shown++
			d.pluginRow(c, p, page)
			if p.enabled {
				for _, panel := range panels[p.id] {
					d.pluginPanelRow(c, panel)
				}
			}
		}
	}
	if shown == 0 && !d.PluginPages.Busy {
		widgets.Empty(c, "没有匹配的插件")
	}
}

func (d *Editor) pluginPanelRow(c *ui.Context, panel magpieapi.PluginPage) {
	widgets.Row(c.Key(panel.Key), 42).PaddingLeft(16).Gap(8).Children(func() {
		widgets.Icon(c, "插件", 15, widgets.Body)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, panel.Label(), 14, widgets.Ink)), panel.Title)
		if panel.Slot == "provider" {
			widgets.Button(c, "选择供应商", false, func() { d.Host.Visit("03-Providers", "") })
			return
		}
		slot := panelSlots[panel.Slot]
		widgets.Label(c, slot, 12, widgets.Body)
		widgets.IconButton(c, "next", "打开", false, func() { d.OpenPlugin(panel, nil, nil) }).Label("打开插件 " + panel.Label())
	})
	widgets.Rule(c)
}

func (d *Editor) pluginRow(c *ui.Context, p extension, page magpieapi.PluginPage) {
	busy := d.Saving || d.Settings.Busy
	title, subtitle := p.name, p.issue
	if p.builtin {
		title = widgets.Fallback(builtinLabels[p.id], p.name)
		if p.inUse && !p.essential {
			subtitle = "使用中，请先停用关联功能"
		}
	} else if p.pageTitle != "" {
		title, subtitle = p.pageTitle, p.name
	}
	if p.enabled && page.Key != "" {
		title = page.Label()
		if target := builtinViews[page.Replaces].title; target != "" {
			subtitle = "替换" + target + " · " + p.name
		}
		if v := d.pluginViews[page.URL]; v != nil && v.busy {
			subtitle = "运行中 · " + p.name
		}
	}
	if title == subtitle {
		subtitle = ""
	}
	height := float32(46)
	if subtitle != "" {
		height = 56
	}
	widgets.Row(c.Key(p.id), height).Gap(8).Children(func() {
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			widgets.Tip(c, widgets.Label(c, title, 14, widgets.Ink).FontWeight(600), title)
			if subtitle != "" {
				widgets.Tip(c, widgets.Label(c, subtitle, 12, widgets.Body), subtitle)
			}
		})
		if !p.builtin {
			if p.enabled && page.Key != "" {
				if target, ok := builtinViews[page.Replaces]; ok {
					widgets.Button(c, "原生页", false, func() { d.Host.Visit(target.section, target.sub) }).Label("打开原生" + target.title)
				}
				widgets.IconButton(c, "next", "打开", false, func() { d.OpenPlugin(page, nil, nil) }).Label("打开插件 " + page.Label())
			}
			widgets.Quick(c, "details", "插件详情 "+title, func() { d.pluginInfo(p) }).Disabled(busy)
			widgets.Quick(c, "trash", "卸载 "+title, func() { d.uninstallPlugin(p, title) }).Disabled(busy)
		}
		if p.builtin && p.enabled {
			if v, ok := builtinViews[p.opens]; ok {
				widgets.Button(c, v.title, false, func() { d.Host.Visit(v.section, v.sub) }).Label("打开" + v.title)
			}
			for _, part := range p.parts {
				if v, ok := builtinViews[part.Key]; ok && part.Slot == "nav.page" {
					widgets.Button(c, v.title, false, func() { d.Host.Visit(v.section, v.sub) }).Label("打开" + v.title)
				}
			}
			tab, _, _ := strings.Cut(p.settings, " ")
			if tab == "otel" {
				field := SettingLabels[tab]
				widgets.Quick(c, "Advanced", "设置 "+title, func() { d.FindSetting(field.Category, field.Title) })
			} else if category := map[string]string{"privacy": "隐私与安全", "models": "模型与路由", "network": "网络与共享"}[tab]; category != "" {
				widgets.Quick(c, "Advanced", "设置 "+title, func() { d.OpenSettings(category) })
			}
		}
		if p.essential {
			widgets.Label(c, "核心组件", 12, widgets.Body)
			return
		}
		on := p.enabled
		widgets.Switch(c.Key("开关"), &on).Label("启用 " + title).Disabled(busy || p.inUse).OnChange(func() {
			d.Host.ChangeAfter("已更新 "+title, func() error { return p.toggle(d.Ctx) }, func() {
				if !p.builtin {
					d.pluginChanged(p.id)
				}
			})
		})
	})
	widgets.Rule(c)
}
