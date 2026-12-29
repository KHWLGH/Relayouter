package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep only display metadata in the catalog. Never cache the
// original source URL, marketplace entry or command contents in this view.
type bundleDetails struct {
	kind, description, components string
	pending, canUpdate            bool
}

func describeBundle(p *library.Plugin) bundleDetails {
	var parts []string
	add := func(label string, names []string) {
		if len(names) > 0 {
			parts = append(parts, label+"　"+strings.Join(names, "、"))
		}
	}
	add("技能", p.Skills)
	add("MCP 服务", p.MCP)
	add("Hooks", p.Hooks)
	add("子 Agent", p.Subagents)
	var commands []string
	for _, cmd := range p.Commands {
		commands = append(commands, cmd.Name)
	}
	add("命令", commands)
	if len(p.Extensions) > 0 {
		parts = append(parts, fmt.Sprintf("Pi 扩展　%d 项", len(p.Extensions)))
	}
	if len(p.Left) > 0 {
		parts = append(parts, fmt.Sprintf("未接入的组件　%d 项", len(p.Left)))
	}
	return bundleDetails{kind: installedBundleKind(p), description: redact.Scrub(p.Description), components: redact.Scrub(strings.Join(parts, "\n")), pending: p.Pending, canUpdate: p.Source != ""}
}

func (d *Library) bundleActions(c *ui.Context, lib *ResourceLibrary, kind string) {
	busy := d.Saving || d.Shelf.Busy || d.Shelf.Issue != ""
	if kind == claudeKind || kind == piKind {
		widgets.Button(c, "本机已装", false, func() { d.nativePackages(lib, kind) }).Disabled(busy)
	}
	if len(lib.Categories[kind]) > 0 {
		check := func() { d.checkBundles(lib, kind) }
		if d.DetailWidth() < 440 {
			widgets.Quick(c, "refresh", "检查更新", check).Disabled(busy)
		} else {
			widgets.Button(c, "检查更新", false, check).Disabled(busy)
		}
	}
	widgets.IconButton(c, "plus", "安装 "+kind, true, func() { d.addBundle(lib, kind) }).Disabled(busy)
}

func (d *Library) bundleRow(row *ui.Context, lib *ResourceLibrary, kind string, r Resource) {
	busy := d.Saving || d.Shelf.Busy || d.Shelf.Issue != ""
	r.bundleKind = kind
	info := lib.bundles[r.Name]
	status := widgets.EnabledText(!r.disabled)
	if info.pending {
		status = "等待下载"
	}
	note := status
	if len(r.Agents) > 0 {
		note += fmt.Sprintf(" · %d 个 Agent", len(r.Agents))
	}
	if len(r.projects) > 0 {
		note += fmt.Sprintf(" · %d 个项目", len(r.projects))
	}
	if len(r.Agents)+len(r.projects) == 0 {
		note += " · 未分配"
	}
	if r.Note != "" {
		note = r.Note + " · " + note
	}
	widgets.Row(row, 64).Gap(8).Children(func() {
		widgets.Flex(widgets.Action(row, "查看"+kind+" "+r.Name, func() { d.bundleDetails(lib, r) })).Height(54).PaddingX(5).Gap(7).Justify(ui.Start).Children(func() {
			if kind == claudeKind {
				widgets.Brand(row, "claude", "", 19)
			} else {
				widgets.Icon(row, kind, 18, widgets.Body)
			}
			widgets.Flex(ui.Column(row)).Gap(5).Children(func() {
				widgets.Tip(row, widgets.Label(row, r.Name, 15, widgets.Ink).FontWeight(600), r.Name)
				widgets.Tip(row, widgets.Label(row, note, 13, widgets.Body), note)
			})
		})
		widgets.Button(row, "分配", false, func() { d.manageResource(lib, "插件", r) }).Label("分配" + kind + " " + r.Name).Disabled(busy)
		verb := widgets.SwitchText(!r.disabled)
		widgets.Button(row, verb, false, func() { d.confirmEnabled(lib, "插件", r) }).Label(verb + kind + " " + r.Name).Disabled(busy)
		widgets.Quick(row, "trash", "移入回收站 "+r.Name, func() { d.confirmRemove(lib, "插件", r) }).Disabled(busy)
	})
	widgets.Rule(row)
}

func (d *Library) bundleDetails(lib *ResourceLibrary, r Resource) {
	info := lib.bundles[r.Name]
	d.Host.PromptSheet(&core.Sheet{Title: r.Name, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "资源类型", r.kindLabel("插件"))
		if r.Note != "" {
			widgets.KeyValue(c, "已安装版本", r.Note)
		}
		if info.description != "" {
			widgets.Paragraph(c, info.description)
		}
		widgets.LinkRow(c, "管理分配", "Agent 与项目", func() { d.manageResource(lib, "插件", r) })
		if info.canUpdate {
			widgets.LinkRow(c, "从来源更新", "保留当前分配和启停状态", func() { d.reviewBundle(lib, bundleChange{name: r.Name}) })
		}
		widgets.SectionLabel(c, "分配范围")
		widgets.Paragraph(c, impact(r))
		if info.components != "" {
			widgets.SectionLabel(c, "包含的组件")
			widgets.Paragraph(c, info.components)
		}
	}})
}

func (d *Library) addBundle(lib *ResourceLibrary, kind string) {
	var input string
	var probe *library.PluginProbe
	formats := map[string]string{}
	d.Host.PromptSheet(&core.Sheet{Title: "安装 " + kind, Submit: "读取插件包", Transient: true, Body: func(c *ui.Context) {
		widgets.Input(c, kind+"来源（安装到资源库）", "本机目录、清单文件或 Git 仓库", &input).Label("输入插件包来源")
	}, Apply: func(ctx context.Context) (string, error) {
		if strings.TrimSpace(input) == "" {
			return "", errors.New("请填写插件包来源")
		}
		if _, err := lib.current(); err != nil {
			return "", err
		}
		p, err := library.ProbePlugins(input)
		if err != nil {
			return "", errors.New("读取失败，请检查来源和插件清单，或确认网络连接")
		}
		if len(p.Candidates) == 0 {
			return "", errors.New("此来源未找到 Agent 插件包")
		}
		for _, item := range p.Candidates {
			source := p.Source
			if p.Marketplace != "" || len(p.Candidates) > 1 {
				source = ""
			}
			format := candidateFormat(source, item)
			formats[item.Name] = format
		}
		if len(p.Candidates) == 1 {
			format := formats[p.Candidates[0].Name]
			if format != kind && (format == claudeKind || format == piKind) {
				return "", fmt.Errorf("识别为%s，请从「%s」安装", format, format)
			}
		}
		probe = p
		return "", ctx.Err()
	}, Success: func(string) { d.chooseBundle(lib, probe, formats, kind) }})
}

func (d *Library) chooseBundle(lib *ResourceLibrary, p *library.PluginProbe, formats map[string]string, kind string) {
	choose := func(item library.PluginCandidate) {
		format := formats[item.Name]
		if format == otherBundleKind {
			format = ""
		}
		d.reviewBundle(lib, bundleChange{name: item.Name, kind: format, requested: kind, source: p.Source, candidate: &item, targets: assignments(lib.Agents, nil)})
	}
	if len(p.Candidates) == 1 {
		choose(p.Candidates[0])
		return
	}
	var query string
	d.Host.PromptSheet(&core.Sheet{Title: "选择" + kind, Body: func(c *ui.Context) {
		widgets.SearchField(c, "筛选插件包", &query, "搜索名称或说明")
		matched := false
		for _, item := range p.Candidates {
			if format := formats[item.Name]; format != otherBundleKind && format != kind {
				continue
			}
			if !widgets.Matches(query, item.Name, item.Description) {
				continue
			}
			note := redact.Scrub(item.Description)
			if item.Have {
				note = "已安装 · " + note
			}
			matched = true
			widgets.LinkRow(c, item.Name, note, func() { choose(item) })
		}
		if !matched {
			widgets.Empty(c, "没有匹配的"+kind)
		}
	}})
}

func (d *Library) checkBundles(lib *ResourceLibrary, kind string) {
	d.Host.Prepare("检查插件包更新", func(ctx context.Context) (*core.Sheet, error) {
		if _, err := lib.current(); err != nil {
			return nil, err
		}
		checks, err := library.CheckPlugins()
		if err != nil {
			return nil, errors.New("检查未完成，请刷新后重试")
		}
		byName := map[string]library.PluginCheck{}
		for _, check := range checks {
			byName[check.Name] = check
		}
		return &core.Sheet{Title: kind + "更新", Body: func(c *ui.Context) {
			for _, r := range lib.Categories[kind] {
				check := byName[r.Name]
				info := lib.bundles[r.Name]
				switch {
				case !info.canUpdate:
					widgets.KeyValue(c, r.Name, "没有更新来源")
				case check.Status == "current":
					widgets.KeyValue(c, r.Name, "已是最新")
				case check.Status == "update" || info.pending:
					label := "可更新"
					if info.pending {
						label = "等待下载"
					}
					change := bundleChange{name: r.Name}
					if check.Held != nil {
						change.held = []library.HeldUpdate{*check.Held}
						label = "查看新增警告"
					}
					widgets.LinkRow(c, r.Name, label, func() { d.reviewBundle(lib, change) })
				default:
					widgets.KeyValue(c, r.Name, "无法读取来源")
				}
			}
		}}, ctx.Err()
	})
}

type bundleChange struct {
	name, source, kind, requested string
	candidate                     *library.PluginCandidate // nil for an update from the saved source
	targets                       []assignment
	held                          []library.HeldUpdate
}

func bundleFindings(c *ui.Context, report *skillscan.Report) {
	if report == nil {
		return
	}
	if report.Off {
		widgets.Paragraph(c, "扫描已关闭")
		return
	}
	for _, f := range report.Findings {
		widgets.Paragraph(c, redact.Scrub(fmt.Sprintf("%s · %s 第 %d 行\n%s", f.Kind, f.File, f.Line, f.Text)))
	}
	if report.More > 0 {
		widgets.Paragraph(c, fmt.Sprintf("另有 %d 条发现未列出", report.More))
	}
}

func (d *Library) reviewBundle(lib *ResourceLibrary, change bundleChange) {
	item := change.candidate
	if item == nil {
		change.kind = lib.bundles[change.name].kind
	}
	title := widgets.Fallback(change.kind, change.requested)
	verb := "更新 " + title
	if item != nil {
		verb = "安装 " + title
		if item.Have {
			verb = "替换 " + title
		}
	}
	if len(change.held) > 0 || item != nil && item.Scan.Warns() > 0 {
		verb = "确认警告并" + verb
	}
	var review []library.HeldUpdate
	var installedKind string
	s := &core.Sheet{Title: change.name, Submit: verb, Body: func(c *ui.Context) {
		if change.kind != "" {
			widgets.KeyValue(c, "资源类型", change.kind)
		} else {
			widgets.Paragraph(c, "来源未提供完整格式信息，安装后将按实际清单归类。")
		}
		if item != nil {
			if item.Version != "" {
				widgets.KeyValue(c, "版本", item.Version)
			}
			if item.Description != "" {
				widgets.Paragraph(c, redact.Scrub(item.Description))
			}
			if item.Remote {
				widgets.Paragraph(c, "安装时将从市场指定的外部仓库下载组件。")
			} else {
				widgets.Paragraph(c, fmt.Sprintf("技能 %d · MCP 服务 %d · Hooks %d · 子 Agent %d · 命令 %d · Pi 扩展 %d", item.Skills, item.MCP, item.Hooks, item.Subagents, item.Commands, item.Extensions))
			}
			for _, part := range item.ClaudeOnly {
				widgets.Paragraph(c, redact.Scrub("仅 Claude Code · "+part.Kind+" · "+part.Name))
			}
			for _, left := range item.Left {
				widgets.Paragraph(c, redact.Scrub("将跳过 · "+left.What+" · "+left.Why))
			}
			bundleFindings(c, item.Scan)
		}
		if item == nil || item.Have {
			widgets.Paragraph(c, "将替换同名的"+title+"及其组件，保留启停状态和分配。")
		} else {
			pickAgents(c, change.targets)
		}
		for _, h := range change.held {
			widgets.SectionLabel(c, "新增警告 · "+h.Name)
			bundleFindings(c, h.Report)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := lib.current(); err != nil {
			return "", err
		}
		if item != nil && item.Have {
			old := lib.bundles[item.Name].kind
			if old != otherBundleKind && (old != title || change.requested != old) {
				return "", fmt.Errorf("已有同名%s，无法从这里替换", old)
			}
		}
		message, next, err := change.apply()
		if err == nil && len(next) == 0 {
			if saved, readErr := storedLibrary(); readErr == nil {
				for _, p := range saved.Plugins {
					if p.Name == change.name {
						installedKind = installedBundleKind(p)
						break
					}
				}
			}
		}
		review = next
		return message, err
	}, Success: func(msg string) {
		if len(review) > 0 {
			change.held = review
			d.reviewBundle(lib, change)
			return
		}
		if item != nil {
			d.SetAgentFilter("")
		}
		if installedKind != "" && (item != nil || installedKind != title) {
			d.OpenResourceKind(installedKind)
			msg += " · " + installedKind
		}
		d.Tell(msg)
	}}
	d.Host.PromptSheet(s)
}

func (change bundleChange) apply() (string, []library.HeldUpdate, error) {
	var seen []string
	for _, h := range change.held {
		if h.Seen == "" || h.Report == nil || len(h.Report.Findings) == 0 {
			return "", nil, errors.New("警告报告不完整，请重新检查来源")
		}
		seen = append(seen, h.Seen)
	}
	var res *library.Result
	var err error
	message := "已更新插件包 "
	if change.candidate != nil {
		message = "已安装插件包 "
		res, err = library.InstallPluginsSeen(change.source, []string{change.name}, chosenAgents(change.targets), strings.Join(seen, ","))
	} else {
		res, err = library.UpdatePluginSeen(change.name, strings.Join(seen, ","))
	}
	var unseen *library.UnseenError
	var warned *library.WarnedError
	switch {
	case errors.As(err, &unseen) && len(unseen.Held) > 0:
		return "", unseen.Held, nil
	case errors.As(err, &warned):
		return "", []library.HeldUpdate{warned.HeldUpdate}, nil
	case err != nil:
		return "", nil, errors.New("未完成，请检查插件包来源、组件和本地文件")
	case res != nil && len(res.Skipped) > 0:
		return fmt.Sprintf("插件包已保存，跳过 %d 项，%d 个同步问题", len(res.Skipped), len(res.Problems)), nil, nil
	case res != nil && len(res.Current) > 0:
		message = "插件包已是最新 · "
	}
	msg, err := changeResult(message+change.name, libraryResult(res, nil))
	return msg, nil, err
}
