package desktop

import (
	"math"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var searchSettings = sync.OnceValue(func() []preferences.Preference {
	return preferences.SettingsFields(settings.Defaults())
})

func (d *desktop) settingCommands(f *commandFinder) {
	f.builtin(command{title: "搜索 API", note: "设置 → 模型与路由", icon: "search", run: d.ManageSearchAPIs}, "联网搜索 搜索服务 搜索密钥 并行搜索 Tavily Brave Exa SearXNG")
	for _, field := range searchSettings() {
		f.builtin(command{title: field.Title, note: "设置 → " + field.Category, icon: "Advanced", run: func() {
			if field.Category == "脱敏" {
				d.Visit("02-Requests", "脱敏规则")
				return
			}
			d.FindSetting(field.Category, field.Title)
		}}, field.Key, field.SearchTerms())
	}
	for _, link := range []struct{ title, group, terms string }{
		{"模型名称格式", "模型与路由", "plainNames modelNameFormat 供应商在前"},
		{"来源地址限制", "网络与共享", "IP 白名单 MAGPIE_ALLOW_IPS"},
		{"快速面板额度", "托盘", "固定账号 窗口 跟随活跃账号 隐藏供应商"},
		{"MCP 服务遥测", "隐私与安全", "请求本机服务关闭遥测 telemetry"},
		{"会话读取权限", "隐私与安全", "会话权限 读取权限"},
		{"请求归档", "隐私与安全", "archive 保存位置 容量"},
	} {
		f.builtin(command{title: link.title, note: "设置 → " + link.group, icon: "Advanced", run: func() {
			d.FindSetting(link.group, link.title)
		}}, link.terms)
	}
	f.builtin(command{title: "网关会话记录", note: "隐私与安全", icon: "Gateway", run: d.GatewayRecording}, "保留天数 保留时间 空间上限 清除记录 聊天记录 history")
	f.builtin(command{title: "数据目录与迁移", note: "设置 → 备份与恢复", icon: "备份", run: d.OpenStorage}, "独立目录 本机导入 共用 切换 Magpie storage")
	f.builtin(command{title: "备份与恢复", note: "设置 → 备份与恢复", icon: "备份", run: func() { d.OpenSettings("备份与恢复") }}, "WebDAV S3 R2 MinIO GitHub Azure Blob 自动备份 导出 导入 同步 加密 还原 backup export import restore")
	f.builtin(command{title: "运行诊断", note: "设置 → 运行状态与配置检查", icon: "诊断", run: func() { d.OpenSettings("运行诊断") }}, "检查网关 用量索引 重新同步 复制诊断摘要 diagnostics")
	f.builtin(command{title: preferences.AboutGroup, note: "设置 → Relayouter", icon: "details", run: func() { d.OpenSettings(preferences.AboutGroup) }}, preferences.AboutTerms())
	f.builtin(command{title: "局域网共享", note: "网关 → LAN", icon: "Gateway", run: d.EditGatewayLAN}, "端口 监听地址 共享网关 内网 远程 手机")
	f.builtin(command{title: "代理管理", note: "供应商 命名代理与代理组", icon: "03-Providers", run: d.ManageProxies}, "proxy proxies 网络代理 VPN SOCKS")
	// Unscoped searches already include the dedicated MCP commands.
	if d.scope == "设置" {
		f.builtin(command{title: "MCP Hub", note: "网络与共享 → MCP 管理", icon: "Gateway", run: d.OpenMCPPrivacy}, "接入 MCP Hub 工具与说明 本机标识 代码模式 run_code")
	}
}

func (d *desktop) connectionCommands(f *commandFinder, src commandSource) {
	if f.includes("连接") && src.agents != nil {
		for _, item := range src.agents.Items {
			cmd := command{title: item.Name, note: "Agent", icon: "Agents", brand: item.ID, mark: src.agents.Agents[item.ID].Icon, run: func() { d.OpenAgent(item.ID) }}
			f.add(cmd, item.ID)
			if src.term == "" {
				continue
			}
			quick, advanced := src.agents.Agents[item.ID].SearchFields()
			addFields := func(tab string, fields []widgets.Item) {
				for _, field := range fields {
					entry := cmd
					entry.title, entry.note = field.Name, item.Name+"  "+i18n.T(tab)
					entry.run = func() { d.OpenAgentField(item.ID, tab, field.Name) }
					f.addField(entry, field.ID, item.ID)
				}
			}
			addFields("快捷切换", quick)
			addFields("高级设置", advanced)

			if !src.disabled.Library {
				addFields("上下文与压缩", []widgets.Item{{ID: "命令压缩 Token 工具", Name: "RTK"}, {ID: "上下文隔离 压缩 ctx-mode", Name: "Context Mode"}})
			}
			for _, tab := range []struct{ name, terms string }{
				{"模型列表", "显示 隐藏 排序 模型显隐 自带模型 model list"},
				{"上下文与压缩", "context compact 压缩阈值"},
				{"高级设置", "高级配置"},
				{"配置预览", "配置文件 config"},
				{"快捷切换", "模型 推理强度 model"},
			} {
				entry := cmd
				entry.title, entry.note = tab.name, "Agent "+item.Name
				entry.run = func() { d.OpenAgentTab(item.ID, tab.name) }
				f.addField(entry, tab.terms, item.ID)
			}
		}
	}
	if f.includes("连接") && src.keyNames != nil {
		for _, key := range *src.keyNames {
			f.add(command{title: key.Name, note: i18n.T("网关密钥"), icon: "网关密钥", run: func() { d.OpenGatewayKey(key.ID) }}, "API Key")
		}
	}
	p := src.providers
	if p == nil {
		return
	}
	if f.includes("连接") && (f.contains("预设") || f.contains("添加") || f.contains("接入")) {
		for i := range p.Presets {
			preset := &p.Presets[i]
			f.add(command{
				title: i18n.T("添加") + " " + widgets.MagpieCaption(preset.Name), note: i18n.T("供应商预设"), icon: "03-Providers",
				brand: preset.ID, mark: preset.Icon,
				run: func() {
					d.Visit("03-Providers", "")
					d.AddProviderPreset(preset.ID)
				},
			}, connections.PresetKeywords(preset), "接入", i18n.T("接入"), "添加", "预设")
		}
	}
	if f.includes("连接") && !src.disabled.Groups {
		for _, item := range p.GroupItems {
			f.add(command{title: item.Name, note: i18n.T("路由组"), icon: "路由组", run: func() { d.OpenRouteGroup(item.ID) }}, item.ID, "group")
		}
	}
	findProxy := f.contains("模型代理") || strings.Contains(f.term, "model proxy") ||
		f.scope == "模型" && (f.contains("代理") || strings.Contains(f.term, "proxy"))
	for _, item := range p.Items {
		provider := p.Sources[item.ID]
		if f.includes("连接") {
			base := command{title: item.Name, note: i18n.T("供应商"), icon: "03-Providers", brand: item.ID, mark: provider.Icon, run: func() { d.OpenProvider(item.ID) }}
			f.add(base, item.ID, "provider")
			if src.term != "" {
				entry := base
				entry.title, entry.note = "网关密钥授权", i18n.T("供应商")+" "+item.Name
				entry.run = func() { d.ProviderKeyAccess(provider) }
				f.addField(entry, "访问权限 模型范围", item.ID)
			}
			for _, key := range provider.Keys {
				if key.Name == "" {
					continue
				}
				entry := base
				entry.title, entry.note = key.Name, i18n.T("密钥")+" "+item.Name
				entry.run = func() { d.ManageKey(provider, key) }
				f.add(entry, "API Key")
			}
			for _, a := range d.FindAccounts(provider, "", math.MaxInt) {
				account := base
				account.title, account.note, account.icon = a.Name, i18n.T("账号")+" "+item.Name, "额度"
				if a.Note != "" {
					account.note += "  " + a.Note
				}
				account.run = func() { d.OpenAccountDetails(item.ID, a.ID) }
				user := ""
				if src.reveal {
					user = a.ID
				}
				f.add(account, user, "账户 登录")
			}
			if src.term != "" && !provider.IsSubscription() {
				for _, opt := range []struct{ title, tab, terms string }{
					{"基础设置", "", "编辑供应商 名称 地址 端点 baseURL"},
					{"代理与兼容", "network", "网络代理 上游代理 代理组 proxy SOCKS"},
					{"更多地址", "api", "模型拉取 多地址"},
					{"请求与认证", "request", "认证方式 auth"},
					{"供应商图标", "", "提取图标 网站图标 favicon icon logo"},
					{"协议探测", "", "测试协议 端点检测"},
					{"额外请求头", "request", "headers 自定义请求头"},
					{"额外请求体", "request", "body 自定义参数 JSON"},
					{"透传请求头", "request", "pass headers"},
					{"透传响应头", "request", "reply response headers"},
				} {
					if opt.title == "协议探测" && !provider.CanDetectProtocol {
						continue
					}
					entry := base
					entry.title, entry.note = opt.title, i18n.T("供应商")+" "+item.Name
					entry.run = func() { d.OpenProviderField(item.ID, opt.tab, opt.title) }
					f.addField(entry, opt.terms, item.ID)
				}
			}
			if src.term != "" {
				keys := base
				keys.title, keys.note = "密钥与账号", i18n.T("供应商")+" "+item.Name
				f.addField(keys, "API Key apikey 秘钥 令牌 订阅 登录", item.ID)
			}
		}
		if !f.includes("模型") {
			continue
		}
		for _, model := range provider.AllModels {
			title := widgets.Fallback(model.Name, model.ID)
			if title != model.ID {
				title += "  " + model.ID
			}
			cmd := command{title: title, note: i18n.T("模型") + " " + item.Name, icon: "model", brand: item.ID, mark: provider.Icon, run: func() { d.OpenProviderModel(item.ID, model.ID) }}
			if findProxy && model.ID != "" && model.ID != "*" {
				entry := cmd
				entry.title = i18n.T("模型代理") + " " + title
				entry.run = func() { d.OpenModelProxy(provider, model) }
				f.add(entry, "model proxy", item.ID)
			}
			if f.scope == "模型" {
				f.add(cmd, model.ID, model.Name, model.Note, item.ID)
			} else {
				f.addChild(cmd, model.ID+" "+model.Name+" "+model.Note, item.ID)
			}
		}
	}
}

// Selecting a resource action from quick find should use the same project
// as clicking it in the library. A lookup by name still isolates the hit.
func (d *desktop) visitResourceAction(kind, query string) {
	to := core.Location{Section: "Library", Sub: kind, Tab: "概览", Query: d.Base(), ResourceQuery: query}
	if (kind == "技能" || kind == "子 Agent" || kind == "MCP 服务") && d.Section == "Library" && d.Sub != "回收站" {
		if d.ResourceMenu.Selected == kind {
			return
		}
		to.ResourceAgent = d.AgentFilter
		to.ResourceProject, _ = d.ResourceFilters()
	}
	d.Navigate(to)
}

func (d *desktop) resourceCommands(f *commandFinder, src commandSource) {
	if lib := src.shelf; lib != nil {
		f.builtin(command{title: "资源回收站", note: "资源库 → 已删除", icon: "trash", run: func() { d.Visit("Library", "回收站") }}, "恢复 还原 永久删除 垃圾 trash")
		for _, entry := range []struct{ title, kind, terms string }{
			{"安装技能", "技能", "导入技能 skills 仓库 GitHub 本机目录 SKILL.md"},
			{"导入子 Agent", "子 Agent", "导入子智能体 subagent Markdown GitHub 本地文件 仓库"},
		} {
			f.builtin(command{title: entry.title, note: "资源库 → " + entry.kind, icon: entry.kind, run: func() {
				d.visitResourceAction(entry.kind, "")
				d.OpenResourceImport(lib, entry.kind)
			}}, entry.terms)
		}
		f.builtin(command{title: "新建子 Agent", note: "资源库 → 子 Agent", icon: "子 Agent", run: func() {
			d.visitResourceAction("子 Agent", "")
			d.NewSubagent()
		}}, "新建子智能体 创建子Agent subagent 子agent模型 子智能体模型 选择模型 推理强度")
		f.builtin(command{title: "共享指令", note: "资源库 → 指令集", icon: "指令集", run: d.OpenSharedInstructions}, "已有指令 导入 预览 写入 Agent 附加内容")
		f.builtin(command{title: "Hub 工具与说明", note: "MCP 管理", icon: "MCP 服务", run: d.OpenHubOptions}, "MCP Hub 代码模式 run_code 路由 按需 工具列表 本机标识")
		f.builtin(command{title: "接入 MCP Hub", note: "网关 → 接入说明", icon: "Gateway", run: d.OpenHubClients}, "Cursor VS Code vscode 安装 客户端")
		if len(lib.Categories["MCP 服务"]) > 0 {
			f.builtin(command{title: "生成项目配置", note: "MCP 服务", icon: "MCP 服务", run: func() { d.OpenServerConfig(lib) }}, "MCP 复制 JSON TOML Agent 项目配置")
		}
		for _, action := range []struct{ title, kind, alias, terms string }{
			{"MCP 管理", "MCP 服务", "MCP Hub", "共享入口 遥测 中心 路由 检查连接 远程 Agent"},
			{"技能管理", "技能", "skills", "自动更新 更新技能 批量 接管 发现已有技能 扫描范围 技能路由 同名冲突 同步方式 同仓库新增技能 副本差异"},
		} {
			f.builtin(command{title: action.title, note: "资源库 → " + action.kind, icon: action.kind, run: func() {
				d.Visit("Library", action.kind)
				d.OpenLibraryManager(lib, action.kind)
			}}, action.alias, action.terms)
		}
		for _, entry := range []struct{ name, kind, terms string }{
			{"技能市场", "技能", "skills.sh 搜索技能 安装技能"},
			{"MCP 市场", "MCP 服务", "添加服务 安装 MCP"},
			{"Claude 官方市场", "Claude 插件", "Claude Code marketplace"},
			{"安装到 Pi", "Pi 包", "npm 市场 Pi 扩展"},
		} {
			f.builtin(command{title: entry.name, note: "资源库 → " + entry.kind, icon: entry.kind, run: func() {
				d.visitResourceAction(entry.kind, "")
				d.OpenResourceMarket(lib, entry.kind)
			}}, entry.terms)
		}
		findDeps := f.contains("依赖") || strings.Contains(f.term, "补全") || strings.Contains(f.term, "depend")
		for _, item := range lib.Menu {
			kind := item.ID
			if kind == "OMP 插件" {
				f.builtin(command{title: kind, note: "资源库 → Oh My Pi", icon: kind, run: func() { d.Visit("Library", kind) }}, "OMP 配置档 Oh My Pi")
			}
			register := func(rows []resources.Resource, source string) {
				for _, r := range rows {
					note := i18n.T(kind) + i18n.T(source)
					if kind == "项目" {
						note += "  " + r.Note
					}
					extra := lib.SearchTerms(r)
					switch kind {
					case "技能":
						if findDeps && source == "" {
							f.add(command{title: i18n.T("技能依赖") + " " + r.Name, note: i18n.T("资源库") + " → " + i18n.T("技能"), icon: kind, run: func() {
								d.visitResourceAction(kind, r.Name)
								d.OpenSkillDependencies(lib, r.Name)
							}}, "补全依赖 补全分配 同源依赖 dependencies", strings.Join(r.Agents, " "))
						}
					case "子 Agent":
						extra += " 子智能体 子agent模型 subagent 模型 推理强度"
					case "MCP 服务":
						extra += " 工具 权限 默认值 图标 直连 超时"
					case "项目":
						extra += " 迁移 导入 导出 项目配置 工作树 自有资源 接管技能 批量分配"
					}
					f.add(command{title: r.Name, note: note, icon: kind, run: func() {
						query := r.Name
						if kind == "项目" {
							query = r.Note
						}
						d.Navigate(core.Location{Section: "Library", Sub: kind, Tab: "概览", Query: d.Base(), ResourceQuery: query})
						if kind == "MCP 服务" || kind == "项目" || kind == "指令集" || kind == "子 Agent" {
							d.OpenResourceDetails(lib, kind, r)
						}
					}}, r.Note, strings.Join(r.Agents, " "), extra)
				}
			}
			register(lib.Categories[kind], "")
			if src.native != nil {
				register(src.native.Items[kind], "（本机）")
			}
		}
	}
	if src.works != nil {
		for _, item := range src.works.Items {
			f.add(command{title: item.Name, note: i18n.T("作品") + " " + item.Note, icon: "Artifacts", run: func() { d.OpenWork(item.ID) }})
		}
	}
	if src.plugins != nil {
		for _, page := range *src.plugins {
			note := "插件页面"
			if page.Slot == "provider" {
				note = "选择供应商以打开面板"
			}
			f.add(command{title: page.Label(), note: i18n.T(note), icon: "插件", run: func() { d.OpenPlugin(page, nil, nil) }}, page.Title, page.Key)
		}
	}
}

func (d *desktop) conversationCommands(f *commandFinder, src commandSource) {
	if src.book == nil {
		return
	}
	for _, item := range src.book.Items {
		s := src.book.ByID[item.ID]
		agent := widgets.Fallback(s.App, s.Agent)
		entry := command{title: item.Name, note: item.Note, icon: "Sessions", brand: agent, mark: d.Clients.Icons[agent], run: func() { d.OpenConversation(item.ID) }}
		before := len(f.results)
		f.add(entry, s.ID, item.ID, s.Title, s.Nickname, s.Cwd, s.Agent, s.App, strings.Join(src.book.Tags[item.ID], " "))
		if _, hit := src.hits.Lookup(item.ID); hit && len(f.results) == before {
			entry.note = i18n.T("正文匹配") + " " + entry.note
			entry.run = func() {
				d.OpenConversation(item.ID)
				d.Phrase = src.term
				d.BookHits.Data = src.hits
			}
			entry.rank = 1
			f.results = append(f.results, entry)
		}
	}
}
