package resources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Magpie combines all installations with the same Agent and name in one
// report. Bind that key to every installation, including project copies.
func nativeDiscoveries(plugins []library.NativePlugin, kind string) []discoveryItem {
	var rows []discoveryItem
	byKey := map[string]int{}
	for _, p := range plugins {
		if p.Name == "" || p.Agent == "" || slices.Contains(settings.Ref().AgentsHidden, p.Agent) {
			continue
		}
		format := piKind
		switch p.Agent {
		case "claude":
			format = claudeKind
		case "codex":
			format = codexKind
		}
		if kind != "" && kind != format {
			continue
		}
		key := p.Agent + " " + p.Name
		i, ok := byKey[key]
		if !ok {
			i = len(rows)
			byKey[key] = i
			name := piSafeName(p.Name, fmt.Sprintf("插件 %d（标识隐藏）", i+1))
			if nativeClaudeID.MatchString(p.Name) || nativeNPM.MatchString("npm:"+p.Name) {
				name = bundleText(p.Name)
			}
			rows = append(rows, discoveryItem{kind: "native", key: key, name: name,
				source: bundleText(widgets.Fallback(p.AgentName, p.Agent)), skip: "原生安装，仅检查内容"})
		}
		row := &rows[i]
		row.version = discoveryVersion([]any{row.version, p.Agent, p.Name, p.Version, p.Dir, p.Project, p.Source})
		if ok {
			row.skip = "同一 Agent 的多处安装合并检查"
		}
		if row.away() {
			row.skip = "暂不支持 WSL 原生插件"
		}
	}
	return rows
}

func commandVersion(c library.CommandCandidate) [32]byte {
	c.Scan = nil
	return discoveryVersion(c)
}

// Keep diagnostics, prompts, secret values and file paths out of labels.
// A command probe already checks its prompt. Reuse the current report.
func foundScanner(kind string) contentScanner {
	switch kind {
	case "skill":
		return contentScanner{library.ScanFoundSkills, library.ScanFoundSkill}
	case "mcp":
		return contentScanner{library.ScanFoundServers, library.ScanFoundServer}
	case "native":
		return contentScanner{library.ScanFoundPlugins, library.ScanFoundPlugin}
	}
	return contentScanner{}
}

// A matching catalog revision does not pin an Agent's configuration.
// Re-read the candidate identity on demand, independently of the import.
func foundSources(kind string, items []discoveryItem) (map[string][32]byte, map[string]*skillscan.Report, error) {
	versions := map[string][32]byte{}
	var commands map[string]*skillscan.Report
	var fresh []discoveryItem
	switch kind {
	case "command":
		probe, err := library.ProbeCommands()
		if err != nil || probe == nil {
			return nil, nil, errors.New("无法复核命令文件，请重新扫描")
		}
		commands = map[string]*skillscan.Report{}
		for _, c := range probe.Candidates {
			if c.State == "" {
				versions[c.Path] = commandVersion(c)
				commands[c.Path] = c.Scan
			}
		}
	case "native":
		fresh = nativeDiscoveries(library.ReadNative(), "")
	case "mcp":
		view, err := library.ReadMCP(nil)
		if err != nil {
			return nil, nil, errors.New("无法复核 MCP 服务，请重新扫描")
		}
		fresh = newDiscovery(view, nil).items
	case "skill":
		// Read would adopt unrelated folders. ScanFoundSkill resolves the
		// upstream key again. Also check that its original entry still exists.
		for _, item := range items {
			if item.kind == kind {
				if id := foundSkillIdentity(item.skillDir); id != ([32]byte{}) {
					versions[item.key] = id
				}
			}
		}
	default:
		return nil, nil, core.ErrChanged
	}
	for _, row := range fresh {
		if row.kind == kind {
			versions[row.key] = row.version
		}
	}
	return versions, commands, nil
}

func foundSkillIdentity(dir string) [32]byte {
	entry, err := entryID(dir)
	if err != nil {
		return [32]byte{}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return [32]byte{}
	}
	target, err := entryID(real)
	if err != nil {
		return [32]byte{}
	}
	return discoveryVersion([]any{entry, target, real})
}

func verifyFound(ctx context.Context, lib *ResourceLibrary, items []discoveryItem) error {
	byKind := map[string]map[string][32]byte{}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if byKind[item.kind] == nil {
			versions, _, err := foundSources(item.kind, items)
			if err != nil {
				return err
			}
			byKind[item.kind] = versions
		}
		if version, ok := byKind[item.kind][item.key]; !ok || version != item.version {
			return errors.New("本机来源已变化，请重新扫描后选择")
		}
	}
	return bundleCurrent(ctx, lib)
}

func (d *Library) checkDiscovered(lib *ResourceLibrary, items []discoveryItem) {
	d.Host.Prepare("内容检查", func(ctx context.Context) (*core.Sheet, error) {
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		rows := d.foundResults(ctx, lib, items)
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		return contentResults("本机资源", rows, func() { d.checkDiscovered(lib, items) }), nil
	})
}

func (d *Library) foundResults(ctx context.Context, lib *ResourceLibrary, items []discoveryItem) []contentResult {
	var rows []contentResult
	for _, kind := range []string{"skill", "mcp", "command", "native"} {
		if ctx.Err() != nil || !slices.ContainsFunc(items, func(item discoveryItem) bool { return item.kind == kind }) {
			continue
		}
		versions, commands, err := foundSources(kind, items)
		var summaries map[string]library.ScanSummary
		if err == nil && kind != "command" {
			summaries, err = foundScanner(kind).all()
		}
		for _, item := range items {
			if item.kind != kind {
				continue
			}
			row := contentResult{name: item.name, source: discoveryKinds[kind] + "  " + item.source}
			switch {
			case err != nil:
				row.skipped = "检查失败，请重试"
			case item.version == ([32]byte{}) || versions[item.key] != item.version:
				row.skipped = "来源已变化，请重新扫描"
			case item.away():
				row.skipped = "暂不支持 WSL 原生插件"
			default:
				row.summary = summaries[item.key]
				if report := commands[item.key]; report != nil {
					row.summary = library.SummaryOf(report)
				}
				row.open = func() { d.checkFoundItem(lib, item) }
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func (item discoveryItem) away() bool {
	if item.kind != "native" {
		return false
	}
	agent, _, _ := strings.Cut(item.key, " ")
	return strings.Contains(agent, "@wsl:")
}

func (d *Library) checkFoundItem(lib *ResourceLibrary, item discoveryItem) {
	d.Host.Prepare("内容检查", func(ctx context.Context) (*core.Sheet, error) {
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		versions, commands, err := foundSources(item.kind, []discoveryItem{item})
		if err != nil {
			return nil, err
		}
		if version, ok := versions[item.key]; !ok || version != item.version {
			return nil, errors.New("本机来源已变化，请重新扫描后选择")
		}
		report := commands[item.key]
		if item.kind == "command" {
			if report == nil {
				report = &skillscan.Report{}
			}
		} else {
			report, err = foundScanner(item.kind).one(item.key)
			if err != nil || report == nil {
				return nil, errors.New("无法检查此项，请核对本机安装和文件权限后重新扫描")
			}
		}
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		return contentDetail(item.title(), item.source, report), nil
	})
}
