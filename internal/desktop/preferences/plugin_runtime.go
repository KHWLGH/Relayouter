package preferences

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type pluginRuntimeSnapshot struct {
	flagged    map[string]plugin.Malware
	lastErrors map[string]string
	clashes    map[string][]plugin.Clash
}

// LastLoaded validates the saved report against plugins.json. It can come
// from another process, so never present it as a live health check.
func cachedPluginRuntime() pluginRuntimeSnapshot {
	s := pluginRuntimeSnapshot{flagged: plugin.Flagged(), lastErrors: make(map[string]string)}
	if loaded, ok := plugin.LastLoaded(); ok {
		s.clashes = plugin.Clashes(loaded)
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
			message += "  " + m.ID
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
			problem += "，" + item.Ended
		}
	case item.Crashed:
		problem = "加载时宿主崩溃，已跳过此插件"
	case item.Error != "":
		problem = "加载失败"
	default:
		return ""
	}
	if item.Error != "" {
		problem += "，" + item.Error
	}
	return core.ErrorText(errors.New(problem))
}

// HasBun accepts any nonempty override. Check its location without
// executing it (BunInUse probes the configured binary) or downloading Bun.
func pluginBunIssue() string {
	if override := os.Getenv("MAGPIE_BUN"); override != "" {
		if _, err := exec.LookPath(override); err != nil {
			return "找不到 MAGPIE_BUN 指定的可执行文件，请检查路径后重试"
		}
	} else if !plugin.HasBun() {
		return "本机缺少 Bun 运行时，请配置 MAGPIE_BUN 后重试"
	}
	return ""
}

// Only the explicit action in the installed plugin sheet may start Bun.
func readHostPlugins(ctx context.Context) ([]plugin.Loaded, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if issue := pluginBunIssue(); issue != "" && !plugin.Running() {
		return nil, errors.New(issue)
	}
	return plugin.Plugins(ctx)
}

type pluginRuntimeReport struct {
	status, hooks, skills string
	failed                bool
	clashes               []plugin.Clash
}

func (i *pluginInfo) runtimeEntry(ctx context.Context) (plugin.Entry, error) {
	if err := ctx.Err(); err != nil {
		return plugin.Entry{}, err
	}
	e, err := i.installed.entry()
	if err != nil {
		return plugin.Entry{}, err
	}
	if advisory, _ := pluginAdvisory(e, plugin.Flagged()); advisory != "" {
		return plugin.Entry{}, errors.New(advisory)
	}
	dir := plugin.Target(e.Spec)
	if e.Off || !i.hosted || plugin.InMagpieOnly(dir) || plugin.Installed(e.Spec) != i.version || plugin.Gateway(dir) != i.hookFile {
		return plugin.Entry{}, core.ErrChanged
	}
	return e, ctx.Err()
}

func (i *pluginInfo) checkRuntime(ctx context.Context, load func(context.Context) ([]plugin.Loaded, error)) (*pluginRuntimeReport, error) {
	entry, err := i.runtimeEntry(ctx)
	if err != nil {
		return nil, err
	}
	loaded, err := load(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range loaded {
		if item.Spec != entry.Spec {
			continue
		}
		report := &pluginRuntimeReport{status: pluginLoadError(item)}
		report.failed = report.status != ""
		if !report.failed {
			report.clashes = plugin.Clashes(loaded)[entry.Spec]
			report.status = "宿主已加载此插件"
			if i.hookFile != "" {
				report.hooks = pluginHookStatus(plugin.GatewayStates(ctx), entry.Spec)
			}
			if item.ReadsSkills {
				report.skills = "工具可读取当前 Agent 的技能"
			} else if i.requestsSkills {
				report.skills = "宿主未授予工具技能读取权限"
			}
		}
		current, err := i.runtimeEntry(ctx)
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(entry.Options, current.Options) {
			return nil, core.ErrChanged
		}
		return report, nil
	}
	return nil, errors.New("宿主未返回此插件的加载结果")
}

func pluginHookStatus(states map[string]plugin.GatewayState, spec string) string {
	state, ok := states[spec]
	if !ok {
		return "宿主未返回此钩子的状态"
	}
	if state.Calls == 0 {
		return "已加载，尚无请求记录"
	}
	outcome := map[string]string{
		"ready": "成功", "empty": "无内容", "skipped": "已跳过", "unbound": "未绑定",
		"unauthorized": "未授权", "unavailable": "不可用", "invalid": "无效结果",
		"timeout": "超时", "cancelled": "已取消", "error": "出错",
	}[state.LastOutcome]
	return i18n.F("调用 %d 次，失败 %d 次，最近结果为%s", state.Calls, state.Failures, i18n.T(widgets.Fallback(outcome, "未知")))
}

// Plugins returns the running host's original load results. Recheck the
// failure before retiring a shared host, and only on an explicit retry.
func (i *pluginInfo) inspectRuntime(ctx context.Context, retry bool) (*pluginRuntimeReport, error) {
	report, err := i.checkRuntime(ctx, readHostPlugins)
	if err != nil || !retry || !report.failed {
		return report, err
	}
	if issue := pluginBunIssue(); issue != "" {
		return nil, errors.New(issue)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	plugin.RestartFor(i.installed.id)
	return i.checkRuntime(ctx, readHostPlugins)
}

func (detail *pluginDetail) runtimeBody(c *ui.Context, d *Editor) {
	info := detail.info.Data
	if detail.canCheck {
		retry := detail.runtime.Issue == "" && detail.runtime.Data != nil && detail.runtime.Data.failed
		widgets.Row(c, 42).Gap(10).Children(func() {
			label, hint := "检查运行状态", "必要时会启动插件宿主"
			if retry {
				label, hint = "重新加载插件", "将重启共享的 Bun 宿主"
			}
			widgets.IconButton(c, "test", label, false, func() {
				core.LoadData(d.Runtime, &detail.runtime, true, func(ctx context.Context) (*pluginRuntimeReport, error) {
					return info.inspectRuntime(ctx, retry)
				})
			}).Disabled(detail.runtime.Busy || d.Saving)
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
		report := detail.runtime.Data
		pluginFact(c, "运行状态", report.status)
		if report.hooks != "" {
			pluginFact(c, "请求钩子", report.hooks)
		}
		if report.skills != "" {
			pluginFact(c, "工具权限", report.skills)
		}
	default:
		if detail.canCheck && info.bunIssue != "" {
			pluginFact(c, "运行环境", info.bunIssue)
		}
		if info.installed.lastError != "" {
			pluginFact(c, "上次加载", info.installed.lastError)
		}
	}
}
