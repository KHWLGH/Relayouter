package connections

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Keep the draft comparable. Map keys are sorted by encoding/json. Never
// render, log or persist these snapshots outside the normal configuration.
func optionJSON[T any](v T) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (v *modelOverrides) readOptions(cfg *settings.Settings, ref string) {
	v.sameAs, v.upstream = cfg.ModelSameAs[ref], cfg.ModelUpstreams[ref]
	v.tier, v.note, v.prompt = cfg.ModelTiers[ref], cfg.ModelNotes[ref], cfg.ModelSystemPrompts[ref]
	v.proxy, v.output = cfg.ModelProxies[ref], cfg.ModelOutputs[ref]
	v.efforts, v.decider = strings.Join(cfg.ModelEfforts[ref], ","), cfg.ModelEffortDeciders[ref]
	if price, ok := cfg.ModelPrices[ref]; ok {
		v.price = optionJSON(price)
	}
	if headers, ok := cfg.ModelHeaders[ref]; ok {
		v.headers = optionJSON(headers)
	}
}

func cloneOptions(c *settings.Settings) {
	c.ModelSameAs = maps.Clone(c.ModelSameAs)
	c.ModelUpstreams = maps.Clone(c.ModelUpstreams)
	c.ModelTiers = maps.Clone(c.ModelTiers)
	c.ModelNotes = maps.Clone(c.ModelNotes)
	c.ModelSystemPrompts = maps.Clone(c.ModelSystemPrompts)
	c.ModelProxies = maps.Clone(c.ModelProxies)
	c.ModelOutputs = maps.Clone(c.ModelOutputs)
	c.ModelEfforts = maps.Clone(c.ModelEfforts)
	c.ModelEffortDeciders = maps.Clone(c.ModelEffortDeciders)
	c.ModelPrices = maps.Clone(c.ModelPrices)
	c.ModelHeaders = maps.Clone(c.ModelHeaders)
}

func setOption[T any](m *map[string]T, ref string, v T, remove bool) {
	if remove {
		delete(*m, ref)
		return
	}
	if *m == nil {
		*m = make(map[string]T)
	}
	(*m)[ref] = v
}

func patchJSON[T any](m *map[string]T, ref, old, next string) error {
	if old == next {
		return nil
	}
	current := ""
	if v, ok := (*m)[ref]; ok {
		current = optionJSON(v)
	}
	if current != old {
		return core.ErrChanged
	}
	var parsed T
	if next != "" {
		if err := json.Unmarshal([]byte(next), &parsed); err != nil {
			return err
		}
	}
	setOption(m, ref, parsed, next == "")
	return nil
}

// Each field is independent during undo. Leave a concurrent edit alone
// while still restoring unrelated fields that we wrote ourselves.
func patchOptions(c *settings.Settings, ref string, a, b modelOverrides) error {
	var conflict error
	for _, err := range []error{
		setModelField(&c.ModelSameAs, ref, a.sameAs, b.sameAs),
		setModelField(&c.ModelUpstreams, ref, a.upstream, b.upstream),
		setModelField(&c.ModelTiers, ref, a.tier, b.tier),
		setModelField(&c.ModelNotes, ref, a.note, b.note),
		setModelField(&c.ModelSystemPrompts, ref, a.prompt, b.prompt),
		setModelField(&c.ModelProxies, ref, a.proxy, b.proxy),
		setModelField(&c.ModelEffortDeciders, ref, a.decider, b.decider),
		patchJSON(&c.ModelPrices, ref, a.price, b.price),
		patchJSON(&c.ModelHeaders, ref, a.headers, b.headers),
	} {
		if err != nil {
			conflict = err
		}
	}
	if a.output != b.output {
		if c.ModelOutputs[ref] != a.output {
			conflict = core.ErrChanged
		} else {
			setOption(&c.ModelOutputs, ref, b.output, b.output == 0)
		}
	}
	return conflict
}

func (d *providerModelDraft) applyWindows(p *provider.Provider) (bool, error) {
	changed := false
	for id, ed := range d.view.preferences {
		if ed.before.window == ed.after.window {
			continue
		}
		if p.Contexts[id] != ed.before.window || ed.after.window < 0 {
			return false, core.ErrChanged
		}
		if !changed {
			p.Contexts = maps.Clone(p.Contexts)
			changed = true
		}
		setOption(&p.Contexts, id, ed.after.window, ed.after.window == 0)
	}
	return changed, nil
}

func (edit preferenceChange) validateOptions(p *provider.Provider, id string) error {
	a, b := edit.before, edit.after
	if err := edit.checkEffortRevision(p, id); err != nil {
		return err
	}
	if a.proxy != b.proxy {
		if proxy, err := provider.CleanModelProxy(b.proxy); err != nil || proxy != b.proxy {
			return core.ErrChanged
		}
	}
	if a.price != b.price && b.price != "" {
		var price settings.ModelPrice
		if err := json.Unmarshal([]byte(b.price), &price); err != nil {
			return err
		}
		if err := settings.CheckModelPrice(p.ID+"/"+id, price); err != nil {
			return err
		}
	}
	if a.tier != b.tier && b.tier != "" {
		tier, err := provider.CleanModelTier(b.tier)
		canFast := b.fast && provider.FastOfferable(*p) || provider.CanFast(*p, id)
		if err != nil || tier != b.tier || !canFast || tier == "ultrafast" && !provider.CanUltra(*p, id) {
			return core.ErrChanged
		}
	}
	if a.headers != b.headers && b.headers != "" && p.Account != nil || b.output < 0 && a.output != b.output {
		return core.ErrChanged
	}
	return nil
}
