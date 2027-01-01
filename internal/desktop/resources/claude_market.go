package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const (
	claudeMarketRepo = "anthropics/claude-plugins-official"
	claudeMarketName = "claude-plugins-official"
)

func (d *Library) claudeMarket(lib *ResourceLibrary) {
	const title = "Claude 官方市场"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		plugins, err := library.MarketClaudePlugins("")
		if err != nil {
			return nil, errors.New("无法读取 Claude 官方市场，请稍后重试")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		options := claudeMarketOptions(lib, plugins)
		return d.bundlePicker(lib, title, claudeKind, options, func() (*library.PluginProbe, error) {
			// The catalog may be a cached snapshot. Read the actual marketplace
			// and its scans before confirmation, never a card's external URL.
			p, err := library.ProbePlugins(claudeMarketRepo)
			if err != nil || p.Source != claudeMarketRepo || p.Marketplace != claudeMarketName {
				return nil, errors.New("无法核对官方市场清单，请重新载入市场")
			}
			return p, nil
		}), nil
	})
}

type bundleOption struct {
	name, title, description, meta, keywords string
	have, disabled                           bool
}

func claudeMarketOptions(lib *ResourceLibrary, plugins []library.ClaudeMarketPlugin) []bundleOption {
	var options []bundleOption
	for _, p := range plugins {
		if p.Source != claudeMarketRepo || p.Marketplace != claudeMarketName || !simpleName(p.Name) {
			continue
		}
		_, have := lib.bundles[p.Name]
		title := p.Name
		if p.Title != "" && p.Title != p.Name {
			title = bundleText(p.Title) + "  " + p.Name
		}
		var meta []string
		if have {
			meta = append(meta, "已安装")
		}
		for _, field := range []string{p.Author, p.Category, p.Version} {
			if field != "" {
				meta = append(meta, bundleText(field))
			}
		}
		options = append(options, bundleOption{
			name: p.Name, title: title, description: bundleText(p.Description),
			meta: strings.Join(meta, "  "), keywords: bundleText(strings.Join(p.Tags, " ")),
			have: have, disabled: have,
		})
	}
	return options
}

func bundleOptions(lib *ResourceLibrary, kind string, p *library.PluginProbe) []bundleOption {
	var options []bundleOption
	for _, item := range p.Candidates {
		format := bundleCandidateKind(p, item)
		if format != otherBundleKind && format != kind || !simpleName(item.Name) {
			continue
		}
		old, have := lib.bundles[item.Name]
		option := bundleOption{name: item.Name, title: item.Name, description: bundleText(item.Description), have: have}
		var meta []string
		switch {
		case bundleCommandsOnly(item):
			option.disabled = true
			meta = append(meta, "仅含斜杠命令，当前版本无法托管")
		case have && old.kind != otherBundleKind && old.kind != kind:
			option.disabled = true
			meta = append(meta, "已有同名"+old.kind)
		case have:
			meta = append(meta, "将替换已安装版本")
		}
		if item.Remote {
			meta = append(meta, "外部仓库")
		}
		if item.Scan != nil && (item.Scan.Off || len(item.Scan.Findings) > 0) {
			meta = append(meta, bundleScanSummary(item.Scan))
		}
		if item.Version != "" {
			meta = append(meta, bundleText(item.Version))
		}
		option.meta = strings.Join(meta, "  ")
		options = append(options, option)
	}
	return options
}

func (d *Library) bundlePicker(lib *ResourceLibrary, title, kind string, options []bundleOption, read func() (*library.PluginProbe, error)) *core.Sheet {
	sheet := &core.Sheet{Title: title, Submit: "核对所选", Back: true}
	var query string
	selected := make([]bool, len(options))
	var visible []int
	list := ui.ListState{Key: func(i int) any { return visible[i] }}
	filter := func() {
		visible = visible[:0]
		for i, opt := range options {
			if widgets.Matches(query, opt.name, opt.title, opt.meta, opt.description, opt.keywords) {
				visible = append(visible, i)
			}
		}
		list.ScrollTo(0, ui.Start)
	}
	filter()
	sheet.Body = func(c *ui.Context) {
		search := widgets.SearchField(c, "筛选插件包", &query, "搜索名称、说明、作者或标签").Label(i18n.T("筛选插件包")).OnChange(filter)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		count := 0
		for _, on := range selected {
			if on {
				count++
			}
		}
		widgets.Row(c, 46).Gap(6).Children(func() {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("已选 %d", count), 14, widgets.Ink))
			widgets.Button(c, "全选新项", false, func() {
				for _, i := range visible {
					if !options[i].have && !options[i].disabled {
						selected[i] = true
					}
				}
				sheet.Issue = ""
			}).Disabled(len(visible) == 0)
			widgets.Button(c, "清空", false, func() { clear(selected) }).Disabled(count == 0)
		})
		if len(visible) == 0 {
			widgets.Empty(c, "没有匹配的"+kind)
			return
		}
		_, height := c.Size()
		ui.List(c.Key("插件包候选"), &list, len(visible), func(row int) {
			i := visible[row]
			opt := options[i]
			rc := c.Key(i)
			widgets.Row(rc, 76).Gap(8).Children(func() {
				ui.Checkbox(rc, &selected[i], "").Label(i18n.T("选择插件包") + " " + opt.name).Disabled(opt.disabled).OnChange(func() { sheet.Issue = "" })
				column := widgets.Action(rc, opt.name, func() {
					selected[i] = !selected[i]
					sheet.Issue = ""
				}).Disabled(opt.disabled)
				widgets.Flex(column).Height(70).PaddingX(9).Justify(ui.Start).Children(func() {
					widgets.Flex(ui.Column(rc)).Gap(4).Children(func() {
						widgets.Tip(rc, widgets.Label(rc, opt.title, 14, widgets.Ink).FontWeight(600), opt.title)
						if opt.meta != "" {
							widgets.Tip(rc, widgets.Label(rc, opt.meta, 13, widgets.Body), opt.meta)
						}
						if opt.description != "" {
							widgets.Tip(rc, widgets.Label(rc, opt.description, 13, widgets.Body), opt.description)
						}
					})
				})
			})
			widgets.Rule(rc)
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(max(154, height-262), float32(len(visible))*77))
	}
	var change bundleChange
	sheet.Apply = func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		var names []string
		for i, on := range selected {
			if on && !options[i].disabled {
				names = append(names, options[i].name)
			}
		}
		if len(names) == 0 {
			return "", errors.New("请先选择要安装的插件包")
		}
		p, err := read()
		if err != nil {
			return "", err
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		change, err = bundleInstall(lib, kind, p, names)
		return "", err
	}
	sheet.Next = func() *core.Sheet { return d.bundleReview(lib, change) }
	return sheet
}
