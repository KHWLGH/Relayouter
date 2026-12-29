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
	"github.com/yetone/magpie/internal/pluginrt"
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

func installedExtension(entry plugin.Entry) extension {
	name := widgets.Fallback(plugin.InstalledName(entry.Spec), plugin.PackageName(entry.Spec))
	p := extension{name: widgets.Fallback(name, plugin.Name(entry.Spec)), id: entry.Spec, enabled: !entry.Off}
	dir := plugin.Target(entry.Spec)
	win, _ := plugin.Window(dir)
	if win != nil && win.Page != nil {
		p.pageTitle = widgets.Fallback(win.Page.Titles["zh"], win.Page.Title)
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

func (d *Editor) installPlugin() {
	var spec string
	d.Host.PromptSheet(&core.Sheet{Title: "安装插件", Submit: "安装", Body: func(c *ui.Context) {
		widgets.Input(c, "插件来源", "包名、仓库地址或本机目录", &spec)
	}, Apply: func(ctx context.Context) (string, error) {
		if strings.TrimSpace(spec) == "" {
			return "", errors.New("请填写插件来源")
		}
		_, err := plugin.Add(ctx, strings.TrimSpace(spec))
		return "", err
	}})
}

func (p extension) current() error {
	l, err := plugin.LoadNow()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(l.Plugins, func(e plugin.Entry) bool { return e.Spec == p.id && e.Off != p.enabled }) {
		return core.ErrChanged
	}
	return nil
}

func (p extension) toggle(ctx context.Context) error {
	if !p.builtin {
		if err := p.current(); err != nil {
			return err
		}
		return provider.SetPluginOff(ctx, p.id, p.enabled)
	}
	if err := pluginrt.Set(p.id, !p.enabled); err != nil {
		return err
	}
	composed, err := pluginrt.Refresh()
	if err != nil {
		return err
	}
	for _, v := range composed {
		if v.ID == p.id && v.Enabled == p.enabled {
			return errors.New("插件仍在使用中，请先停用关联功能")
		}
	}
	return nil
}

func (d *Editor) plugins(c *ui.Context, v *Configuration) {
	widgets.Row(c, 52).Gap(12).Children(func() {
		widgets.Flex(widgets.SearchField(c, "搜索插件", &d.pluginFilter, "搜索插件或页面"))
		widgets.IconButton(c, "plus", "安装插件", true, d.installPlugin)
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
		slot := map[string]string{"usage": "用量面板", "agents": "Agent 面板", "settings": "设置面板"}[panel.Slot]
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
	} else if p.pageTitle != "" {
		title, subtitle = p.pageTitle, p.name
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
				widgets.IconButton(c, "next", "打开", false, func() { d.OpenPlugin(page, nil, nil) }).Label("打开插件 " + page.Label())
			}
			widgets.Quick(c, "trash", "卸载 "+title, func() {
				d.Host.PromptSheet(core.Confirmation("卸载插件", "卸载「"+title+"」及其提供的扩展功能。", "卸载", func() error {
					if err := p.current(); err != nil {
						return err
					}
					return provider.RemovePlugin(d.Ctx, p.id)
				}))
			}).Disabled(busy)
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
			if category := map[string]string{"privacy": "隐私与安全", "models": "模型与路由", "network": "网络与共享", "otel": "网络与共享"}[tab]; category != "" {
				widgets.Quick(c, "Advanced", "设置 "+title, func() { d.OpenSettings(category) })
			}
		}
		if p.essential {
			widgets.Label(c, "核心组件", 12, widgets.Body)
			return
		}
		on := p.enabled
		ui.Switch(c.Key("开关"), &on).Label("启用 " + title).Disabled(busy).OnChange(func() {
			d.Host.ChangeAfter("已更新 "+title, func() error { return p.toggle(d.Ctx) }, nil)
		})
	})
	widgets.Rule(c)
}
