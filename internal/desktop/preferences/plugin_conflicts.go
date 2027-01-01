package preferences

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A cached provider list only shows the winner. Only the host's load report
// knows which other plugins also offered to serve this provider.
func (detail *pluginDetail) providerConflicts(c *ui.Context, d *Editor) {
	info := detail.info.Data
	clashes := info.clashes
	if r := detail.runtime.Data; r != nil {
		clashes = r.clashes
	}
	if len(clashes) == 0 {
		return
	}
	widgets.FormSection(c, "供应商冲突", "上次加载时，多个插件提供同一个供应商。每个供应商只使用一个插件。")
	for j, clash := range clashes {
		title := pluginSafeName(clash.ID)
		status := "选择服务插件"
		if title == "" || clash.By == "" {
			widgets.Paragraph(c, "供应商信息不完整，请重新检查运行状态。")
			continue
		}
		if clash.By == info.installed.id {
			status = "上次使用此插件"
		}
		widgets.SheetLink(c.Key(j), title, status, func() {
			d.chooseServingPlugin(info.installed.id, clash)
		}).Label(i18n.T("选择服务插件 ") + title).Disabled(d.Saving || detail.runtime.Busy)
	}
}

type pluginCandidate struct {
	spec, version, name, issue string
	modified                   int64
}

type pluginConflict struct {
	source  string
	clash   plugin.Clash
	saved   string
	choices []pluginCandidate
}

func pluginConflictName(spec string, position int) string {
	var name string
	switch {
	case plugin.IsPath(spec):
		name = widgets.Fallback(pluginSafeName(filepath.Base(spec)), "本机插件") + "（本机）"
	case plugin.IsGit(spec):
		name = widgets.Fallback(githubPluginName(spec), "Git 插件")
	default:
		name = plugin.PackageName(spec)
		if !plugin.NPMName(name) || redact.Scrub(name) != name {
			name = "npm 插件"
		}
	}
	return fmt.Sprintf("%d. %s", position, name)
}

// LastLoaded validates the saved report against plugins.json, including
// enablement, order and preferences. Recheck the participating packages
// too: a local directory can have been replaced since the picker opened.
func readPluginConflict(ctx context.Context, source string, clash plugin.Clash) (*pluginConflict, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if source == "" || pluginSafeName(clash.ID) == "" || clash.By == "" || len(clash.With) == 0 {
		return nil, core.ErrChanged
	}
	loaded, ok := plugin.LastLoaded()
	if !ok {
		return nil, errors.New("插件加载记录已过期，请返回插件详情重新检查运行状态")
	}
	if !slices.ContainsFunc(plugin.Clashes(loaded)[source], func(c plugin.Clash) bool {
		return c.ID == clash.ID && c.By == clash.By && slices.Equal(c.With, clash.With)
	}) {
		return nil, core.ErrChanged
	}
	// Reject ambiguous or incomplete reports instead of guessing a winner.
	members := map[string]bool{}
	for _, item := range loaded {
		if !slices.Contains(item.Provides, clash.ID) {
			continue
		}
		expected := clash.By
		if item.Spec == clash.By {
			expected = ""
		}
		if members[item.Spec] || item.ServedBy[clash.ID] != expected || item.Error != "" || item.Crashed || item.Ended != "" {
			return nil, core.ErrChanged
		}
		members[item.Spec] = true
	}
	if !members[clash.By] || len(members) != 1+len(clash.With) {
		return nil, core.ErrChanged
	}
	list, err := plugin.LoadChecked()
	if err != nil {
		return nil, errors.New("无法读取已安装插件，请刷新后重试")
	}
	p := &pluginConflict{source: source, clash: clash, saved: list.Prefer[clash.ID]}
	flagged := plugin.Flagged()
	for j, e := range list.Plugins {
		if !members[e.Spec] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Off || plugin.WithoutUser(e.Spec) != e.Spec {
			return nil, core.ErrChanged
		}
		dir := plugin.Target(e.Spec)
		if plugin.InMagpieOnly(dir) {
			return nil, core.ErrChanged
		}
		fi, err := os.Stat(dir)
		if err == nil && fi.IsDir() {
			fi, err = os.Stat(filepath.Join(dir, "package.json"))
		}
		if err != nil || !fi.Mode().IsRegular() {
			return nil, core.ErrChanged
		}
		v := pluginCandidate{spec: e.Spec, name: pluginConflictName(e.Spec, j+1), version: plugin.Installed(e.Spec), modified: fi.ModTime().UnixNano()}
		if warning, _ := pluginAdvisory(e, flagged); warning != "" {
			v.issue = "此插件存在安全风险，无法选择"
		}
		p.choices = append(p.choices, v)
		delete(members, e.Spec)
	}
	if len(members) != 0 {
		return nil, core.ErrChanged
	}
	return p, nil
}

func (p *pluginConflict) prefer(ctx context.Context, index int) error {
	if index < 0 || index >= len(p.choices) || p.choices[index].issue != "" || p.choices[index].spec == p.clash.By {
		return core.ErrChanged
	}
	current, err := readPluginConflict(ctx, p.source, p.clash)
	if err != nil {
		return err
	}
	if current.saved != p.saved || !slices.Equal(current.choices, p.choices) {
		return core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := plugin.Prefer(p.choices[index].spec, p.clash.ID); err != nil {
		return errors.New("无法保存首选插件，请检查插件清单的写入权限")
	}
	return nil
}

func (d *Editor) chooseServingPlugin(source string, clash plugin.Clash) {
	const title = "选择服务插件"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		p, err := readPluginConflict(ctx, source, clash)
		if err != nil {
			return nil, err
		}
		selected := -1
		s := &core.Sheet{Title: title, Back: true, Submit: "切换并重启宿主"}
		s.Validate = func() string {
			if selected < 0 {
				return "请选择要切换到的插件"
			}
			return ""
		}
		s.Body = func(c *ui.Context) {
			widgets.DetailHeader(c, "插件", clash.ID, "仅切换此供应商，其他供应商保持不变", "")
			for k, v := range p.choices {
				label := "选择"
				switch {
				case v.spec == clash.By:
					label = "上次使用"
				case v.issue != "":
					label = "不可用"
				case selected == k:
					label = "已选择"
				}
				name := v.name
				if version := pluginSafeName(v.version); strings.TrimSpace(version) != "" {
					name += "  " + version
				}
				widgets.SheetLink(c.Key(k), name, label, func() { selected = k }).Label(i18n.T("选择插件 ") + v.name).Disabled(v.issue != "" || v.spec == clash.By)
				if v.issue != "" {
					widgets.Paragraph(c, v.issue)
				}
			}
			if selected >= 0 {
				pluginFact(c, "将切换到", p.choices[selected].name)
			}
			widgets.FormSection(c, "切换前请确认", "所选插件将处理此供应商的登录和请求。请仅选择信任的插件。")
			widgets.Paragraph(c, "Magpie 将重启共享的 Bun 宿主。后续调用会使用新宿主，旧宿主最多保留 10 分钟以完成正在进行的调用。")
		}
		s.Apply = func(ctx context.Context) (string, error) {
			if err := p.prefer(ctx, selected); err != nil {
				return "", err
			}
			return p.choices[selected].name, nil
		}
		s.Success = func(name string) {
			core.DiscardData(&d.Plugins)
			d.pluginOptionOwners = nil
			d.LoadPluginPages(true)
			d.SavedNotice("已为「" + clash.ID + "」选择 " + name + "，下次调用时生效")
		}
		return s, nil
	})
}
