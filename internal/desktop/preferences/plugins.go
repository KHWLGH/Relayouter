package preferences

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var builtinViews = map[string]struct{ title, section, sub string }{
	"usage":     {"用量", "01-Usage", ""},
	"gateway":   {"网关", "Gateway", ""},
	"library":   {"资源库", "Library", ""},
	"artifacts": {"作品", "Artifacts", ""},
	"sessions":  {"会话", "Sessions", ""},
	"masking":   {"脱敏记录", "02-Requests", "脱敏记录"},
	"routing":   {"请求路由", "02-Requests", "请求路由"},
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
	if pages := d.PluginPages.Data; pages != nil {
		for _, page := range *pages {
			if !widgets.Matches(d.pluginFilter, page.Label(), page.Title, page.Key) {
				continue
			}
			if shown == 0 {
				widgets.SectionLabel(c, "扩展页面")
			}
			shown++
			widgets.Row(c.Key(page.Key), 46).Gap(10).Children(func() {
				widgets.Icon(c, "插件", 17, widgets.Body)
				widgets.Tip(c, widgets.Flex(widgets.Label(c, page.Label(), 14, widgets.Ink)).FontWeight(600), page.Title)
				if page.Slot == "provider" {
					widgets.Button(c, "选择供应商", false, func() { d.Host.Visit("03-Providers", "") })
				} else {
					if page.Slot != "" {
						widgets.Label(c, map[string]string{"usage": "用量面板", "agents": "Agent 面板", "settings": "设置面板"}[page.Slot], 12, widgets.Body)
					}
					widgets.IconButton(c, "next", "打开", false, func() { d.OpenPlugin(page, nil, nil) }).Label("打开插件 " + page.Label())
				}
			})
		}
	}
	for _, builtin := range []bool{false, true} {
		header := "已安装的扩展"
		if builtin {
			header = "内置功能"
		}
		for _, p := range v.plugins {
			if p.builtin != builtin || !widgets.Matches(d.pluginFilter, p.name, p.id) {
				continue
			}
			if header != "" {
				widgets.SectionLabel(c, header)
				header = ""
			}
			shown++
			d.pluginRow(c, p)
		}
	}
	if shown == 0 && !d.PluginPages.Busy {
		widgets.Empty(c, "没有匹配的插件")
	}
}

func (d *Editor) pluginRow(c *ui.Context, p extension) {
	busy := d.Saving || d.Settings.Busy
	widgets.Row(c.Key(p.id), 46).Gap(8).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, p.name, 14, widgets.Ink)).FontWeight(550), p.name)
		if !p.builtin {
			widgets.Quick(c, "trash", "卸载 "+p.name, func() {
				d.Host.PromptSheet(core.Confirmation("卸载插件", "卸载 "+p.name+"，同时断开该插件提供的 Agent。", "卸载", func() error {
					if err := p.current(); err != nil {
						return err
					}
					return provider.RemovePlugin(d.Ctx, p.id)
				}))
			}).Disabled(busy)
		}
		if p.builtin && p.enabled {
			for _, part := range p.parts {
				if v, ok := builtinViews[part.Key]; ok && part.Slot == "nav.page" {
					widgets.Button(c, v.title, false, func() { d.Host.Visit(v.section, v.sub) }).Label("打开" + v.title)
				}
			}
			tab, _, _ := strings.Cut(p.settings, " ")
			if category := map[string]string{"privacy": "隐私与安全", "models": "模型与路由", "network": "网络与共享", "otel": "网络与共享"}[tab]; category != "" {
				widgets.Quick(c, "Advanced", "设置 "+p.name, func() { d.OpenSettings(category) })
			}
		}
		if p.essential {
			widgets.Label(c, "核心组件", 12, widgets.Body)
			return
		}
		on := p.enabled
		ui.Switch(c.Key("开关"), &on).Label("启用 " + p.name).Disabled(busy).OnChange(func() {
			d.Host.ChangeAfter("已更新 "+p.name, func() error { return p.toggle(d.Ctx) }, nil)
		})
	})
	widgets.Rule(c)
}
