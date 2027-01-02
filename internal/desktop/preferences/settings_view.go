package preferences

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var settingsGroups = []struct{ name, icon string }{
	{"通用", "Advanced"},
	{"托盘", "tray"},
	{"用量与通知", "01-Usage"},
	{"网络与共享", "Gateway"},
	{"模型与路由", "路由组"},
	{"隐私与安全", "脱敏记录"},
	{"备份与恢复", "export"},
	{"运行诊断", "test"},
	{AboutGroup, "details"},
}

func (d *Editor) OpenSettings(group string) {
	d.FindSetting(group, "")
}

func (d *Editor) FindSetting(group, query string) {
	d.Host.Navigate(core.Location{
		Section: "Advanced", Sub: "Magpie 设置", Tab: "概览", Query: d.Base(),
		SettingsGroup: widgets.Fallback(group, "通用"), SettingsFilter: query,
	})
}

func (d *Editor) SettingsSelection() (string, string) {
	return widgets.Fallback(d.settingsGroup, "通用"), d.settingsFilter
}

func (d *Editor) RestoreSettings(group, query string) {
	if group == "Magpie" {
		group = AboutGroup
	}
	d.settingsGroup, d.settingsFilter = group, query
	if d.Sub == "会话权限" {
		// A directory may have appeared or moved since Settings was opened.
		d.InvalidateSettings()
	}
	if group == "托盘" {
		d.Host.FetchTrayCards()
	}
}

func (d *Editor) ClearSettingsSearch() { d.settingsFilter = "" }

func (d *Editor) SettingView(c *ui.Context, v *Configuration) {
	if d.Sub == "插件" {
		if v == nil {
			v = &Configuration{pluginIssue: d.Plugins.Issue}
		}
		d.plugins(c, v)
		return
	}
	if v == nil || d.Settings.Issue != "" {
		fields := append(localFields(), displayFields(d.Display)...)
		v = &Configuration{localOnly: true, Fields: append(fields, resourceSyncField), providerIssue: "尚未检查", pluginIssue: "尚未检查"}
	}
	d.settingsView(c, v)
}

func (d *Editor) settingsView(c *ui.Context, v *Configuration) {
	group, query := d.SettingsSelection()
	query = strings.TrimSpace(query)
	navWidth := min(float32(158), max(118, d.ContentWidth*.21))
	showIcons := true
	if i18n.Lang() != "zh" {
		need := navWidth
		for _, group := range settingsGroups {
			w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(group.name), Font: c.Theme().Font, Size: 14, Weight: 650})
			need = max(need, w+51)
		}
		// At minimum window size the icon column is less useful than
		// uncropped navigation labels. Leave room for the zoom controls.
		limit := min(float32(220), max(118, d.ContentWidth-360))
		showIcons = limit >= need
		if !showIcons {
			need = max(navWidth, need-25)
		}
		navWidth = min(limit, need)
	}
	gap := widgets.PaneGap(d.ContentWidth)
	ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(gap).Children(func() {
		ui.Column(c).Width(navWidth).Shrink(0).FillHeight().Children(func() {
			d.settingsMenu(c, group, query != "", showIcons)
		})
		widgets.Flex(ui.Column(c)).FillHeight().Children(func() {
			width := d.ContentWidth - navWidth - gap
			key := d.Sub + "/" + group + "/" + query
			widgets.ScrollPage(c, key, func() {
				switch {
				case query != "":
					d.searchSettings(c, v, query, width)
				case d.Sub == "会话权限":
					widgets.SettingRow(c).Children(func() {
						widgets.IconButton(c, "prev", "隐私与安全", false, func() { d.OpenSettings("隐私与安全") })
					})
					if v.localOnly {
						settingHeading(c, "会话读取权限")
						if d.Settings.Issue != "" {
							widgets.Paragraph(c, "暂时无法读取会话权限。请在上方重试，原有设置会保留。")
						}
					} else {
						d.permissions(c, v)
					}
				case group == "备份与恢复":
					d.backups(c, width)
				case group == "运行诊断":
					d.diagnostics(c, v)
				case group == AboutGroup:
					d.about(c, v, width)
				default:
					d.groupSettings(c, v, group, "", width)
				}
			})
		})
	})
}

func (d *Editor) settingsMenu(c *ui.Context, current string, searching, showIcons bool) {
	const spacing = 3
	h := min(float32(38), max(30, (d.ContentHeight-47-24)/float32(len(settingsGroups)))) - spacing
	widgets.Scroll(c.Key("设置分类")).Children(func() {
		ui.Column(c).FillWidth().PaddingY(6).Shrink(0).Children(func() {
			for _, group := range settingsGroups {
				if group.name == "备份与恢复" {
					ui.Box(c).Height(1).FillWidth().Background(widgets.Line).MarginY(5)
				}
				active := !searching && group.name == current
				tone := widgets.Body
				row := widgets.Action(c, group.name, func() {
					d.OpenSettings(group.name)
				}).FillWidth().Height(h).MarginBottom(spacing).Justify(ui.Start).Gap(9).PaddingX(10)
				if active {
					tone = widgets.Ink
					row.Background(widgets.Shade)
				} else if row.Hovered() {
					row.Background(widgets.Soft)
				}
				row.Children(func() {
					if active {
						widgets.SelectionMark(c, h)
					}
					if showIcons {
						widgets.Icon(c, group.icon, 16, tone)
					}
					name := widgets.Flex(widgets.Label(c, group.name, 14, tone))
					widgets.Tip(c, name, group.name)
					if active {
						name.FontWeight(650)
					}
					if group.name == AboutGroup && d.Updates.Badge() {
						ui.Box(c).Absolute().Top(4).Right(4).Size(6, 6).Radius(3).Background(ui.Hex("#de653b")).IgnoreInput(true)
					}
				})
			}
		})
	})
}

func settingHeading(c *ui.Context, title string) {
	widgets.SettingRow(c).PaddingTop(6).Children(func() { widgets.Heading(c, title) })
	widgets.Rule(c)
}

func settingLink(c *ui.Context, title, value string, open func()) {
	settingDetail(c, title, title, value, open)
}

func settingDetail(c *ui.Context, key, title, value string, open func()) {
	value = settingDisplayValue(value)
	widgets.SettingAction(c, key, open).Children(func() {
		widgets.Tip(c, widgets.Label(c, title, 14, widgets.Ink).MaxWidthPercent(54), title)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, value, 14, widgets.Body)).TextAlign(ui.End), value)
		widgets.Icon(c, "next", 16, widgets.Body)
	})
	widgets.Rule(c)
}

func settingStatus(c *ui.Context, title, value string) {
	widgets.Row(c, 40).PaddingX(widgets.SettingInset).Gap(10).Children(func() {
		widgets.Tip(c, widgets.Label(c, title, 14, widgets.Body).MaxWidthPercent(54), title)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, value, 14, widgets.Ink)).TextAlign(ui.End), value)
		ui.Box(c).Width(16) // Reserve the arrow column used by settingLink.
	})
}

func (d *Editor) searchSettings(c *ui.Context, v *Configuration, query string, width float32) {
	matched := false
	for _, group := range settingsGroups {
		if d.groupSettings(c, v, group.name, query, width) {
			matched = true
		}
	}
	if !matched {
		widgets.Empty(c, "暂无匹配的设置")
	}
}

// Only matching fields and destinations are rendered. Search uses the same
// controls as the category view, including local preferences.
func (d *Editor) groupSettings(c *ui.Context, v *Configuration, group, query string, width float32) bool {
	c = c.Key(group)
	var fields []Preference
	if group == "模型与路由" && !v.localOnly && widgets.Matches(query, group, "模型名称格式", i18n.T(group), i18n.T("模型名称格式"), "Agent 全局模型列表名称 plainNames modelNameFormat 供应商在前") {
		fields = append(fields, Preference{Key: "modelNameFormat", Title: "模型名称格式",
			Inline: widgets.Fallback(v.nameFormat, provider.SuffixOn), options: widgets.ModelNameFormats})
	}
	for _, field := range v.Fields {
		if field.Category == group && (query == "" || widgets.Matches(query, field.Key, field.Title, group, field.SearchTerms())) {
			fields = append(fields, field)
		}
	}
	shown := false
	begin := func() {
		if shown {
			return
		}
		shown = true
		if query != "" {
			settingHeading(c, group)
		}
	}
	link := func(name, note, terms string, open func()) {
		if query == "" || widgets.Matches(query, name, group, terms, i18n.T(name), i18n.T(group), i18n.T(note)) {
			begin()
			settingLink(c, name, note, open)
		}
	}
	switch {
	case group == "模型与路由" && !v.localOnly && query != "":
		link(searchAPITitle, searchAPINote, "联网搜索 搜索服务 搜索密钥 搜索引擎 并行搜索 Search API Tavily Brave Exa SearXNG", d.ManageSearchAPIs)
	case group == "隐私与安全" && !v.localOnly:
		link("会话读取权限", v.reads.summary(), "Agent 会话权限 暂未发现 以后发现的 Agent", func() { d.Host.Visit("Advanced", "会话权限") })
		link("网关会话记录", "保留时间与空间上限", "网关会话保留天数 网关会话空间上限 gatewayKeepDays gatewayKeepMB 清除记录", func() { d.Host.GatewayRecording() })
		link("MCP 服务遥测", "在 MCP 管理中调整", "关闭遥测 隐私 telemetry", func() { d.Host.OpenMCPPrivacy() })
		link("请求归档", "保存位置与容量", "archive 请求响应", d.archiveSettings)
		d.maskSettingsLink(c, v, query, begin)
	case group == "网络与共享" && !v.localOnly:
		link("局域网共享", "网关监听地址与端口", "LAN 监听地址 端口", func() { d.Host.Visit("Gateway", "") })
		allowed := widgets.Fallback(strings.Join(v.allowed, "、"), "无限制")
		if v.allowEnv {
			allowed = "由环境变量指定 " + allowed
		}
		link("来源地址限制", allowed, "IP 白名单 MAGPIE_ALLOW_IPS", func() {
			if v.allowEnv {
				d.Host.PromptSheet(&core.Sheet{Title: "来源地址限制", Body: func(c *ui.Context) {
					widgets.Paragraph(c, "当前由环境变量 MAGPIE_ALLOW_IPS 指定。")
					widgets.Paragraph(c, strings.Join(v.allowed, "\n"))
				}})
				return
			}
			d.editAllowed(v.allowed)
		})
		link("网关密钥", "管理接入授权", "API key", func() { d.Host.Visit("Gateway", "网关密钥") })
		link("MCP Hub", "共享服务、工具与客户端", "MCP 管理 代码模式 路由工具 接入 MCP Hub 本机标识 run_code", func() { d.Host.OpenMCPPrivacy() })
		link("代理管理", "命名代理与代理组", "proxy proxies SSH SOCKS5 最低延迟 故障切换", func() { d.Host.ManageProxies() })
	case group == "备份与恢复":
		link("数据目录与迁移", "独立目录与本机导入", "Magpie 共享 共用 切换 数据迁移", d.OpenStorage)
		link("管理备份", "本机备份与同步", "导入 导出 加密 还原 WebDAV S3 R2 MinIO GitHub Azure Blob 自动备份 立即备份 同步", func() { d.OpenSettings(group) })
	case group == "运行诊断":
		link("查看诊断", "运行状态与配置检查", "检查网关 本机用量索引 重新同步 复制诊断摘要", func() { d.OpenSettings(group) })
	case group == AboutGroup:
		link("关于 Relayouter", "版本与更新", AboutTerms(), func() { d.OpenSettings(group) })
	}
	if len(fields) > 0 {
		begin()
		if group == "模型与路由" && query == "" {
			d.modelSections(c, fields, width)
		} else {
			d.fieldRows(c, fields, width)
		}
	}
	if v.displayIssue != "" && (group == "托盘" || group == "通用") && query == "" {
		widgets.Paragraph(c, "无法读取本机外观和托盘偏好，"+v.displayIssue)
	}
	if group == "托盘" && v.displayIssue == "" && (!v.localOnly || d.Display != nil) {
		if query == "" {
			d.Host.TraySettings(c, width)
		} else {
			link("快速面板额度", "托盘", "账号 固定 窗口 跟随活跃账号 隐藏供应商 trayUsages trayWindows panelUsageHidden", func() { d.OpenSettings(group) })
		}
	}
	return shown
}

func (d *Editor) maskSettingsLink(c *ui.Context, v *Configuration, query string, begin func()) {
	const name = "请求脱敏"
	match := widgets.Matches(query, name, "隐私与安全", "脱敏记录 脱敏规则 自定义规则 测试脱敏 本机测试 预览 例外名单 项目脱敏例外 按类型处理 处理方式",
		"原文改发 改发目标 允许原文 免脱敏 例外供应商 redactRouteTo", "本机脱敏模型 本地模型 图片文字识别 OCR 规则包")
	for _, f := range v.Fields {
		if f.Category == "脱敏" && widgets.Matches(query, f.Title, f.Key, f.aliases) {
			match = true
			break
		}
	}
	if !match {
		return
	}
	begin()
	title, destination := name, "脱敏规则"
	if query != "" {
		switch {
		case widgets.Matches(query, "测试脱敏", "本机测试", "预览") && !widgets.Matches(query, name):
			title, destination = "测试脱敏", "测试脱敏"
		case widgets.Matches(query, "脱敏记录") && !widgets.Matches(query, name):
			title, destination = "脱敏记录", "脱敏记录"
		case widgets.Matches(query, "自定义规则"):
			title = "自定义规则"
		}
	}
	settingLink(c, title, "网关 → "+destination, func() { d.Host.Visit("02-Requests", destination) })
}

func (d *Editor) fieldRows(c *ui.Context, fields []Preference, width float32) {
	const gap = 24
	if width < 900 {
		for _, field := range fields {
			d.settingRow(c.Key(field.Key), field, width)
		}
		return
	}
	for i := 0; i < len(fields); i += 2 {
		ui.Row(c).FillWidth().Gap(gap).Shrink(0).Children(func() {
			for col := range 2 {
				widgets.Flex(ui.Column(c)).Children(func() {
					if i+col < len(fields) {
						field := fields[i+col]
						d.settingRow(c.Key(field.Key), field, (width-gap)/2)
					}
				})
			}
		})
	}
}

// Set by build.ps1. Magpie's own version identifies the embedded gateway.
var clientVersion = "开发版"

func ClientVersion() string { return clientVersion }

func (d *Editor) indexStatus() string {
	switch {
	case d.Refreshing:
		return "正在同步"
	case d.RefreshError != "" || d.ReadError != "":
		return "读取失败"
	case d.Page == nil:
		return "等待读取"
	default:
		return "就绪"
	}
}

// Raw errors can contain paths, URLs and credentials. Only copy fixed
// status labels, including when the configuration could not be loaded.
func (d *Editor) diagnosticSummary(v *Configuration) string {
	check := func(issue string) string {
		if issue != "" {
			return "读取失败"
		}
		if v.localOnly {
			return "尚未检查"
		}
		return "读取正常"
	}
	lines := []string{
		"Relayouter " + clientVersion,
		"Magpie " + gateway.Version,
		runtime.GOOS + "/" + runtime.GOARCH + " " + runtime.Version(),
		d.Host.GatewayStatus(),
		"共享配置 " + check(d.Settings.Issue),
	}
	if !v.localOnly {
		lines = append(lines, "供应商配置 "+check(v.providerIssue), "插件配置 "+check(v.pluginIssue))
	}
	return strings.Join(append(lines, "用量索引 "+d.indexStatus()), "\r\n")
}

func (d *Editor) diagnostics(c *ui.Context, v *Configuration) {
	widgets.SettingRow(c).Gap(10).Children(func() {
		widgets.Heading(c, "运行状态")
		ui.Spacer(c)
		widgets.Tip(c, widgets.Button(c, "复制诊断摘要", false, func() {
			d.CopyText(d.diagnosticSummary(v))
		}), "仅复制版本、系统架构及各项检查状态")
	})
	settingLink(c, "检查网关", d.Host.GatewayStatus(), func() { d.Host.Visit("Gateway", "") })
	if v.address != "" {
		settingStatus(c, "网关地址", v.address)
	}
	settingHeading(c, "配置检查")
	status := "读取正常"
	if v.localOnly {
		status = widgets.Fallback(d.Settings.Issue, "读取中")
	}
	settingStatus(c, "共享配置", status)
	settingStatus(c, "供应商配置", widgets.Fallback(v.providerIssue, "读取正常"))
	settingStatus(c, "插件配置", widgets.Fallback(v.pluginIssue, "读取正常"))
	settingHeading(c, "本机用量索引")
	state := d.indexStatus()
	if !d.Refreshing {
		state = widgets.Fallback(d.RefreshError, widgets.Fallback(d.ReadError, state))
	}
	settingStatus(c, "同步状态", state)
	if d.Page != nil && !d.Page.Updated.IsZero() {
		settingStatus(c, "最近同步", d.Page.Updated.Local().Format("2006-01-02 15:04:05"))
		settingStatus(c, "统计范围", widgets.PeriodName(d.Query.Period)+"    /    "+widgets.Number(d.Page.Total)+" 条记录")
	}
	settingLink(c, "重新同步", "重新读取本机账本", d.Host.Refresh)
}
