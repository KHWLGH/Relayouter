package resources

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gwtool"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Magpie matches market entries by arguments alone. Check the program too
// before offering a custom service as the recipient of a model assignment.
func installedMCPID(s *library.Server) string {
	if s.Plugin != "" || s.Bridge != "" || s.Remote() || len(s.Args) != 2 || s.Args[0] != "mcp" {
		return ""
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(s.Command)), ".exe")
	if base != "magpie" && !strings.HasPrefix(base, "magpie-") && base != "relayouter" {
		if exe, err := update.Program(); err != nil || s.Command == "" || !strings.EqualFold(exe, s.Command) {
			return ""
		}
	}
	switch s.Args[1] {
	case "image", "vision", "artifacts":
		return "magpie-" + s.Args[1]
	case "search":
		return "magpie-web-search"
	}
	return ""
}

type mcpInfo struct {
	title, model, issue, hint string
}

func (info mcpInfo) summary() string {
	if info.issue != "" {
		return info.issue
	}
	return info.model
}

// Resolve capabilities from the gateway without making a paid tool call.
// Success here says only that a model or search API is configured.
func ownMCPInfo(id string) mcpInfo {
	var info mcpInfo
	switch id {
	case "magpie-image":
		info.title = "图像生成模型"
		info.hint = "允许所选 Agent 生成图片，也可使用已配置的视频模型。生成内容可能产生费用。"
		if gateway.OwnUnready(id) != "" {
			info.issue = "没有可用的图像生成模型"
			if settings.Ref().ImageGen == "off" {
				info.issue = "图像生成已关闭"
			}
		} else {
			info.model = gateway.Drawer()
		}
	case "magpie-vision":
		info.title = "视觉模型"
		info.hint = "识图会将图片发给视觉模型，可能产生费用。读取视频可单独使用。"
		v := provider.HeldSettings().Vision
		if gateway.OwnUnready(id) != "" {
			info.issue = "没有可用的视觉模型"
			if v == "off" {
				info.issue = "图片识别已关闭"
			}
		} else if v == "" || gateway.VisionMissing() != "" {
			info.model = gateway.AutoVision()
		} else {
			info.model = v
		}
	case "magpie-web-search":
		info.title = "搜索模型"
		info.hint = "允许所选 Agent 联网搜索和读取网页。查询会发给搜索服务，可能产生费用。"
		if gateway.OwnUnready(id) != "" {
			info.issue = "尚未配置可用的搜索模型或搜索 API"
			if !gwtool.Served(gwtool.WebSearch) {
				info.issue = "内置联网搜索插件已关闭"
			}
		} else {
			info.model = widgets.Fallback(gateway.Searcher(), "使用已配置的搜索 API")
		}
	}
	info.model = bundleText(info.model)
	return info
}

func mcpAccessHint(id string) string {
	switch id {
	case "magpie-browser":
		return "所选 Agent 可操作你的浏览器标签页，并使用其中已登录的账号。"
	case "magpie-sessions":
		return "所选 Agent 可搜索和读取其他会话中的对话内容。"
	case "magpie-settings":
		return "所选 Agent 可读取配置并更改 Agent 的模型和模型设置。"
	case "magpie-mailbox":
		return "所选 Agent 可通过共享信箱互相发送和读取消息。"
	}
	return ""
}

func (d *Library) showMCPInfo(c *ui.Context, info mcpInfo) {
	if info.title == "" {
		return
	}
	if host, ok := d.Host.(interface{ FindSetting(group, query string) }); ok {
		widgets.SheetLink(c, info.title, info.summary(), func() {
			d.Host.PromptSheet(nil)
			host.FindSetting("模型与路由", info.title)
		})
	} else {
		widgets.KeyValue(c, info.title, info.summary())
	}
	widgets.Paragraph(c, info.hint)
}

// OpenModelMCP opens the same review as the resource market, or the
// existing assignments. Only an explicit submission can grant access.
func (d *Library) OpenModelMCP(name string) {
	d.Host.Prepare("分配 MCP 服务", func(ctx context.Context) (*core.Sheet, error) {
		info := ownMCPInfo(name)
		if info.title == "" {
			return nil, errors.New("未知的模型服务")
		}
		lib, err := ReadLibrary(ctx)
		if err != nil {
			return nil, err
		}
		// The empty query reads the bundled catalog and resolves Have by
		// server identity without searching an external registry.
		servers, err := library.MarketServers("")
		if err != nil {
			return nil, err
		}
		for _, s := range servers {
			if s.ID != name {
				continue
			}
			if s.Have == "" {
				item := marketEntry{title: s.Title, server: &s}
				return d.marketInstallSheet(ctx, lib, item, nil, "", d.Tell)
			}
			current, err := storedServer(s.Have)
			if err != nil {
				return nil, err
			}
			if installedMCPID(current) != name {
				return nil, errors.New("其他服务使用了相同的启动参数，请在「资源库 → MCP 服务」检查「" + s.Have + "」的连接设置")
			}
			for _, r := range lib.Categories["MCP 服务"] {
				if r.Name == s.Have {
					sheet := d.assignmentSheet(lib, "MCP 服务", r)
					body := sheet.Body
					sheet.Body = func(c *ui.Context) {
						widgets.KeyValue(c, info.title, info.summary())
						widgets.Paragraph(c, info.hint)
						body(c)
					}
					return sheet, bundleCurrent(ctx, lib)
				}
			}
			return nil, core.ErrChanged
		}
		return nil, errors.New("未在内置市场找到此服务")
	})
}
