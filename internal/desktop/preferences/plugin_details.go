package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// plugin.open shows package information above the caller. It cannot
// choose a local path, change options or install anything by messaging.
type pluginDetail struct {
	name        string
	info        core.Dataset[pluginInfo]
	readme      core.Dataset[plugin.Page]
	document    pluginDocument
	canCheck    bool
	runtime     core.Dataset[pluginRuntimeReport]
	refresh     func()
	switches    []pluginProviderSwitch
	switchIssue string
}

type pluginInfo struct {
	installed                       *extension
	server                          library.PluginServer
	serverScope                     string
	version, publisher, description string
	window                          *plugin.WindowSpec
	hosted                          bool
	hookFile, bunIssue              string
	requestsSkills                  bool
	unsupported                     []string
	middleware, agent, privacy      bool
	autoUpdate                      string
	restrictions                    magpieapi.PluginRestrictions
	permissionIssue                 string
	signedProvider                  string
	canSignIn                       bool
	clashes                         []plugin.Clash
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
		info = inspectInstalledPlugins().info(e)
		p := info.installed
		if exact && p.enabled {
			info.server = library.PluginServers()[plugin.Name(p.id)]
			if info.server.Name != "" {
				info.serverScope = pluginServerScope(info.server)
			}
		}
		_, summary, descriptions := plugin.PackageAbout(plugin.Target(e.Spec))
		info.description = i18n.Localized(descriptions, summary)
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

// Only Window.Reads grants page reads. The raw list explains declarations
// Magpie ignored and the separate permission for a loaded tool.
func (i *pluginInfo) readPermissions(dir string) {
	file, ok := plugin.FileIn(dir, "package.json")
	if !ok {
		return
	}
	var pkg struct {
		Magpie struct{ Permissions []string }
	}
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &pkg) != nil {
		return
	}
	for _, name := range pkg.Magpie.Permissions {
		switch {
		case name == plugin.SkillsRead:
			i.requestsSkills = true
		case !slices.Contains(plugin.PageReads, name) && !slices.Contains(i.unsupported, name):
			i.unsupported = append(i.unsupported, name)
		}
	}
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
	widgets.Row(c, 50).Gap(10).Children(func() {
		widgets.IconButton(c, "prev", "返回插件", false, func() {
			v.closeDetail()
			v.update(!d.pluginHidden, d.Night, nil)
		})
		widgets.Flex(widgets.Heading(c, "插件详情"))
		if info := detail.info.Data; info != nil {
			item := marketItem{spec: detail.name, source: "页面推荐",
				npm: plugin.NPM{Version: info.version, Publisher: info.publisher}}
			d.pluginDetailAction(c, info, item, false)
		}
	})
	widgets.ScrollPage(c, "插件详情", func() {
		core.ShowData(func() { d.showPluginDetail(v, detail.name) }, c, &detail.info, func(c *ui.Context, info *pluginInfo) {
			title, icon := detail.name, ""
			if info.installed != nil {
				title = info.installed.title()
				icon = info.installed.icon
			}
			pluginIdentity(c, icon, "插件", title, detail.name)
			if info.installed == nil {
				widgets.Paragraph(c, "此插件由当前页面推荐。请核对发布者和插件说明后再安装。")
			}
			info.render(c)
			detail.actions(c, d, nil)
		})
	})
}

func (d *Editor) pluginDetailAction(c *ui.Context, info *pluginInfo, item marketItem, checking bool) {
	if info == nil {
		return
	}
	if info.installed != nil {
		widgets.Button(c, "在插件管理中查看", false, func() { d.showInstalledPlugin(info.installed) })
		return
	}
	widgets.IconButton(c, "plus", "安装插件…", true, func() {
		d.confirmPluginInstall(item)
	}).Disabled(d.Saving || checking)
}

func pluginIdentity(c *ui.Context, icon, fallback, title, spec string) {
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).MarginBottom(12).Children(func() {
		pluginMark(c, icon, fallback)
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			ui.Text(c, widgets.Fallback(title, spec)).FillWidth().Font(c.Theme().Font).FontWeight(650).
				FontSize(16).TextColor(widgets.Ink).Selectable()
			if spec != "" && title != "" && title != spec {
				ui.Text(c, spec).FillWidth().Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).Selectable()
			}
		})
	})
}

// Let package paths, repository URLs and granted permissions wrap in details.
func pluginFact(c *ui.Context, key, value string) {
	ui.Row(c).FillWidth().PaddingY(6).AlignItems(ui.Start).Gap(12).Children(func() {
		widgets.Label(c, key, 13, widgets.Body).Width(112).Shrink(0)
		widgets.Flex(ui.Text(c, widgets.Display(value))).Font(c.Theme().Font).FontSize(13).TextColor(widgets.Ink).Selectable()
	})
}

func (d *Editor) showInstalledPlugin(p *extension) {
	d.pluginScope = "已安装"
	d.pluginFilter = plugin.WithoutUser(p.id)
	d.Host.PromptSheet(nil)
	d.Host.Visit("Advanced", "插件")
}

func (i *pluginInfo) render(c *ui.Context) {
	if i.description != "" {
		widgets.RawParagraph(c, i.description)
	}
	widgets.Rule(c)
	if p := i.installed; p != nil {
		pluginFact(c, "安装状态", widgets.EnabledText(p.enabled))
		if p.advisory != "" {
			pluginFact(c, "安全提示", p.advisory)
		}
		if p.issue != "" {
			pluginFact(c, "插件清单", p.issue)
		}
		if len(p.moved) > 0 {
			pluginFact(c, "接管订阅", strings.Join(p.moved, "、"))
		}
	}
	if i.version != "" {
		pluginFact(c, "版本", i.version)
	}
	if i.publisher != "" {
		pluginFact(c, "发布者", i.publisher)
	}
	if w := i.window; w != nil {
		widgets.Heading(c, "页面与权限").MarginTop(12).MarginBottom(5)
		if p := w.Page; p != nil {
			pluginFact(c, "页面", i18n.Localized(p.Titles, widgets.Fallback(p.Title, i.installed.name)))
			if target := builtinViews[p.Replaces].title; target != "" {
				pluginFact(c, "声明替换", target)
			}
			if p.KeepAlive {
				pluginFact(c, "离开页面后", "保持运行")
			}
		}
		for _, p := range w.Panels {
			pluginFact(c, panelSlots[p.Slot], i18n.Localized(p.Titles, widgets.Fallback(p.Title, i.installed.name)))
		}
		for _, a := range w.Actions {
			menu := "供应商菜单"
			if a.Menu == "agent" {
				menu = "Agent 菜单"
			}
			pluginFact(c, menu, i18n.Localized(a.Titles, widgets.Fallback(a.Title, i.installed.title())))
		}
		pluginFact(c, "页面读取权限", i.pageReads(false))
	}
	if i.requestsSkills {
		pluginFact(c, "工具权限声明", plugin.SkillsRead+"，仅适用于宿主加载的工具")
	}
	if len(i.unsupported) > 0 {
		pluginFact(c, "不支持的权限", strings.Join(i.unsupported, "、"))
	}
	if i.installed != nil {
		pluginFact(c, "网络相关", i.networkAccess())
		pluginFact(c, "运行时钩子", i.runtimeHooks())
		pluginFact(c, "自动更新", i.updateStatus())
	}
	if i.hosted {
		part := "插件宿主"
		if i.hookFile != "" {
			part = "请求钩子"
		}
		pluginFact(c, "运行依赖", part+"需要 Bun")
		widgets.Paragraph(c, "此插件会在页面沙箱外运行本机代码，可访问本机文件。")
	}
}

// Only the installed plugin sheet supplies an options editor. Links opened
// by another plugin and market listings can request documentation only.
func (detail *pluginDetail) actions(c *ui.Context, d *Editor, edit func()) {
	load := func() {
		name := detail.name
		if p := detail.info.Data.installed; p != nil {
			name = plugin.Target(p.id)
		}
		core.LoadData(d.Runtime, &detail.readme, true, func(ctx context.Context) (*plugin.Page, error) {
			lang := i18n.Lang()
			if lang == "zh" {
				lang = "zh-CN"
			}
			doc, err := plugin.ReadmeIn(ctx, name, lang)
			return &doc, err
		})
	}
	canLoad := detail.readme.Data == nil && !detail.readme.Busy && detail.readme.Issue == ""
	if canLoad || edit != nil {
		widgets.Row(c, 42).Gap(8).Children(func() {
			if edit != nil {
				widgets.IconButton(c, "Advanced", "编辑插件选项", true, edit)
			}
			if canLoad {
				widgets.IconButton(c, "Library", "查看插件说明", false, load)
			}
			if edit != nil {
				widgets.Tip(c, widgets.Button(c, "离线检查", false, func() { d.scanInstalledPlugin(detail.info.Data) }).Disabled(d.Saving), "检查本机插件包，不会运行插件或联网")
			}
		})
	}
	if detail.readme.Busy {
		widgets.Label(c, "正在读取插件说明…", 13, widgets.Body)
		return
	}
	core.ShowData(load, c, &detail.readme, func(c *ui.Context, p *plugin.Page) {
		detail.document.render(c, p)
	})
}

func (d *Editor) pluginInfo(p extension) {
	d.openPluginInfo(p, nil)
}

func (d *Editor) openPluginInfo(p extension, refresh func()) {
	d.Host.Prepare(p.name, func(context.Context) (*core.Sheet, error) {
		info, err := readPluginInfo(p.id, true)
		if err != nil {
			return nil, err
		}
		detail := &pluginDetail{name: p.id, refresh: refresh}
		detail.info.Data = info
		detail.readProviderSwitches()
		detail.canCheck = info.installed.enabled && info.installed.advisory == "" && info.hosted
		return &core.Sheet{Back: true, Title: "插件详情", Body: func(c *ui.Context) {
			detail.installedBody(c, d)
		}, Dismiss: func() {
			if detail.runtime.Data != nil || detail.runtime.Issue != "" {
				d.LoadPlugins()
				if refresh != nil {
					refresh()
				}
			}
			core.DiscardData(&detail.runtime)
			core.DiscardData(&detail.readme)
		}}, nil
	})
}

func (detail *pluginDetail) installedBody(c *ui.Context, d *Editor) {
	info := detail.info.Data
	p := info.installed
	pluginIdentity(c, p.icon, "插件", p.title(), plugin.WithoutUser(p.id))
	detail.runtimeBody(c, d)
	detail.providerConflicts(c, d)
	if detail.refresh != nil {
		info.permissionControls(c, d, detail.refresh)
	}
	if server := info.server; server.Name != "" {
		widgets.SectionLabel(c, "MCP 服务")
		widgets.SheetLink(c, server.Name, "查看工具与分配", func() {
			d.openPluginTools(server.Name)
		})
		widgets.SheetSwitch(c, "启用服务", server.On, false, func(on bool) { d.pluginToolAccess(*p, server, info.serverScope, on) })
		widgets.Rule(c)
		widgets.Paragraph(c, info.serverScope)
	}
	detail.actions(c, d, func() { d.editPluginOptions(*p) })
	detail.providerSwitches(c, d)
	info.render(c)
	if detail.refresh == nil {
		info.permissionControls(c, d, nil)
	}
}

func (d *Editor) openPluginTools(name string) {
	d.Host.PromptSheet(nil)
	d.Host.Navigate(core.Location{Section: "Library", Sub: "MCP 服务", Tab: "概览", Query: d.Base(), ResourceQuery: name})
}

func pluginServerScope(server library.PluginServer) string {
	data, err := edit.Read(filepath.Join(settings.Dir(), "library.json"))
	var saved library.Library
	if err != nil || json.Unmarshal(data, &saved) != nil {
		return ""
	}
	for _, s := range saved.MCP {
		if s == nil || s.Name != server.Name || s.Plugin != server.Plugin || s.Hidden == server.On {
			continue
		}
		status, ids := "已启用", s.Agents
		if s.Hidden {
			status, ids = "已禁用", s.Paused
		}
		projects := 0
		for _, p := range saved.Projects {
			if p != nil && len(p.Servers[s.Name]) > 0 {
				projects++
			}
		}
		if len(ids)+projects == 0 {
			return status + "，未分配"
		}
		if len(ids) > 0 {
			status += "，全局 " + strings.Join(ids, "、")
		}
		if projects > 0 {
			status += fmt.Sprintf("，%d 个项目", projects)
		}
		return status
	}
	return ""
}

func (d *Editor) pluginToolAccess(p extension, server library.PluginServer, scope string, on bool) {
	verb, note := "隐藏工具", "从所有 Agent 和 MCP Hub 撤下此服务，保留插件及原分配。"
	if on {
		verb, note = "启用工具", "恢复原分配。没有原分配时仅启用服务，可在「查看工具与分配」中选择 Agent。"
	}
	var partial bool
	s := core.Confirmation(verb+"  "+server.Name, scope+"\n"+note, verb, func() error {
		if _, err := p.entry(); err != nil {
			return err
		}
		if scope == "" || library.PluginServers()[server.Plugin] != server || pluginServerScope(server) != scope {
			return core.ErrChanged
		}
		result, err := library.ServerOn(server.Name, on)
		if err != nil {
			return err
		}
		partial = result != nil && len(result.Problems) > 0
		return nil
	})
	s.Success = func(string) {
		if partial {
			d.Tell("工具设置已保存，部分 Agent 同步失败，请在资源库检查分配")
			return
		}
		d.pluginInfo(p)
	}
	d.Host.PromptSheet(s)
}

func (p extension) entry() (plugin.Entry, error) {
	l, err := plugin.LoadChecked()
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
	options, issue := parsePluginOptions(text)
	if issue != "" {
		return errors.New(issue)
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
		version := plugin.Installed(p.id)
		form := newPluginOptions(entry.Options, plugin.OptionsExample(plugin.Target(p.id)))
		return &core.Sheet{
			Back: true, Resume: true, Title: "插件选项", Submit: "保存",
			Dirty: form.dirty, Validate: form.validate,
			Body: func(c *ui.Context) { form.body(c, p) },
			Apply: func(context.Context) (string, error) {
				if issue := form.validate(); issue != "" {
					return "", errors.New(issue)
				}
				if plugin.Installed(p.id) != version {
					return "", core.ErrChanged
				}
				return p.id, p.saveOptions(entry.Options, form.value())
			},
			Success: func(spec string) {
				d.pluginChanged(spec)
				d.SavedNotice("已保存「" + p.name + "」的插件选项")
			},
		}, nil
	})
}
