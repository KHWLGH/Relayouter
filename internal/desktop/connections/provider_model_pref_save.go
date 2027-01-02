package connections

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Validate the reviewed selection before publishing a fetched list or
// allocating a provider ID. Never silently discard a delisted row's edits.
func (d *providerModelDraft) checkPreferenceTargets(p *provider.Provider) error {
	if err := d.checkMediaTargets(p); err != nil {
		return err
	}
	if len(d.view.preferences) == 0 {
		return nil
	}
	options := modelProtocolOptions(p)
	for id, edit := range d.view.preferences {
		if d.view.away[id] || !d.view.Allowed[id] && !d.view.modelState.vendor[id] {
			return errors.New(i18n.F("模型 %s 已不在列表中，请恢复该模型或撤销它的设置", id))
		}
		if id == "" || id == "*" || strings.TrimSpace(id) != id {
			return core.ErrChanged
		}
		if edit.after.name != edit.before.name && utf8.RuneCountInString(edit.after.name) > 80 {
			return errors.New(i18n.F("模型 %s 的别名不能超过 80 个字符", id))
		}
		if edit.after.api != edit.before.api && !slices.ContainsFunc(options, func(o widgets.NamedValue) bool { return o.Value == edit.after.api }) {
			return core.ErrChanged
		}
	}
	return nil
}

// Magpie's SetModelPrefs commits one setting at a time. These fields
// live together in settings, so compare and change all of them in one Edit.
// No provider calls inside the settings lock: they can read settings too.
type modelPreferencePatch map[string]preferenceChange

func (d *providerModelDraft) preferencePatch(ctx context.Context, p *provider.Provider) (modelPreferencePatch, error) {
	if err := d.checkPreferenceTargets(p); err != nil {
		return nil, err
	}
	if len(d.view.preferences) == 0 && !d.view.media.hasKindEdits() {
		return nil, nil
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return nil, err
	}
	kinds := make(map[string]provider.ModelPref)
	if err := d.view.media.mergePrefs(p.ID, cfg, kinds); err != nil {
		return nil, err
	}
	// Resolve against the proposed picks, including models entered by hand.
	available := p.Available()
	if d.fetched != nil {
		available = slices.Clone(catalog.Chat(d.fetched))
		for i := range available {
			available[i].ID = p.ListedModelID(available[i].ID)
		}
	}
	served := make(map[string]bool, len(available))
	imageInputs := make(map[string]bool)
	for _, m := range available {
		served[m.ID] = true
		if m.ImageInput != nil {
			imageInputs[m.ID] = *m.ImageInput
		}
	}
	for _, m := range p.ExposedOf(available) {
		served[m.ID] = true
	}
	patch := make(modelPreferencePatch)
	for id, edit := range d.view.preferences {
		if !served[id] {
			return nil, core.ErrChanged
		}
		if err := edit.checkProxyRevision(p, cfg, id); err != nil {
			return nil, err
		}
		if err := validateAssociation(p, id, edit.before, edit.after); err != nil {
			return nil, err
		}
		if err := edit.validateOptions(p, id); err != nil {
			return nil, err
		}
		if err := edit.validateCapabilities(p, id); err != nil {
			return nil, err
		}
		if edit.before.api != edit.after.api && edit.after.api == string(provider.Responses) {
			if err := p.MistralResponsesRefused(ctx); err != nil {
				return nil, err
			}
		}
		// Mirror setModelImage: a known vendor answer needs no override.
		if edit.before.images != edit.after.images && edit.after.images != "" {
			if own, known := imageInputs[id]; known && own == (edit.after.images == "on") {
				edit.after.images = ""
			}
		}
		patch[p.ID+"/"+id] = edit
	}
	if len(kinds) != 0 {
		all, _ := catalog.LiveAll(p.ID)
		if d.fetched != nil {
			all = d.fetched
		}
		for _, m := range all {
			served[p.ListedModelID(m.ID)] = true
		}
		for id, change := range kinds {
			if change.Kind == nil || *change.Kind != "" && (!p.MarksKinds() || !served[id]) {
				return nil, core.ErrChanged
			}
			ref := p.ID + "/" + id
			edit := patch[ref]
			edit.before.kind, edit.after.kind = cfg.ModelKinds[ref], *change.Kind
			patch[ref] = edit
		}
	}
	return patch, ctx.Err()
}

func setModelField(values *map[string]string, ref, before, after string) error {
	if before == after {
		return nil
	}
	if (*values)[ref] != before {
		return core.ErrChanged
	}
	if after == "" {
		delete(*values, ref)
	} else {
		if *values == nil {
			*values = make(map[string]string)
		}
		(*values)[ref] = after
	}
	return nil
}

func (patch modelPreferencePatch) write(undo bool) error {
	var conflict error
	err := settings.Edit(func(cfg *settings.Settings) error {
		// Use private copies even on a failed edit. No caller holding an
		// earlier settings snapshot should see a partial change.
		cloneOptions(cfg)
		cfg.ModelNames = maps.Clone(cfg.ModelNames)
		cfg.ModelAPIs = maps.Clone(cfg.ModelAPIs)
		cfg.ModelKinds = maps.Clone(cfg.ModelKinds)
		cfg.ModelImages = maps.Clone(cfg.ModelImages)
		cfg.ModelFastOffered = maps.Clone(cfg.ModelFastOffered)
		cfg.ModelEffortOverrides = maps.Clone(cfg.ModelEffortOverrides)
		cfg.ModelReasonless = maps.Clone(cfg.ModelReasonless)
		for ref, edit := range patch {
			old, next := edit.before, edit.after
			if undo {
				old, next = next, old
			}
			if err := setModelField(&cfg.ModelNames, ref, old.name, next.name); err != nil {
				conflict = err
			}
			if err := setModelField(&cfg.ModelAPIs, ref, old.api, next.api); err != nil {
				conflict = err
			}
			if err := setModelField(&cfg.ModelKinds, ref, old.kind, next.kind); err != nil {
				conflict = err
			}
			if err := patchOptions(cfg, ref, old, next); err != nil {
				conflict = err
			}
			if err := patchCapabilities(cfg, ref, old, next); err != nil {
				conflict = err
			}
			if old.images != next.images {
				if readOverrides(cfg, ref).images != old.images {
					conflict = core.ErrChanged
					continue
				}
				if next.images == "" {
					delete(cfg.ModelImages, ref)
				} else {
					if cfg.ModelImages == nil {
						cfg.ModelImages = make(map[string]bool)
					}
					cfg.ModelImages[ref] = next.images == "on"
				}
			}
		}
		// A normal save is all-or-nothing. During recovery leave newly
		// edited fields alone, restore the rest and surface the conflict.
		if !undo {
			return conflict
		}
		return nil
	})
	if err != nil {
		return err
	}
	return conflict
}

func (patch modelPreferencePatch) save(writeProvider func() error) error {
	if len(patch) == 0 {
		return writeProvider()
	}
	if err := patch.write(false); err != nil {
		return err
	}
	// A failed provider save must leave the user's old settings in place.
	// Only roll back our own fields and never overwrite a concurrent edit.
	if err := writeProvider(); err != nil {
		if restore := patch.write(true); restore != nil {
			catalog.Touched()
			return errors.Join(err, errors.New(i18n.T("未能还原模型设置，请重新核对")), restore)
		}
		return err
	}
	catalog.Touched()
	return nil
}
