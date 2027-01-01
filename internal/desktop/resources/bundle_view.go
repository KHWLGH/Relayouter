package resources

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// NativeCatalog belongs to a single library snapshot. Its rows share the
// library's filters but keep the Agent's own install and removal semantics.
type NativeCatalog struct {
	Items map[string][]Resource
	empty []library.PiHere
}

type nativeItem struct {
	pi     *library.PiHere
	ext    *library.PiExt
	pkg    *library.PiPackage
	claude nativePackage
}

func (d *Library) NativeCatalog(lib *ResourceLibrary) *NativeCatalog {
	if lib == nil {
		return nil
	}
	if lib.native.Issue == "" {
		core.LoadData(d.Runtime, &lib.native, false, func(ctx context.Context) (*NativeCatalog, error) {
			claude := nativeClaudePackages(lib.projects)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nativeRows(lib.projects, claude, visiblePis()), ctx.Err()
		})
	}
	return lib.native.Data
}

func nativeRows(projects []*library.Project, claude []nativePackage, pis []library.PiHere) *NativeCatalog {
	catalog := &NativeCatalog{Items: make(map[string][]Resource)}
	add := func(kind, group, agent, name, note string, item *nativeItem) {
		row := Resource{Name: name, Note: note, Agents: []string{agent}, group: group, native: item}
		for _, project := range projects {
			if item.pkg != nil && project.Pi[item.pkg.Source] != "" || item.pi == nil && item.claude.assigned(project) != "" {
				row.projects = append(row.projects, projectUse{Dir: project.Dir, Agents: row.Agents})
			}
		}
		catalog.Items[kind] = append(catalog.Items[kind], row)
	}
	for _, p := range claude {
		add(claudeKind, "Claude Code 本机安装", "claude", p.name, p.status(projects), &nativeItem{claude: p})
	}
	for i := range pis {
		pi := &pis[i]
		if piUnavailable(*pi) != "" || len(pi.Extensions)+len(pi.Packages) == 0 {
			catalog.empty = append(catalog.empty, *pi)
			continue
		}
		group := piLabel(*pi)
		for j := range pi.Extensions {
			ext := &pi.Extensions[j]
			add(piKind, group, pi.ID, piSafeName(ext.Name, "独立扩展"), "独立扩展", &nativeItem{pi: pi, ext: ext})
		}
		for j := range pi.Packages {
			pkg := &pi.Packages[j]
			add(piKind, group, pi.ID, piPackageLabel(*pkg), piSafeName(pkg.Version, ""), &nativeItem{pi: pi, pkg: pkg})
		}
	}
	return catalog
}

func (d *Library) resourceSearch(c *ui.Context, lib *ResourceLibrary, kind, hint string, shown []Resource) {
	canSort := kind == "技能" && len(lib.Categories[kind]) > 1
	separate := canSort && d.DetailWidth() < 380
	controls := func() {
		if canSort {
			sort := widgets.SelectValue(c, "技能排序", d.skillOrder, skillOrders, func(order string) {
				d.skillOrder = order
			})
			if separate {
				widgets.Flex(sort)
			} else {
				sort.Width(100)
			}
		}
		if kind != "项目" {
			filters := []widgets.NamedValue{{Name: "全部"}, {Value: "assigned", Name: "已分配"}, {Value: "free", Name: "未分配"}}
			if supportsExceptions(kind) && (len(lib.projects) > 0 || d.resourceFilter == "off") {
				filters[1].Name, filters[2].Name = "已配置", "未配置"
				filters = append(filters, widgets.NamedValue{Value: "off", Name: "项目内禁用"})
			}
			choose := func(value string) { d.resourceFilter = value }
			if separate {
				widgets.Flex(widgets.SelectValue(c, "资源分配", d.resourceFilter, filters, choose))
			} else if d.DetailWidth() < 420 || canSort && d.DetailWidth() < 540 {
				widgets.SelectValue(c, "资源分配", d.resourceFilter, filters, choose).Width(112)
			} else {
				widgets.ChoiceBar(c, "资源分配", d.resourceFilter, filters, false, choose)
			}
		}
	}
	widgets.Row(c, 43).Gap(6).Children(func() {
		search := widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "本机资源查询", &d.ResourceQuery, hint)), "搜索资源   Ctrl F")
		if d.FocusResource {
			d.FocusResource = false
			search.Focus()
		}
		if d.ResourceQuery != "" {
			widgets.Quick(c, "close", "清空资源搜索", func() { d.ResourceQuery = "" })
		}
		if !separate {
			controls()
		}
	})
	if separate {
		widgets.Row(c, 36).Gap(6).Children(controls)
	}
	if d.selection != nil && (d.selection.key != d.listKey(kind) || d.selection.catalog != lib) {
		d.selection = nil
	}
	if d.selection != nil {
		d.selectionBar(c, lib, kind, shown)
	} else {
		d.scopeBar(c, lib, kind, shown)
	}
}

func (d *Library) bundleView(c *ui.Context, lib *ResourceLibrary, kind string) {
	managed := d.filtered(kind, lib, lib.Categories[kind])
	var native []Resource
	var empty []library.PiHere
	if kind == piKind || kind == claudeKind {
		if catalog := lib.native.Data; catalog != nil {
			native = d.filtered(kind, lib, catalog.Items[kind])
			if kind == piKind && d.ResourceQuery == "" && d.projectFilter == "" && d.resourceFilter == "" {
				for _, pi := range catalog.empty {
					if d.AgentFilter == "" || d.AgentFilter == pi.ID {
						empty = append(empty, pi)
					}
				}
			}
		}
	}
	summary := fmt.Sprintf("托管 %d  本机 %d", len(managed), len(native))
	if d.DetailWidth() < 395 || kind != piKind && kind != claudeKind {
		summary = fmt.Sprintf("%d 项", len(native)+len(managed))
	}
	if lib.native.Busy {
		summary = "正在读取本机安装…"
	}
	busy := d.Saving || d.Shelf.Busy || d.Shelf.Issue != ""
	widgets.TitleRow(c, kind, summary, func() {
		if len(lib.Categories[kind]) > 0 {
			check := func() { d.checkBundles(lib, kind) }
			if d.DetailWidth() < 480 {
				widgets.Quick(c, "refresh", "检查托管更新", check).Disabled(busy)
			} else {
				widgets.Button(c, "检查托管更新", false, check).Disabled(busy)
			}
		}
		add := func() { d.addBundle(lib, kind) }
		label := i18n.F("安装 %s", i18n.T(kind))
		heading, _ := c.MeasureText(0, ui.Span{Text: i18n.T(kind), Font: c.Theme().Font, Size: 18, Weight: 700})
		if (kind == claudeKind || kind == piKind) && d.DetailWidth() < heading+256 {
			widgets.Quick(c, "plus", "导入托管", add).Label(label).Disabled(busy)
		} else {
			widgets.IconButton(c, "plus", "导入托管", kind != claudeKind && kind != piKind, add).Label(label).Disabled(busy)
		}
		switch kind {
		case claudeKind:
			widgets.Button(c, "官方市场", true, func() { d.claudeMarket(lib) }).Disabled(busy)
		case piKind:
			widgets.Button(c, "安装到 Pi", true, func() { d.installPi(lib) }).Disabled(busy)
		}
	})
	widgets.Rule(c)
	d.resourceSearch(c, lib, kind, "搜索名称、组件或 Agent", managed)
	if d.selection != nil {
		native, empty = nil, nil
	}
	if len(native)+len(managed)+len(empty) == 0 {
		if lib.native.Busy {
			return
		}
		if d.filteredView() {
			widgets.Empty(c, i18n.F("暂无匹配的%s", i18n.T(kind)))
			widgets.IconButton(c, "close", "清除筛选", false, func() { d.SetAgentFilter("") })
		} else {
			widgets.Empty(c, i18n.F("暂无%s", i18n.T(kind)))
		}
		return
	}
	// Native discovery finishes asynchronously. Append those results so
	// managed rows keep their positions and keys during a click.
	list := c.Key(d.listKey(kind))
	widgets.List(list, nil, len(native)+len(empty)+len(managed), func(i int) {
		row := list.Key(i)
		ui.Column(row).FillWidth().Children(func() {
			j := i - len(managed)
			switch {
			case i < len(managed):
				if i == 0 {
					bundleHeading(row, "资源库托管")
				}
				r := managed[i]
				d.bundleRow(row.Key(resourceRowKey{lib, kind, r.Name, r.Note}), lib, kind, r)
			case j < len(native):
				r := native[j]
				if j == 0 || r.group != native[j-1].group {
					bundleHeading(row, r.group)
				}
				item := r.native
				if item.pi != nil {
					d.nativePiRow(row, lib, *item.pi, item.ext, item.pkg)
				} else {
					d.nativePackageRow(row, lib, item.claude)
				}
			default:
				pi := empty[j-len(native)]
				name := piLabel(pi)
				status := widgets.Fallback(piUnavailable(pi), "暂无扩展或包")
				widgets.Row(row, 36).PaddingX(10).Gap(10).Children(func() {
					widgets.Tip(row, widgets.Flex(widgets.Label(row, name, 13, widgets.Body)).FontWeight(600), name)
					widgets.Tip(row, widgets.Flex(widgets.Label(row, status, 13, widgets.Body)).TextAlign(ui.End), status)
				})
			}
		})
	})
}

func bundleHeading(c *ui.Context, title string) {
	widgets.Row(c, 31).PaddingX(10).Children(func() {
		widgets.Tip(c, widgets.Label(c, title, 13, widgets.Body).FontWeight(600), title)
	})
}
