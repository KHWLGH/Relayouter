package preferences

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (m *pluginMarket) checkUpdates(refresh bool) {
	d := m.editor
	core.LoadData(d.Runtime, &m.checks, refresh, func(ctx context.Context) (*plugin.VersionChecks, error) {
		before, err := plugin.LoadNow()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		checks := plugin.CheckNow(ctx)
		// Magpie's advisory check can disable an installed plugin.
		for i, check := range checks.Plugins {
			if i >= len(before.Plugins) || before.Plugins[i].Spec != check.Spec || before.Plugins[i].Off != check.Off {
				d.refreshPluginState()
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
		return "已是最新版本 · " + version
	case "pinned":
		return "已固定提交 · " + version
	case "folder":
		return "本机目录"
	case "git":
		return "无法比较仓库提交"
	default:
		switch check.Why {
		case "offline":
			return "暂时无法连接到插件来源"
		case "limited":
			return "来源限制了请求频率，请稍后重试"
		case "missing":
			return "未在来源中找到此插件"
		}
		return "检查失败 · " + widgets.Fallback(core.ErrorText(errors.New(check.Error)), "请稍后重试")
	}
}

func (m *pluginMarket) updatesBody(c *ui.Context) {
	checks := m.checks.Data
	widgets.Rule(c)
	switch {
	case m.checks.Busy:
		widgets.Empty(c, "正在检查已安装的插件…")
		return
	case m.checks.Issue != "":
		widgets.LinkRow(c, "重新检查", m.checks.Issue, func() { m.checkUpdates(true) })
		return
	case checks == nil || len(checks.Plugins) == 0:
		widgets.Empty(c, "尚未安装插件")
		return
	}
	count := 0
	for _, check := range checks.Plugins {
		if check.Status == "update" {
			count++
		}
	}
	widgets.Row(c, 38).Children(func() {
		widgets.Flex(widgets.Label(c, widgets.Number(count)+" 个插件可更新", 14, widgets.Ink))
		widgets.Label(c, checks.At.Local().Format("15:04")+" 检查", 12, widgets.Body)
	})
	marketScroll(c, "插件版本", &m.updates, func() {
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
					pluginMark(c, icon)
					widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
						widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FillWidth().FontWeight(650), name)
						status := pluginVersionStatus(check)
						widgets.Tip(c, widgets.Label(c, status, 12, widgets.Body).FillWidth(), status)
					})
					if updates {
						widgets.Button(c, "更新…", false, func() {
							m.confirmPluginUpgrade(check)
						}).Label("更新插件 " + name).Disabled(m.editor.Saving)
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
	s.Body = func(c *ui.Context) {
		widgets.Paragraph(c, plugin.WithoutUser(check.Spec))
		widgets.KeyValue(c, "检查结果", pluginVersionStatus(check))
		if plugin.Pinned(check.Spec) {
			widgets.Paragraph(c, "本次更新将解除当前版本固定。")
		}
		if check.Pin != "" {
			widgets.Paragraph(c, "将恢复到指定的提交，保留插件选项和启用状态。")
		} else {
			widgets.Paragraph(c, "将从原来源获取最新版本，保留插件选项和启用状态。")
		}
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
		d.Tell(notice)
	}
	m.returnOnCancel(s)
	d.Host.PromptSheet(s)
}
