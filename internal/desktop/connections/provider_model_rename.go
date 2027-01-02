package connections

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var errModelDestination = errors.New("目标 ID 已有模型配置，请使用其他 ID")

// Magpie's MoveModel keeps each destination preference over the source.
// A delisted ID can still carry a price, headers or a proxy. A rename
// must never adopt them, even when the source has no overrides.
func (p ProviderInfo) checkModelDestination(live *provider.Provider, cfg *settings.Settings, next string) error {
	ref := live.ID + "/" + next
	if _, exists := cfg.ModelWires[ref]; exists {
		return errors.New("目标 ID 已有上游请求映射，请使用其他 ID")
	}
	busy := errModelDestination
	if slices.Contains(live.Models, next) || slices.Contains(live.ByHand, next) ||
		slices.Contains(live.PickedFrom, next) || slices.Contains(live.Delisted, next) {
		return busy
	}
	if _, ok := live.Contexts[next]; ok {
		return busy
	}
	if _, ok := live.MaxImages[next]; ok {
		return busy
	}
	occupied := false
	settings.PerModelKeys(cfg, func(_ string, m reflect.Value) {
		if m.MapIndex(reflect.ValueOf(ref).Convert(m.Type().Key())).IsValid() {
			occupied = true
		}
	})
	for _, contexts := range cfg.AgentContexts {
		if _, ok := contexts[ref]; ok {
			return busy
		}
		if _, ok := contexts["magpie/"+ref]; ok {
			return busy
		}
	}
	for _, lists := range []map[string][]string{cfg.PickedModels, cfg.HiddenModels, cfg.OrderedModels, cfg.FastPicks, cfg.UltraPicks} {
		for _, ids := range lists {
			if slices.Contains(ids, ref) || slices.Contains(ids, "magpie/"+ref) {
				return busy
			}
		}
	}
	if slices.Contains(cfg.DisabledModels, ref) || slices.Contains(cfg.DisabledModels, "magpie/"+ref) {
		return busy
	}
	if p.modelState != nil {
		for m := &p.modelState.memory; m != nil; m = m.Previous {
			if slices.Contains(m.Picks, next) || slices.Contains(m.Away, next) || slices.Contains(m.Hand, next) {
				return busy
			}
		}
	}
	for _, ids := range []map[string][]string{live.AccountModels, live.AccountAdded, live.AccountModelsSeen} {
		for _, models := range ids {
			if slices.Contains(models, next) {
				return busy
			}
		}
	}
	for _, w := range live.RateWindows {
		if slices.Contains(w.Models, next) {
			return busy
		}
	}
	for _, group := range mediaKinds {
		if p.media.has(group.kind, next) {
			return busy
		}
	}
	if occupied || slices.Contains(live.DecisionIDs, next) || live.DrawerHidden(next) ||
		live.VideomakerHidden(next) || live.APIModelHidden(next) {
		return busy
	}
	return nil
}

func (p ProviderInfo) renameModel(ctx context.Context, from, input, next, sent string, mappings map[string]string) (bool, error) {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	// This order also matches backup and restore. Acquire all locks before
	// re-reading the provider, the parked selection and the other records.
	paths := []string{memoryPath(), offlineModelsFile(), widgets.ModelPreferencesPath()}
	for _, path := range paths {
		unlock, held := filelock.Lock(path+".lock", time.Second)
		if !held {
			return false, core.ErrChanged
		}
		defer unlock()
	}
	live, err := p.currentModels(ctx)
	if err != nil {
		return false, err
	}
	if !live.TakesModelIDs() || !maps.Equal(mappings, live.ModelIDs()) || provider.UpstreamName(*live, from) != sent {
		return false, core.ErrChanged
	}
	if from == next {
		return false, nil
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return false, err
	}
	if err := p.checkModelDestination(live, cfg, next); err != nil {
		return false, err
	}
	files, err := modelReferenceChanges(paths, live, from, next)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return withModelReferences(files, func() (bool, error) {
		// Keep a previously hidden model hidden at both spellings while
		// Magpie updates its providers and settings files separately.
		hidden := live.DrawerHidden(from) || live.VideomakerHidden(from) || live.APIModelHidden(from)
		if hidden {
			for _, ids := range mediaHiddenIDs(live) {
				if slices.Contains(*ids, from) {
					*ids = append(slices.Clone(*ids), next)
				}
			}
			if err := provider.Save(*live); err != nil {
				return false, err
			}
		}
		// A blank input restores the original spelling, even if that ID
		// would not be valid as a user-supplied local ID.
		_, changed, err := provider.SetModelID(p.ID+"/"+from, input)
		if hidden {
			err = errors.Join(err, p.finishModelVisibility(live, from, next, changed))
		}
		return changed, err
	})
}

func mediaHiddenIDs(p *provider.Provider) [3]*[]string {
	return [3]*[]string{&p.HiddenDrawers, &p.HiddenVideomakers, &p.HiddenAPIModels}
}

func (p ProviderInfo) finishModelVisibility(staged *provider.Provider, from, to string, changed bool) error {
	current, err := p.requestTarget()
	if err != nil {
		return err
	}
	before := mediaHiddenIDs(staged)
	for i, ids := range mediaHiddenIDs(current) {
		if !slices.Equal(*before[i], *ids) {
			return core.ErrChanged
		}
		if !slices.Contains(*ids, from) {
			continue
		}
		// The last entry is the extra spelling added by renameModel.
		*ids = slices.Clone((*ids)[:len(*ids)-1])
		if changed {
			for j, id := range *ids {
				if id == from {
					(*ids)[j] = to
				}
			}
		}
	}
	return provider.Save(*current)
}
