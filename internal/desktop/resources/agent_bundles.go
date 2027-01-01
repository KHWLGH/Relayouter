package resources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Keep only display metadata in the catalog. Never cache the
// original source URL, marketplace entry or command contents in this view.
type bundleDetails struct {
	kind, description, components, pin string
	pending, canUpdate                 bool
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
	return bundleDetails{
		kind: installedBundleKind(p), description: bundleText(p.Description), components: bundleText(strings.Join(parts, "\n")),
		pending: p.Pending, canUpdate: p.Source != "", pin: bundlePin(p.Source),
	}
}

func bundleAction(action, kind, name string) string {
	if i18n.Lang() == "zh" {
		return action + kind + " " + name
	}
	return i18n.T(action) + " " + i18n.T(kind) + " " + name
}

func (d *Library) bundleRow(row *ui.Context, lib *ResourceLibrary, kind string, r Resource) {
	busy := d.Saving || d.Shelf.Busy || d.Shelf.Issue != ""
	r.bundleKind = kind
	info := lib.bundles[r.Name]
	status := widgets.EnabledText(!r.disabled)
	if info.pending {
		status = "等待下载"
	}
	note := i18n.T(status)
	if len(r.Agents) > 0 {
		note += "  " + i18n.T(fmt.Sprintf("%d 个 Agent", len(r.Agents)))
	}
	if len(r.projects) > 0 {
		note += "  " + i18n.T(fmt.Sprintf("%d 个项目", len(r.projects)))
	}
	if len(r.Agents)+len(r.projects) == 0 {
		note += i18n.T("（未分配）")
	}
	if r.Note != "" {
		note = bundleText(r.Note) + "  " + note
	}
	widgets.Row(row, 64).PaddingRight(5).Gap(8).Children(func() {
		if d.selection != nil {
			d.selectionRow(row, kind, r)
			return
		}
		widgets.Flex(widgets.Action(row, bundleAction("查看", kind, r.Name), func() { d.bundleDetails(lib, r) })).Height(54).PaddingX(10).Gap(7).Justify(ui.Start).Children(func() {
			if kind == claudeKind {
				widgets.Brand(row, "claude", "", 19)
			} else {
				widgets.Icon(row, kind, 18, widgets.Body)
			}
			widgets.Flex(ui.Column(row)).Gap(5).Children(func() {
				widgets.RawTip(row, widgets.RawLabel(row, r.Name, 15, widgets.Ink).FontWeight(600), r.Name)
				widgets.RawTip(row, widgets.RawLabel(row, note, 13, widgets.Body), note)
			})
		})
		assign := func() { d.manageResource(lib, "插件", r) }
		label := bundleAction("分配", kind, r.Name)
		if d.DetailWidth() < 412 {
			widgets.Quick(row, "路由组", label, assign).Disabled(busy)
		} else {
			widgets.Button(row, "分配", false, assign).Label(i18n.T(label)).Disabled(busy)
		}
		verb := widgets.SwitchText(!r.disabled)
		widgets.Button(row, verb, false, func() { d.confirmEnabled(lib, "插件", r) }).Label(bundleAction(verb, kind, r.Name)).Disabled(busy)
		widgets.Quick(row, "trash", "移入回收站 "+r.Name, func() { d.confirmRemove(lib, "插件", r) }).Disabled(busy)
	})
	widgets.Rule(row)
}

func (d *Library) bundleDetails(lib *ResourceLibrary, r Resource) {
	info := lib.bundles[r.Name]
	d.Host.PromptSheet(&core.Sheet{Title: r.Name, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "资源类型", r.kindLabel("插件"))
		if r.Note != "" {
			widgets.KeyValue(c, "已安装版本", bundleText(r.Note))
		}
		if info.description != "" {
			widgets.Paragraph(c, info.description)
		}
		widgets.LinkRow(c, "管理分配", "Agent 与项目", func() { d.manageResource(lib, "插件", r) })
		if !info.pending {
			widgets.LinkRow(c, "内容检查", "查看已安装文件的检查结果", func() { d.scanBundle(lib, r) })
		}
		if info.canUpdate {
			widgets.LinkRow(c, "从来源更新", "保留当前分配和启停状态", func() { d.reviewBundle(lib, bundleChange{name: r.Name}) })
		}
		if info.pin != "" {
			widgets.LinkRow(c, "升级版本标签", "当前 "+info.pin, func() { d.bundleTags(lib, r.Name) })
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
	var change bundleChange
	var options []bundleOption
	d.Host.PromptSheet(&core.Sheet{Title: "安装 " + kind, Submit: "读取插件包", Body: func(c *ui.Context) {
		widgets.Input(c, kind+"来源（安装到资源库）", "本机目录、清单文件或 Git 仓库", &input).Label(i18n.T("输入插件包来源"))
	}, Apply: func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		source := strings.TrimSpace(input)
		if source == "" {
			return "", errors.New("请填写插件包来源")
		}
		if bundleSourceCredentials(source) {
			return "", errors.New("请使用不含凭据的仓库地址，凭据交给 Git 管理")
		}
		p, err := library.ProbePlugins(source)
		if err != nil {
			return "", errors.New("读取失败，请检查来源和插件清单，或确认网络连接")
		}
		if len(p.Candidates) == 0 {
			return "", errors.New("此来源未找到 Agent 插件包")
		}
		if len(p.Candidates) == 1 {
			change, err = bundleInstall(lib, kind, p, []string{p.Candidates[0].Name})
			if err != nil {
				return "", err
			}
		} else {
			options = bundleOptions(lib, kind, p)
		}
		probe = p
		return "", bundleCurrent(ctx, lib)
	}, Next: func() *core.Sheet {
		if len(probe.Candidates) == 1 {
			return d.bundleReview(lib, change)
		}
		return d.bundlePicker(lib, "选择"+kind, kind, options, func() (*library.PluginProbe, error) {
			return probe, nil
		})
	}})
}

// Magpie retains the original input as the update source, even when Git
// fetches a cleaned URL. Keep credentials out of the saved catalog.
func bundleSourceCredentials(source string) bool {
	if filepath.IsAbs(source) || strings.HasPrefix(source, "~") {
		return false
	}
	u, err := url.Parse(source)
	if err != nil {
		return strings.Contains(source, "://")
	}
	if u.User != nil {
		_, password := u.User.Password()
		if password || !strings.Contains(u.Scheme, "ssh") {
			return true
		}
	}
	for key := range u.Query() {
		if redact.SecretName(key) {
			return true
		}
	}
	return redact.Scrub(source) != source
}

func bundleCurrent(ctx context.Context, lib *ResourceLibrary) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if lib == nil {
		return core.ErrChanged
	}
	if _, err := lib.current(); err != nil {
		if errors.Is(err, core.ErrChanged) {
			return err
		}
		return errors.New("无法读取资源库，请刷新后重试")
	}
	return nil
}

type bundleCandidate struct {
	library.PluginCandidate
	kind string
}

type bundleChange struct {
	name, tag    string // Updates use only the saved source, optionally at a newer tag.
	kind, source string
	items        []bundleCandidate
	targets      []assignment
	held         []library.HeldUpdate
}

func bundleCandidateKind(p *library.PluginProbe, item library.PluginCandidate) string {
	source := p.Source
	if p.Marketplace != "" || len(p.Candidates) > 1 {
		source = ""
	}
	return candidateFormat(source, item)
}

// Magpie v0.1.7906 counts commands while probing, but installPlugin
// requires at least one other component when it saves the plugin.
func bundleCommandsOnly(item library.PluginCandidate) bool {
	return item.Commands > 0 && item.Skills+item.MCP+item.Hooks+item.Subagents+item.Extensions == 0
}

var errBundleCommands = errors.New("插件包仅含斜杠命令，当前版本无法托管")

// A marketplace can defer fetching an external plugin until the write.
// Magpie v0.1.7906 indexes skipped[-1] in installPlugin for commands alone.
// Contain only that bounds error at the library boundary.
func bundleWrite(write func() (*library.Result, error)) (result *library.Result, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			bounds, ok := failure.(runtime.Error)
			if !ok || !strings.HasSuffix(bounds.Error(), "index out of range [-1]") {
				panic(failure)
			}
			err = fmt.Errorf("%w，请刷新并检查已安装文件", errBundleCommands)
		}
	}()
	return write()
}

func bundleInstall(lib *ResourceLibrary, kind string, p *library.PluginProbe, names []string) (bundleChange, error) {
	if len(names) == 0 || p == nil || p.Source == "" || !isBundleKind(kind) {
		return bundleChange{}, errors.New("请先选择要安装的插件包")
	}
	byName := make(map[string]library.PluginCandidate, len(p.Candidates))
	for _, item := range p.Candidates {
		key := strings.ToLower(item.Name)
		if _, duplicate := byName[key]; duplicate {
			// Magpie picks by name. Ambiguous names may also share a Windows directory.
			byName[key] = library.PluginCandidate{}
			continue
		}
		byName[key] = item
	}
	change := bundleChange{kind: kind, source: p.Source}
	existing := make(map[string]string, len(lib.bundles))
	for name := range lib.bundles {
		existing[strings.ToLower(name)] = name
	}
	replace := false
	for _, name := range names {
		key := strings.ToLower(name)
		item := byName[key]
		delete(byName, key)
		if !simpleName(name) || item.Name != name || existing[key] != "" && existing[key] != name {
			return bundleChange{}, errors.New("插件包名称重复或已变更，请重新读取来源")
		}
		if bundleCommandsOnly(item) {
			return bundleChange{}, fmt.Errorf("%s  %w", name, errBundleCommands)
		}
		format := bundleCandidateKind(p, item)
		known := format != otherBundleKind
		if known && format != kind && (len(p.Candidates) > 1 || format == claudeKind || format == piKind) {
			return bundleChange{}, fmt.Errorf("识别为%s，请从「%s」安装", format, format)
		}
		old, have := lib.bundles[name]
		if have != item.Have {
			return bundleChange{}, core.ErrChanged
		}
		if have && old.kind != otherBundleKind && (old.kind != kind || known && old.kind != format) {
			return bundleChange{}, fmt.Errorf("已有同名%s，无法从这里替换", old.kind)
		}
		replace = replace || have
		change.items = append(change.items, bundleCandidate{item, format})
	}
	// InstallPluginsSeen applies non-empty agents to replacements too.
	if !replace {
		change.targets = assignments(lib.Agents, nil)
	}
	return change, nil
}

func (change bundleChange) names() []string {
	if len(change.items) == 0 {
		return []string{change.name}
	}
	names := make([]string, len(change.items))
	for i, item := range change.items {
		names[i] = item.Name
	}
	return names
}

func (item bundleCandidate) preview(c *ui.Context) {
	if item.kind == otherBundleKind {
		widgets.Paragraph(c, "来源未提供完整格式信息，安装后将按实际清单归类。")
	} else {
		widgets.KeyValue(c, "资源类型", item.kind)
	}
	if item.Version != "" {
		widgets.KeyValue(c, "版本", bundleText(item.Version))
	}
	if item.Description != "" {
		widgets.Paragraph(c, bundleText(item.Description))
	}
	if item.Remote {
		widgets.Paragraph(c, "安装时将从市场指定的外部仓库下载组件。")
	} else {
		widgets.Paragraph(c, fmt.Sprintf("技能 %d  MCP 服务 %d  Hooks %d  子 Agent %d  命令 %d  Pi 扩展 %d", item.Skills, item.MCP, item.Hooks, item.Subagents, item.Commands, item.Extensions))
	}
	for _, part := range item.ClaudeOnly {
		widgets.Paragraph(c, bundleText("仅 Claude Code  "+part.Kind+"  "+part.Name))
	}
	if len(item.Left) > 0 {
		widgets.Paragraph(c, fmt.Sprintf("将跳过 %d 个无法接入的组件", len(item.Left)))
	}
	if item.Have {
		widgets.Paragraph(c, "将替换同名插件包及其组件，保留启停状态和分配。")
	}
	bundleFindings(c, item.Scan)
}

func (d *Library) reviewBundle(lib *ResourceLibrary, change bundleChange) {
	d.Host.PromptSheet(d.bundleReview(lib, change))
}

func (d *Library) bundleReview(lib *ResourceLibrary, change bundleChange) *core.Sheet {
	info := lib.bundles[change.name]
	title := change.name
	verb := "更新 " + info.kind
	if change.tag != "" {
		verb = "升级版本"
	}
	replace := 0
	warnings := len(change.held) > 0
	for _, item := range change.items {
		if item.Have {
			replace++
		}
		warnings = warnings || item.Scan.Warns() > 0
	}
	switch {
	case len(change.items) == 1:
		title = change.items[0].Name
		kind := change.items[0].kind
		if kind == otherBundleKind {
			kind = change.kind
		}
		verb = "安装 " + kind
		if replace > 0 {
			verb = "替换 " + kind
		}
	case len(change.items) > 1:
		title = fmt.Sprintf("安装 %d 个插件包", len(change.items))
		verb = "批量安装"
		if replace > 0 {
			verb = "安装并替换"
		}
	}
	if warnings {
		verb = "确认警告并" + verb
	}
	var review []library.HeldUpdate
	var installedKind string
	return &core.Sheet{Back: true, Title: title, Submit: verb, Body: func(c *ui.Context) {
		if len(change.items) == 0 {
			widgets.KeyValue(c, "资源类型", info.kind)
			if change.tag != "" {
				widgets.KeyValue(c, "版本标签", info.pin+" → "+change.tag)
				widgets.Paragraph(c, "升级后将跟随新标签更新。")
			}
			widgets.Paragraph(c, "将从已保存的来源更新插件包及其组件，保留启停状态和分配。")
		} else {
			if len(change.items) > 1 {
				widgets.Paragraph(c, fmt.Sprintf("新装 %d 项，替换 %d 项", len(change.items)-replace, replace))
			}
			switch {
			case replace == 0:
				pickAgents(c, change.targets)
			case replace < len(change.items):
				widgets.Paragraph(c, "同批替换会保留原分配，新插件包安装后请单独分配。")
			}
			for _, item := range change.items {
				if len(change.items) > 1 {
					widgets.SectionLabel(c, item.Name)
				}
				item.preview(c)
			}
		}
		for _, h := range change.held {
			widgets.SectionLabel(c, "新增警告  "+h.Name)
			bundleFindings(c, h.Report)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		if err := change.validate(ctx, lib); err != nil {
			return "", err
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		message, next, err := change.apply()
		review = next
		if err == nil && len(next) == 0 {
			installedKind = change.installedKind()
		}
		return message, err
	}, Success: func(msg string) {
		if len(review) > 0 {
			change.held = review
			d.reviewBundle(lib, change)
			return
		}
		if len(change.items) > 0 {
			d.SetAgentFilter("")
		}
		if installedKind != "" && (len(change.items) > 0 || installedKind != info.kind) {
			d.OpenResourceKind(installedKind)
			msg += "  " + installedKind
		}
		d.Tell(msg)
	}}
}

func (change bundleChange) installedKind() string {
	saved, err := storedLibrary()
	if err != nil {
		return ""
	}
	names := change.names()
	var kind string
	for _, p := range saved.Plugins {
		if slices.Contains(names, p.Name) {
			found := installedBundleKind(p)
			if kind != "" && found != kind {
				return ""
			}
			kind = found
		}
	}
	return kind
}

func (change bundleChange) validate(ctx context.Context, lib *ResourceLibrary) error {
	if len(change.items) == 0 {
		info := lib.bundles[change.name]
		if !simpleName(change.name) || !info.canUpdate || change.tag != "" && info.pin == "" {
			return core.ErrChanged
		}
		if change.tag == "" {
			return checkBundleComponents(ctx, change.names())
		}
		return nil
	}
	// Local probes aren't cached by Magpie. A changed manifest or a new
	// warning needs a fresh preview instead of the old confirmation.
	if filepath.IsAbs(change.source) || strings.HasPrefix(change.source, "~") {
		p, err := library.ProbePlugins(change.source)
		if err != nil {
			return errors.New("无法重新读取插件包，请检查来源")
		}
		fresh, err := bundleInstall(lib, change.kind, p, change.names())
		if err != nil || !reflect.DeepEqual(fresh.items, change.items) {
			return errors.New("插件包内容已变更，请重新读取并确认")
		}
	}
	return nil
}

func (change bundleChange) apply() (string, []library.HeldUpdate, error) {
	names := change.names()
	var seen []string
	for _, h := range change.held {
		if !slices.Contains(names, h.Name) || h.Seen == "" || strings.Contains(h.Seen, ",") || h.Report.Warns() == 0 || h.Report.Off {
			return "", nil, errors.New("警告报告不完整，请重新检查来源")
		}
		seen = append(seen, h.Seen)
	}
	message := "已更新插件包 " + change.name
	confirmed := strings.Join(seen, ",")
	res, err := bundleWrite(func() (*library.Result, error) {
		switch {
		case len(change.items) > 0:
			message = "已安装插件包 " + names[0]
			if len(names) > 1 {
				message = fmt.Sprintf("已安装 %d 个插件包", len(names))
			}
			return library.InstallPluginsSeen(change.source, names, chosenAgents(change.targets), confirmed)
		case change.tag != "":
			message = change.name + " 已升级至 " + change.tag
			return library.UpgradePluginSeen(change.name, change.tag, confirmed)
		default:
			return library.UpdatePluginSeen(change.name, confirmed)
		}
	})
	var unseen *library.UnseenError
	var warned *library.WarnedError
	switch {
	case errors.As(err, &unseen) && len(unseen.Held) > 0:
		// Subsequent downloads may add warnings for another selection.
		return "", append(slices.Clone(change.held), unseen.Held...), nil
	case errors.As(err, &warned):
		return "", []library.HeldUpdate{warned.HeldUpdate}, nil
	case errors.Is(err, errBundleCommands):
		return "", nil, err
	case err != nil:
		return "", nil, errors.New("未完成，请检查插件包来源、组件和本地文件")
	case res != nil && (len(res.Skipped) > 0 || len(res.Problems) > 0):
		message += fmt.Sprintf("，跳过 %d 项，遇到 %d 个同步问题", len(res.Skipped), len(res.Problems))
	case change.tag == "" && res != nil && len(res.Current) == len(names):
		message = "插件包已是最新"
	}
	return message, nil, nil
}
