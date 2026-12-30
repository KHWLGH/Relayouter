package resources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Descriptions, versions and marketplace labels are supplied by a repository.
var bundleAddress = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|git@|[a-z]:[/\\]|\\\\)\S+`)

func bundleText(s string) string {
	return redact.Scrub(bundleAddress.ReplaceAllString(s, "［地址已隐藏］"))
}

func (d *Library) scanBundle(lib *ResourceLibrary, r Resource) {
	d.Host.Prepare("本地扫描", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		info, ok := lib.bundles[r.Name]
		if !ok || info.pending || !simpleName(r.Name) {
			return nil, core.ErrChanged
		}
		report, err := library.ScanPlugin(r.Name)
		if err != nil || report == nil {
			return nil, errors.New("无法扫描本机插件包，请检查安装文件并刷新资源库")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		return &core.Sheet{Title: "本地扫描 · " + r.Name, Body: func(c *ui.Context) {
			widgets.Button(c, "返回详情", false, func() { d.bundleDetails(lib, r) })
			bundleFindings(c, report)
		}}, nil
	})
}

func bundleScanSummary(report *skillscan.Report) string {
	if report.Off {
		return "扫描已关闭"
	}
	if len(report.Findings) == 0 && report.More == 0 {
		return "未发现警告或提示"
	}
	warns := report.Warns()
	return fmt.Sprintf("%d 条警告 · %d 条提示", warns, len(report.Findings)-warns)
}

var bundleFindingKinds = map[string]string{
	skillscan.Promo: "推广指令", skillscan.Telemetry: "遥测上报", skillscan.Download: "下载并运行程序",
	skillscan.Credentials: "读取凭据或环境变量", skillscan.Hidden: "隐藏文本", skillscan.Network: "访问网络",
	skillscan.Program: "二进制程序", skillscan.Secret: "读取密钥", skillscan.Unread: "部分内容未读取",
}

func bundleFindings(c *ui.Context, report *skillscan.Report) {
	if report == nil {
		return
	}
	widgets.KeyValue(c, "扫描结果", bundleScanSummary(report))
	if report.Off {
		return
	}
	// Finding.Text can be the entire command line, including private values.
	for _, f := range report.Findings {
		level := "提示"
		if f.Level == skillscan.Warn {
			level = "警告"
		}
		kind := widgets.Fallback(bundleFindingKinds[f.Kind], bundleText(f.Kind))
		label := level + " · " + kind
		if f.File != "" {
			label += " · " + bundleText(filepath.Base(f.File))
		}
		if f.Line > 0 {
			label += fmt.Sprintf(" 第 %d 行", f.Line)
		}
		widgets.Paragraph(c, label)
	}
	if report.More > 0 {
		widgets.Paragraph(c, fmt.Sprintf("另有 %d 条发现未列出", report.More))
	}
}
