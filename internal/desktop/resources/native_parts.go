package resources

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var nativeKinds = map[string]string{"技能": "skill", "MCP 服务": "mcp", "Hooks": "hook", "子 Agent": "subagent"}

type pluginPart struct {
	name, origin, agent, dir, server, reason string
}

func nativeComponents(plugins []library.NativePlugin, hidden []string, kind, agent, project string) []pluginPart {
	var out []pluginPart
	for _, p := range plugins {
		if slices.Contains(hidden, p.Agent) || agent != "" && agent != p.Agent || project != "" && p.Project != project {
			continue
		}
		origin := p.AgentName + " · " + p.Name
		if p.Project != "" {
			origin += " · " + filepath.Base(p.Project)
		}
		for _, part := range p.Parts {
			if part.Kind != nativeKinds[kind] {
				continue
			}
			// A hook's detail can contain its entire command, including secrets.
			row := pluginPart{name: bundleText(part.Name), origin: bundleText(origin)}
			if part.Kind == "mcp" {
				row.agent, row.dir, row.server = p.Agent, p.Dir, part.Name
				if part.NoCopy != "" {
					row.reason = bundleText(library.NoCopyWhy(part.NoCopy, p.AgentName))
				}
			}
			out = append(out, row)
		}
	}
	return out
}

func (d *Library) nativeParts(lib *ResourceLibrary, kind string) {
	agent, project := d.AgentFilter, d.projectFilter
	title := "来自插件的" + kind
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		parts := nativeComponents(library.ReadNative(), settings.Ref().AgentsHidden, kind, agent, project)
		var query string
		return &core.Sheet{Title: title, FullBody: func(c *ui.Context) {
			widgets.SearchField(c, title, &query, "搜索组件、插件或 Agent").FillWidth().MarginY(10)
			var shown []pluginPart
			for _, part := range parts {
				if widgets.Matches(query, part.name, part.origin) {
					shown = append(shown, part)
				}
			}
			if len(shown) == 0 {
				widgets.Empty(c, "当前范围内未找到插件提供的"+kind)
				return
			}
			widgets.List(c.Key(query), nil, len(shown), func(i int) {
				part := shown[i]
				nativeActionRow(c.Key(i), "", part.name, part.origin, func() { d.pluginPartInfo(lib, kind, part) })
			})
		}}, ctx.Err()
	})
}

func (d *Library) pluginPartInfo(lib *ResourceLibrary, kind string, part pluginPart) {
	form := &core.Sheet{Title: part.name}
	copyable := kind == "MCP 服务" && part.reason == "" && part.dir != "" && part.server != ""
	form.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "来源", part.origin)
		if copyable {
			widgets.Paragraph(c, "在资源库中建立可独立分配的服务副本，初始分配为空。")
		} else {
			widgets.Paragraph(c, widgets.Fallback(part.reason, "此组件随原插件管理。"))
		}
	}
	if copyable {
		form.Submit = "复制到资源库"
		form.Apply = func(ctx context.Context) (string, error) {
			if err := bundleCurrent(ctx, lib); err != nil {
				return "", err
			}
			res, err := library.CopyNativeServer(part.agent, part.dir, part.server)
			if err != nil {
				return "", errors.New("复制失败，请检查同名服务和插件安装状态")
			}
			return changeResult("已复制 MCP 服务", libraryResult(res, nil))
		}
		form.Success = d.Tell
	}
	d.Host.PromptSheet(form)
}
