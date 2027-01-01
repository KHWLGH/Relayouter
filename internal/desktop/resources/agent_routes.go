package resources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// A global preference is not necessarily how an individual agent receives
// its servers or skills. Ask Magpie on demand, outside the catalog read.
func (d *Library) agentRoutes(lib *ResourceLibrary, skills bool, server string) {
	title := "Agent 路由"
	if server != "" {
		title = server + " 的全局分配"
	}
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		// ReadMCP also fills in AgentView's skill routing and copy reasons
		// without walking the entire set of skill directories.
		view, err := library.ReadMCP(nil)
		if err != nil {
			return nil, err
		}
		var selected *library.ServerView
		if server != "" {
			for i := range view.Servers {
				if view.Servers[i].Name == server {
					selected = &view.Servers[i]
					break
				}
			}
			if selected == nil {
				return nil, core.ErrChanged
			}
		}
		hidden := settings.Ref().AgentsHidden
		type route struct{ name, note string }
		var rows []route
		for _, a := range view.Agents {
			if a.Gone || a.HiddenIn(hidden) {
				continue
			}
			var note string
			if skills {
				if a.Skills == "" {
					continue
				}
				note = skillRouteNote(a, view.SkillRouter)
			} else {
				if selected != nil && !slices.Contains(selected.Agents, a.ID) || a.MCP == "" && !a.Remote && selected == nil {
					continue
				}
				note = hubRouteNote(a, view.MCPHub, selected)
			}
			if a.Asleep != "" || a.Unseen {
				note = "WSL 未运行，启动后再检查"
			} else if len(a.Elsewhere) > 0 {
				note = "由其他设备同步，无法在本机确认"
			}
			rows = append(rows, route{widgets.Fallback(a.Name, a.ID), note})
		}
		var query string
		return &core.Sheet{Back: true, Title: title, Width: 650, Body: func(c *ui.Context) {
			if skills {
				widgets.KeyValue(c, "统一技能入口", widgets.EnabledText(view.SkillRouter))
				widgets.Paragraph(c, "单独指定为独立入口的技能仍按原方式分配。")
			} else {
				widgets.KeyValue(c, "MCP Hub", widgets.EnabledText(view.MCPHub))
				widgets.Paragraph(c, "按全局分配和客户端配置判断，项目配置单独生效。可在服务详情中检查连接。")
			}
			if len(rows) > 7 {
				widgets.SearchField(c, "筛选路由", &query, "搜索 Agent、路由方式或原因")
			}
			n := 0
			for _, r := range rows {
				if widgets.Matches(query, r.name, r.note) {
					widgets.KeyValue(c, r.name, r.note)
					widgets.Rule(c)
					n++
				}
			}
			if n == 0 {
				widgets.Empty(c, "暂无匹配的 Agent")
			}
		}}, bundleCurrent(ctx, lib)
	})
}

func hubRouteNote(a library.AgentView, enabled bool, s *library.ServerView) string {
	if s != nil {
		if s.Problems[a.ID] != "" {
			return "配置不兼容，请检查连接方式和分配"
		}
		if s.Hub == library.HubDirect {
			return "直连 · 此服务始终使用独立入口"
		}
		if strings.Contains(a.ID, "@wsl:") {
			switch installedMCPID(s.Server) {
			case "magpie-image", "magpie-vision", "magpie-artifacts":
				return "独立入口 · 需要读取 WSL 路径"
			}
		}
	}
	if !enabled {
		return "Hub 已关闭"
	}
	if a.Remote {
		return "远程 Agent · 通过 Hub 访问"
	}
	switch a.Hub {
	case "on":
		return "Hub 共享入口"
	case "own":
		return "独立入口 · 客户端已有名为 magpie 的服务"
	case "taken":
		return "独立入口 · 资源库中有服务占用 magpie 名称"
	case "commands":
		return "独立入口 · 客户端只支持命令启动"
	case "no-remote":
		return "独立入口 · 客户端无法接入 Hub"
	case "unreadable":
		return "无法读取 MCP 配置"
	}
	return "暂无通过 Hub 分配的服务"
}

func skillRouteNote(a library.AgentView, enabled bool) string {
	if enabled && a.SkillRouter == "on" {
		if a.RouterUnnamed > 0 {
			return fmt.Sprintf("统一入口 · %d 个技能需打开入口后查看", a.RouterUnnamed)
		}
		return "统一入口"
	}
	method := "链接"
	if a.How == library.HowCopy {
		method = "独立副本"
	}
	switch a.CopyWhy {
	case "shared":
		return "独立副本 · 与其他只读取副本的 Agent 共用目录"
	case "desktop", "liveagent", "links":
		return "独立副本 · 客户端不读取链接"
	case "wsl", "junction":
		return "独立副本 · 当前位置不支持链接"
	}
	switch a.SkillRouter {
	case "copies":
		return "独立副本 · 统一入口需要链接"
	case "liveagent":
		return "独立入口 · 客户端仅加载选中的技能"
	case "shared":
		return method + " · 使用共享技能目录"
	case "taken":
		return method + " · 资源库有同名技能"
	case "own":
		return method + " · 客户端有同名技能"
	case "none":
		return method + " · 暂无需要汇总的技能"
	}
	return method
}
