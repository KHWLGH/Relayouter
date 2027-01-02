package connections

import (
	"slices"
	"strconv"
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
	window, maxWindow, output   int
	inputs, outputs             []string
	images                      string
	original                    string
}

func prepareCapabilities(p *provider.Provider, fetched []catalog.Model, rows []preferenceRow) {
	candidates := fetched
	if candidates == nil && p.ID != "" {
		candidates = p.Available()
	}
	byID := make(map[string]catalog.Model, min(len(rows), len(candidates)))
	for _, m := range candidates {
		id := m.ID
		if fetched != nil && p.ID != "" {
			id = p.ListedModelID(id)
		}
		if len(rows) != 1 || rows[0].model.ID == id {
			byID[id] = m
		}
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
			window: m.Context, maxWindow: m.MaxContext, output: m.Output, original: original[m.ID],
			inputs: provider.InputsOf(m), outputs: m.OutputModalities}
		switch {
		case m.ImageInput != nil && !*m.ImageInput:
			caps.images = "off"
		case m.ImageInput != nil || m.Images || catalog.SeesImages(m.ID):
			caps.images = "on"
		}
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

func (r *preferenceRow) automaticImages() string {
	answer := "未知"
	switch r.capabilities.images {
	case "on":
		answer = "支持"
	case "off":
		answer = "不支持"
	}
	return i18n.T("自动") + " · " + i18n.T(answer)
}

func modalityNames(kinds []string) string {
	var names []string
	for _, kind := range kinds {
		switch kind {
		case "text":
			kind = i18n.T("文本")
		case "image":
			kind = i18n.T("图片")
		case "audio":
			kind = i18n.T("音频")
		case "video":
			kind = i18n.T("视频")
		case "pdf":
			kind = "PDF"
		}
		names = append(names, kind)
	}
	return strings.Join(names, " · ")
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
	r.setLevels(strings.Join(next, ","))
}

func (r *preferenceRow) setLevels(levels string) {
	r.value.levels = levels
	// Like Magpie, supplying levels enables reasoning. Apply that when
	// editing them so a later explicit choice of Disabled still wins.
	if levels == "" || levels == r.initial.levels {
		r.value.off, r.reenabled = r.value.off || r.reenabled, false
	} else if r.value.off {
		r.value.off, r.reenabled = false, true
	}
}

func (r *preferenceRow) editCapabilities(c *ui.Context) {
	caps := r.capabilities
	if caps.maxWindow > 0 && caps.maxWindow != caps.window {
		widgets.RawKeyValue(c, i18n.T("最大上下文"), strconv.Itoa(caps.maxWindow))
	}
	// Follow Magpie's model list, including the pending image override.
	entry := provider.Entry{Inputs: caps.inputs, Outputs: caps.outputs}
	if images := widgets.Fallback(r.value.images, caps.images); images != "" {
		entry.Images = images == "on"
		entry.ImageInput = &entry.Images
	}
	in, out := entry.Modalities()
	if len(in) > 0 {
		widgets.RawKeyValue(c, i18n.T("输入模态"), modalityNames(in))
	}
	if len(out) > 0 {
		widgets.RawKeyValue(c, i18n.T("输出模态"), modalityNames(out))
	}
	widgets.Row(c, 38).Gap(6).Children(func() {
		widgets.Flex(widgets.Label(c, "支持的推理等级", 13, widgets.Ink))
		widgets.Button(c, "沿用供应商列表", false, func() { r.setLevels("") }).Disabled(r.value.levels == "")
	})
	on := caps.listed
	if r.value.levels != "" {
		on = strings.Split(r.value.levels, ",")
	} else if len(on) == 0 {
		providerHint(c, "模型列表未声明推理等级，可按上游支持的等级自选。")
	}
	for chunk := range slices.Chunk(r.supportedLevels(), 4) {
		widgets.Row(c, 32).Gap(6).Children(func() {
			for _, level := range chunk {
				selected := slices.Contains(on, level)
				ui.Checkbox(c.Key(level), &selected, i18n.T(effortNames[level])).WidthPercent(23).Label(i18n.T("推理等级") + " " + level).OnChange(func() { r.toggleLevel(level) })
			}
		})
	}
	if r.reenabled {
		widgets.Paragraph(c, "保存自定义等级后将重新启用推理。")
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
