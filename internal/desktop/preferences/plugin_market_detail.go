package preferences

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type marketDetail struct {
	pluginDetail
	item     marketItem
	metadata core.Dataset[plugin.NPM]
	scroll   ui.ScrollState
	notice   string
}

func (m *pluginMarket) closeDetail() {
	if detail := m.detail; detail != nil {
		core.DiscardData(&detail.info)
		core.DiscardData(&detail.readme)
		core.DiscardData(&detail.metadata)
		m.detail = nil
	}
}

func (m *pluginMarket) openDetail(p marketItem) {
	m.closeDetail()
	detail := &marketDetail{item: p}
	m.detail = detail
	detail.name = p.spec
	core.LoadData(m.editor.Runtime, &detail.info, false, func(context.Context) (*pluginInfo, error) {
		return readMarketInfo(p.spec, false)
	})
	// Read a package's npm metadata only when the user picks it.
	if plugin.NPMName(p.spec) && p.source != "npm" && p.blocked() == "" {
		detail.loadMetadata(m.editor)
	}
}

// Use only previously discovered providers. Reading a listing must never
// start a plugin host or send an authentication request.
func readMarketInfo(spec string, exact bool) (*pluginInfo, error) {
	info, err := readPluginInfo(spec, exact)
	if err != nil || info.installed == nil || !info.installed.enabled || info.installed.advisory != "" || info.installed.issue != "" {
		return info, err
	}
	id := info.installed.id
	if !exact {
		info.server = library.PluginServers()[plugin.Name(id)]
	}
	for _, p := range plugin.CachedBySpec()[id] {
		if p.SignedIn {
			info.signedProvider = provider.PluginID(p.ID)
			break
		}
		for _, method := range p.Methods {
			if method.Type == "api" || method.Type == "oauth" {
				info.canSignIn = true
			}
		}
	}
	return info, nil
}

func (m *pluginMarket) afterInstall(item marketItem, info *pluginInfo, notice string) {
	m.closeDetail()
	item.market = nil
	m.detail = &marketDetail{item: item, notice: notice}
	m.detail.name = item.spec
	if info == nil || info.installed == nil {
		m.detail.info.Issue = "已安装，暂时无法读取本机详情。请重新读取，无需重复安装。"
	} else {
		m.detail.info.Data = info
		if m.installed.Data != nil {
			(*m.installed.Data)[strings.ToLower(item.spec)] = marketInstall{icon: info.installed.icon, off: !info.installed.enabled}
			m.snapshot = marketSnapshot{}
		}
	}
	core.LoadData(m.editor.Runtime, &m.installed, true, marketInstalled)
	core.DiscardData(&m.checks)
	s := m.sheet()
	// Allow returning from the just-installed plugin's local settings.
	s.Back = true
	m.editor.Host.PromptSheet(s)
}

// Management remains available even when the plugin cannot run. Other
// actions target the installed package, never an ID supplied by a listing.
func (m *pluginMarket) nextStep(c *ui.Context, info *pluginInfo) {
	d, p := m.editor, info.installed
	if p.advisory != "" || p.issue != "" {
		widgets.FormSection(c, "插件需要处理", widgets.Fallback(p.advisory, p.issue))
		return
	}
	if !p.enabled {
		detail := m.detail
		widgets.LinkRow(c, "启用插件", "当前已停用", func() {
			d.changePluginState(*p, p.name, func() {
				if host, ok := d.Host.(interface{ Showing(*core.Sheet) bool }); ok && host.Showing(nil) {
					return
				}
				core.LoadData(d.Runtime, &m.installed, true, marketInstalled)
				core.DiscardData(&m.checks)
				if detail == m.detail {
					detail.notice = ""
					core.DiscardData(&detail.info)
					core.LoadData(d.Runtime, &detail.info, true, func(context.Context) (*pluginInfo, error) {
						return readMarketInfo(p.id, true)
					})
				}
			})
		})
		return
	}
	if d.PluginPages.Data != nil {
		for _, page := range *d.PluginPages.Data {
			if page.Spec == p.id && page.Slot == "" && page.Key != "" {
				widgets.LinkRow(c, "打开插件", page.Label(), func() { d.OpenPlugin(page, nil, nil) })
				break
			}
		}
	}
	if name := info.server.Name; name != "" && !d.DisabledPages.Library {
		widgets.LinkRow(c, "查看工具与分配", name, func() { d.openPluginTools(name) })
	}
	if id := info.signedProvider; id != "" {
		if host, ok := d.Host.(interface{ OpenProvider(string) }); ok {
			widgets.LinkRow(c, "打开供应商", id, func() {
				d.Host.PromptSheet(nil)
				host.OpenProvider(id)
			})
		}
	} else if host, ok := d.Host.(interface{ ChooseLogin() }); ok && info.canSignIn {
		widgets.LinkRow(c, "登录订阅", "选择插件提供的登录方式", host.ChooseLogin)
	}
	if m.detail.notice != "" {
		widgets.LinkRow(c, "配置已安装插件", "选项与权限", func() { d.pluginInfo(*p) })
	}
}

func (detail *marketDetail) loadMetadata(d *Editor) {
	name := detail.name
	core.LoadData(d.Runtime, &detail.metadata, true, func(ctx context.Context) (*plugin.NPM, error) {
		all, _ := plugin.InfoPage(ctx, []string{name}, true)
		npm, ok := all[name]
		if !ok || npm.Version == "" {
			return nil, errors.New("未能获取 npm 版本信息")
		}
		npm.Icon = pluginIcon(npm.Icon)
		return &npm, nil
	})
}

// A search hit can lack the manifest fields that the repository or
// registry already provided. Keep the advisory through confirmation.
func (p marketItem) withMetadata(npm plugin.NPM) marketItem {
	if !npm.Risk {
		npm.BanRisk = p.npm.BanRisk
	}
	npm.Repository = widgets.Fallback(npm.Repository, p.npm.Repository)
	npm.Description = widgets.Fallback(npm.Description, p.npm.Description)
	npm.Publisher = widgets.Fallback(npm.Publisher, p.npm.Publisher)
	npm.License = widgets.Fallback(npm.License, p.npm.License)
	if npm.Version == p.npm.Version {
		npm.Needs = widgets.Fallback(npm.Needs, p.npm.Needs)
	}
	p.npm = npm
	return p
}

func (p marketItem) facts(c *ui.Context) {
	source := i18n.T(p.source)
	if plugin.NPMName(p.spec) && p.source != "npm" {
		source += " / npm"
	}
	pluginFact(c, "来源", source)
	if p.owner != "" {
		pluginFact(c, "仓库所有者", p.owner)
	}
	if p.npm.Publisher != "" {
		pluginFact(c, "发布者", p.npm.Publisher)
	}
	if p.npm.Version != "" {
		pluginFact(c, "市场版本", p.npm.Version)
	}
	if p.npm.Needs != "" {
		pluginFact(c, "所需 Magpie 版本", p.npm.Needs+" 或更新")
	}
	if p.npm.Risk {
		widgets.Paragraph(c, "插件声明了账号风险。"+p.npm.RiskNote)
	}
}

func (m *pluginMarket) detailBody(c *ui.Context) {
	detail := m.detail
	p := detail.item
	if npm := detail.metadata.Data; npm != nil {
		p = p.withMetadata(*npm)
		p.icon = widgets.Fallback(p.icon, npm.Icon)
	}
	info := detail.info.Data
	reason := p.blocked()
	widgets.Row(c, 50).Gap(8).Children(func() {
		widgets.IconButton(c, "prev", "返回市场", false, m.closeDetail)
		widgets.Flex(ui.Box(c))
		if reason == "" || info != nil && info.installed != nil {
			p.market = m
			m.editor.pluginDetailAction(c, info, p, detail.metadata.Busy)
		}
	})
	marketScroll(c, "市场详情 "+p.spec, &detail.scroll, func() {
		icon := widgets.Fallback(m.local(p.spec).icon, p.icon)
		if info != nil && info.installed != nil {
			icon = widgets.Fallback(info.installed.icon, icon)
		}
		pluginIdentity(c, icon, marketIcons[p.kind], p.title, p.spec)
		if detail.notice != "" {
			ui.Text(c, i18n.T(detail.notice)).FillWidth().Padding(10).Background(widgets.Soft).Radius(6).MarginBottom(8).FontSize(14).TextColor(widgets.Ink)
		}
		if info != nil && info.installed != nil && reason == "" {
			m.nextStep(c, info)
		}
		if reason != "" {
			widgets.Paragraph(c, reason)
		}
		if p.source != "Magpie 社区" {
			widgets.Paragraph(c, "作者自行发布，未经社区审核。")
		}
		if summary := p.localSummary(); summary != "" {
			widgets.RawParagraph(c, summary)
		}
		widgets.Rule(c)
		pluginFact(c, "类别", widgets.NameOf(marketKinds, p.kind))
		if p.replaces != "" {
			pluginFact(c, "可接管内置订阅", p.replaces)
		}
		if len(p.providers) != 0 {
			pluginFact(c, "支持的订阅", strings.Join(p.providers, "、"))
		}
		p.facts(c)
		if detail.metadata.Busy {
			widgets.Label(c, "正在读取 npm 版本…", 13, widgets.Body)
		} else if detail.metadata.Issue != "" {
			widgets.LinkRow(c, "重新查询版本", detail.metadata.Issue, func() { detail.loadMetadata(m.editor) })
		}
		m.links(c, p)
		if p.npm.License != "" {
			pluginFact(c, "许可证", p.npm.License)
		}
		if p.npm.Weekly > 0 {
			pluginFact(c, "npm 周下载量", widgets.Number(p.npm.Weekly))
		}
		if p.source == "GitHub" {
			pluginFact(c, "GitHub Stars", widgets.Number(p.stars))
			if !p.pushed.IsZero() {
				pluginFact(c, "最近推送", p.pushed.Local().Format("2006-01-02"))
			}
		}
		core.ShowData(func() { m.openDetail(detail.item) }, c, &detail.info, func(c *ui.Context, info *pluginInfo) {
			if info.installed != nil {
				widgets.FormSection(c, "本机插件", "")
				info.render(c)
			}
			detail.actions(c, m.editor, nil)
		})
	})
}

// A repository value from npm can contain credentials, another host, or a
// custom scheme. Only build external actions from validated package names.
func (m *pluginMarket) links(c *ui.Context, p marketItem) {
	open := func(address string) {
		if err := mygo.Shell.OpenExternal(address); err != nil {
			m.editor.Tell("无法打开浏览器")
		}
	}
	repo := githubPluginName(p.npm.Repository)
	if repo == "" && plugin.GitHubSpec("github:"+p.npm.Repository) {
		repo = "github:" + p.npm.Repository
	}
	if plugin.GitHubSpec(p.spec) {
		repo = p.spec
	}
	if repo != "" {
		name := strings.TrimPrefix(repo, "github:")
		widgets.LinkRow(c, "GitHub 仓库", name, func() { open("https://github.com/" + name) })
	} else if p.npm.Repository != "" {
		pluginFact(c, "仓库", plugin.WithoutUser(p.npm.Repository))
	}
	if plugin.NPMName(p.spec) {
		widgets.LinkRow(c, "npm 包", p.spec, func() { open("https://www.npmjs.com/package/" + p.spec) })
	}
}
