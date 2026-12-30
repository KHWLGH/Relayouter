package resources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// This is just a display hint. PluginTags resolves the pin and decides
// which newer stable releases can be offered.
var bundleTagPath = regexp.MustCompile(`/(?:tree|blob|src/tag|src/branch)/(v?[0-9]+(?:\.[0-9]+){0,3})(?:/|$)`)

func bundlePin(source string) string {
	if filepath.IsAbs(source) || strings.HasPrefix(source, "~") {
		return ""
	}
	source, _, _ = strings.Cut(source, "?")
	source, _, _ = strings.Cut(source, "#")
	match := bundleTagPath.FindStringSubmatch(source)
	if match == nil {
		return ""
	}
	pin := match[1]
	if len(pin) >= 7 && !strings.ContainsAny(pin, "v.") {
		return "" // Git interprets a long all-digit ref as a commit.
	}
	return pin
}

func (d *Library) bundleTags(lib *ResourceLibrary, name string) {
	d.Host.Prepare("升级版本标签", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		if lib.bundles[name].pin == "" || !simpleName(name) {
			return nil, core.ErrChanged
		}
		pin, err := library.PluginTags(name)
		if err != nil {
			return nil, errors.New("无法读取版本标签，请检查 Git、仓库连接和当前标签")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		if pin.Name != name || pin.Pin != lib.bundles[name].pin {
			return nil, core.ErrChanged
		}
		return d.bundleTagSheet(lib, pin), nil
	})
}

func (d *Library) bundleTagSheet(lib *ResourceLibrary, pin *library.PluginPin) *core.Sheet {
	return &core.Sheet{Title: "版本标签 · " + pin.Name, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "当前标签", pin.Pin)
		if len(pin.Newer) == 0 {
			widgets.Empty(c, "已是最新稳定版本")
		}
		for _, tag := range pin.Newer {
			widgets.LinkRow(c, tag, "升级到此版本", func() {
				d.reviewBundle(lib, bundleChange{name: pin.Name, tag: tag})
			})
		}
	}}
}

func (d *Library) checkBundles(lib *ResourceLibrary, kind string) {
	d.Host.Prepare("检查插件包更新", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		checks, err := library.CheckPlugins()
		if err != nil {
			return nil, errors.New("检查未完成，请刷新后重试")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		return d.bundleCheckSheet(lib, kind, checks), nil
	})
}

// An update may have dropped its last non-command component. Check the
// selected plugin before Magpie swaps its installed files. Marketplace
// members share a probe and are identified by the saved pick.
func checkBundleComponents(ctx context.Context, names []string) error {
	saved, err := storedLibrary()
	if err != nil {
		return core.ErrChanged
	}
	probes := make(map[string]*library.PluginProbe)
	for _, plugin := range saved.Plugins {
		if !slices.Contains(names, plugin.Name) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		p, checked := probes[plugin.Source]
		if !checked {
			// The update API reports unreachable sources per plugin.
			p, _ = library.ProbePlugins(plugin.Source)
			probes[plugin.Source] = p
		}
		if p == nil {
			continue
		}
		for _, item := range p.Candidates {
			if item.Name == plugin.Pick || plugin.Pick == "" && len(p.Candidates) == 1 {
				if bundleCommandsOnly(item) {
					return fmt.Errorf("%s · %w", plugin.Name, errBundleCommands)
				}
				break
			}
		}
	}
	return nil
}

type bundleUpdate struct {
	name, status        string
	held                *library.HeldUpdate
	available, selected bool
}

func bundleUpdates(lib *ResourceLibrary, kind string, checks []library.PluginCheck) []bundleUpdate {
	byName := make(map[string]library.PluginCheck, len(checks))
	for _, check := range checks {
		byName[check.Name] = check
	}
	var rows []bundleUpdate
	for _, r := range lib.Categories[kind] {
		check := byName[r.Name]
		info := lib.bundles[r.Name]
		row := bundleUpdate{name: r.Name}
		switch {
		case !info.canUpdate || !simpleName(r.Name):
			row.status = "没有更新来源"
		case info.pending:
			row.status, row.available = "等待下载", true
		case check.Status == "current":
			row.status = "已是最新"
		case check.Status == "update" && check.Held != nil:
			row.status, row.available, row.held = "查看新增警告", true, check.Held
		case check.Status == "update":
			row.status, row.available, row.selected = "可更新", true, true
		default:
			row.status = "无法读取来源"
		}
		rows = append(rows, row)
	}
	return rows
}

func (d *Library) bundleCheckSheet(lib *ResourceLibrary, kind string, checks []library.PluginCheck) *core.Sheet {
	rows := bundleUpdates(lib, kind, checks)
	sheet := &core.Sheet{Title: kind + "更新"}
	if slices.ContainsFunc(rows, func(row bundleUpdate) bool { return row.selected }) {
		sheet.Submit = "批量更新"
		sheet.SubmitLocal = func() {
			var names []string
			for _, row := range rows {
				if row.selected {
					names = append(names, row.name)
				}
			}
			if len(names) == 0 {
				sheet.Issue = "请先选择要更新的插件包"
				return
			}
			d.confirmBundleUpdates(lib, kind, names, sheet)
		}
	}
	sheet.Body = func(c *ui.Context) {
		if len(rows) == 0 {
			widgets.Empty(c, "当前分类没有插件包")
			return
		}
		if sheet.SubmitLocal != nil {
			count := 0
			for _, row := range rows {
				if row.selected {
					count++
				}
			}
			widgets.KeyValue(c, "批量更新", fmt.Sprintf("已选 %d 项", count))
		}
		for i := range rows {
			row := &rows[i]
			info := lib.bundles[row.name]
			rc := c.Key(row.name)
			widgets.Row(rc, 54).Gap(8).Children(func() {
				if row.available && row.held == nil && !info.pending {
					ui.Checkbox(rc, &row.selected, "").Label("选择更新 " + row.name).OnChange(func() { sheet.Issue = "" })
				}
				open := func() {
					change := bundleChange{name: row.name}
					if row.held != nil {
						change.held = []library.HeldUpdate{*row.held}
					}
					d.reviewBundle(lib, change)
				}
				action := widgets.Action(rc, row.name, open).Disabled(!row.available)
				widgets.Flex(action).Height(46).PaddingX(6).Gap(8).Justify(ui.Start).Children(func() {
					widgets.Tip(rc, widgets.Flex(widgets.Label(rc, row.name, 14, widgets.Ink)), row.name)
					widgets.Label(rc, row.status, 13, widgets.Body)
					if row.available {
						widgets.Icon(rc, "next", 16, widgets.Ink)
					}
				})
			})
			if info.pin != "" {
				widgets.LinkRow(rc, "升级版本标签", "当前 "+info.pin, func() { d.bundleTags(lib, row.name) })
			} else {
				widgets.Rule(rc)
			}
		}
	}
	return sheet
}

func (d *Library) confirmBundleUpdates(lib *ResourceLibrary, kind string, names []string, back *core.Sheet) {
	var report *core.Sheet
	d.Host.PromptSheet(&core.Sheet{Title: "确认批量更新", Submit: "确认更新", Body: func(c *ui.Context) {
		widgets.Paragraph(c, fmt.Sprintf("将从各自来源更新以下 %d 个%s，保留分配、启停状态和当前版本标签。出现新增警告的插件包会暂停更新。", len(names), kind))
		widgets.Button(c, "返回选择", false, func() { d.Host.PromptSheet(back) })
		widgets.SectionLabel(c, "所选插件包")
		widgets.Paragraph(c, strings.Join(names, "\n"))
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		// A nil slice means every plugin across the whole library.
		if len(names) == 0 {
			return "", errors.New("请先选择要更新的插件包")
		}
		for _, name := range names {
			info := lib.bundles[name]
			if !simpleName(name) || info.kind != kind || !info.canUpdate || info.pending {
				return "", core.ErrChanged
			}
		}
		if err := checkBundleComponents(ctx, names); err != nil {
			return "", err
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		result, err := bundleWrite(func() (*library.Result, error) {
			return library.UpdatePlugins(names)
		})
		if errors.Is(err, errBundleCommands) {
			return "", err
		}
		if err != nil {
			return "", errors.New("批量更新未完成，请刷新并重新检查更新")
		}
		report = bundleUpdateReport(names, result)
		return "", nil
	}, Success: func(string) { d.Host.PromptSheet(report) }})
}

func bundleUpdateReport(names []string, result *library.Result) *core.Sheet {
	// Project only the selected names and counts. Problems can contain
	// private source URLs, commands or local paths.
	status := make(map[string]string, len(names))
	for _, name := range result.Updated {
		status[name] = "已更新"
	}
	for _, name := range result.Current {
		status[name] = "已是最新"
	}
	for _, p := range result.Unupdated {
		status[strings.TrimPrefix(p.What, "plugin:")] = "更新失败"
	}
	for _, h := range result.Warned {
		status[h.Name] = "等待确认警告"
	}
	skipped, problems := len(result.Skipped), len(result.Problems)
	return &core.Sheet{Title: "批量更新结果", Body: func(c *ui.Context) {
		for _, name := range names {
			widgets.Row(c, 42).Gap(8).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Ink)), name)
				widgets.Label(c, widgets.Fallback(status[name], "未更新"), 14, widgets.Body)
			})
			widgets.Rule(c)
		}
		if skipped+problems > 0 {
			widgets.Paragraph(c, fmt.Sprintf("跳过 %d 项 · %d 个同步问题，请检查「同步分配」", skipped, problems))
		}
		for _, h := range result.Warned {
			if slices.Contains(names, h.Name) {
				widgets.SectionLabel(c, "新增警告 · "+h.Name)
				bundleFindings(c, h.Report)
			}
		}
		if len(result.Warned) > 0 {
			widgets.Paragraph(c, "请重新检查更新，逐项确认新增警告。")
		}
	}}
}
