package preferences

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (m *pluginMarket) checkUpdates(refresh bool) {
	d := m.editor
	core.LoadData(d.Runtime, &m.checks, refresh, func(readCtx context.Context) (*plugin.VersionChecks, error) {
		before, err := plugin.LoadNow()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(readCtx, time.Minute)
		defer cancel()
		checks := plugin.CheckNow(ctx)
		// Magpie's advisory check can disable an installed plugin.
		for i, check := range checks.Plugins {
			if i >= len(before.Plugins) || before.Plugins[i].Spec != check.Spec || before.Plugins[i].Off != check.Off {
				d.refreshPluginState()
				d.Win.Update(func() {
					if readCtx.Err() == nil {
						core.LoadData(d.Runtime, &m.installed, true, marketInstalled)
					}
				})
				break
			}
		}
		return &checks, ctx.Err()
	})
}

func pluginVersionStatus(check plugin.VersionCheck) string {
	version := widgets.Fallback(check.Commit, widgets.Fallback(check.Version, "未知版本"))
	switch check.Status {
	case "update":
		if check.Pin != "" {
			return version + " → 固定提交 " + check.Pin
		}
		return version + " → " + widgets.Fallback(check.Latest, check.Head)
	case "current":
		return "已是最新版本 " + version
	case "pinned":
		return "已固定提交 " + version
	case "folder":
		return "本机目录"
	case "git":
		return "无法比较仓库提交"
	default:
		if limit := check.Limited; limit != nil {
			if until, err := time.Parse(time.RFC3339, limit.Until); err == nil {
				return "GitHub 请求受限，" + until.Local().Format("01-02 15:04") + " 后重试"
			}
			return "GitHub 请求受限，请稍后重试"
		}
		switch check.Why {
		case "offline":
			return "暂时无法连接到插件来源"
		case "limited":
			return "来源限制了请求频率，请稍后重试"
		case "missing":
			return "未在来源中找到此插件"
		}
		return "检查失败，" + widgets.Fallback(core.ErrorText(errors.New(check.Error)), "请稍后重试")
	}
}

func (m *pluginMarket) showUpdateReport(c *ui.Context) {
	report := m.updateReport
	if len(report) == 0 {
		return
	}
	widgets.Row(c, 34).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, report[0], 14, widgets.Ink)).FontWeight(650), report[0])
		widgets.Quick(c, "close", "收起更新结果", func() { m.updateReport = nil })
	})
	for _, line := range report[1:] {
		widgets.Paragraph(c, line)
	}
}

func (m *pluginMarket) updatesBody(c *ui.Context) {
	checks := m.checks.Data
	widgets.Rule(c)
	if m.checks.Busy || m.checks.Issue != "" || checks == nil || len(checks.Plugins) == 0 {
		widgets.ScrollPage(c, "检查插件更新", func() {
			switch {
			case m.checks.Busy:
				widgets.Empty(c, "正在检查已安装的插件…")
			case m.checks.Issue != "":
				widgets.LinkRow(c, "重新检查", m.checks.Issue, func() { m.checkUpdates(true) })
			default:
				widgets.Empty(c, "尚未安装插件")
			}
			m.showUpdateReport(c)
		})
		return
	}
	var available []plugin.VersionCheck
	for _, check := range checks.Plugins {
		if check.Status == "update" {
			available = append(available, check)
		}
	}
	widgets.Row(c, 42).Gap(8).Children(func() {
		widgets.Flex(widgets.Label(c, widgets.Number(len(available))+" 个插件可更新", 14, widgets.Ink))
		widgets.Label(c, checks.At.Local().Format("15:04")+" 检查", 12, widgets.Body)
		if len(available) > 1 {
			widgets.Button(c, "批量更新…", false, func() {
				m.chooseUpgrades(available, upgradePlugin)
			}).Disabled(m.editor.Saving).Shrink(0)
		}
	})
	marketScroll(c, "插件版本", &m.updates, func() {
		m.showUpdateReport(c)
		for _, updates := range []bool{true, false} {
			for _, check := range checks.Plugins {
				if (check.Status == "update") != updates {
					continue
				}
				name := plugin.WithoutUser(check.Package)
				if plugin.IsPath(check.Spec) {
					name = check.Spec
				}
				widgets.Row(c.Key(check.Spec), 60).PaddingX(6).Gap(11).Children(func() {
					icon := "插件"
					if updates {
						icon = "refresh"
					} else if plugin.IsPath(check.Spec) {
						icon = "folder"
					}
					pluginMark(c, m.local(check.Package).icon, icon)
					widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
						widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FillWidth().FontWeight(650), name)
						status := pluginVersionStatus(check)
						widgets.Tip(c, widgets.Label(c, status, 12, widgets.Body).FillWidth(), status)
					})
					if updates {
						widgets.Button(c, "更新…", false, func() {
							m.confirmPluginUpgrade(check)
						}).Label(i18n.T("更新插件 ") + name).Disabled(m.editor.Saving)
					}
				})
				widgets.Rule(c)
			}
		}
	})
}

// Validate the installed side of the comparison again on confirmation.
// Upgrade uses Magpie's latest release or the repository's current head.
func upgradePlugin(ctx context.Context, check plugin.VersionCheck) error {
	if check.Status != "update" || check.Spec == "" || plugin.IsPath(check.Spec) {
		return core.ErrChanged
	}
	p := extension{id: check.Spec, enabled: !check.Off}
	if _, err := p.entry(); err != nil {
		return err
	}
	if plugin.Name(p.id) != check.Package || plugin.Installed(p.id) != check.Version {
		return core.ErrChanged
	}
	if plugin.IsGit(p.id) {
		if !plugin.SameCommit(plugin.GitCommit(p.id), check.Commit) {
			return core.ErrChanged
		}
		return plugin.Upgrade(ctx, p.id)
	}
	return plugin.Upgrade(ctx, check.Package)
}

func (m *pluginMarket) confirmPluginUpgrade(check plugin.VersionCheck) {
	d := m.editor
	s := &core.Sheet{Title: "更新插件", Submit: "更新"}
	var notice string
	var notes core.Dataset[plugin.Change]
	s.Body = func(c *ui.Context) {
		pluginIdentity(c, m.local(check.Package).icon, "refresh", plugin.WithoutUser(check.Package), plugin.WithoutUser(check.Spec))
		pluginFact(c, "版本变化", pluginVersionStatus(check))
		pluginFact(c, "当前状态", widgets.EnabledText(!check.Off))
		if plugin.Pinned(check.Spec) {
			widgets.Paragraph(c, "本次更新将解除当前版本固定。")
		}
		if check.Pin != "" {
			widgets.Paragraph(c, "将恢复到指定的提交，保留插件选项和启用状态。")
		} else {
			widgets.Paragraph(c, "将从原来源获取最新版本，保留插件选项和启用状态。")
		}
		if plugin.Official(check.Package) && !plugin.IsGit(check.Spec) && check.Latest != "" {
			pluginUpgradeNotes(c, d, check, &notes)
		}
	}
	s.Progress = func(c *ui.Context) {
		widgets.Pending(c, "正在获取并更新插件…")
		widgets.Paragraph(c, plugin.WithoutUser(check.Package))
	}
	s.Apply = func(ctx context.Context) (string, error) {
		err := upgradePlugin(ctx, check)
		if err != nil {
			d.refreshPluginState()
		} else {
			notice = pluginHandoverNotice(ctx, "插件已更新")
		}
		return check.Spec, err
	}
	s.Success = func(spec string) {
		d.pluginChanged(spec)
		m.returnToUpdates([]string{notice})
	}
	m.returnOnCancel(s)
	dismiss := s.Dismiss
	s.Dismiss = func() {
		core.DiscardData(&notes)
		if dismiss != nil {
			dismiss()
		}
	}
	d.Host.PromptSheet(s)
}

// The community changelog may lag the registry. Never present a different
// version's notes as the release being reviewed.
func pluginUpgradeNotes(c *ui.Context, d *Editor, check plugin.VersionCheck, data *core.Dataset[plugin.Change]) {
	read := func() {
		core.LoadData(d.Runtime, data, true, func(ctx context.Context) (*plugin.Change, error) {
			for _, note := range plugin.Changes(ctx, []string{check.Package})[check.Package] {
				if note.Version == check.Latest && note.Text != "" {
					return &note, nil
				}
			}
			return nil, errors.New("暂时没有此版本的更新说明，或当前无法读取")
		})
	}
	switch {
	case data.Busy:
		widgets.Pending(c, "正在读取更新说明…")
	case data.Issue != "":
		widgets.LinkRow(c, "重试", data.Issue, read)
	case data.Data == nil:
		widgets.LinkRow(c, "查看更新说明", "Magpie 社区", read)
	default:
		widgets.FormSection(c, "更新说明  "+data.Data.Version, data.Data.Date)
		widgets.Paragraph(c, data.Data.Text)
	}
}

func (m *pluginMarket) returnToUpdates(report []string) {
	m.updateReport = report
	m.updates = ui.ScrollState{}
	m.editor.Host.PromptSheet(m.sheet())
	m.load(true)
}

// Magpie's global Update also reinstalls packages that were not selected.
// Run the same checked Upgrade as the single-item action for each selection.
func (m *pluginMarket) chooseUpgrades(checks []plugin.VersionCheck, upgrade func(context.Context, plugin.VersionCheck) error) {
	d := m.editor
	selected := make([]bool, len(checks))
	for i, check := range checks {
		selected[i] = !check.Off && !plugin.Pinned(check.Spec) && check.Pin == ""
	}
	s := &core.Sheet{Title: "批量更新插件", Submit: "更新所选"}
	count := func() int {
		n := 0
		for _, on := range selected {
			if on {
				n++
			}
		}
		return n
	}
	s.Validate = func() string {
		if count() == 0 {
			return "请选择要更新的插件"
		}
		return ""
	}
	s.Body = func(c *ui.Context) {
		widgets.DetailHeader(c, "refresh", "选择要更新的插件", "保留插件选项和启用状态", fmt.Sprintf("已选 %d / %d", count(), len(checks)))
		widgets.Paragraph(c, "从原来源逐个更新。已停用或固定版本的插件默认不选。")
		for i, check := range checks {
			name := plugin.WithoutUser(check.Package)
			key := c.Key(check.Spec)
			widgets.Row(key, 38).Gap(8).Children(func() {
				ui.Checkbox(key, &selected[i], "").Label(i18n.T("选择更新 ") + name).Shrink(0)
				widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Ink)).FontWeight(650), name)
				if check.Off {
					widgets.Label(c, "已停用", 12, widgets.Body)
				}
			})
			status := pluginVersionStatus(check)
			if plugin.Pinned(check.Spec) {
				status += "，更新将解除版本固定"
			}
			ui.Text(key, i18n.T(status)).FillWidth().PaddingLeft(26).MarginBottom(10).FontSize(13).TextColor(widgets.Body)
			widgets.Rule(c)
		}
	}
	var changed, issues []string
	var done atomic.Int32
	s.Progress = func(c *ui.Context) {
		total := count()
		n := int(done.Load())
		widgets.KeyValue(c, "正在更新插件", fmt.Sprintf("%d / %d", n, total))
		widgets.Meter(c, float64(n)/float64(max(total, 1)), 5)
		for j, on := range selected {
			if on && n == 0 {
				widgets.Paragraph(c, plugin.WithoutUser(checks[j].Package))
				break
			}
			if on {
				n--
			}
		}
		c.After(150 * time.Millisecond)
	}
	s.Apply = func(ctx context.Context) (string, error) {
		changed, issues = nil, nil
		done.Store(0)
		for i, check := range checks {
			if !selected[i] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if err := upgrade(ctx, check); err != nil {
				issues = append(issues, plugin.WithoutUser(check.Package)+" 更新失败，"+core.ErrorText(err))
			} else {
				changed = append(changed, check.Spec)
			}
			done.Add(1)
		}
		if done.Load() == 0 {
			return "", errors.New("请选择要更新的插件")
		}
		summary := fmt.Sprintf("已更新 %d 个插件，%d 个失败", len(changed), len(issues))
		if len(changed) > 0 {
			summary = pluginHandoverNotice(ctx, summary)
		}
		if len(issues) > 0 {
			d.refreshPluginState()
		}
		return summary, nil
	}
	s.Success = func(summary string) {
		for _, spec := range changed {
			d.pluginChanged(spec)
		}
		m.returnToUpdates(append([]string{summary}, issues...))
	}
	m.returnOnCancel(s)
	d.Host.PromptSheet(s)
}
