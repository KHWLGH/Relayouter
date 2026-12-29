package preferences

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type pluginRuntimeSnapshot struct {
	flagged    map[string]plugin.Malware
	lastErrors map[string]string
}

// LastLoaded validates the saved report against plugins.json. It can come
// from another process, so never present it as a live health check.
func cachedPluginRuntime() pluginRuntimeSnapshot {
	s := pluginRuntimeSnapshot{flagged: plugin.Flagged(), lastErrors: make(map[string]string)}
	if loaded, ok := plugin.LastLoaded(); ok {
		for _, item := range loaded {
			if issue := pluginLoadError(item); issue != "" {
				s.lastErrors[item.Spec] = issue
			}
		}
	}
	return s
}

func pluginAdvisory(e plugin.Entry, flagged map[string]plugin.Malware) (string, bool) {
	if m, ok := flagged[e.Spec]; ok {
		message := "此版本已被标记为恶意软件，请卸载或更新"
		if m.ID != "" {
			message += " · " + m.ID
		}
		return core.ErrorText(errors.New(message)), true
	}
	if unsafe := plugin.Unsafe(e); unsafe != nil {
		return "此版本存在安全风险，须更新至 " + unsafe.From + " 或更高版本才能接收请求", false
	}
	return "", false
}

func pluginLoadError(item plugin.Loaded) string {
	var problem string
	switch {
	case item.Ended != "":
		problem = "加载时尝试退出宿主"
		if !strings.Contains(item.Error, item.Ended) {
			problem += " · " + item.Ended
		}
	case item.Crashed:
		problem = "加载时宿主崩溃，已跳过此插件"
	case item.Error != "":
		problem = "加载失败"
	default:
		return ""
	}
	if item.Error != "" {
		problem += " · " + item.Error
	}
	return core.ErrorText(errors.New(problem))
}

// Only the explicit action in the installed plugin sheet may start Bun.
func readHostPlugins(ctx context.Context) ([]plugin.Loaded, error) {
	if !plugin.Running() && !plugin.HasBun() {
		return nil, errors.New("本机缺少可用的 Bun 运行时")
	}
	return plugin.Plugins(ctx)
}

func (i *pluginInfo) checkRuntime(ctx context.Context, load func(context.Context) ([]plugin.Loaded, error)) (*string, error) {
	p := i.installed
	e, err := p.entry()
	if err != nil {
		return nil, err
	}
	if advisory, _ := pluginAdvisory(e, plugin.Flagged()); advisory != "" {
		return nil, errors.New(advisory)
	}
	if e.Off || plugin.InMagpieOnly(plugin.Target(e.Spec)) || plugin.Installed(e.Spec) != i.version {
		return nil, core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	loaded, err := load(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := p.entry(); err != nil {
		return nil, err
	}
	if plugin.Installed(p.id) != i.version {
		return nil, core.ErrChanged
	}
	for _, item := range loaded {
		if item.Spec == p.id {
			status := widgets.Fallback(pluginLoadError(item), "宿主已加载此插件")
			return &status, nil
		}
	}
	return nil, errors.New("宿主未返回此插件的加载结果")
}

func (detail *pluginDetail) runtimeBody(c *ui.Context, d *Editor) {
	info := detail.info.Data
	if detail.canCheck {
		widgets.Row(c, 42).Gap(10).Children(func() {
			widgets.IconButton(c, "test", "检查运行状态", false, func() {
				core.LoadData(d.Runtime, &detail.runtime, true, func(ctx context.Context) (*string, error) {
					return info.checkRuntime(ctx, readHostPlugins)
				})
			}).Disabled(detail.runtime.Busy || d.Saving)
			hint := "必要时会启动插件宿主"
			if detail.runtime.Busy {
				hint = "正在检查…"
			}
			widgets.Flex(widgets.Label(c, hint, 12, widgets.Body))
		})
	}
	switch {
	case detail.runtime.Busy:
		return
	case detail.runtime.Issue != "":
		pluginFact(c, "检查失败", detail.runtime.Issue)
	case detail.runtime.Data != nil:
		pluginFact(c, "运行状态", *detail.runtime.Data)
	case info.installed.lastError != "":
		pluginFact(c, "上次加载", info.installed.lastError)
	}
}
