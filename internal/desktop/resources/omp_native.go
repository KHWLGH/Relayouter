package resources

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const ompKind = "OMP 插件"

func ompVisible(id string, hidden []string) bool {
	return id != "" && !slices.Contains(hidden, id)
}

func ompMenuItem(data *library.OmpPlugins, hidden []string) (widgets.Item, bool) {
	visible, total := false, 0
	for _, p := range data.Omps {
		if !ompVisible(p.ID, hidden) {
			continue
		}
		visible = true
		if p.Err == "" {
			total += len(p.Plugins)
		}
	}
	return widgets.Item{ID: ompKind, Name: ompKind, Note: widgets.Number(total)}, visible
}

func ompLabel(p library.OmpHere) string {
	if p.Name == "" || strings.EqualFold(p.Name, p.ID) {
		return redact.Scrub(p.ID)
	}
	return redact.Scrub(p.Name + "  " + p.ID)
}

func ompDescription(x library.OmpPlugin) string {
	parts := []string{widgets.EnabledText(x.On)}
	if x.Version != "" {
		parts = append(parts, x.Version)
	}
	switch {
	case x.Marketplace:
		parts = append(parts, "插件市场")
	case x.Linked:
		parts = append(parts, "本地链接")
	default:
		parts = append(parts, "npm / Git")
	}
	if x.About != "" {
		parts = append(parts, strings.Join(strings.Fields(x.About), " "))
	}
	return redact.Scrub(strings.Join(parts, "  "))
}

type ompRow struct {
	profile    *library.OmpHere
	plugin     *library.OmpPlugin // nil for the profile heading, including empty profiles
	name, note string
	readOnly   bool
}

// Keep the profile picker local to this page. Changing it must not change
// the Agent used by the library's assignment controls.
type ompBrowser struct {
	data    *library.OmpPlugins
	scope   string
	choices []widgets.NamedValue
	rows    []ompRow
}

func (b *ompBrowser) load(data *library.OmpPlugins, hidden []string) {
	b.data = data
	b.choices = []widgets.NamedValue{{Name: "全部配置档"}}
	b.rows = nil
	for i := range data.Omps {
		p := &data.Omps[i]
		if !ompVisible(p.ID, hidden) {
			continue
		}
		name := ompLabel(*p)
		b.choices = append(b.choices, widgets.NamedValue{Value: p.ID, Name: name})
		note := redact.Scrub(p.Dir)
		if p.Err != "" {
			note = "无法读取  " + redact.Scrub(p.Err) + "  " + note
			b.rows = append(b.rows, ompRow{profile: p, name: name, note: note})
			continue
		}
		if len(p.Plugins) == 0 {
			note = "暂无插件  " + note
		}
		if !p.CLI {
			note = "未找到 omp 命令  " + note
		}
		b.rows = append(b.rows, ompRow{profile: p, name: name, note: note})
		counts := make(map[string]int)
		for _, x := range p.Plugins {
			counts[x.ID]++
		}
		for j := range p.Plugins {
			x := &p.Plugins[j]
			row := ompRow{profile: p, plugin: x, name: redact.Scrub(x.ID), note: ompDescription(*x)}
			if counts[x.ID] != 1 || !ompPluginID(x.ID) {
				row.name = "插件标识异常或重复"
				row.note = "只读  " + row.note
				row.readOnly = true
			}
			b.rows = append(b.rows, row)
		}
	}
	if !slices.ContainsFunc(b.choices, func(v widgets.NamedValue) bool { return v.Value == b.scope }) {
		b.scope = ""
	}
}

func (b *ompBrowser) filter(query string) []ompRow {
	if b.scope == "" && strings.TrimSpace(query) == "" {
		return b.rows
	}
	var shown []ompRow
	var heading ompRow
	for _, row := range b.rows {
		if b.scope != "" && b.scope != row.profile.ID {
			continue
		}
		if row.plugin == nil {
			heading = row
			if widgets.Matches(query, row.name) {
				shown = append(shown, row)
			}
			continue
		}
		if !widgets.Matches(query, heading.name, row.name, row.note) {
			continue
		}
		if len(shown) == 0 || shown[len(shown)-1].profile != row.profile {
			shown = append(shown, heading)
		}
		shown = append(shown, row)
	}
	return shown
}

func (d *Library) ompView(c *ui.Context, lib *ResourceLibrary) {
	if lib == nil || lib.omp == nil || len(lib.omp.Omps) == 0 {
		return
	}
	widgets.TitleRow(c, ompKind, "下次启动 OMP 时生效", func() {
		widgets.IconButton(c, "refresh", "重新核对", false, func() {
			core.LoadData(d.Runtime, &d.Shelf, true, ReadLibrary)
		}).Disabled(d.Saving || d.Shelf.Busy)
	})
	widgets.Rule(c)
	bar := widgets.Row(c, 43).Gap(6)
	browser := ui.Local(bar, "omp", func() ompBrowser { return ompBrowser{scope: d.AgentFilter} })
	if browser.data != lib.omp {
		browser.load(lib.omp, settings.Ref().AgentsHidden)
	}
	bar.Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "本机资源查询", &d.ResourceQuery, "搜索插件、版本或说明")).Label(i18n.T("搜索 OMP 插件"))
		if d.FocusResource {
			d.FocusResource = false
			search.Focus()
		}
		if d.ResourceQuery != "" {
			widgets.Quick(c, "close", "清空资源搜索", func() { d.ResourceQuery = "" })
		}
		if len(browser.choices) > 2 {
			widgets.SelectValue(c, "OMP 配置档", browser.scope, browser.choices, func(id string) {
				browser.scope = id
			}).Width(min(175, d.DetailWidth()*.42))
		}
	})
	widgets.Rule(c)
	shown := browser.filter(d.ResourceQuery)
	if len(shown) == 0 {
		widgets.Empty(c, "暂无匹配的 OMP 插件")
		return
	}
	busy := d.Saving || d.Shelf.Busy || d.Shelf.Issue != ""
	list := c.Key([3]string{ompKind, browser.scope, d.ResourceQuery})
	widgets.List(list, nil, len(shown), func(i int) {
		row := shown[i]
		p := *row.profile
		line := widgets.Row(list.Key(i), 56).Gap(8).PaddingX(8)
		if row.plugin == nil {
			line.Background(widgets.Soft)
		} else {
			line.PaddingLeft(18)
		}
		line.Children(func() {
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Label(c, row.name, 15, widgets.Ink).FontWeight(600), row.name)
				widgets.Tip(c, widgets.Label(c, row.note, 13, widgets.Body), row.note)
			})
			if row.plugin == nil {
				if p.CLI && p.Err == "" {
					widgets.IconButton(c, "plus", "安装插件", false, func() {
						d.installOmp(lib, p)
					}).Label(i18n.T("安装插件到") + " " + p.ID).Disabled(busy)
				}
				return
			}
			if row.readOnly {
				return
			}
			x := *row.plugin
			key := p.ID + " " + x.ID
			on := x.On
			widgets.Switch(c.Key(key), &on).Label(i18n.T(widgets.SwitchText(on) + " " + key)).Disabled(busy).OnChange(func() {
				d.Host.PromptSheet(d.ompPreview(lib, ompChange{profile: p, plugin: x}))
			})
			if p.CLI {
				widgets.Quick(c, "trash", "卸载 "+key, func() {
					d.Host.PromptSheet(d.ompPreview(lib, ompChange{profile: p, plugin: x, remove: true}))
				}).Disabled(busy)
			}
		})
		widgets.Rule(c)
	})
}
