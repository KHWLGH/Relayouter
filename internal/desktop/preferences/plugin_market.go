package preferences

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// The market belongs to its sheet. Only an explicit visit reads the
// catalog, and only submitting the search field sends its text to npm.
type pluginMarket struct {
	editor                *Editor
	search                func(context.Context, string) ([]plugin.Hit, error)
	tab, query, kind      string
	catalog, github, hits core.Dataset[marketResults]
	installed             core.Dataset[map[string]bool]
	checks                core.Dataset[plugin.VersionChecks]
	list                  ui.ListState
	detail                *marketDetail
}

type marketItem struct {
	spec, title, source, kind string
	summary, keywords, owner  string
	npm                       plugin.NPM
	malware                   *plugin.Malware
}

type marketResults struct {
	items []marketItem
	issue string // GitHub can answer with both repositories and a partial error.
}

var marketKinds = []widgets.NamedValue{
	{Value: "", Name: "全部类别"},
	{Value: "page", Name: "页面"},
	{Value: "provider", Name: "订阅"},
	{Value: "middleware", Name: "中间件"},
	{Value: "agent", Name: "Agent"},
	{Value: "tools", Name: "工具"},
	{Value: "privacy", Name: "隐私"},
	{Value: "hooks", Name: "Hooks"},
	{Value: "unknown", Name: "其他"},
}

func marketKind(kind string) string {
	return widgets.Fallback(kind, "provider")
}

func marketSummary(summary map[string]string) string {
	return widgets.Fallback(summary["zh"], widgets.Fallback(summary["zh-CN"], summary["en"]))
}

func readMarket(ctx context.Context, refresh bool) (*marketResults, error) {
	if refresh {
		plugin.RefreshMarket()
	}
	listings := plugin.Offered(plugin.Market(ctx))
	if plugin.MarketReading() {
		listings = plugin.Offered(plugin.MarketWait(ctx))
	}
	names := make([]string, 0, len(listings))
	for _, l := range listings {
		names = append(names, l.Package)
	}
	known := plugin.InfoCached(names)
	results := &marketResults{}
	for _, l := range listings {
		if !plugin.NPMName(l.Package) {
			continue
		}
		source := "作者发布"
		if l.Community {
			source = "Magpie 社区"
		}
		results.items = append(results.items, marketItem{
			spec: l.Package, title: l.Name, source: source, kind: marketKind(l.Kind),
			summary: marketSummary(l.Summary), keywords: strings.Join(l.Providers, " ") + " " + l.Replaces,
			npm: known[l.Package],
		})
	}
	return results, ctx.Err()
}

func readGitHubMarket(ctx context.Context, refresh bool) (*marketResults, error) {
	if refresh {
		plugin.TaggedAskAgain()
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	repos, err := plugin.TaggedRepos(ctx)
	if err != nil && len(repos) == 0 {
		return nil, err
	}
	results := &marketResults{issue: core.ErrorText(err)}
	for _, r := range repos {
		if !plugin.LinkName(r.Spec) {
			continue
		}
		results.items = append(results.items, marketItem{
			spec: r.Spec, title: widgets.Fallback(r.Name, r.Repo), source: "GitHub", kind: marketKind(r.Kind),
			summary: marketSummary(r.Summary), keywords: r.Package, owner: r.Owner,
			npm: plugin.NPM{Version: r.Version, Description: r.Description, Repository: r.Repo,
				License: widgets.Fallback(r.License, r.PkgLicense), BanRisk: r.BanRisk},
		})
	}
	return results, nil
}

func (m *pluginMarket) searchNPM() {
	q := strings.TrimSpace(m.query)
	if utf8.RuneCountInString(q) < 2 || m.hits.Busy {
		return
	}
	m.list.ScrollTo(0, ui.Start)
	core.LoadData(m.editor.Runtime, &m.hits, true, func(ctx context.Context) (*marketResults, error) {
		hits, err := m.search(ctx, q)
		if err != nil {
			return nil, err
		}
		results := &marketResults{}
		for _, h := range hits {
			if !plugin.NPMName(h.Package) {
				continue
			}
			kind := marketKind(h.Kind)
			if h.KindUnknown {
				kind = "unknown"
			}
			results.items = append(results.items, marketItem{
				spec: h.Package, title: h.Package, source: "npm", kind: kind, npm: h.NPM, malware: h.Malware,
			})
		}
		return results, nil
	})
}

func (m *pluginMarket) source() *core.Dataset[marketResults] {
	if m.tab == "GitHub" {
		return &m.github
	}
	return &m.catalog
}

func (m *pluginMarket) load(refresh bool) {
	if m.tab == "检查更新" {
		m.checkUpdates(refresh)
		return
	}
	core.LoadData(m.editor.Runtime, &m.installed, refresh, marketInstalled)
	read := readMarket
	if m.tab == "GitHub" {
		read = readGitHubMarket
	}
	core.LoadData(m.editor.Runtime, m.source(), refresh, func(ctx context.Context) (*marketResults, error) {
		return read(ctx, refresh)
	})
}

func (m *pluginMarket) dismiss() {
	core.DiscardData(&m.catalog)
	core.DiscardData(&m.github)
	core.DiscardData(&m.hits)
	core.DiscardData(&m.installed)
	core.DiscardData(&m.checks)
	m.closeDetail()
}

// A command can open the market before Settings has ever been visited.
// Use package names, including those installed from local directories.
func marketInstalled(ctx context.Context) (*map[string]bool, error) {
	list, err := plugin.LoadNow()
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool, len(list.Plugins))
	for _, e := range list.Plugins {
		names[plugin.PackageName(e.Spec)] = true
		if repo := githubPluginName(e.Spec); repo != "" {
			names[repo] = true
		}
	}
	return &names, ctx.Err()
}

// OpenPluginMarket opens the market from Plugins or a selected command.
// Discovery starts in Opened, never while building navigation or commands.
func (d *Editor) OpenPluginMarket() {
	if d.Saving {
		return
	}
	m := &pluginMarket{editor: d, tab: "发现", search: plugin.Search}
	d.Host.PromptSheet(&core.Sheet{
		Title: "插件市场", Width: 568, FullBody: m.body, Dismiss: m.dismiss,
		Opened: func() { m.load(false) },
	})
}

func (m *pluginMarket) body(c *ui.Context) {
	if m.detail != nil {
		m.detailBody(c)
		return
	}
	widgets.Row(c, 46).Gap(10).Children(func() {
		for _, tab := range []string{"发现", "GitHub", "检查更新"} {
			widgets.TabButton(c, tab, m.tab == tab, func() {
				if m.tab != tab {
					m.tab = tab
					m.list.ScrollTo(0, ui.Start)
					m.load(false)
				}
			})
		}
		widgets.Flex(ui.Box(c))
		busy := m.source().Busy
		if m.tab == "检查更新" {
			busy = m.checks.Busy
		}
		widgets.Quick(c, "refresh", "刷新"+m.tab, func() { m.load(true) }).Disabled(busy)
	})
	if m.tab == "检查更新" {
		m.updatesBody(c)
		return
	}
	widgets.Row(c, 40).Gap(8).Children(func() {
		widgets.Flex(widgets.SearchField(c, "搜索插件市场", &m.query, "筛选名称、包名或说明")).Label("搜索插件市场").
			OnChange(func() {
				core.DiscardData(&m.hits)
				m.list.ScrollTo(0, ui.Start)
			}).OnSubmit(m.searchNPM)
		widgets.Button(c, "搜索 npm", true, m.searchNPM).Disabled(m.hits.Busy || utf8.RuneCountInString(strings.TrimSpace(m.query)) < 2)
	})
	items := m.filtered()
	widgets.Row(c, 36).Gap(8).Children(func() {
		ui.ButtonBase(c.Key("插件类别")).Label("插件类别").Cursor(ui.CursorPointer).Height(28).Gap(5).
			PopoverMenuButton(func(menu *ui.Menu) {
				for _, kind := range marketKinds {
					if menu.Item(kind.Name).ID(kind.Name).Chosen() {
						m.kind = kind.Value
						m.list.ScrollTo(0, ui.Start)
					}
				}
			}).Children(func() {
			widgets.Label(c, widgets.NameOf(marketKinds, m.kind)+" ▾", 13, widgets.Ink)
		})
		widgets.Flex(ui.Box(c))
		status := widgets.Number(len(items)) + " 个插件"
		switch {
		case m.hits.Busy:
			status = "正在搜索 npm…"
		case m.source().Busy:
			status = "正在读取" + m.tab + "…"
		case m.hits.Data != nil:
			status += " · 含 npm 结果"
		case m.query != "" && utf8.RuneCountInString(strings.TrimSpace(m.query)) < 2:
			status = "搜索 npm 至少需要两个字符"
		}
		widgets.Label(c, status, 12, widgets.Body)
	})
	widgets.Rule(c)
	source := m.source()
	issue := source.Issue
	if issue == "" && source.Data != nil {
		issue = source.Data.issue
	}
	if issue != "" {
		widgets.LinkRow(c, "重试"+m.tab, issue, func() { m.load(true) })
	}
	if m.hits.Issue != "" {
		widgets.LinkRow(c, "重试 npm 搜索", m.hits.Issue, m.searchNPM)
	}
	if m.installed.Issue != "" {
		widgets.LinkRow(c, "重读已安装插件", m.installed.Issue, func() {
			core.LoadData(m.editor.Runtime, &m.installed, true, marketInstalled)
		})
	}
	if len(items) == 0 && !source.Busy && !m.hits.Busy && issue == "" && m.hits.Issue == "" {
		widgets.Empty(c, "没有匹配的插件")
		return
	}
	ui.List(c.Key("市场结果"), &m.list, len(items), func(i int) {
		m.row(c, *items[i])
	}).Grow(1).Basis(0).FillWidth().MinHeight(0)
}

// A catalog result keeps its name and category when npm returns the
// same package. Always carry across npm's advisory for that version.
func (m *pluginMarket) filtered() []*marketItem {
	query := strings.TrimSpace(m.query)
	var items []*marketItem
	seen := make(map[string]int)
	if src := m.source().Data; src != nil {
		for i := range src.items {
			p := &src.items[i]
			if m.kind != "" && p.kind != m.kind || query == "" && p.source == "作者发布" {
				continue
			}
			if !widgets.Matches(query, p.title, p.spec, p.summary, p.keywords, p.npm.Description, p.npm.Publisher, p.npm.Repository, widgets.NameOf(marketKinds, p.kind)) {
				continue
			}
			if _, ok := seen[p.spec]; !ok {
				seen[p.spec] = len(items)
				items = append(items, p)
			}
		}
	}
	if m.hits.Data != nil {
		for j := range m.hits.Data.items {
			hit := &m.hits.Data.items[j]
			if i, ok := seen[hit.spec]; ok {
				merged := items[i].withMetadata(hit.npm)
				merged.malware = hit.malware
				items[i] = &merged
			} else if m.kind == "" || hit.kind == m.kind {
				seen[hit.spec] = len(items)
				items = append(items, hit)
			}
		}
	}
	return items
}

func (p marketItem) blocked() string {
	switch {
	case !plugin.LinkName(p.spec):
		return "插件来源无效"
	case p.malware != nil:
		return "此版本已被标记为恶意软件，已阻止安装。" + p.malware.ID
	}
	if w, ok := plugin.WithdrawnOf(p.spec); ok {
		return "此插件已下架，请使用 " + w.Instead
	}
	if w, ok := plugin.HeldBack(p.spec); ok {
		return "此插件已暂停分发，请使用 " + w.Instead
	}
	return ""
}

func (m *pluginMarket) row(c *ui.Context, p marketItem) {
	status := p.npm.Version
	if m.installed.Data != nil && (*m.installed.Data)[strings.ToLower(p.spec)] {
		status = "已安装"
	} else if p.blocked() != "" {
		status = "不可安装"
	}
	widgets.Action(c, "市场详情 "+p.spec, func() { m.openDetail(p) }).FillWidth().Height(68).PaddingX(4).Gap(10).Children(func() {
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			widgets.Row(c, 18).Gap(8).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, p.title, 14, widgets.Ink)).FontWeight(650), p.title)
				widgets.Label(c, status, 12, widgets.Body).MaxWidth(96)
			})
			meta := p.source + " · " + widgets.NameOf(marketKinds, p.kind)
			if p.title != p.spec {
				meta += " · " + p.spec
			}
			widgets.Tip(c, widgets.Label(c, meta, 12, widgets.Body), meta)
			if summary := widgets.Fallback(p.summary, p.npm.Description); summary != "" {
				widgets.Tip(c, widgets.Label(c, summary, 12, widgets.Body), summary)
			}
		})
		widgets.Icon(c, "next", 16, widgets.Body)
	})
	widgets.Rule(c)
}
