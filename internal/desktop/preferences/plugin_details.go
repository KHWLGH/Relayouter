package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// plugin.open shows package information above the caller. It cannot
// choose a local path, change options or install anything by messaging.
type pluginDetail struct {
	name   string
	info   core.Dataset[pluginInfo]
	readme core.Dataset[plugin.Page]
}

type pluginInfo struct {
	installed                       *extension
	version, publisher, description string
	window                          *plugin.WindowSpec
	hosted                          bool
}

func readPluginInfo(name string, exact bool) (*pluginInfo, error) {
	list, err := plugin.LoadNow()
	if err != nil {
		return nil, err
	}
	info := &pluginInfo{}
	for _, e := range list.Plugins {
		if exact && e.Spec != name {
			continue
		}
		if !exact && !pluginMatchesLink(e.Spec, name) {
			continue
		}
		p := installedExtension(e)
		info.installed = &p
		info.version = plugin.Installed(e.Spec)
		dir := plugin.Target(e.Spec)
		w, only := plugin.Window(dir)
		info.window, info.hosted = w, w != nil && !only
		_, summary, descriptions := plugin.PackageAbout(dir)
		info.description = widgets.Fallback(descriptions["zh"], summary)
		return info, nil
	}
	if exact {
		return nil, core.ErrChanged
	}
	if plugin.GitHubSpec(name) {
		info.publisher, _, _ = strings.Cut(strings.TrimPrefix(name, "github:"), "/")
	} else {
		npm := plugin.InfoCached([]string{name})[name]
		info.version, info.publisher, info.description = npm.Version, npm.Publisher, npm.Description
	}
	return info, nil
}

func pluginMatchesLink(spec, name string) bool {
	if plugin.NPMName(name) {
		return plugin.PackageName(spec) == name
	}
	return plugin.GitHubSpec(name) && githubPluginName(spec) == strings.ToLower(name)
}

func githubPluginName(spec string) string {
	if !plugin.IsGit(spec) {
		return ""
	}
	repo, _, _ := strings.Cut(strings.ToLower(spec), "#")
	for _, prefix := range []string{"github:", "git+https://github.com/", "https://github.com/", "git+ssh://git@github.com/", "git://github.com/"} {
		repo = strings.TrimPrefix(repo, prefix)
	}
	name := "github:" + strings.TrimSuffix(repo, ".git")
	if plugin.GitHubSpec(name) {
		return name
	}
	return ""
}

func (d *Editor) showPluginDetail(v *pluginView, name string) {
	v.closeDetail()
	detail := &pluginDetail{name: name}
	v.detail = detail
	v.update(false, d.Night, nil)
	core.LoadData(d.Runtime, &detail.info, false, func(context.Context) (*pluginInfo, error) {
		return readPluginInfo(name, false)
	})
	d.Win.Invalidate()
}

func (v *pluginView) closeDetail() {
	if v.detail != nil {
		core.DiscardData(&v.detail.info)
		core.DiscardData(&v.detail.readme)
		v.detail = nil
	}
}

func (d *Editor) pluginDetailBody(c *ui.Context, v *pluginView) {
	detail := v.detail
	widgets.Row(c, 44).Gap(10).Children(func() {
		widgets.Button(c, "返回插件", false, func() {
			v.closeDetail()
			v.update(!d.pluginHidden, d.Night, nil)
		})
		widgets.Heading(c, "插件详情")
	})
	widgets.ScrollPage(c, "插件详情", func() {
		widgets.Paragraph(c, detail.name)
		core.ShowData(func() { d.showPluginDetail(v, detail.name) }, c, &detail.info, func(c *ui.Context, info *pluginInfo) {
			info.render(c)
			if p := info.installed; p != nil {
				widgets.Button(c, "在插件管理中查看", false, func() { d.showInstalledPlugin(p) })
			} else {
				widgets.Paragraph(c, "此插件由当前页面推荐。请核对发布者和插件说明后再安装。")
				widgets.Button(c, "安装插件…", true, func() {
					d.confirmPluginInstall(marketItem{spec: detail.name, source: "页面推荐",
						npm: plugin.NPM{Version: info.version, Publisher: info.publisher}})
				}).Disabled(d.Saving)
			}
			detail.readmeBody(c, d)
		})
	})
}

func (d *Editor) showInstalledPlugin(p *extension) {
	d.pluginFilter = p.id
	d.Host.PromptSheet(nil)
	d.Host.Visit("Advanced", "插件")
}

func (i *pluginInfo) render(c *ui.Context) {
	if i.installed != nil {
		widgets.KeyValue(c, "安装状态", widgets.EnabledText(i.installed.enabled))
	}
	if i.version != "" {
		widgets.KeyValue(c, "版本", i.version)
	}
	if i.publisher != "" {
		widgets.KeyValue(c, "发布者", i.publisher)
	}
	if i.description != "" {
		widgets.Paragraph(c, i.description)
	}
	if w := i.window; w != nil {
		if p := w.Page; p != nil {
			widgets.KeyValue(c, "页面", widgets.Fallback(p.Titles["zh"], widgets.Fallback(p.Title, i.installed.name)))
			if target := builtinViews[p.Replaces].title; target != "" {
				widgets.KeyValue(c, "声明替换", target)
			}
			if p.KeepAlive {
				widgets.KeyValue(c, "离开页面后", "保持运行")
			}
		}
		for _, p := range w.Panels {
			widgets.KeyValue(c, panelSlots[p.Slot], widgets.Fallback(p.Titles["zh"], widgets.Fallback(p.Title, i.installed.name)))
		}
		for _, a := range w.Actions {
			menu := "供应商菜单"
			if a.Menu == "agent" {
				menu = "Agent 菜单"
			}
			widgets.KeyValue(c, menu, widgets.Fallback(a.Titles["zh"], widgets.Fallback(a.Title, i.installed.pageTitle)))
		}
		widgets.KeyValue(c, "页面读取权限", widgets.Fallback(strings.Join(w.Reads, "、"), "无"))
		if w.Hooks || i.hosted {
			widgets.Paragraph(c, "此插件还会在页面沙箱外运行本机代码，可访问本机文件。")
		}
	}
}

func (detail *pluginDetail) readmeBody(c *ui.Context, d *Editor) {
	load := func() {
		name := detail.name
		if p := detail.info.Data.installed; p != nil {
			name = plugin.Target(p.id)
		}
		core.LoadData(d.Runtime, &detail.readme, true, func(ctx context.Context) (*plugin.Page, error) {
			doc, err := plugin.ReadmeIn(ctx, name, "zh-CN")
			return &doc, err
		})
	}
	if detail.readme.Data == nil && !detail.readme.Busy && detail.readme.Issue == "" {
		widgets.Button(c, "查看插件说明", false, load).MarginTop(12)
		return
	}
	if detail.readme.Busy {
		widgets.Label(c, "正在读取插件说明…", 13, widgets.Body)
		return
	}
	core.ShowData(load, c, &detail.readme, func(c *ui.Context, p *plugin.Page) {
		widgets.Paragraph(c, widgets.Fallback(strings.TrimSpace(p.Readme), "插件没有提供说明"))
	})
}

func (d *Editor) pluginInfo(p extension) {
	d.Host.Prepare(p.name, func(context.Context) (*core.Sheet, error) {
		info, err := readPluginInfo(p.id, true)
		if err != nil {
			return nil, err
		}
		detail := &pluginDetail{name: p.id}
		detail.info.Data = info
		return &core.Sheet{Title: p.name, Body: func(c *ui.Context) {
			widgets.Paragraph(c, plugin.WithoutUser(p.id))
			widgets.Button(c, "编辑插件选项", false, func() { d.editPluginOptions(*info.installed) }).MarginY(8)
			info.render(c)
			detail.readmeBody(c, d)
		}, Dismiss: func() { core.DiscardData(&detail.readme) }}, nil
	})
}

func (p extension) entry() (plugin.Entry, error) {
	l, err := plugin.LoadNow()
	if err != nil {
		return plugin.Entry{}, err
	}
	for _, e := range l.Plugins {
		if e.Spec == p.id && e.Off != p.enabled {
			return e, nil
		}
	}
	return plugin.Entry{}, core.ErrChanged
}

func (p extension) saveOptions(previous map[string]any, text string) error {
	var options map[string]any
	if json.Unmarshal([]byte(text), &options) != nil || options == nil {
		return errors.New("请填写有效的 JSON 对象，使用 {} 清空选项")
	}
	entry, err := p.entry()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(previous, entry.Options) {
		return core.ErrChanged
	}
	if w, _ := plugin.Window(plugin.Target(p.id)); w != nil {
		return plugin.SetPageOptions(p.id, options)
	}
	return plugin.SetOptions(p.id, options)
}

func (d *Editor) editPluginOptions(p extension) {
	d.Host.Prepare("插件选项", func(context.Context) (*core.Sheet, error) {
		entry, err := p.entry()
		if err != nil {
			return nil, err
		}
		text := "{}"
		if entry.Options != nil {
			doc, err := json.MarshalIndent(entry.Options, "", "  ")
			if err != nil {
				return nil, err
			}
			text = string(doc)
		}
		return &core.Sheet{Title: "插件选项", Submit: "保存", Body: func(c *ui.Context) {
			widgets.Paragraph(c, p.name)
			widgets.Area(c, "JSON 对象 · 最多 1 MiB", &text, 180)
		}, Apply: func(context.Context) (string, error) {
			return p.id, p.saveOptions(entry.Options, text)
		}, Success: d.pluginChanged}, nil
	})
}
