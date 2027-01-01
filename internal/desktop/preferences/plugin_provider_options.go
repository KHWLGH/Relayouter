package preferences

import (
	"context"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Magpie stores auth.options by provider, separate from package options.
// Keep only declarations here, never the provider's accounts or credentials.
type pluginProviderSwitch struct {
	provider, name string
	option         plugin.Option
	on             bool
}

var providerOptionKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// Resolve desktop provider IDs off the render path. CachedBySpec never
// starts the host, and also includes disabled plugins, which we skip.
func pluginOptionOwners() map[string]string {
	cached := plugin.CachedBySpec()
	if len(cached) == 0 {
		return nil
	}
	list, err := plugin.LoadChecked()
	if err != nil {
		return nil
	}
	owners := map[string]string{}
	loaded, _ := plugin.LastLoaded()
	clashes := plugin.Clashes(loaded)
	for _, e := range list.Plugins {
		if e.Off {
			continue
		}
		for _, p := range cached[e.Spec] {
			if p.ID == "" || !servesProvider(clashes[e.Spec], e.Spec, p.ID) || !slices.ContainsFunc(p.Options, func(o plugin.Option) bool { return providerOptionKey.MatchString(o.Key) }) {
				continue
			}
			id := provider.PluginID(p.ID)
			if _, found := owners[id]; found {
				// An ambiguous owner should not receive a provider action.
				owners[id] = ""
			} else {
				owners[id] = e.Spec
			}
		}
	}
	return owners
}

// Provider settings belong to the shared provider ID. A losing plugin's
// declarations must not change the serving plugin's options.
func servesProvider(clashes []plugin.Clash, spec, id string) bool {
	return !slices.ContainsFunc(clashes, func(c plugin.Clash) bool { return c.ID == id && c.By != spec })
}

func (d *Editor) openProviderOptions(spec, id string) {
	d.Host.Prepare("供应商插件选项", func(context.Context) (*core.Sheet, error) {
		if pluginOptionOwners()[id] != spec {
			return nil, core.ErrChanged
		}
		info, err := readPluginInfo(spec, true)
		if err != nil {
			return nil, err
		}
		detail := &pluginDetail{}
		detail.info.Data = info
		detail.readProviderSwitches()
		detail.switches = slices.DeleteFunc(detail.switches, func(v pluginProviderSwitch) bool {
			return provider.PluginID(v.provider) != id
		})
		if len(detail.switches) == 0 {
			return nil, core.ErrChanged
		}
		return &core.Sheet{Back: true, Title: "供应商插件选项", Body: func(c *ui.Context) {
			pluginIdentity(c, info.installed.icon, "插件", info.installed.name, plugin.WithoutUser(spec))
			detail.providerSwitches(c, d)
		}}, nil
	})
}

func (detail *pluginDetail) readProviderSwitches() {
	p := detail.info.Data.installed
	if !p.enabled || p.advisory != "" || p.issue != "" {
		return
	}
	for _, provider := range plugin.CachedBySpec()[p.id] {
		if !servesProvider(detail.info.Data.clashes, p.id, provider.ID) {
			continue
		}
		for _, option := range provider.Options {
			if provider.ID == "" || !providerOptionKey.MatchString(option.Key) {
				continue
			}
			detail.switches = append(detail.switches, pluginProviderSwitch{
				provider: provider.ID, name: widgets.Fallback(provider.Name, provider.ID), option: option,
			})
		}
	}
	if len(detail.switches) == 0 {
		return
	}
	s, err := settings.LoadChecked()
	if err != nil {
		detail.switchIssue = core.ErrorText(err)
		return
	}
	for j := range detail.switches {
		v := &detail.switches[j]
		v.on = plugin.OptionOn(s.PluginOptions, v.provider, v.option)
	}
}

func (detail *pluginDetail) providerSwitches(c *ui.Context, d *Editor) {
	if detail.switchIssue != "" {
		widgets.FormSection(c, "供应商选项暂时不可用", detail.switchIssue)
		return
	}
	for j := range detail.switches {
		v := &detail.switches[j]
		if j == 0 || detail.switches[j-1].provider != v.provider {
			widgets.FormSection(c, v.name+" 的供应商选项", "")
		}
		o := v.option
		title := i18n.Localized(o.Labels, widgets.Fallback(o.Label, o.Key))
		widgets.SheetSwitch(c.Key(j), title, v.on, d.Saving, func(on bool) {
			v.change(d, detail.info.Data, title, on)
		})
		if hint := i18n.Localized(o.Descriptions, o.Description); hint != "" {
			widgets.Paragraph(c, hint)
		}
		if o.FiltersModels {
			widgets.Paragraph(c, "开启后，供应商只列出符合条件的模型。")
		}
		widgets.Rule(c)
	}
}

func (v *pluginProviderSwitch) change(d *Editor, info *pluginInfo, title string, on bool) {
	var pending bool
	apply := func() error {
		if err := v.save(info, on); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(d.Ctx, 5*time.Second)
		defer cancel()
		pending = plugin.SetProviderOptions(ctx) != nil
		return nil
	}
	message := "已更新「" + title + "」"
	done := func() {
		v.on = on
		if pending {
			d.Tell("选项已保存，插件宿主暂未同步，下次启动时生效")
		}
	}
	if confirm := i18n.Localized(v.option.Confirms, v.option.Confirm); on && confirm != "" {
		s := core.Confirmation("开启「"+title+"」", v.name+"\n"+confirm, "开启", apply)
		s.Resume = true
		s.Success = func(string) {
			d.SavedNotice(message)
			done()
		}
		d.Host.PromptSheet(s)
		return
	}
	d.Host.ChangeAfter(message, apply, done)
}

func (v pluginProviderSwitch) save(info *pluginInfo, on bool) error {
	p := info.installed
	entry, err := p.entry()
	if err != nil {
		return err
	}
	if !p.enabled || plugin.Installed(p.id) != info.version || !providerOptionKey.MatchString(v.option.Key) {
		return core.ErrChanged
	}
	if warning, _ := pluginAdvisory(entry, plugin.Flagged()); warning != "" {
		return core.ErrChanged
	}
	if pluginOptionOwners()[provider.PluginID(v.provider)] != p.id {
		return core.ErrChanged
	}
	// The provider, default or consent text may have changed since the
	// sheet opened. Never apply old consent to a replacement declaration.
	if !slices.ContainsFunc(plugin.CachedBySpec()[p.id], func(provider plugin.Provider) bool {
		return provider.ID == v.provider && slices.ContainsFunc(provider.Options, func(o plugin.Option) bool {
			return reflect.DeepEqual(o, v.option)
		})
	}) {
		return core.ErrChanged
	}
	return settings.Edit(func(s *settings.Settings) error {
		if plugin.OptionOn(s.PluginOptions, v.provider, v.option) != v.on {
			return core.ErrChanged
		}
		opts := map[string]map[string]bool{}
		maps.Copy(opts, s.PluginOptions)
		own := map[string]bool{}
		maps.Copy(own, opts[v.provider])
		own[v.option.Key] = on
		opts[v.provider] = own
		s.PluginOptions = opts
		return nil
	})
}
