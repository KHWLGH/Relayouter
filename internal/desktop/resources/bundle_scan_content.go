package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type contentScanner struct {
	all func() (map[string]library.ScanSummary, error)
	one func(string) (*skillscan.Report, error)
}

func managedScanner(kind string) contentScanner {
	switch kind {
	case "技能":
		return contentScanner{library.ScanSkills, library.ScanSkill}
	case "MCP 服务":
		return contentScanner{library.ScanServers, library.ScanServer}
	case "命令":
		return contentScanner{library.ScanCommands, library.ScanCommand}
	case "子 Agent":
		return contentScanner{library.ScanSubagents, library.ScanSubagent}
	}
	if isBundleKind(kind) {
		return contentScanner{library.ScanPlugins, library.ScanPlugin}
	}
	return contentScanner{}
}

type contentResult struct {
	name, source, skipped string
	summary               library.ScanSummary
	open                  func()
}

func (r contentResult) note() string {
	switch {
	case r.skipped != "":
		return r.skipped
	case r.summary.Warns+r.summary.Notes == 0:
		return "未发现警告或提示"
	default:
		return fmt.Sprintf("%d 条警告  %d 条提示", r.summary.Warns, r.summary.Notes)
	}
}

func contentResults(title string, rows []contentResult, retry func()) *core.Sheet {
	var warned, noted, skipped int
	for _, row := range rows {
		warned += row.summary.Warns
		noted += row.summary.Notes
		if row.skipped != "" {
			skipped++
		}
	}
	// The upstream maps omit clean entries. Keep those accessible for
	// individual rechecks, after the findings and unreadable entries.
	slices.SortStableFunc(rows, func(a, b contentResult) int {
		if a.summary.Warns != b.summary.Warns {
			return b.summary.Warns - a.summary.Warns
		}
		return b.summary.Notes - a.summary.Notes
	})
	var query string
	return &core.Sheet{Title: "内容检查  " + title, Back: true, Body: func(c *ui.Context) {
		if len(rows) == 0 {
			widgets.Empty(c, "没有可检查的资源")
			return
		}
		widgets.Row(c, 44).Gap(6).Children(func() {
			label := fmt.Sprintf("已检查 %d 项  %d 条警告  %d 条提示", len(rows)-skipped, warned, noted)
			widgets.Flex(widgets.Label(c, label, 14, widgets.Ink))
			widgets.Button(c, "重新检查", false, retry)
		})
		if skipped > 0 {
			widgets.Paragraph(c, fmt.Sprintf("%d 项未完成，请核对来源和文件后重试。", skipped))
		}
		widgets.SearchField(c, "筛选检查结果", &query, "搜索名称、来源或检查结果").FillWidth()
		for i, row := range rows {
			note := row.note()
			if row.source != "" {
				note = row.source + "  " + note
			}
			if !widgets.Matches(query, row.name, note) {
				continue
			}
			if row.open == nil {
				widgets.KeyValue(c.Key(i), row.name, note)
			} else {
				widgets.LinkRow(c.Key(i), row.name, note, row.open)
			}
		}
	}}
}

func contentDetail(name, source string, report *skillscan.Report) *core.Sheet {
	return &core.Sheet{Back: true, Title: "内容检查  " + name, Body: func(c *ui.Context) {
		if source != "" {
			widgets.Paragraph(c, source)
		}
		bundleFindings(c, report)
	}}
}

func checkContentReady(ctx context.Context, lib *ResourceLibrary) error {
	if err := bundleCurrent(ctx, lib); err != nil {
		return err
	}
	if !skillscan.On() {
		return errors.New("内容检查已关闭")
	}
	return nil
}

// ScanSkills and ScanPlugins silently skip missing directories.
func contentUnavailable(lib *ResourceLibrary, kind, name string) string {
	var dir string
	switch {
	case isBundleKind(kind):
		b, ok := lib.bundles[name]
		if !ok || b.kind != kind || !simpleName(name) {
			return "插件记录已变化，请刷新"
		}
		if b.pending {
			return "等待下载"
		}
		dir = filepath.Join(library.Dir(), "plugins", name)
	case kind == "技能":
		if !simpleName(name) {
			return "技能名称无效"
		}
		dir = library.SkillPath(name)
	default:
		return ""
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "安装目录缺失或无法访问"
	}
	return ""
}

func (d *Library) checkContent(lib *ResourceLibrary, kind string) {
	d.Host.Prepare("内容检查", func(ctx context.Context) (*core.Sheet, error) {
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		scan := managedScanner(kind)
		if scan.all == nil {
			return nil, errors.New("此分类不支持内容检查")
		}
		results, err := scan.all()
		if err != nil {
			return nil, errors.New("内容检查失败，请刷新资源库并核对文件权限")
		}
		// ScanPlugins spans all formats. Project strictly onto this category.
		var rows []contentResult
		for _, r := range lib.Categories[kind] {
			if r.native != nil {
				continue
			}
			row := contentResult{name: r.Name, skipped: contentUnavailable(lib, kind, r.Name)}
			if isBundleKind(kind) {
				row.source = "托管"
			}
			if row.skipped == "" {
				row.summary = results[r.Name]
				row.open = func() { d.scanResource(lib, kind, r.Name) }
			}
			rows = append(rows, row)
		}
		if kind == claudeKind || kind == piKind || kind == codexKind {
			items := nativeDiscoveries(library.ReadNative(), kind)
			rows = append(rows, d.foundResults(ctx, lib, items)...)
		}
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		return contentResults(kind, rows, func() { d.checkContent(lib, kind) }), nil
	})
}

func (d *Library) scanResource(lib *ResourceLibrary, kind, name string) {
	d.Host.Prepare("内容检查", func(ctx context.Context) (*core.Sheet, error) {
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		scan := managedScanner(kind)
		if scan.one == nil || !slices.ContainsFunc(lib.Categories[kind], func(r Resource) bool {
			return r.native == nil && r.Name == name
		}) {
			return nil, core.ErrChanged
		}
		if issue := contentUnavailable(lib, kind, name); issue != "" {
			return nil, errors.New(issue)
		}
		report, err := scan.one(name)
		if err != nil || report == nil {
			return nil, errors.New("无法检查内容，请核对安装文件后刷新资源库")
		}
		if err := checkContentReady(ctx, lib); err != nil {
			return nil, err
		}
		return contentDetail(name, kind, report), nil
	})
}
