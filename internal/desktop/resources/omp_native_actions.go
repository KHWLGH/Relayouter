package resources

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Magpie owns discovery, backups, profile selection and CLI execution.
// Offline tests replace all four calls.
var (
	ompRead    = library.ReadOmpPlugins
	ompSet     = library.SetOmpPlugin
	ompInstall = library.InstallOmpPlugin
	ompRemove  = library.RemoveOmpPlugin
)

func ompPluginID(id string) bool {
	// Marketplace IDs can also start with an npm scope, e.g. @team/tool@market.
	if redact.Scrub(id) != id {
		return false
	}
	if i := strings.LastIndex(id, "@"); i > 0 {
		if !nativeBase.MatchString(id[i+1:]) {
			return false
		}
		id = id[:i]
	}
	return nativeNPM.MatchString("npm:" + strings.ToLower(id))
}

func validOmpSource(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsAny(s, ";&|\x60$(){}<>\\?\"'") ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) ||
		bundleSourceCredentials(s) || redact.Scrub(s) != s {
		return false
	}
	// OMP accepts npm features, e.g. @scope/plugin@1.2.3[lsp,tools].
	name, features, ok := strings.Cut(s, "[")
	if !ok {
		return !strings.Contains(s, "]")
	}
	return name != "" && !strings.Contains(name, "]") && len(features) > 1 &&
		strings.HasSuffix(features, "]") && !strings.ContainsAny(features[:len(features)-1], "[]")
}

func (d *Library) installOmp(lib *ResourceLibrary, p library.OmpHere) {
	var input, source string
	d.Host.PromptSheet(&core.Sheet{Title: "安装 OMP 插件", Submit: "预览安装", Transient: true, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "配置档", ompLabel(p))
		widgets.Input(c, "插件来源", "@scope/plugin@1.2.3[lsp]", &input)
		widgets.Paragraph(c, "支持 npm 包、Git 仓库地址或「名称@市场」。请使用不含凭据的来源。")
	}, Apply: func(ctx context.Context) (string, error) {
		source = strings.TrimSpace(input)
		if !validOmpSource(source) {
			return "", errors.New("请核对插件来源，移除凭据、查询参数或无效字符")
		}
		return "", bundleCurrent(ctx, lib)
	}, Next: func() *core.Sheet {
		return d.ompPreview(lib, ompChange{profile: p, source: source})
	}})
}

type ompChange struct {
	profile library.OmpHere
	plugin  library.OmpPlugin
	source  string
	remove  bool
}

func (a ompChange) preview() (verb, note string) {
	switch {
	case a.source != "":
		return "安装", "将运行 omp plugin install 安装插件和依赖。安装过程可能执行第三方代码，请确认来源可信。"
	case a.remove:
		return "卸载", "将运行 omp plugin uninstall，从此配置档移除插件及安装记录。"
	case a.plugin.Marketplace:
		return widgets.SwitchText(a.plugin.On), "将更新此市场插件的安装记录和关联包的加载设置。"
	default:
		return widgets.SwitchText(a.plugin.On), "将更新 omp-plugins.lock.json 中的加载设置。"
	}
}

func (d *Library) ompPreview(lib *ResourceLibrary, a ompChange) *core.Sheet {
	a.profile.Plugins = slices.Clone(a.profile.Plugins)
	verb, note := a.preview()
	var submitted bool
	return &core.Sheet{Title: "确认" + verb + " OMP 插件", Submit: verb, Back: true, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "配置档", ompLabel(a.profile))
		widgets.KeyValue(c, "插件目录", redact.Scrub(a.profile.Dir))
		if a.source != "" {
			widgets.SectionLabel(c, "插件来源")
			widgets.Paragraph(c, redact.Scrub(a.source))
		} else {
			widgets.KeyValue(c, "插件", redact.Scrub(a.plugin.ID))
			widgets.Paragraph(c, ompDescription(a.plugin))
		}
		widgets.Paragraph(c, note+"影响使用此配置档的所有项目，下次启动 OMP 时生效。")
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if submitted {
			return "", core.ErrChanged
		}
		if err := a.check(ctx, lib); err != nil {
			return "", err
		}
		submitted = true
		after, err := a.run()
		// A failed CLI call can already have changed the install. Close this
		// preview and let the host reload even when the result is uncertain.
		if err != nil {
			return "OMP 插件" + verb + "失败，请核对 " + ompLabel(a.profile) + " 的插件列表", nil
		}
		if !a.confirmed(after) {
			return "OMP 插件" + verb + "结果未确认，请核对 " + ompLabel(a.profile) + " 的插件列表", nil
		}
		return "已" + verb + " OMP 插件，下次启动 OMP 时生效", nil
	}, Success: d.Tell}
}

func ompProfile(data *library.OmpPlugins, id string) *library.OmpHere {
	if data == nil || id == "" {
		return nil
	}
	var found *library.OmpHere
	for i := range data.Omps {
		if data.Omps[i].ID == id {
			if found != nil {
				return nil
			}
			found = &data.Omps[i]
		}
	}
	return found
}

func (a ompChange) check(ctx context.Context, lib *ResourceLibrary) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p := a.profile
	if p.Dir == "" || p.Err != "" || !ompVisible(p.ID, settings.Ref().AgentsHidden) {
		return core.ErrChanged
	}
	if (a.source != "" || a.remove) && !p.CLI {
		return errors.New("未找到 omp 命令，无法安装或卸载插件")
	}
	if a.source != "" {
		if !validOmpSource(a.source) {
			return errors.New("请重新核对插件来源")
		}
	} else {
		matches := 0
		for _, x := range p.Plugins {
			if x.ID == a.plugin.ID {
				if !reflect.DeepEqual(x, a.plugin) {
					return core.ErrChanged
				}
				matches++
			}
		}
		if matches != 1 || !ompPluginID(a.plugin.ID) {
			return core.ErrChanged
		}
	}
	// Also compare the directory and Magpie's private lock / package fields.
	// Other profiles can change independently while the preview is open.
	if !reflect.DeepEqual(ompProfile(ompRead(), p.ID), &p) {
		return core.ErrChanged
	}
	return bundleCurrent(ctx, lib)
}

func (a ompChange) run() (*library.OmpPlugins, error) {
	switch {
	case a.source != "":
		return ompInstall(a.profile.ID, a.source)
	case a.remove:
		return ompRemove(a.profile.ID, a.plugin.ID)
	default:
		return ompSet(a.profile.ID, a.plugin.ID, !a.plugin.On)
	}
}

func (a ompChange) confirmed(after *library.OmpPlugins) bool {
	p := ompProfile(after, a.profile.ID)
	if p == nil || p.Dir != a.profile.Dir || p.Err != "" {
		return false
	}
	if a.source != "" {
		// A Git URL can resolve to a different package name. For a reinstall
		// the same ID may already be present, including name@marketplace.
		spec, _, _ := strings.Cut(a.source, "[")
		before := make(map[string]bool, len(a.profile.Plugins))
		for _, x := range a.profile.Plugins {
			before[x.ID] = true
		}
		for _, x := range p.Plugins {
			if !before[x.ID] || x.ID == spec || strings.HasPrefix(spec, x.ID+"@") {
				return true
			}
		}
		return false
	}
	for _, x := range p.Plugins {
		if x.ID == a.plugin.ID {
			return !a.remove && x.On != a.plugin.On
		}
	}
	return a.remove
}
