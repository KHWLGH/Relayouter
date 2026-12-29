package preferences

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type marketDetail struct {
	pluginDetail
	item     marketItem
	metadata core.Dataset[plugin.NPM]
	scroll   ui.ScrollState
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
		return readPluginInfo(p.spec, false)
	})
	// Read a package's npm metadata only when the user picks it.
	if plugin.NPMName(p.spec) && p.source != "npm" && p.blocked() == "" {
		detail.loadMetadata(m.editor)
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
	source := p.source
	if plugin.NPMName(p.spec) && source != "npm" {
		source += " · npm"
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
		pluginIdentity(c, marketIcons[p.kind], p.title, p.spec)
		if reason != "" {
			widgets.Paragraph(c, reason)
		}
		if p.source != "Magpie 社区" {
			widgets.Paragraph(c, "作者自行发布，未经社区审核。")
		}
		if summary := widgets.Fallback(p.summary, p.npm.Description); summary != "" {
			widgets.Paragraph(c, summary)
		}
		widgets.Rule(c)
		pluginFact(c, "类别", widgets.NameOf(marketKinds, p.kind))
		p.facts(c)
		if detail.metadata.Busy {
			widgets.Label(c, "正在读取 npm 版本…", 13, widgets.Body)
		} else if detail.metadata.Issue != "" {
			widgets.LinkRow(c, "重新查询版本", detail.metadata.Issue, func() { detail.loadMetadata(m.editor) })
		}
		if p.npm.Repository != "" {
			pluginFact(c, "仓库", plugin.WithoutUser(p.npm.Repository))
		}
		if p.npm.License != "" {
			pluginFact(c, "许可证", p.npm.License)
		}
		core.ShowData(func() { m.openDetail(detail.item) }, c, &detail.info, func(c *ui.Context, info *pluginInfo) {
			if info.installed != nil {
				widgets.Heading(c, "本机插件").MarginTop(12).MarginBottom(5)
				info.render(c)
			}
			detail.actions(c, m.editor, nil)
		})
	})
}
