package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Read may adopt directories and repair links. Only an explicit scan
// starts discovery, including when retrying a partially successful import.
func (d *Library) Discover() {
	d.discover(nil, "", nil)
}

func (d *Library) discover(lib *ResourceLibrary, kind string, retry []discoveryItem) {
	var scan *discovery
	d.Host.PromptSheet(&core.Sheet{Title: "发现本机资源", Back: lib != nil || len(retry) > 0, Submit: "开始扫描", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "查找本机 Agent 和共享目录中的技能、MCP 服务、Hooks 和命令。还可检查项目自有技能和原生插件的内容。")
		widgets.Paragraph(c, "扫描时 Magpie 会收录手动放入资源库的目录，修复已移动的链接，清理外部工具移除的技能记录，可能触发同步。")
		if len(retry) > 0 {
			widgets.Paragraph(c, "重新扫描后仅勾选仍可导入的失败项，请再次核对来源。")
		}
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		dir := settings.Dir()
		if lib != nil {
			if _, err := lib.skillCatalog(ctx); err != nil {
				return "", err
			}
		} else if _, err := storedLibrary(); err != nil {
			return "", errors.New("无法读取资源库，请检查资源库文件和访问权限")
		}
		refreshDiscoveryFiles()
		view, err := library.Read(nil)
		if err != nil {
			return "", errors.New("扫描失败，请检查本机资源和目录权限")
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		commands, probeErr := library.ProbeCommands()
		scan = newDiscovery(view, commands)
		scan.skills, err = skillsFromDiscovery(ctx, dir, view, scan.items)
		if err != nil {
			return "", err
		}
		scan.catalog = scan.skills.catalog
		scan.importBatch = importDiscovered
		scan.removals = discoveryRemovals(view, "")
		scan.items = append(scan.items, nativeDiscoveries(library.ReadNative(), "")...)
		if probeErr != nil {
			scan.notice = "部分命令无法读取，请检查文件权限后重新扫描。"
		}
		return "", bundleCurrent(ctx, &scan.catalog)
	}, Success: func(string) {
		d.skillChecks = nil
		d.Host.PromptSheet(d.discoverySelection(scan, kind, retry))
	}})
}

var discoveryKinds = map[string]string{"skill": "技能", "mcp": "MCP 服务", "hook": "Hooks", "command": "命令", "native": "原生插件"}

type discoveryItem struct {
	kind, key                   string // Magpie imports by name, opaque hook key or command path.
	name, source, warning, skip string
	joins                       string
	skillDir                    string // Used only to confirm the installation behind a Magpie key.
	version                     [32]byte
}

func (item discoveryItem) title() string { return discoveryKinds[item.kind] + "  " + item.name }

type discovery struct {
	catalog     ResourceLibrary
	skills      *skillDiscovery
	items       []discoveryItem
	removals    map[string]discoveryRemoval
	notice      string
	importBatch func(string, []string) (*library.Result, error)
}

func discoveryVersion(value any) [32]byte {
	data, _ := json.Marshal(value)
	return sha256.Sum256(data)
}

func hookSkip(h library.FoundHook) string {
	switch h.Why {
	case "several":
		return "含多个处理程序，只能导入单条命令"
	case "type":
		return "仅支持命令类型的 Hook"
	case "twice":
		return "同一 Agent 中已有相同条目"
	case "shape":
		return "无法按原格式保留事件或参数"
	}
	if h.Hook == nil || h.Why != "" {
		return "无法按原格式导入"
	}
	return ""
}

// Keep display metadata, keys and source identities. The full view contains
// headers, URLs, environment variables, hook commands and prompt text.
func newDiscovery(view *library.View, commands *library.CommandProbe) *discovery {
	scan := &discovery{}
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
		return "同名冲突，保留其他版本  " + sources(others)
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
			from = strings.TrimPrefix(from+"  相同副本 "+sources(s.Copies), "  ")
		}
		if s.Link != "" {
			from += "（链接目录）"
		}
		warning := conflict(s.Others)
		if s.FrontmatterError != "" {
			warning = strings.TrimSpace(warning + "  技能头信息有误")
		}
		add(discoveryItem{kind: "skill", key: s.Name, name: s.Name, source: from, warning: warning, skillDir: s.Path})
	}
	for _, s := range view.SameNameSkills {
		add(discoveryItem{kind: "skill", key: s.Path, name: s.Name, source: sources(s.Agents), skip: "同名副本，可比较差异", skillDir: s.Path})
	}
	for _, p := range view.Projects {
		for _, s := range p.Own["skills"] {
			if !p.Missing && filepath.IsLocal(filepath.FromSlash(s.Path)) {
				add(discoveryItem{kind: "skill", key: p.Dir + "/" + s.Path, name: s.Name, source: "项目  " + bundleText(filepath.Base(p.Dir)),
					skip: "项目自有技能，请在项目内接管", skillDir: filepath.Join(p.Dir, filepath.FromSlash(s.Path))})
			}
		}
	}
	for _, f := range view.FoundServers {
		s := f.Server
		if s == nil || f.Own || s.Bundle != "" {
			continue
		}
		from := sources(s.Agents)
		switch s.Transport {
		case "stdio", "http", "sse":
			from = strings.TrimPrefix(from+"  "+s.Transport, "  ")
		}
		// Website icons can change independently of the service settings.
		f.Icon = ""
		add(discoveryItem{kind: "mcp", key: s.Name, name: s.Name, source: from, warning: conflict(f.Others), version: discoveryVersion(f)})
	}
	managedHooks := map[string]bool{}
	for _, h := range view.Hooks {
		if h.Hook != nil {
			managedHooks[h.Name] = true
		}
	}
	for i, h := range view.FoundHooks {
		if h.Own != "" || h.Hook != nil && h.Joins == "" && managedHooks[h.Hook.Name] {
			continue
		}
		// An event can have several handlers. Never show the command or matcher.
		name := fmt.Sprintf("%s  #%d", widgets.Fallback(h.Event, "Hook"), i+1)
		item := discoveryItem{kind: "hook", key: h.Key, name: name, source: sources([]string{h.Agent}), skip: hookSkip(h)}
		if h.Joins != "" && item.skip == "" {
			item.joins = h.Joins
			item.warning = "沿用已有 Hook，补分配  " + bundleText(h.Joins)
		}
		add(item)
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
		item := discoveryItem{kind: "command", key: c.Path, name: c.Name, source: sources(c.Agents), version: commandVersion(c)}
		if c.Clash {
			item.warning = "同名命令冲突，只能选择一个版本"
		}
		if c.Scan != nil && len(c.Scan.Findings) > 0 {
			item.warning = strings.TrimSpace(item.warning + "  " + bundleScanSummary(c.Scan))
		}
		add(item)
	}
	return scan
}

func (scan *discovery) selection(host Host) *core.Sheet {
	return (&Library{Host: host}).discoverySelection(scan, "", nil)
}

func (d *Library) discoverySelection(scan *discovery, kind string, retry []discoveryItem) *core.Sheet {
	sheet := &core.Sheet{Title: "发现本机资源"}
	kinds := []widgets.NamedValue{{Name: "全部类型"}}
	for _, k := range []string{"skill", "mcp", "hook", "command", "native"} {
		if k == kind || slices.ContainsFunc(scan.items, func(item discoveryItem) bool { return item.kind == k }) {
			kinds = append(kinds, widgets.NamedValue{Value: k, Name: discoveryKinds[k]})
		}
	}
	var query string
	var visible []int
	selected := make([]bool, len(scan.items))
	selectable := 0
	for i, item := range scan.items {
		if item.skip != "" {
			continue
		}
		selectable++
		selected[i] = slices.ContainsFunc(retry, func(old discoveryItem) bool {
			return old.kind == item.kind && old.key == item.key
		})
	}
	list := ui.ListState{Key: func(i int) any { return visible[i] }}
	filter := func() {
		visible = visible[:0]
		for i, item := range scan.items {
			if (kind == "" || kind == item.kind) && widgets.Matches(query, item.title(), item.source, item.warning, item.skip) {
				visible = append(visible, i)
			}
		}
		list.ScrollTo(0, ui.Start)
	}
	filter()
	picked := func() []discoveryItem {
		var items []discoveryItem
		for i, on := range selected {
			if on && scan.items[i].skip == "" {
				items = append(items, scan.items[i])
			}
		}
		return items
	}
	sheet.Body = func(c *ui.Context) {
		if scan.notice != "" {
			widgets.Paragraph(c, scan.notice)
		}
		widgets.Row(c, 44).Gap(6).Children(func() {
			widgets.SelectValue(c, "资源类型", kind, kinds, func(k string) {
				kind = k
				filter()
			}).Width(116)
			search := widgets.Flex(widgets.SearchField(c, "筛选发现", &query, "名称、来源或冲突")).Label(i18n.T("筛选发现")).OnChange(filter)
			if c.Shortcut(ui.Cmd, ui.KeyF) {
				search.Focus()
			}
			var checks []discoveryItem
			for _, i := range visible {
				if scan.items[i].kind != "hook" {
					checks = append(checks, scan.items[i])
				}
			}
			widgets.Tip(c, widgets.Button(c, "内容检查", false, func() {
				d.checkDiscovered(&scan.catalog, checks)
			}).Disabled(len(checks) == 0), "检查当前筛选结果中的技能、MCP 服务、命令和原生插件")
		})
		choices := picked()
		widgets.Row(c, 44).Gap(8).Children(func() {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("已选 %d / %d", len(choices), selectable), 14, widgets.Ink))
			widgets.Button(c, "全选无提示项", false, func() {
				for _, i := range visible {
					if scan.items[i].warning == "" && scan.items[i].skip == "" {
						selected[i] = true
					}
				}
				sheet.Issue = ""
			}).Disabled(len(visible) == 0)
			widgets.Button(c, "清空选择", false, func() { clear(selected) }).Disabled(len(choices) == 0)
		})
		if scan.skills != nil && (kind == "skill" || kind == "") {
			d.discoverySkillActions(c, scan.skills, choices)
		}
		if len(visible) == 0 {
			widgets.Empty(c, "未发现匹配的本机资源")
			return
		}
		_, h := c.Size()
		ui.List(c.Key("扫描候选"), &list, len(visible), func(row int) {
			i := visible[row]
			item := scan.items[i]
			widgets.Row(c.Key(i), 64).Gap(8).Children(func() {
				if item.skip == "" {
					ui.Checkbox(c, &selected[i], "").Label(i18n.T("选择 " + item.title() + " " + item.source)).OnChange(func() {
						sheet.Issue = ""
						if selected[i] && item.kind == "command" {
							for j, other := range scan.items {
								if i != j && other.kind == item.kind && other.name == item.name {
									selected[j] = false
								}
							}
						}
					})
				}
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Tip(c, widgets.Label(c, item.title(), 14, widgets.Ink).FontWeight(600), item.title())
					widgets.Tip(c, widgets.Label(c, item.source, 13, widgets.Body), item.source)
					note := widgets.Fallback(item.skip, item.warning)
					if note != "" {
						widgets.Tip(c, widgets.Label(c, note, 13, widgets.Ink), note)
					}
				})
				if item.kind != "hook" && !item.away() {
					widgets.Button(c, "检查", false, func() {
						d.checkFoundItem(&scan.catalog, item)
					}).Label(i18n.T("内容检查 " + item.title() + " " + item.source))
				}
				if removal, ok := scan.removals[item.kind+":"+item.key]; ok {
					widgets.Quick(c, "trash", "移除原配置 "+item.title(), func() {
						d.confirmDiscoveryRemoval(&scan.catalog, item, removal)
					})
				}
			})
			widgets.Rule(c)
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(max(130, h-300), float32(len(visible))*65))
	}
	if selectable > 0 {
		sheet.Submit = "核对所选"
		sheet.SubmitLocal = func() {
			items := picked()
			if len(items) == 0 {
				sheet.Issue = "请先选择要导入的资源"
				return
			}
			d.Host.PromptSheet(d.discoveryConfirmation(scan, items))
		}
	}
	return sheet
}

func (scan *discovery) confirmation(host Host, picked []discoveryItem) *core.Sheet {
	return (&Library{Host: host}).discoveryConfirmation(scan, picked)
}

func (d *Library) discoveryConfirmation(scan *discovery, picked []discoveryItem) *core.Sheet {
	var report discoveryReport
	return &core.Sheet{Back: true, Title: "确认导入本机资源", Submit: "确认导入", Body: func(c *ui.Context) {
		widgets.Paragraph(c, fmt.Sprintf("将以下 %d 项交由 Magpie 管理，沿用来源 Agent 的全局分配，并同步整个资源库的 Agent 和项目配置。", len(picked)))
		if scan.skills != nil && slices.ContainsFunc(picked, func(item discoveryItem) bool { return item.kind == "skill" }) {
			widgets.Paragraph(c, scan.skills.batch(skillImport).note)
		}
		for _, item := range picked {
			widgets.Rule(c)
			lines := []string{item.title(), "来源  " + item.source}
			if item.warning != "" {
				lines = append(lines, item.warning)
			}
			widgets.Paragraph(c, strings.Join(lines, "\n"))
		}
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if _, err := scan.catalog.current(); err != nil || scan.importBatch == nil {
			return "", errors.New("资源库已变更或无法读取，请重新扫描后选择")
		}
		if scan.skills != nil {
			var names []string
			var other []discoveryItem
			for _, item := range picked {
				if item.skip != "" {
					return "", core.ErrChanged
				}
				switch item.kind {
				case "skill":
					names = append(names, item.name)
				case "command", "mcp":
					other = append(other, item)
				}
			}
			if len(names) > 0 {
				if err := scan.skills.verify(ctx, skillImport, names); err != nil {
					return "", err
				}
			}
			if err := verifyFound(ctx, &scan.catalog, other); err != nil {
				return "", err
			}
		}
		report = scan.importItems(ctx, picked)
		return "", nil
	}, Success: func(string) {
		d.Host.PromptSheet(&core.Sheet{Title: "导入结果", Body: func(c *ui.Context) {
			if len(report.failed) > 0 {
				widgets.LinkRow(c, "重新扫描失败项", "重新核对后再导入", func() { d.discover(nil, "", report.failed) })
			}
			report.view(c)
		}})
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
	failed       []discoveryItem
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
		line := i18n.F("%s，更新 %d 个 Agent，写入失败 %d 项，不支持 %d 项", discoveryKinds[kind], len(res.Changed), n, len(res.Problems)-n)
		if res.Backup != "" {
			line += "（已备份）"
		}
		// A result with an error means Magpie saved the catalog before
		// syncing but failed to persist the final synchronization ledger.
		if err != nil {
			line += "，同步记录保存失败，请重新同步分配"
		}
		report.syncs = append(report.syncs, line)
	}
	for _, item := range batch {
		status := "导入失败，请重新扫描并检查来源"
		imported := false
		switch {
		case res != nil && !failed[kind+":"+item.key]:
			if name := item.importedName(res); name != "" {
				report.succeeded++
				imported = true
				status = "已导入" + syncIssue[kind+":"+name]
				if item.joins != "" {
					status = "已沿用已有 Hook，补分配  " + bundleText(name) + syncIssue[kind+":"+name]
				}
			}
		case errors.Is(err, context.Canceled):
			status = "已取消"
		case errors.Is(err, os.ErrPermission):
			status = "导入失败，请检查文件权限"
		}
		if !imported {
			report.failed = append(report.failed, item)
		}
		report.items = append(report.items, status+"  "+item.title()+"  "+item.source)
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
