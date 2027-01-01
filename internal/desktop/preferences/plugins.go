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
	"github.com/yetone/magpie/relayouter/internal/i18n"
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

var builtinPlugins = map[string]struct{ title, icon, description string }{
	"budget":     {"网关密钥限额", "网关密钥", "按密钥限制用量或费用"},
	"gateway":    {"网关管理", "Gateway", "查看网关状态、密钥和接入方式"},
	"groups":     {"模型路由组", "路由组", "组合多个模型，失败时自动切换"},
	"library":    {"资源库与作品", "Library", "管理指令、技能、MCP 服务和作品"},
	"middleware": {"网关脚本扩展", "命令", "运行处理请求与响应的 JavaScript 插件"},

	"redact":   {"请求脱敏", "脱敏记录", "按脱敏规则替换请求中的敏感信息"},
	"rotation": {"路由策略", "switch", "按优先级、成本或速度选择账户"},
	"routing":  {"路由追踪", "请求路由", "查看每次请求的选路和响应"},
	"search":   {"联网搜索", "search", "为模型接入外部搜索服务"},
	"sessions": {"会话管理", "Sessions", "检索、恢复和导出历史会话"},
	"tools":    {"插件工具", "MCP 服务", "通过 MCP 向 Agent 提供插件工具"},
	"usage":    {"用量与额度", "01-Usage", "查看剩余额度、费用和请求明细"},
	"warmups":  {"预热与签到", "clock", "定时开启用量窗口或领取签到额度"},
}

var panelSlots = map[string]string{
	"usage": "用量面板", "agents": "Agent 面板", "settings": "设置面板", "provider": "供应商面板",
}

var panelIcons = map[string]string{
	"usage": "01-Usage", "agents": "Agents", "settings": "Advanced", "provider": "03-Providers",
}

func installedExtension(entry plugin.Entry) extension {
	return cachedPluginRuntime().installedExtension(entry)
}

func (snapshot pluginRuntimeSnapshot) installedExtension(entry plugin.Entry) extension {
	name := widgets.Fallback(plugin.InstalledName(entry.Spec), plugin.PackageName(entry.Spec))
	p := extension{name: widgets.Fallback(name, plugin.Name(entry.Spec)), id: entry.Spec, enabled: !entry.Off}
	p.icon = installedPluginIcon(entry.Spec)
	p.moved = provider.MovedOnto(entry.Spec)
	p.advisory, p.flagged = pluginAdvisory(entry, snapshot.flagged)
	if p.enabled {
		p.lastError = snapshot.lastErrors[entry.Spec]
	}
	dir := plugin.Target(entry.Spec)
	win, _ := plugin.Window(dir)
	// Disabled plugins have no live routes. Keep searchable titles from
	// the validated manifest, including the untranslated names.
	if win != nil {
		for _, panel := range win.Panels {
			p.indexTitles(panel.Title, panel.Titles, panelSlots[panel.Slot])
		}
		if page := win.Page; page != nil {
			p.indexTitles(page.Title, page.Titles, builtinViews[page.Replaces].title)
			p.pageTitle, p.pageTitles = widgets.Fallback(page.Title, p.name), page.Titles
			return p
		}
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

func (p *extension) indexTitles(title string, localized map[string]string, destination string) {
	p.searchTitles = append(p.searchTitles, title, destination)
	for _, value := range localized {
		p.searchTitles = append(p.searchTitles, value)
	}
}

func (p extension) title() string {
	return i18n.Localized(p.pageTitles, widgets.Fallback(p.pageTitle, p.name))
}

func (d *Editor) uninstallPlugin(p extension, title string) {
	explanation := i18n.F("卸载「%s」及其提供的扩展功能，保留登录记录。", title)
	if len(p.moved) > 0 {
		explanation += "\n" + i18n.F("重新安装并启用前，以下订阅将不可用：%s。", strings.Join(p.moved, i18n.T("、")))
	}
	d.confirmPluginStop(p, "卸载", explanation, provider.RemovePlugin)
}

// An empty approval is also checked on the direct switch path. A subscription
// moved after the list was read must never be stopped without confirmation.
func (p extension) verifyStop(approved []string) error {
	if _, err := p.entry(); err != nil {
		return err
	}
	if !slices.Equal(provider.MovedOnto(p.id), approved) {
		return core.ErrChanged
	}
	return nil
}

func (d *Editor) confirmPluginStop(p extension, verb, explanation string, stop func(context.Context, string) error) {
	s := &core.Sheet{Back: true, Title: verb + "插件", Submit: verb, Body: func(c *ui.Context) {
		widgets.RawParagraph(c, explanation)
	}}
	s.Apply = func(ctx context.Context) (string, error) {
		if err := p.verifyStop(p.moved); err != nil {
			d.refreshPluginState()
			return "", err
		}
		if err := stop(ctx, p.id); err != nil {
			// Removal commits before migration and model picks are saved.
			// Revoke the old pages instead of offering to remove it again.
			list, readErr := plugin.LoadChecked()
			if readErr == nil && !slices.ContainsFunc(list.Plugins, func(e plugin.Entry) bool { return e.Spec == p.id }) {
				return "插件已移除，后续处理失败：" + core.ErrorText(err), nil
			}
			d.refreshPluginState()
			return "", err
		}
		return "", nil
	}
	s.Success = func(warning string) {
		d.pluginChanged(p.id)
		if warning != "" {
			d.Tell(warning)
		} else {
			d.SavedNotice("已" + verb + "「" + p.title() + "」")
		}
	}
	d.Host.PromptSheet(s)
}

func (d *Editor) refreshPluginState() {
	if d.Win != nil {
		d.Win.Update(func() {
			if d.Ctx.Err() == nil {
				d.LoadPluginPages(true)
				d.LoadPlugins()
			}
		})
	}
}

// Revoke old origins immediately, including keepAlive pages. Refresh the
// catalog here too when a linked install completes outside Plugins.
func (d *Editor) pluginChanged(spec string) {
	core.DiscardData(&d.Plugins)
	for id, owner := range d.pluginOptionOwners {
		if owner == spec {
			delete(d.pluginOptionOwners, id)
		}
	}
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
		if p.enabled {
			if err := p.verifyStop(nil); err != nil {
				return err
			}
		} else if _, err := p.entry(); err != nil {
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

func (d *Editor) PluginTabs(c *ui.Context) {
	for _, tab := range []string{"", "已安装", "页面与面板", "内置", "已停用"} {
		name := widgets.Fallback(tab, "应用插件")
		widgets.TabControl(c, "筛选插件 "+name, name, d.pluginScope == tab, func() {
			d.pluginScope = tab
		})
	}
}

func (d *Editor) plugins(c *ui.Context, v *Configuration) {
	if c.Shortcut(0, ui.KeyEscape) {
		d.pluginFilter = ""
	}
	items, pages := d.pluginListings(v.plugins)
	widgets.Row(c, 56).Gap(8).Children(func() {
		width := d.ContentWidth
		if width == 0 {
			width, _ = c.Size()
		}
		open := func() { d.openPluginPermissions("") }
		sortable := d.pluginScope == "页面与面板" && len(pages) > 1
		if width < 460 || sortable && width < 550 {
			pluginSearch(c, "搜索插件", &d.pluginFilter, "搜索插件", nil)
			widgets.Quick(c, "内容检查", "权限与恢复", open).Size(32, 32).Disabled(d.Saving)
		} else {
			pluginSearch(c, "搜索插件", &d.pluginFilter, "搜索插件、页面或面板", nil)
			widgets.IconButton(c, "内容检查", "权限与恢复", false, open).Height(32).Shrink(0).Disabled(d.Saving)
		}
		if sortable {
			arrange := func() { d.arrangePluginPages(pages) }
			disabled := d.Saving || d.Plugins.Busy || d.PluginPages.Busy || d.PluginPages.Issue != ""
			if width < 460 {
				widgets.Quick(c, "sort", "页面排序", arrange).Size(32, 32).Disabled(disabled)
			} else {
				widgets.Button(c, "页面排序", false, arrange).Height(32).Shrink(0).Disabled(disabled)
			}
		}
		widgets.IconButton(c, "plus", "安装插件", false, d.installPlugin).Height(32).Shrink(0).Disabled(d.Saving)
		widgets.IconButton(c, "Artifacts", "插件市场", true, d.OpenPluginMarket).Height(32).Shrink(0).Disabled(d.Saving)
	})
	query := strings.TrimSpace(d.pluginFilter)
	widgets.ScrollPage(c, "插件列表 "+d.pluginScope+"/"+query, func() {
		if v.pluginIssue != "" {
			widgets.Paragraph(c, v.pluginIssue)
		}
		if d.PluginPages.Issue != "" {
			widgets.LinkRow(c, "重新读取插件页面", d.PluginPages.Issue, func() { d.LoadPluginPages(true) })
		}
		d.pluginList(c, items, v.pluginIssue, query)
	})
}

func pluginSearch(c *ui.Context, label string, query *string, hint string, changed func()) ui.Element {
	var field ui.Element
	widgets.Flex(ui.Row(c)).Height(32).Children(func() {
		field = widgets.SearchField(c, label, query, hint).Label(i18n.T(label)).Height(32).PaddingLeft(32)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			field.Focus()
		}
		ui.Icon(c, widgets.SearchIcon).Absolute().Left(9).Top(8).Size(16, 16).TextColor(widgets.Body).IgnoreInput(true)
		if changed != nil {
			field.OnChange(changed)
		}
		if *query != "" {
			field.PaddingRight(32)
			widgets.Quick(c, "close", "清空"+label, func() {
				*query = ""
				if changed != nil {
					changed()
				}
				field.Focus()
			}).Absolute().Right(2).Top(2)
		}
	})
	return field
}

type pluginListing struct {
	extension
	page   magpieapi.PluginPage
	panels []magpieapi.PluginPage
}

func (p extension) destinations() []string {
	var keys []string
	if _, ok := builtinViews[p.opens]; ok {
		keys = append(keys, p.opens)
	}
	for _, part := range p.parts {
		if _, ok := builtinViews[part.Key]; ok && part.Slot == "nav.page" && !slices.Contains(keys, part.Key) {
			keys = append(keys, part.Key)
		}
	}
	return keys
}

func (p pluginListing) matches(query string) bool {
	if query == "" || widgets.Matches(query, p.name, plugin.WithoutUser(p.id), p.pageTitle) {
		return true
	}
	if p.builtin {
		meta := builtinPlugins[p.id]
		return widgets.Matches(query, meta.title, meta.description) || slices.ContainsFunc(p.destinations(), func(key string) bool {
			return widgets.Matches(query, builtinViews[key].title, key)
		})
	}
	if widgets.Matches(query, p.searchTitles...) || widgets.Matches(query, p.moved...) ||
		widgets.Matches(query, p.page.Label(), p.page.Title, p.page.Key, builtinViews[p.page.Replaces].title) {
		return true
	}
	return slices.ContainsFunc(p.panels, func(panel magpieapi.PluginPage) bool {
		return widgets.Matches(query, panel.Label(), panel.Title, panel.Key, panelSlots[panel.Slot])
	})
}

func (p pluginListing) visibleIn(scope string) bool {
	switch scope {
	case "已安装":
		return !p.builtin
	case "页面与面板":
		return p.page.Key != "" || len(p.panels) != 0
	case "内置":
		return p.builtin
	case "已停用":
		return !p.enabled
	}
	return true
}

// Only active page owners trade places. Keep the other packages in their
// installation slots and attach each panel to its owner before filtering.
func (d *Editor) pluginListings(plugins []extension) (items, pages []*pluginListing) {
	active := make(map[string]*pluginListing)
	for _, p := range plugins {
		item := &pluginListing{extension: p}
		items = append(items, item)
		if !p.builtin && p.enabled && !p.flagged {
			active[p.id] = item
		}
	}
	if d.PluginPages.Data == nil {
		return items, nil
	}
	for _, page := range *d.PluginPages.Data {
		item := active[page.Spec]
		if item == nil {
			continue
		}
		if page.Slot != "" {
			item.panels = append(item.panels, page)
		} else if page.Key != "" && item.page.Key == "" {
			item.page = page
			pages = append(pages, item)
		}
	}
	next := 0
	for i, item := range items {
		if item.page.Key != "" {
			items[i] = pages[next]
			next++
		}
	}
	return items, pages
}

func (d *Editor) arrangePluginPages(pages []*pluginListing) {
	order := slices.Clone(pages)
	s := &core.Sheet{Title: "页面排序"}
	s.Dirty = func() bool { return !slices.Equal(order, pages) }
	s.Body = func(c *ui.Context) {
		for i, item := range order {
			page := item.page
			row := c.Key(page.Key)
			widgets.Row(row, 48).Gap(8).Children(func() {
				widgets.Flex(ui.Column(row)).Gap(2).Children(func() {
					widgets.Label(row, page.Label(), 14, widgets.Ink)
					widgets.Label(row, page.Key, 12, widgets.Body)
				})
				widgets.Button(row, "上移", false, func() {
					order[i-1], order[i] = order[i], order[i-1]
				}).Label(i18n.T("上移 ") + page.Label()).Disabled(i == 0)
				widgets.Button(row, "下移", false, func() {
					order[i+1], order[i] = order[i], order[i+1]
				}).Label(i18n.T("下移 ") + page.Label()).Disabled(i+1 == len(order))
			})
		}
	}
	s.Apply = func(ctx context.Context) (string, error) {
		if !s.Dirty() {
			return "", nil
		}
		current, err := magpieapi.Local.PluginPages(ctx)
		if err != nil {
			return "", err
		}
		current = slices.DeleteFunc(current, func(p magpieapi.PluginPage) bool { return p.Slot != "" })
		if !slices.EqualFunc(current, pages, func(p magpieapi.PluginPage, item *pluginListing) bool {
			return p.Spec == item.id && p.Key == item.page.Key
		}) {
			return "", core.ErrChanged
		}
		keys := make([]string, len(order))
		for i, item := range order {
			keys[i] = item.page.Key
		}
		return "", magpieapi.Local.ArrangePluginPages(ctx, keys)
	}
	d.Host.PromptSheet(s)
}

func (d *Editor) pluginList(c *ui.Context, items []*pluginListing, issue, query string) {
	var installed, builtin, essential []*pluginListing
	for _, item := range items {
		if !item.visibleIn(d.pluginScope) || !item.matches(query) {
			continue
		}
		switch {
		case !item.builtin:
			installed = append(installed, item)
		case item.essential:
			essential = append(essential, item)
		default:
			builtin = append(builtin, item)
		}
	}
	if len(installed)+len(builtin)+len(essential) == 0 {
		switch {
		case d.Plugins.Busy || d.PluginPages.Busy:
			widgets.Empty(c, "正在读取插件…")
		case issue != "" || d.PluginPages.Issue != "":
			return
		case query != "":
			pluginEmpty(c, "没有匹配的插件", "清空搜索", func() { d.pluginFilter = "" })
		case d.pluginScope == "页面与面板":
			pluginEmpty(c, "暂无可打开的插件页面或面板", "查看已安装插件", func() { d.pluginScope = "已安装" })
		case d.pluginScope == "已停用":
			pluginEmpty(c, "当前没有已停用的插件", "查看全部插件", func() { d.pluginScope = "" })
		case d.pluginScope == "内置":
			pluginEmpty(c, "暂无内置功能", "重新读取", d.LoadPlugins)
		default:
			pluginEmpty(c, "尚未安装插件", "浏览插件市场", d.OpenPluginMarket)
		}
		return
	}
	if len(installed) == 0 && query == "" && d.pluginScope == "" && issue == "" && d.PluginPages.Issue == "" {
		widgets.Row(c, 38).PaddingX(10).Gap(9).Children(func() {
			widgets.Icon(c, "插件", 17, widgets.Body)
			widgets.Label(c, "尚未安装第三方插件", 13, widgets.Body)
		})
	}
	width := d.ContentWidth
	if width == 0 {
		width, _ = c.Size()
	}
	for _, group := range []struct {
		title string
		items []*pluginListing
	}{
		{"已安装", installed}, {"内置功能", builtin}, {"核心组件", essential},
	} {
		if len(group.items) == 0 {
			continue
		}
		if d.pluginScope != "已安装" && d.pluginScope != "页面与面板" {
			widgets.Row(c, 32).PaddingX(10).Gap(8).Radius(6).Background(widgets.Soft).Children(func() {
				widgets.Label(c, group.title, 13, widgets.Ink).FontWeight(650)
				widgets.Label(c, widgets.Number(len(group.items)), 12, widgets.Body)
				if group.items[0].essential {
					widgets.Flex(ui.Box(c))
					widgets.Label(c, "始终启用", 12, widgets.Body)
				}
			})
		}
		for i, item := range group.items {
			if i > 0 {
				widgets.Rule(c)
			}
			d.pluginRow(c, *item, width < 460)
		}
	}
}

func pluginEmpty(c *ui.Context, title, action string, run func()) {
	ui.Column(c).FillWidth().PaddingY(20).Gap(10).AlignItems(ui.Center).Children(func() {
		widgets.Icon(c, "插件", 28, widgets.Body)
		widgets.Label(c, title, 14, widgets.Ink).FontWeight(600)
		if run != nil {
			widgets.Button(c, action, false, run)
		}
	})
}

func pluginMark(c *ui.Context, icon, fallback string) {
	if icon != "" {
		ui.Box(c).Size(34, 34).Shrink(0).Radius(8).Border(1, widgets.Line).Center().Children(func() {
			widgets.Brand(c, icon, icon, 32)
		})
		return
	}
	glyph := widgets.Icons[fallback]
	if fallback == "search" {
		glyph = widgets.SearchIcon
	} else if glyph == nil {
		glyph = widgets.Icons["插件"]
	}
	ui.Box(c).Size(34, 34).Shrink(0).Radius(8).Border(1, widgets.Line).Background(widgets.Soft).Center().Children(func() {
		ui.Icon(c, glyph).Size(19, 19).TextColor(widgets.Ink)
	})
}

func (p pluginListing) presentation() (title, subtitle, icon string) {
	if p.builtin {
		meta := builtinPlugins[p.id]
		description := meta.description
		if p.inUse && !p.essential {
			description = "使用中，请先停用关联功能"
		}
		return widgets.Fallback(meta.title, p.name), description, meta.icon
	}
	title, subtitle, icon = p.title(), p.name, "插件"
	if p.page.Key != "" {
		title = p.page.Label()
		icon = widgets.Fallback(builtinPlugins[p.page.Replaces].icon, "Artifacts")
	} else if len(p.panels) != 0 {
		icon = panelIcons[p.panels[0].Slot]
	} else if p.pageTitle != "" {
		icon = "Artifacts"
	}
	switch {
	case p.advisory != "":
		subtitle = p.advisory
	case p.issue != "":
		subtitle = p.issue
	case p.lastError != "":
		subtitle = "上次" + p.lastError
	case len(p.moved) > 0:
		subtitle = i18n.F("接管订阅 %s", strings.Join(p.moved, i18n.T("、")))
	case subtitle == title:
		spec := plugin.WithoutUser(p.id)
		switch {
		case len(p.panels) == 1:
			subtitle = panelSlots[p.panels[0].Slot]
		case plugin.IsPath(p.id):
			subtitle = "本机目录"
		case spec != title:
			subtitle = spec
		case plugin.IsGit(p.id):
			subtitle = "Git 仓库"
		default:
			subtitle = "npm 包"
		}
	}
	return title, subtitle, icon
}

func (d *Editor) pluginRow(c *ui.Context, p pluginListing, compact bool) {
	title, subtitle, icon := p.presentation()
	if p.builtin {
		title = i18n.T(title)
	}
	key := "插件 " + p.id
	if p.builtin {
		key = "内置 " + p.id
	}
	ui.Column(c.Key(key)).FillWidth().Shrink(0).Children(func() {
		ui.Row(c).FillWidth().MinHeight(56).Shrink(0).AlignItems(ui.Center).Padding(6, 8).Gap(10).Children(func() {
			pluginMark(c, p.icon, icon)
			widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
				widgets.RawTip(c, ui.Text(c, title).FillWidth().FontSize(14).FontWeight(650).LineHeight(1.25).MaxLines(2).TextColor(widgets.Ink), title)
				widgets.Row(c, 20).Gap(6).Children(func() {
					if target, ok := builtinViews[p.page.Replaces]; ok && p.page.Key != "" {
						widgets.TextAction(c, "打开原生"+target.title, func() {
							d.Host.Visit(target.section, target.sub)
						}).Height(20).Gap(2).Shrink(0).Children(func() {
							widgets.Label(c, "原生"+target.title, 12, widgets.Ink)
							widgets.Icon(c, "up", 12, widgets.Ink)
						})
						if compact {
							return
						}
						ui.Box(c).Size(1, 11).Background(widgets.Line)
					}
					widgets.Tip(c, widgets.Flex(widgets.Label(c, subtitle, 12, widgets.Body)), subtitle)
				})
			})
			d.pluginActions(c, p, title)
			if !p.essential {
				d.pluginToggle(c, p, title, compact)
			}
		})
		for _, panel := range p.panels {
			d.pluginPanelRow(c, panel, subtitle)
		}
	})
}

func pluginLink(c *ui.Context, label, text string, run func()) {
	widgets.Action(c, label, run).Height(28).PaddingX(5).Gap(4).Shrink(0).Children(func() {
		widgets.Label(c, text, 13, widgets.Ink)
		widgets.Icon(c, "up", 14, widgets.Ink)
	})
}

func (d *Editor) pluginActions(c *ui.Context, p pluginListing, title string) {
	ui.Row(c).AlignItems(ui.Center).Gap(3).Shrink(0).Children(func() {
		if !p.builtin {
			if p.page.Key != "" {
				pluginLink(c, "打开插件 "+p.page.Label(), "打开", func() { d.OpenPlugin(p.page, nil, nil) })
			}
			busy := d.Saving || d.Plugins.Busy
			widgets.Action(c, "插件详情 "+title, func() { d.pluginInfo(p.extension) }).
				Height(28).PaddingX(6).Disabled(busy).Children(func() {
				widgets.Label(c, "详情", 13, widgets.Ink)
			})
			widgets.Quick(c, "trash", "卸载 "+title, func() { d.uninstallPlugin(p.extension, title) }).Disabled(busy)
			return
		}
		if !p.enabled {
			return
		}
		for _, key := range p.destinations() {
			target := builtinViews[key]
			pluginLink(c, "打开"+target.title, target.title, func() { d.Host.Visit(target.section, target.sub) })
		}
		tab, _, _ := strings.Cut(p.settings, " ")
		if p.id == "redact" {
			pluginLink(c, "设置 "+title, "设置", func() { d.Host.Visit("02-Requests", "脱敏规则") })
		} else if category := map[string]string{"privacy": "隐私与安全", "models": "模型与路由", "network": "网络与共享"}[tab]; category != "" {
			pluginLink(c, "设置 "+title, "设置", func() { d.OpenSettings(category) })
		}
	})
}

func (d *Editor) pluginToggle(c *ui.Context, p pluginListing, title string, compact bool) {
	status := widgets.EnabledText(p.enabled)
	if p.advisory != "" {
		status = "有风险"
	} else if v := d.pluginViews[p.page.URL]; p.page.Key != "" && v != nil && v.busy {
		status = "运行中"
	}
	on := p.enabled
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Box(c).Size(1, 18).Background(widgets.Line)
		if !compact {
			widgets.Label(c, status, 12, widgets.Body).Width(38).TextAlign(ui.End)
		}
		locked := d.Saving || d.Plugins.Busy || p.inUse || p.flagged && !p.enabled
		toggle := widgets.Switch(c.Key("开关"), &on).Label(i18n.T("启用 ") + title).Disabled(locked)
		widgets.Tip(c, toggle, title+"  "+status).OnChange(func() {
			d.changePluginState(p.extension, title, nil)
		})
	})
}

func (d *Editor) changePluginState(p extension, title string, refresh func()) {
	if p.enabled && len(p.moved) > 0 {
		explanation := i18n.F("停用「%s」将同时停用以下订阅：%s。登录记录会保留，重新启用插件后可继续使用。", title, strings.Join(p.moved, i18n.T("、")))
		d.confirmPluginStop(p, "停用", explanation, func(ctx context.Context, spec string) error {
			return provider.SetPluginOff(ctx, spec, true)
		})
		return
	}
	d.Host.ChangeAfter(widgets.EnabledText(!p.enabled)+"「"+title+"」", func() error { return p.toggle(d.Ctx) }, func() {
		if !p.builtin {
			d.pluginChanged(p.id)
		}
		if refresh != nil {
			refresh()
		}
	})
}

var panelBranch = widgets.Symbol("M6 3v8a4 4 0 0 0 4 4h10")

func (d *Editor) pluginPanelRow(c *ui.Context, panel magpieapi.PluginPage, subtitle string) {
	label, action := "打开插件 "+panel.Label(), "打开"
	open := func() { d.OpenPlugin(panel, nil, nil) }
	if panel.Slot == "provider" {
		label, action = "选择供应商 "+panel.Label(), "选择供应商"
	}
	widgets.Action(c, "面板 "+panel.Key, open).Label(i18n.T(label)).FillWidth().Height(32).MarginBottom(5).
		PaddingLeft(22).PaddingRight(13).Gap(10).Children(func() {
		ui.Icon(c, panelBranch).Size(20, 20).TextColor(widgets.Dim).Shrink(0)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, panel.Label(), 13, widgets.Ink)), panel.Label())
		if slot := panelSlots[panel.Slot]; slot != "" && slot != panel.Label() && slot != subtitle && panel.Slot != "provider" {
			widgets.Label(c, slot, 12, widgets.Body).Shrink(0)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
			widgets.Label(c, action, 13, widgets.Ink)
			widgets.Icon(c, "up", 14, widgets.Ink)
		})
	})
}

// A provider panel needs the same subject as an invocation from the provider
// editor. Only keep its public selection fields while the picker is open.
func (d *Editor) choosePanelProvider(panel magpieapi.PluginPage) {
	d.Host.Prepare("选择供应商", func(ctx context.Context) (*core.Sheet, error) {
		if err := provider.FileError(); err != nil {
			return nil, err
		}
		type option struct{ id, name, icon string }
		var options []option
		for _, p := range provider.All() {
			if !p.Hidden && !p.Forgot && panel.SupportsProvider(p.ID) {
				options = append(options, option{p.ID, p.Shown(), p.Icon})
			}
		}
		var filter string
		return &core.Sheet{Title: "选择供应商", FullBody: func(c *ui.Context) {
			widgets.Row(c, 40).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, panel.Label(), 14, widgets.Body)), panel.Label())
			})
			if len(options) == 0 {
				pluginEmpty(c, "暂无适用的供应商", "管理供应商", func() {
					d.Host.PromptSheet(nil)
					d.Host.Visit("03-Providers", "")
				})
				return
			}
			widgets.Row(c, 42).Children(func() {
				pluginSearch(c, "搜索适用的供应商", &filter, "搜索供应商名称或 ID", nil)
			})
			var matches []option
			for _, o := range options {
				if widgets.Matches(filter, o.id, o.name) {
					matches = append(matches, o)
				}
			}
			if len(matches) == 0 {
				widgets.Empty(c, "没有匹配的供应商")
				return
			}
			widgets.List(c.Key(filter), nil, len(matches), func(i int) {
				o := matches[i]
				widgets.Action(c, "打开供应商面板 "+o.id, func() {
					d.OpenPlugin(panel, map[string]any{"id": o.id, "name": o.name}, nil)
				}).FillWidth().Height(48).PaddingX(8).Gap(10).Children(func() {
					widgets.Brand(c, o.id, o.icon, 24)
					widgets.Tip(c, widgets.Flex(widgets.Label(c, o.name, 14, widgets.Ink)), o.name)
					widgets.Tip(c, widgets.Label(c, o.id, 13, widgets.Body).MaxWidth(148), o.id)
					widgets.Icon(c, "up", 15, widgets.Body)
				})
				widgets.Rule(c)
			})
		}}, ctx.Err()
	})
}
