package preferences

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Editor) installPlugin() {
	d.promptPluginInstall(nil, "", nil)
}

func (d *Editor) confirmPluginInstall(item marketItem) {
	if reason := item.blocked(); reason != "" {
		d.Tell(reason)
		return
	}
	d.promptPluginInstall(&item, item.spec, nil)
}

// A market result or plugin.open names a specific package. Only a
// manually entered source can be an alias, a folder or a version range.
func (p marketItem) installSource() (string, error) {
	if reason := p.blocked(); reason != "" {
		return "", errors.New(reason)
	}
	info, err := readPluginInfo(p.spec, false)
	if err != nil {
		return "", err
	}
	if info.installed != nil {
		return "", errors.New("此插件已安装，请在插件管理中查看")
	}
	if plugin.NPMName(p.spec) {
		return "npm:" + p.spec, nil
	}
	return p.spec, nil
}

type pluginReplacement struct {
	name, source string
	previous     extension
}

// KeepHere resolves community aliases and repository package names before
// modifying the installed copy. Bind the retry to that package and version.
func replacementFor(source string, here *plugin.HereError) (*pluginReplacement, error) {
	list, err := plugin.LoadNow()
	if err != nil {
		return nil, err
	}
	source = plugin.WithoutUser(source)
	if !plugin.IsPath(source) && !plugin.IsGit(source) {
		typed := strings.TrimSpace(strings.TrimPrefix(source, "npm:"))
		source = "npm:" + here.Name
		if at := strings.LastIndex(typed, "@"); at > 0 {
			source += typed[at:]
		}
	}
	for _, e := range list.Plugins {
		if e.Spec == here.Spec && plugin.Name(e.Spec) == here.Name {
			return &pluginReplacement{
				name: here.Name, source: source,
				previous: extension{id: e.Spec, enabled: !e.Off},
			}, nil
		}
	}
	return nil, core.ErrChanged
}

func (r *pluginReplacement) sameSource() bool {
	if plugin.IsGit(r.source) {
		// Name recognizes equivalent repository URLs and other refs.
		return plugin.IsGit(r.previous.id) && plugin.Name(r.source) == r.name
	}
	return !plugin.IsGit(r.previous.id)
}

func (r *pluginReplacement) body(c *ui.Context) {
	old := plugin.WithoutUser(r.previous.id)
	if !plugin.IsGit(old) && !plugin.IsPath(old) {
		old = "npm:" + old
	}
	widgets.RawParagraph(c, i18n.F("两个来源提供同名插件「%s」，只能保留一个。", r.name))
	widgets.RawParagraph(c, i18n.F("当前来源：%s", old))
	widgets.RawParagraph(c, i18n.F("新来源：%s", r.source))
	if r.previous.enabled {
		widgets.Paragraph(c, "新插件将继承原插件的选项和登录记录，并保持「已启用」状态。")
	} else {
		widgets.Paragraph(c, "新插件将继承原插件的选项和登录记录，并保持「已停用」状态。")
	}
}

func (r *pluginReplacement) check() error {
	if _, err := r.previous.entry(); err != nil {
		return err
	}
	if plugin.Name(r.previous.id) != r.name {
		return core.ErrChanged
	}
	// Another install may have identified this repository while the
	// confirmation was open. Never authorize replacing a different package.
	if plugin.IsGit(r.source) {
		if name := plugin.Name(r.source); name != r.source && name != r.name {
			return core.ErrChanged
		}
	}
	return nil
}

func pluginHandoverNotice(ctx context.Context, success string) string {
	for _, err := range provider.HandOver(ctx, false) {
		if err != nil {
			return success + "，部分供应商交接失败"
		}
	}
	return success
}

type pluginInstallForm struct {
	item     *marketItem
	spec     string
	report   *skillscan.Report
	approved *pluginReplacement
	add      func(context.Context, string) (plugin.Entry, error)
}

func (d *Editor) promptPluginInstall(item *marketItem, spec string, report *skillscan.Report) {
	form := pluginInstallForm{item: item, spec: spec, report: report, add: provider.AddPlugin}
	form.show(d)
}

func (f *pluginInstallForm) body(c *ui.Context) {
	switch {
	case f.approved != nil:
		f.approved.body(c)
	case f.report != nil:
		pluginIdentity(c, "", "alert", plugin.WithoutUser(f.spec), "")
		widgets.Paragraph(c, "安全检查发现 "+widgets.Number(f.report.Warns())+" 项警告。请核实来源和以下文件后再继续。")
		for _, finding := range f.report.Findings {
			if finding.Level == skillscan.Warn {
				pluginFact(c, widgets.Fallback(pluginFindingNames[finding.Kind], "其他发现"), pluginFindingLocation(finding))
			}
		}
		if f.report.More > 0 {
			widgets.Paragraph(c, fmt.Sprintf("另有 %d 项发现未列出。", f.report.More))
		}
	case f.item == nil:
		widgets.Input(c, "插件来源", "包名、仓库地址或本机目录", &f.spec).Label(i18n.T("输入插件来源"))
		widgets.FormSection(c, "支持的来源", "可填写 npm 包名和版本、GitHub 仓库地址，或包含 package.json 的本机目录。")
		widgets.Paragraph(c, "仅安装可信来源的插件。包含本机代码的插件可在页面沙箱外访问本机文件。")
	default:
		pluginIdentity(c, f.item.icon, marketIcons[f.item.kind], f.item.title, f.spec)
		f.item.facts(c)
		widgets.Paragraph(c, "将从以上来源安装最新版本。包含本机代码的插件可在页面沙箱外运行。")
	}
}

// Only a manual install can switch sources. Market and plugin.open always
// keep the current package, even when its name is discovered after fetching.
func (f *pluginInstallForm) install(ctx context.Context) (plugin.Entry, *pluginReplacement, error) {
	if f.approved != nil {
		if err := f.approved.check(); err != nil {
			return plugin.Entry{}, nil, err
		}
		entry, err := f.add(ctx, f.approved.source)
		return entry, f.approved, err
	}
	source := strings.TrimSpace(f.spec)
	if source == "" {
		return plugin.Entry{}, nil, errors.New("请填写插件来源")
	}
	if f.item != nil {
		var err error
		source, err = f.item.installSource()
		if err != nil {
			return plugin.Entry{}, nil, err
		}
	}
	entry, err := f.add(plugin.KeepHere(ctx), source)
	var here *plugin.HereError
	if f.item != nil || !errors.As(err, &here) {
		return entry, nil, err
	}
	change, err := replacementFor(source, here)
	if err != nil || !change.sameSource() {
		return plugin.Entry{}, change, err
	}
	entry, err = f.add(ctx, change.source)
	return entry, change, err
}

func (f *pluginInstallForm) show(d *Editor) {
	s := &core.Sheet{Title: "安装插件", Submit: "安装", Body: f.body}
	switch {
	case f.approved != nil:
		s.Title, s.Submit = "替换插件来源", "替换"
	case f.report != nil:
		s.Title, s.Submit = "插件检查", "仍然安装"
	case f.item == nil:
		s.Validate = func() string {
			if strings.TrimSpace(f.spec) == "" {
				return "请填写插件来源"
			}
			return ""
		}
	}
	s.Progress = func(c *ui.Context) {
		widgets.Pending(c, "正在检查并安装插件…")
	}
	var held *skillscan.Report
	var change *pluginReplacement
	var notice string
	var installed *pluginInfo
	s.Apply = func(ctx context.Context) (string, error) {
		held = nil
		entry, replacement, err := f.install(library.HoldPackage(ctx, f.report.Warns(), &held))
		change = replacement
		var stopped *plugin.CheckHeld
		if errors.As(err, &stopped) && held != nil {
			// The original add has removed the held package. A separate
			// confirmation repeats it with this exact source and count.
			return stopped.Spec, nil
		}
		if entry.Spec == "" {
			return "", err
		}
		if err != nil {
			// AddPlugin already committed the install before restoring model picks.
			notice = "插件已安装，恢复供应商模型选择失败，请检查供应商配置"
		} else {
			notice = pluginHandoverNotice(ctx, "插件已安装")
		}
		if f.item != nil && f.item.market != nil {
			// A failure to read details must never retry a committed install.
			installed, _ = readMarketInfo(entry.Spec, true)
		}
		return entry.Spec, nil
	}
	s.Success = func(result string) {
		// Only a committed install should invalidate the desktop's other pages.
		s.Transient = held != nil || result == ""
		if held != nil {
			if f.item == nil && !plugin.IsPath(result) && !plugin.IsGit(result) {
				result = "npm:" + result
			}
			next := pluginInstallForm{item: f.item, spec: result, report: held, add: f.add}
			next.show(d)
			return
		}
		if result == "" && change != nil {
			next := pluginInstallForm{approved: change, add: f.add}
			next.show(d)
			return
		}
		if change != nil && change.previous.id != result {
			d.pluginChanged(change.previous.id)
		}
		d.pluginChanged(result)
		if f.item != nil && f.item.market != nil {
			f.item.market.afterInstall(*f.item, installed, notice)
			return
		}
		d.pluginScope, d.pluginFilter = "已安装", ""
		if notice == "插件已安装" {
			d.SavedNotice(notice)
		} else {
			d.Tell(notice)
		}
	}
	if f.item != nil && f.item.market != nil {
		f.item.market.returnOnCancel(s)
	}
	d.Host.PromptSheet(s)
}
