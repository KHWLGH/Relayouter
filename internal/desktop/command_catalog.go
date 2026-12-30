package desktop

import (
	"math"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var searchSettings = sync.OnceValue(func() []preferences.Preference {
	return preferences.SettingsFields(settings.Defaults())
})

func (d *desktop) settingCommands(f *commandFinder) {
	for _, field := range searchSettings() {
		f.add(command{title: field.Title, note: "设置 · " + field.Category, icon: "Advanced", run: func() {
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
		{"会话读取权限", "隐私与安全", "会话权限 读取权限"},
		{"请求归档", "隐私与安全", "archive 保存位置 容量"},
	} {
		f.add(command{title: link.title, note: "设置 · " + link.group, icon: "Advanced", run: func() {
			d.FindSetting(link.group, link.title)
		}}, link.terms)
	}
	f.add(command{title: "网关会话记录", note: "隐私与安全", icon: "Gateway", run: d.GatewayRecording}, "保留天数 保留时间 空间上限 清除记录 聊天记录 history")
	f.add(command{title: "备份与恢复", note: "设置 · 备份与同步", icon: "备份", run: func() { d.OpenSettings("备份与恢复") }}, "WebDAV 自动备份 导出 导入 同步 加密 还原 backup export import restore")
	f.add(command{title: "运行诊断", note: "设置 · 用量索引", icon: "诊断", run: func() { d.OpenSettings("运行诊断") }}, "检查网关 重新同步 diagnostics")
	f.add(command{title: "局域网共享", note: "网关 · LAN", icon: "Gateway", run: d.EditGatewayLAN}, "端口 监听地址 共享网关 内网 远程 手机")
	f.add(command{title: "代理管理", note: "供应商 · 命名代理与代理组", icon: "03-Providers", run: d.ManageProxies}, "proxy proxies 网络代理 VPN SOCKS")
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
					entry.title, entry.note = field.Name, item.Name+" · "+tab
					entry.run = func() { d.OpenAgentField(item.ID, tab, field.Name) }
					f.addChild(entry, field.ID, item.ID)
				}
			}
			addFields("快捷切换", quick)
			addFields("高级设置", advanced)
			for _, tab := range []struct{ name, terms string }{
				{"上下文与压缩", "context compact 压缩阈值"},
				{"高级设置", "高级配置"},
				{"配置预览", "配置文件 config"},
				{"快捷切换", "模型 推理强度 model"},
			} {
				entry := cmd
				entry.title, entry.note = tab.name, "Agent · "+item.Name
				entry.run = func() { d.OpenAgentTab(item.ID, tab.name) }
				f.addChild(entry, tab.terms, item.ID)
			}
		}
	}
	if f.includes("连接") && src.keyNames != nil {
		for _, key := range *src.keyNames {
			f.add(command{title: key.Name, note: "网关密钥", icon: "网关密钥", run: func() { d.OpenGatewayKey(key.ID) }}, "API Key")
		}
	}
	p := src.providers
	if p == nil {
		return
	}
	if f.includes("连接") && !src.disabled.Groups {
		for _, item := range p.GroupItems {
			f.add(command{title: item.Name, note: "路由组", icon: "路由组", run: func() { d.OpenRouteGroup(item.ID) }}, item.ID, "group")
		}
	}
	for _, item := range p.Items {
		provider := p.Sources[item.ID]
		if f.includes("连接") {
			base := command{title: item.Name, note: "供应商", icon: "03-Providers", brand: item.ID, mark: provider.Icon, run: func() { d.OpenProvider(item.ID) }}
			f.add(base, item.ID, "provider")
			for _, key := range provider.Keys {
				if key.Name == "" {
					continue
				}
				entry := base
				entry.title, entry.note = key.Name, "密钥 · "+item.Name
				entry.run = func() { d.ManageKey(provider, key) }
				f.add(entry, "API Key")
			}
			for _, a := range d.FindAccounts(provider, "", math.MaxInt) {
				account := base
				account.title, account.note, account.icon = a.Name, "账号 · "+item.Name, "额度"
				if a.Note != "" {
					account.note += " · " + a.Note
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
					entry.title, entry.note = opt.title, "供应商 · "+item.Name
					entry.run = func() { d.OpenProviderField(item.ID, opt.tab, opt.title) }
					f.addChild(entry, opt.terms, item.ID)
				}
			}
			if src.term != "" {
				keys := base
				keys.title, keys.note = "密钥与账号", "供应商 · "+item.Name
				f.addChild(keys, "API Key apikey 秘钥 令牌 订阅 登录", item.ID)
			}
		}
		if !f.includes("模型") {
			continue
		}
		for _, model := range provider.AllModels {
			title := widgets.Fallback(model.Name, model.ID)
			if title != model.ID {
				title += " · " + model.ID
			}
			cmd := command{title: title, note: "模型 · " + item.Name, icon: "model", brand: item.ID, mark: provider.Icon, run: func() { d.OpenProviderModel(item.ID, model.ID) }}
			if f.scope == "模型" {
				f.add(cmd, model.ID, model.Name, model.Note, item.ID)
			} else {
				f.addChild(cmd, model.ID+" "+model.Name+" "+model.Note, item.ID)
			}
		}
	}
}

func (d *desktop) resourceCommands(f *commandFinder, src commandSource) {
	if lib := src.shelf; lib != nil {
		f.add(command{title: "资源回收站", note: "资源库 · 已删除", icon: "trash", run: func() { d.Visit("Library", "回收站") }}, "恢复 还原 永久删除 垃圾 trash")
		for _, action := range []struct{ title, kind, terms string }{
			{"MCP 管理", "MCP 服务", "共享入口 遥测 中心 路由 MCP Hub 检查连接 批量启停 扫描所有服务"},
			{"技能管理", "技能", "自动更新 更新技能 批量 接管 发现已有技能 扫描范围 skills 技能路由 同名冲突 同步方式"},
		} {
			f.add(command{title: action.title, note: "资源库 · " + action.kind, icon: action.kind, run: func() {
				d.Visit("Library", action.kind)
				d.OpenLibraryManager(lib, action.kind)
			}}, action.terms)
		}
		for _, entry := range []struct{ name, kind, terms string }{
			{"技能市场", "技能", "skills.sh 搜索技能 安装技能"},
			{"MCP 市场", "MCP 服务", "添加服务 安装 MCP"},
			{"Claude 官方市场", "Claude 插件", "Claude Code marketplace"},
			{"安装到 Pi", "Pi 包", "npm 市场 Pi 扩展"},
		} {
			f.add(command{title: entry.name, note: "资源库 · " + entry.kind, icon: entry.kind, run: func() {
				d.Visit("Library", entry.kind)
				d.OpenResourceMarket(lib, entry.kind)
			}}, entry.terms)
		}
		for _, item := range lib.Menu {
			kind := item.ID
			register := func(rows []resources.Resource, source string) {
				for _, r := range rows {
					note := kind + source
					if kind == "项目" {
						note += " · " + r.Note
					}
					extra := lib.SearchTerms(r)
					switch kind {
					case "MCP 服务":
						extra += " 工具 权限 默认值 图标 直连 超时"
					case "项目":
						extra += " 迁移 导入 导出 项目配置 工作树"
					}
					f.add(command{title: r.Name, note: note, icon: kind, run: func() {
						query := r.Name
						if kind == "项目" {
							query = r.Note
						}
						d.Navigate(core.Location{Section: "Library", Sub: kind, Tab: "概览", Query: d.Base(), ResourceQuery: query})
						if kind == "MCP 服务" || kind == "项目" {
							d.OpenResourceDetails(lib, kind, r)
						}
					}}, r.Note, strings.Join(r.Agents, " "), extra)
				}
			}
			register(lib.Categories[kind], "")
			if src.native != nil {
				register(src.native.Items[kind], " · 本机")
			}
		}
	}
	if src.works != nil {
		for _, item := range src.works.Items {
			f.add(command{title: item.Name, note: "作品 · " + item.Note, icon: "Artifacts", run: func() { d.OpenWork(item.ID) }})
		}
	}
	if src.plugins != nil {
		for _, page := range *src.plugins {
			note := "插件页面"
			if page.Slot == "provider" {
				note = "插件面板 · 选择供应商"
			}
			f.add(command{title: page.Label(), note: note, icon: "插件", run: func() { d.OpenPlugin(page, nil, nil) }}, page.Title, page.Key)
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
			entry.note = "正文 · " + entry.note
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
