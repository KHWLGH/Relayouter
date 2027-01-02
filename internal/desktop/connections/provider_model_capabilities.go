package connections

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// What the provider accepts is independent of the default speed, the
// levels a client keeps, and per-Agent Fast picks.
type modelCapabilities struct {
	listed                      []string
	fast, persistent, responses bool
	window, output              int
	original                    string
}

func prepareCapabilities(p *provider.Provider, fetched []catalog.Model, rows []preferenceRow) {
	candidates := fetched
	if candidates == nil && p.ID != "" {
		candidates = p.Available()
	}
	byID := make(map[string]catalog.Model, len(candidates))
	for _, m := range candidates {
		id := m.ID
		if fetched != nil && p.ID != "" {
			id = p.ListedModelID(id)
		}
		byID[id] = m
	}
	target := *p
	if target.ID == "" {
		// Only test the proposed endpoints. Never consult a similarly
		// named provider's preferences before Add allocates an ID.
		target.ID = "draft"
	}
	fast := provider.FastOfferable(target)
	responses := p.SetsPersistent() && slices.Contains(p.Speaks(), provider.Responses)
	var original map[string]string
	if p.ID != "" {
		original = p.ModelIDs()
	}
	for i := range rows {
		r := &rows[i]
		m := byID[r.model.ID]
		m.ID = r.model.ID
		caps := modelCapabilities{listed: p.ListedEfforts(m), fast: fast, responses: responses,
			window: m.Context, output: m.Output, original: original[m.ID]}
		if responses {
			if len(m.APIs) != 0 {
				caps.persistent = slices.Contains(m.APIs, string(provider.Responses))
			} else {
				apis := p.ListedAPIs(m.ID)
				caps.persistent = len(apis) == 0 || slices.Contains(apis, provider.Responses)
			}
		}
		r.capabilities = caps
	}
}

func (r *preferenceRow) canEditCapabilities() bool {
	return r.capabilities.fast || r.saved.fast || r.initial.fast || len(r.capabilities.listed) != 0 || r.saved.levels != "" || r.initial.levels != ""
}

func (r *preferenceRow) supportedLevels() []string {
	c := r.capabilities
	if c.responses && (r.value.api == string(provider.Responses) || r.value.api == "" && c.persistent) {
		return append(slices.Clone(provider.Levels), provider.PersistentEffort)
	}
	return provider.Levels
}

func (r *preferenceRow) toggleLevel(level string) {
	enabled := r.capabilities.listed
	if r.value.levels != "" {
		enabled = strings.Split(r.value.levels, ",")
	}
	var next, listed []string
	for _, l := range r.supportedLevels() {
		if slices.Contains(r.capabilities.listed, l) {
			listed = append(listed, l)
		}
		if slices.Contains(enabled, l) != (level == l) {
			next = append(next, l)
		}
	}
	if slices.Equal(next, listed) {
		next = nil
	}
	r.value.levels = strings.Join(next, ",")
}

func (r *preferenceRow) editCapabilities(c *ui.Context, back func()) {
	widgets.Row(c, 36).Gap(8).Children(func() {
		widgets.Quick(c, "prev", "返回模型设置", back)
		widgets.Label(c, "补充模型能力", 14, widgets.Ink).FontWeight(600)
		widgets.Flex(widgets.RawLabel(c, r.model.ID, 13, widgets.Body)).TruncateMiddle()
	})
	widgets.Rule(c)
	if len(r.capabilities.listed) != 0 || r.saved.levels != "" || r.initial.levels != "" {
		widgets.Row(c, 38).Children(func() {
			widgets.Label(c, "推理等级", 13, widgets.Ink)
			ui.Spacer(c)
			widgets.Button(c, "沿用供应商列表", false, func() { r.value.levels = "" }).Disabled(r.value.levels == "")
		})
		on := r.capabilities.listed
		if r.value.levels != "" {
			on = strings.Split(r.value.levels, ",")
		}
		for chunk := range slices.Chunk(r.supportedLevels(), 4) {
			widgets.Row(c, 32).Gap(6).Children(func() {
				for _, level := range chunk {
					selected := slices.Contains(on, level)
					ui.Checkbox(c.Key(level), &selected, i18n.T(effortNames[level])).WidthPercent(23).Label(i18n.T("推理等级") + " " + level).OnChange(func() { r.toggleLevel(level) })
				}
			})
		}
		if r.saved.off && r.saved.levels != r.value.levels && r.value.levels != "" {
			widgets.Paragraph(c, "保存自定义等级后将重新启用推理。")
		}
	}
	if r.capabilities.fast || r.saved.fast || r.initial.fast {
		ui.Checkbox(c, &r.value.fast, i18n.T("支持快速模式")).Label(i18n.T("支持快速模式")).Height(34).Disabled(!r.capabilities.fast && !r.value.fast)
		widgets.Paragraph(c, "仅在供应商支持时勾选。已有的加速设置可能重新生效并产生额外费用。")
	}
}

func (edit preferenceChange) validateCapabilities(p *provider.Provider, id string) error {
	if edit.after.fast && !edit.before.fast && !provider.FastOfferable(*p) {
		return core.ErrChanged
	}
	if edit.before.levels == edit.after.levels || edit.after.levels == "" {
		return nil
	}
	for _, level := range strings.Split(edit.after.levels, ",") {
		if slices.Contains(provider.Levels, level) {
			continue
		}
		if level != provider.PersistentEffort || !p.SetsPersistent() || !slices.Contains(p.Speaks(), provider.Responses) {
			return core.ErrChanged
		}
		if edit.after.api == "" {
			if apis := p.ListedAPIs(id); len(apis) != 0 && !slices.Contains(apis, provider.Responses) {
				return core.ErrChanged
			}
		} else if edit.after.api != string(provider.Responses) {
			return core.ErrChanged
		}
	}
	return nil
}

func setModelFlag(flags *map[string]bool, key string, enabled bool) {
	if !enabled {
		delete(*flags, key)
		return
	}
	if *flags == nil {
		*flags = make(map[string]bool)
	}
	(*flags)[key] = true
}

func patchCapabilities(cfg *settings.Settings, ref string, old, next modelOverrides) error {
	var conflict error
	if old.fast != next.fast {
		if cfg.ModelFastOffered[ref] != old.fast {
			conflict = core.ErrChanged
		} else {
			setModelFlag(&cfg.ModelFastOffered, ref, next.fast)
		}
	}
	if old.levels != next.levels || old.off != next.off || old.efforts != next.efforts {
		// As in Magpie, explicitly supplying levels re-enables reasoning.
		// Check and restore these coupled values together, leaving the
		// separately configured subset of levels and model speed intact.
		if strings.Join(cfg.ModelEffortOverrides[ref], ",") != old.levels || strings.Join(cfg.ModelEfforts[ref], ",") != old.efforts || cfg.ModelReasonless[ref] != old.off {
			return core.ErrChanged
		}
		if old.efforts != next.efforts {
			setOption(&cfg.ModelEfforts, ref, strings.Split(next.efforts, ","), next.efforts == "")
		}
		if next.levels != old.levels {
			setOption(&cfg.ModelEffortOverrides, ref, strings.Split(next.levels, ","), next.levels == "")
		}
		if old.off != next.off {
			setModelFlag(&cfg.ModelReasonless, ref, next.off)
		}
	}
	return conflict
}
