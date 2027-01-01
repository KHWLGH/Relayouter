package preferences

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Findings can contain the entire source line, including credentials.
// Keep only a recognized category, a safe filename and a line number.
var pluginFindingNames = map[string]string{
	skillscan.Promo: "推广指令", skillscan.Telemetry: "遥测上报", skillscan.Download: "下载并运行程序",
	skillscan.Credentials: "读取凭据或环境变量", skillscan.Hidden: "隐藏文本", skillscan.Network: "访问网络",
	skillscan.Program: "二进制程序", skillscan.Secret: "读取密钥", skillscan.Unread: "部分内容未读取",
}

func pluginSafeName(s string) string {
	if s == "" || len(s) > 192 || strings.IndexFunc(s, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(" .+_@-", r))
	}) >= 0 || redact.Scrub(s) != s {
		return ""
	}
	return s
}

func pluginFindingLocation(f skillscan.Finding) string {
	name := ""
	if f.File != "" && !strings.ContainsAny(f.File, "?:=#") {
		name = pluginSafeName(filepath.Base(strings.ReplaceAll(f.File, "\\", "/")))
	}
	name = widgets.Fallback(name, "文件名已隐藏")
	if f.Line > 0 {
		name += fmt.Sprintf("，第 %d 行", f.Line)
	}
	return name
}

type pluginScan struct {
	off             bool
	more            int
	warnings, notes []string
}

func pluginScanResult(r *skillscan.Report) pluginScan {
	out := pluginScan{off: r.Off, more: r.More}
	for _, f := range r.Findings {
		line := widgets.Fallback(pluginFindingNames[f.Kind], "其他发现") + "（" + pluginFindingLocation(f) + "）"
		if f.Level == skillscan.Warn {
			out.warnings = append(out.warnings, line)
		} else {
			out.notes = append(out.notes, line)
		}
	}
	return out
}

func readPluginScan(ctx context.Context, i *pluginInfo) (pluginScan, error) {
	p := i.installed
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := p.entry(); err != nil || plugin.Installed(p.id) != i.version {
			return core.ErrChanged
		}
		return nil
	}
	if err := check(); err != nil {
		return pluginScan{}, err
	}
	if !skillscan.On() {
		return pluginScan{off: true}, nil
	}
	report, err := library.ScanPackage(plugin.Target(p.id))
	if err != nil || report == nil {
		// ScanPackage errors include the absolute installation path.
		return pluginScan{}, errors.New("无法读取插件包，请确认插件文件仍在原位置且有读取权限")
	}
	if err := check(); err != nil {
		return pluginScan{}, err
	}
	return pluginScanResult(report), nil
}

func (r pluginScan) render(c *ui.Context) {
	if r.off {
		widgets.FormSection(c, "内容检查已关闭", "未读取插件内容。如需检查，请在「隐私与安全」中取消「关闭技能检查」。")
		return
	}
	widgets.Paragraph(c, "仅检查本机插件包，不运行插件、不联网。跳过 node_modules 中的依赖，检查结果无法保证安全。")
	if len(r.warnings)+len(r.notes)+r.more == 0 {
		widgets.FormSection(c, "未发现警告或提示", "")
		return
	}
	for _, group := range []struct {
		label string
		lines []string
	}{{"警告", r.warnings}, {"提示", r.notes}} {
		if len(group.lines) == 0 {
			continue
		}
		widgets.FormSection(c, i18n.F("%s（%d 项）", group.label, len(group.lines)), "")
		for _, line := range group.lines {
			ui.Text(c, i18n.T(line)).FillWidth().Font(c.Theme().Font).FontSize(14).TextColor(widgets.Ink).Selectable().MarginY(8)
			widgets.Rule(c)
		}
	}
	if r.more > 0 {
		widgets.Paragraph(c, fmt.Sprintf("另有 %d 项发现未列出。", r.more))
	}
}

func (d *Editor) scanInstalledPlugin(i *pluginInfo) {
	d.Host.Prepare("离线检查插件", func(ctx context.Context) (*core.Sheet, error) {
		r, err := readPluginScan(ctx, i)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: "离线检查插件", Back: true, Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "内容检查", widgets.Fallback(pluginSafeName(i.installed.name), "已安装插件"), pluginSafeName(i.version), "本机文件")
			r.render(c)
		}}, nil
	})
}

type pluginScanRow struct {
	info          *pluginInfo
	name, summary string
	priority      int
}

// The overview also covers disabled packages. Never discard a read error
// or count a skipped or unreadable package as having no findings.
func (d *Editor) scanAllPlugins() {
	const title = "已安装插件离线检查"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if !skillscan.On() {
			return &core.Sheet{Title: title, Back: true, Body: pluginScan{off: true}.render}, nil
		}
		list, err := plugin.LoadChecked()
		if err != nil {
			return nil, errors.New("无法读取已安装插件，请刷新后重试")
		}
		rows := make([]pluginScanRow, 0, len(list.Plugins))
		warned, failed := 0, 0
		for j, entry := range list.Plugins {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			p := &extension{id: entry.Spec, name: plugin.InstalledName(entry.Spec), enabled: !entry.Off}
			i := &pluginInfo{installed: p, version: plugin.Installed(entry.Spec)}
			row := pluginScanRow{info: i, name: pluginConflictName(p.id, j+1)}
			if safe := pluginSafeName(p.name); safe != "" {
				row.name = fmt.Sprintf("%d. %s", j+1, safe)
			} else {
				p.name = row.name
			}
			r, err := readPluginScan(ctx, i)
			switch {
			case err != nil:
				row.summary = "读取失败，重试"
				row.priority = 1
				failed++
			case r.off:
				row.summary = "检查已关闭"
				row.priority = 1
				failed++
			case len(r.warnings) > 0:
				row.summary = fmt.Sprintf("%d 条警告", len(r.warnings))
				warned++
			case len(r.notes)+r.more > 0:
				row.summary = fmt.Sprintf("%d 项发现", len(r.notes)+r.more)
				row.priority = 2
			default:
				row.summary = "未发现提示"
				row.priority = 3
			}
			rows = append(rows, row)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		slices.SortStableFunc(rows, func(a, b pluginScanRow) int { return a.priority - b.priority })
		var review widgets.TrashReview
		return &core.Sheet{Title: title, Back: true, Body: func(c *ui.Context) {
			if len(rows) == 0 {
				widgets.Empty(c, "尚未安装插件")
				return
			}
			widgets.DetailHeader(c, "内容检查", fmt.Sprintf("已检查 %d / %d 个插件", len(rows)-failed, len(rows)), fmt.Sprintf("%d 个有警告，%d 个未能检查", warned, failed), "本机文件")
			widgets.Paragraph(c, "包含已停用插件，不检查 node_modules 依赖。选择插件可重新读取并查看详情。")
			review.List(c, len(rows), func(j int) {
				row := rows[j]
				widgets.SheetLink(c.Key(j), row.name, row.summary, func() { d.scanInstalledPlugin(row.info) })
			})
		}}, nil
	})
}
