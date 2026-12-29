package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Read may adopt directories and repair links. Only the scan button runs it.
func (d *Library) Discover() {
	var scan *discovery
	d.Host.PromptSheet(&core.Sheet{Title: "扫描本机资源", Submit: "开始扫描", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "扫描本机 Agent 的技能、MCP 服务、Hooks 和命令。扫描后可以选择要导入的资源。")
		widgets.Paragraph(c, "扫描时 Magpie 会接收手动放入资源库的目录，并修复已移动或删除的资源链接。")
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := storedLibrary(); err != nil {
			return "", errors.New("无法读取资源库，请检查资源库文件和访问权限")
		}
		view, err := library.Read(nil)
		if err != nil {
			return "", errors.New("扫描失败，请检查本机资源和目录权限")
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		commands, probeErr := library.ProbeCommands()
		data, err := libraryBytes()
		if err != nil {
			return "", errors.New("无法核对扫描后的资源库，请重新扫描")
		}
		scan = newDiscovery(view, commands)
		scan.catalog = ResourceLibrary{dir: settings.Dir(), revision: sha256.Sum256(data)}
		if probeErr != nil {
			scan.notice = "命令扫描失败，其他类型的扫描结果仍可导入。"
		}
		return "", ctx.Err()
	}, Success: func(string) { d.Host.PromptSheet(scan.selection(d.Host)) }})
}

var discoveryKinds = map[string]string{"skill": "技能", "mcp": "MCP 服务", "hook": "Hooks", "command": "命令"}

type discoveryItem struct {
	kind, key             string // Magpie imports by name, opaque hook key or command path.
	name, source, warning string
}

func (item discoveryItem) title() string { return discoveryKinds[item.kind] + " · " + item.name }

type discovery struct {
	catalog     ResourceLibrary
	items       []discoveryItem
	notice      string
	importBatch func(string, []string) (*library.Result, error)
}

// Keep only display metadata and import keys. The full view may contain MCP
// headers, URLs, environment variables, hook commands and prompt text.
func newDiscovery(view *library.View, commands *library.CommandProbe) *discovery {
	scan := &discovery{importBatch: importDiscovered}
	agents := make(map[string]string)
	for _, a := range view.Agents {
		if a.Name != "" && a.Name != a.ID {
			agents[a.ID] = a.Name + " (" + a.ID + ")"
		}
	}
	sources := func(ids []string) string {
		var names []string
		for _, id := range ids {
			names = append(names, widgets.Fallback(agents[id], id))
		}
		return strings.Join(names, "、")
	}
	conflict := func(others []string) string {
		if len(others) == 0 {
			return ""
		}
		return "同名冲突，保留其他版本 · " + sources(others)
	}
	seen := make(map[string]bool)
	for _, s := range view.Skills {
		seen["skill:"+s.Name] = true
	}
	for _, s := range view.Servers {
		if s.Server != nil {
			seen["mcp:"+s.Name] = true
		}
	}
	add := func(item discoveryItem) {
		id := item.kind + ":" + item.key
		if seen[id] || item.key == "" || strings.TrimSpace(item.name) == "" {
			return
		}
		seen[id] = true
		item.source = widgets.Fallback(item.source, "本机")
		scan.items = append(scan.items, item)
	}
	for _, s := range view.FoundSkills {
		from := sources(s.Agents)
		if s.Shared != "" {
			from = strings.TrimSuffix("共享目录、"+from, "、")
		} else if s.Library != "" {
			from = strings.TrimSuffix("资源库目录、"+from, "、")
		}
		if len(s.Copies) > 0 {
			from = strings.TrimPrefix(from+" · 相同副本 "+sources(s.Copies), " · ")
		}
		add(discoveryItem{kind: "skill", key: s.Name, name: s.Name, source: from, warning: conflict(s.Others)})
	}
	for _, f := range view.FoundServers {
		s := f.Server
		if s == nil || f.Own || s.Bundle != "" {
			continue
		}
		from := sources(s.Agents)
		switch s.Transport {
		case "stdio", "http", "sse":
			from = strings.TrimPrefix(from+" · "+s.Transport, " · ")
		}
		add(discoveryItem{kind: "mcp", key: s.Name, name: s.Name, source: from, warning: conflict(f.Others)})
	}
	managedHooks := map[string]bool{}
	for _, h := range view.Hooks {
		if h.Hook != nil {
			managedHooks[h.Name] = true
		}
	}
	for i, h := range view.FoundHooks {
		if h.Own != "" || h.Hook == nil || h.Why != "" || h.Joins != "" || managedHooks[h.Hook.Name] {
			continue
		}
		// An event can have several handlers. Never show the command or matcher.
		name := fmt.Sprintf("%s · #%d", h.Event, i+1)
		add(discoveryItem{kind: "hook", key: h.Key, name: name, source: sources([]string{h.Agent})})
	}
	if commands == nil {
		return scan
	}
	managedCommands := map[string]bool{}
	for _, c := range view.Commands {
		if c.Command != nil {
			managedCommands[c.Name] = true
		}
	}
	for _, c := range commands.Candidates {
		if c.State != "" || managedCommands[c.Name] {
			continue
		}
		item := discoveryItem{kind: "command", key: c.Path, name: c.Name, source: sources(c.Agents)}
		if c.Clash {
			item.warning = "同名命令冲突，只能选择一个版本"
		}
		if c.Scan != nil && len(c.Scan.Findings) > 0 {
			item.warning = strings.TrimSpace(item.warning + "  命令内容有检查提示")
		}
		add(item)
	}
	return scan
}

func (scan *discovery) selection(host Host) *core.Sheet {
	sheet := &core.Sheet{Title: "发现的资源", Submit: "核对所选"}
	var query string
	var visible []int
	selected := make([]bool, len(scan.items))
	list := ui.ListState{Key: func(i int) any { return visible[i] }}
	filter := func() {
		visible = visible[:0]
		for i, item := range scan.items {
			if widgets.Matches(query, item.title(), item.source, item.warning) {
				visible = append(visible, i)
			}
		}
		list.ScrollTo(0, ui.Start)
	}
	filter()
	sheet.Body = func(c *ui.Context) {
		if scan.notice != "" {
			widgets.Paragraph(c, scan.notice)
		}
		if len(scan.items) == 0 {
			widgets.Empty(c, "未发现可导入的本机资源")
			return
		}
		search := widgets.SearchField(c, "筛选发现", &query, "搜索名称、类型、来源或冲突").Label("筛选发现").OnChange(filter)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		count := 0
		for _, on := range selected {
			if on {
				count++
			}
		}
		widgets.Row(c, 48).Gap(8).Children(func() {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("已选 %d / %d", count, len(scan.items)), 14, widgets.Ink))
			widgets.Button(c, "全选无提示项", false, func() {
				for _, i := range visible {
					if scan.items[i].warning == "" {
						selected[i] = true
					}
				}
				sheet.Issue = ""
			}).Disabled(len(visible) == 0)
			widgets.Button(c, "清空选择", false, func() { clear(selected) }).Disabled(count == 0)
		})
		if len(visible) == 0 {
			widgets.Empty(c, "没有匹配的资源")
			return
		}
		_, h := c.Size()
		ui.List(c.Key("扫描候选"), &list, len(visible), func(row int) {
			i := visible[row]
			item := scan.items[i]
			widgets.Row(c.Key(i), 64).Gap(8).Children(func() {
				ui.Checkbox(c, &selected[i], "").Label("选择 " + item.title() + " " + item.source).OnChange(func() {
					sheet.Issue = ""
					if selected[i] && item.kind == "command" {
						for j, other := range scan.items {
							if i != j && other.kind == item.kind && other.name == item.name {
								selected[j] = false
							}
						}
					}
				})
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Tip(c, widgets.Label(c, item.title(), 14, widgets.Ink).FontWeight(600), item.title())
					widgets.Tip(c, widgets.Label(c, item.source, 13, widgets.Body), item.source)
					if item.warning != "" {
						widgets.Tip(c, widgets.Label(c, item.warning, 13, widgets.Ink), item.warning)
					}
				})
			})
			widgets.Rule(c)
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(max(130, h-265), float32(len(visible))*65))
	}
	if len(scan.items) > 0 {
		sheet.SubmitLocal = func() {
			var picked []discoveryItem
			for i, on := range selected {
				if on {
					picked = append(picked, scan.items[i])
				}
			}
			if len(picked) == 0 {
				sheet.Issue = "请先选择要导入的资源"
				return
			}
			host.PromptSheet(scan.confirmation(host, sheet, picked))
		}
	}
	return sheet
}

func (scan *discovery) confirmation(host Host, back *core.Sheet, picked []discoveryItem) *core.Sheet {
	var report discoveryReport
	return &core.Sheet{Title: "确认导入本机资源", Submit: "确认导入", Body: func(c *ui.Context) {
		widgets.Paragraph(c, fmt.Sprintf("将以下 %d 项交由 Magpie 管理，沿用来源 Agent 的分配，并同步整个资源库的 Agent 和项目配置。技能目录可能移入资源库，原位置改用链接或副本。", len(picked)))
		widgets.Button(c, "返回选择", false, func() { host.PromptSheet(back) })
		for _, item := range picked {
			widgets.Rule(c)
			lines := []string{item.title(), "来源 · " + item.source}
			if item.warning != "" {
				lines = append(lines, item.warning)
			}
			widgets.Paragraph(c, strings.Join(lines, "\n"))
		}
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if _, err := scan.catalog.current(); err != nil {
			return "", errors.New("资源库已变更或无法读取，请重新扫描后选择")
		}
		report = scan.importItems(ctx, picked)
		return "", nil
	}, Success: func(string) {
		host.PromptSheet(&core.Sheet{Title: "导入结果", Body: report.view})
	}}
}

func importDiscovered(kind string, keys []string) (*library.Result, error) {
	switch kind {
	case "skill":
		return library.ImportSkills(keys)
	case "mcp":
		return library.ImportServers(keys)
	case "hook":
		return library.ImportSomeHooks(keys)
	case "command":
		return library.ImportCommands(keys)
	default:
		return nil, errors.New("未知资源类型")
	}
}

type discoveryReport struct {
	succeeded    int
	items, syncs []string
}

func (scan *discovery) importItems(ctx context.Context, picked []discoveryItem) discoveryReport {
	var report discoveryReport
	// Each import already syncs the whole library. Group by kind and keep
	// successful batches even if a later one fails or the operation stops.
	for _, kind := range []string{"skill", "mcp", "hook", "command"} {
		var batch []discoveryItem
		var keys []string
		for _, item := range picked {
			if item.kind == kind {
				batch = append(batch, item)
				keys = append(keys, item.key)
			}
		}
		if len(keys) == 0 {
			continue
		}
		var res *library.Result
		err := ctx.Err()
		if err == nil {
			res, err = scan.importBatch(kind, keys)
		}
		report.record(kind, batch, res, err)
	}
	return report
}

// Hook import keys identify source entries, while synchronization problems
// refer to the final hook name. Commands are selected by path but reported by name.
func (item discoveryItem) importedName(res *library.Result) string {
	switch item.kind {
	case "hook":
		return res.Brought[item.key]
	case "command":
		if res.Commands == nil {
			return ""
		}
		if !slices.Contains(res.Commands.Added, item.name) && !slices.Contains(res.Commands.Joined, item.name) {
			return ""
		}
	}
	return item.name
}

func (report *discoveryReport) record(kind string, batch []discoveryItem, res *library.Result, err error) {
	// Errors, paths and Problem.What can all contain private configuration.
	// Use them only for matching, never as display text.
	failed := map[string]bool{}
	syncIssue := map[string]string{}
	if res != nil {
		for _, p := range res.Unimported {
			failed[p.What] = true
		}
		for _, p := range res.Problems {
			switch {
			case p.Own:
				syncIssue[p.What] = "，存在本地同名冲突"
			case !p.Unfit:
				syncIssue[p.What] = "，同步写入受阻"
			case syncIssue[p.What] == "":
				syncIssue[p.What] = "，部分 Agent 不支持"
			}
		}
		n := len(library.Failed(res.Problems))
		line := fmt.Sprintf("%s · 更新 %d 个 Agent，写入失败 %d 项，不支持 %d 项", discoveryKinds[kind], len(res.Changed), n, len(res.Problems)-n)
		if res.Backup != "" {
			line += " · 已备份"
		}
		// A result with an error means Magpie saved the catalog before
		// syncing but failed to persist the final synchronization ledger.
		if err != nil {
			line += " · 同步记录保存失败，请重新同步分配"
		}
		report.syncs = append(report.syncs, line)
	}
	for _, item := range batch {
		status := "导入失败，请重新扫描并检查来源"
		switch {
		case res != nil && !failed[kind+":"+item.key]:
			if name := item.importedName(res); name != "" {
				report.succeeded++
				status = "已导入" + syncIssue[kind+":"+name]
			}
		case errors.Is(err, context.Canceled):
			status = "已取消"
		case errors.Is(err, os.ErrPermission):
			status = "导入失败，请检查文件权限"
		}
		report.items = append(report.items, status+" · "+item.title()+" · "+item.source)
	}
}

func (report discoveryReport) view(c *ui.Context) {
	widgets.Paragraph(c, fmt.Sprintf("已导入 %d 项，未导入 %d 项", report.succeeded, len(report.items)-report.succeeded))
	if len(report.syncs) > 0 {
		widgets.SectionLabel(c, "同步结果")
		for _, line := range report.syncs {
			widgets.Paragraph(c, line)
		}
	}
	widgets.SectionLabel(c, "分项结果")
	for _, line := range report.items {
		widgets.Paragraph(c, line)
	}
}
