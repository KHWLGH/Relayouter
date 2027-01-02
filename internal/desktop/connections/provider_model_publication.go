package connections

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type modelPublication struct {
	base         string
	list         []catalog.Model
	sides        map[string][]catalog.Model
	keys, unread int
	before       []byte // expected live catalog, nil for an unallocated ID
}

func sameReviewedModels(a, b []catalog.Model) bool {
	if len(a) != len(b) {
		return false
	}
	// Match every persisted capability, including pricing, image input,
	// context and reasoning, but ignore the order of models and keys.
	items := make(map[string][]byte, len(a))
	for pass, ms := range [][]catalog.Model{a, b} {
		for _, m := range ms {
			m.Keys = slices.Sorted(slices.Values(m.Keys))
			raw, err := json.Marshal(m)
			if err != nil {
				return false
			}
			if pass == 0 {
				items[m.ID] = raw
			} else if !bytes.Equal(items[m.ID], raw) {
				return false
			} else {
				delete(items, m.ID)
			}
		}
	}
	return len(items) == 0
}

// Let Magpie build the per-key and per-endpoint partitions under a unique
// ID. Seed it only from this saved connection, never an Add form's proposed
// ID. Its fetchPerKey can then retain unread keys' previously listed models.
func fetchPartitions(ctx context.Context, p *provider.Provider, existing bool) (*modelPublication, error) {
	isolated := *p
	isolated.ID = "relayouter-review-" + strings.ToLower(rand.Text())
	isolated.AutoInclude = nil
	isolated.Models, isolated.ByHand, isolated.Delisted = nil, nil, nil
	path := catalog.LivePath(isolated.ID)
	defer func() {
		for _, tmp := range providerCatalogPaths(isolated.ID) {
			_ = os.Remove(tmp)
			filememo.Look(tmp)
		}
	}()
	keys := p.KeysOn()
	var previous []catalog.Model
	if existing && len(keys) > 1 {
		if _, listed := p.Listed(); listed {
			raw, err := liveBytes(p.ID)
			if err != nil {
				return nil, err
			}
			if raw != nil {
				if err = edit.WritePrivate(path, raw); err != nil {
					return nil, err
				}
				filememo.Look(path)
				_, previous, _ = catalog.LiveSplit(isolated.ID)
			}
		}
	}
	run, read := provider.CountKeysRead(ctx)
	if _, err := isolated.Fetch(run); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if read.Unread > 0 {
		// No safe merge is possible when the old list cannot say which
		// key owned a model. Do not turn an outage into a delisting.
		if len(previous) == 0 || slices.ContainsFunc(previous, func(m catalog.Model) bool { return len(m.Keys) == 0 }) {
			return nil, errors.New(i18n.F("%d/%d 把密钥未读，无法核对旧列表，请重新拉取。", read.Unread, read.Keys))
		}
	}
	sides, all, ok := catalog.LiveSplit(isolated.ID)
	if !ok {
		// Presets with a built-in catalog do not have a cache to publish.
		if !isolated.ListAsks() {
			return nil, nil
		}
		return nil, core.ErrChanged
	}
	return &modelPublication{base: catalog.LiveBase(isolated.ID), list: all, sides: sides, unread: read.Unread, keys: read.Keys}, nil
}

// RefetchTaking on the real ID mutates saved picks and key memberships
// before its caller can compare the vendor response with the preview.
// Recheck ordinary lists without saving. For multiple bases or keys let
// Magpie build the endpoint partitions under a private, temporary ID.
func (d *providerModelDraft) publication(ctx context.Context, p *provider.Provider) (*modelPublication, error) {
	if d.fetched == nil {
		return nil, nil
	}
	plan := &modelPublication{base: strings.TrimSpace(p.ModelsURL), list: d.fetched}
	if plan.base == "" {
		for _, api := range p.Speaks() {
			base := p.Base(api)
			if plan.base != "" && base != plan.base {
				plan.base = ""
				break
			}
			plan.base = base
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	simple := plan.base != "" && p.Preset == "" && !p.Decides() && !p.IsRemoteMagpie() && len(p.KeysOn()) <= 1
	if simple {
		if len(p.Delisted)+len(d.selection.Away) == 0 && !slices.ContainsFunc(p.Models, func(id string) bool { return slices.Contains(d.missing, id) }) {
			return plan, nil
		}
		ms, err := discoverModels(ctx, p)
		if err != nil {
			return nil, err
		}
		plan.list = ms
	} else {
		var err error
		plan, err = fetchPartitions(ctx, p, d.newTarget == (endpointDigest{}))
		if err != nil || plan == nil {
			return nil, err
		}
	}
	partsMatch := plan.unread == 0
	if prev := d.partitions; prev != nil {
		partsMatch = plan.unread == prev.unread && plan.keys == prev.keys && plan.base == prev.base && maps.EqualFunc(plan.sides, prev.sides, sameReviewedModels)
	}
	if !partsMatch || !sameReviewedModels(plan.list, d.fetched) {
		return nil, errors.New(i18n.T("供应商列表已更新，与预览不一致，请重新检查选择"))
	}
	return plan, ctx.Err()
}

func liveBytes(id string) ([]byte, error) {
	raw, err := os.ReadFile(catalog.LivePath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(raw) {
		return nil, core.ErrChanged
	}
	return raw, nil
}

// The engine reads the live list to stamp PickedFrom. Undo the publication
// if that write fails, but never roll a subsequent fetch back over itself.
func (plan *modelPublication) publish(id string, save func() error) error {
	if plan == nil {
		return save()
	}
	path := catalog.LivePath(id)
	unlock, ok := filelock.Lock(path+".lock", 2*time.Second)
	if !ok {
		return core.ErrChanged
	}
	defer unlock()
	before, err := liveBytes(id)
	if err != nil {
		return err
	}
	// The final preference checks can themselves make requests. A refresh
	// during that time must not be overwritten by this older projection.
	if !bytes.Equal(before, plan.before) {
		return core.ErrChanged
	}
	// Seed an isolated file with the prior list so Magpie retains the
	// per-model first-seen timestamps. Never truncate the live catalog.
	tmpID := "relayouter-publish-" + strings.ToLower(rand.Text())
	tmp := catalog.LivePath(tmpID)
	defer func() { _ = os.Remove(tmp); filememo.Look(tmp) }()
	if before != nil {
		if err = edit.WritePrivate(tmp, before); err != nil {
			return err
		}
	}
	if err = catalog.SaveLiveSides(tmpID, plan.base, plan.list, plan.sides); err != nil {
		return err
	}
	written, err := liveBytes(tmpID)
	if err != nil {
		return err
	}
	if written == nil {
		return core.ErrChanged
	}
	if current, err := liveBytes(id); err != nil || !bytes.Equal(before, current) {
		return errors.Join(core.ErrChanged, err)
	}
	if err = edit.WritePrivate(path, written); err != nil {
		return err
	}
	filememo.Look(path)
	catalog.Touched()
	if err = save(); err == nil {
		return nil
	}
	current, readErr := liveBytes(id)
	if readErr != nil || !bytes.Equal(written, current) {
		return errors.Join(err, core.ErrChanged, readErr)
	}
	var restore error
	if before == nil {
		restore = catalog.SaveLive(id, "", nil)
	} else {
		restore = edit.WritePrivate(path, before)
		filememo.Look(path)
		catalog.Touched()
	}
	if restore != nil {
		return errors.Join(err, fmt.Errorf("%s: %w", i18n.T("未能还原模型设置，请重新核对"), restore))
	}
	return err
}

// SavePicks interprets dropping the last pick as "serve the vendor's
// list". Here all picks went away at the vendor, so keep Magpie's waiting
// state. Use the stored record, never the resolved account credentials.
func saveWaitingPicks(before, next provider.Provider) error {
	stored, err := provider.Stored()
	if err != nil {
		return err
	}
	for _, row := range stored {
		if row.ID != before.ID {
			continue
		}
		if !slices.Equal(row.Models, before.Models) || !slices.Equal(row.Match, before.Match) || !slices.Equal(row.Delisted, before.Delisted) {
			return core.ErrChanged
		}
		row.Models, row.PickedFrom, row.ByHand = nil, nil, nil
		row.Match, row.Delisted, row.DelistedAt = next.Match, next.Delisted, next.DelistedAt
		row.NoModels, row.FreeOnly, row.BestInFamily = false, false, false
		row.Unlisted, row.HideGrouped = next.Unlisted, next.HideGrouped
		row.Contexts = next.Contexts
		row.AccountModels = next.AccountModels
		row.HiddenDrawers, row.HiddenVideomakers = next.HiddenDrawers, next.HiddenVideomakers
		row.HiddenAPIModels, row.DecisionIDs = next.HiddenAPIModels, next.DecisionIDs
		_, replaced, err := provider.Restore([]provider.Provider{row})
		if err == nil && replaced != 1 {
			return core.ErrChanged
		}
		return err
	}
	return core.ErrChanged
}

func (p ProviderInfo) forgetFetched(ctx context.Context) error {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	unlock, ok := filelock.Lock(catalog.LivePath(p.ID)+".lock", 2*time.Second)
	if !ok {
		return core.ErrChanged
	}
	defer unlock()
	live, err := p.currentModels(ctx)
	if err != nil {
		return err
	}
	if p.modelState == nil || p.refreshOnly || live.Account != nil || live.IsPlugin() || live.DecideOnly() {
		return core.ErrChanged
	}
	if at, ok := live.Listed(); !ok || at.IsZero() || !at.Equal(p.modelState.listedAt) {
		return core.ErrChanged
	}
	if _, err := liveBytes(p.ID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return catalog.SaveLive(p.ID, "", nil)
}

// Mirror Magpie's per-key list delta against the *reviewed* catalog.
// Explicit "all", custom additions and unticked models stay intact. A
// zero-length restriction would grant all models, so never write one.
func (plan *modelPublication) mergeKeyModels(p *provider.Provider) bool {
	if plan == nil || len(p.KeysOn()) < 2 {
		return false
	}
	marks := func(list []catalog.Model) map[string]map[string]bool {
		out := map[string]map[string]bool{}
		for _, m := range list {
			if m.Serves != "" && !m.Draws && !m.Films {
				continue
			}
			for _, key := range m.Keys {
				if out[key] == nil {
					out[key] = map[string]bool{}
				}
				out[key][m.ID] = true
			}
		}
		return out
	}
	var old []catalog.Model
	if p.ID != "" {
		_, old, _ = catalog.LiveSplit(p.ID)
	}
	before, after := marks(old), marks(plan.list)
	all := map[string]bool{}
	for _, set := range after {
		maps.Copy(all, set)
	}
	changed := false
	for _, k := range p.KeysOn() {
		key := provider.KeyID(k.Key)
		was, now := before[key], after[key]
		picks := p.AccountModels[key]
		if len(now) == 0 || p.AccountModelsAll[key] || picks == nil && len(now) == len(all) || picks != nil && len(was) == 0 {
			continue
		}
		var next []string
		for _, id := range picks {
			own := p.OwnModelID(id)
			if !was[own] || now[own] {
				next = append(next, id)
			}
		}
		for _, id := range slices.Sorted(maps.Keys(now)) {
			if (picks == nil || !was[id]) && !slices.ContainsFunc(next, func(other string) bool { return id == other || id == p.OwnModelID(other) }) {
				next = append(next, p.ListedModelID(id))
			}
		}
		if len(next) == 0 || slices.Equal(next, picks) {
			continue
		}
		if !changed {
			p.AccountModels = maps.Clone(p.AccountModels)
			changed = true
		}
		setOption(&p.AccountModels, key, next, false)
	}
	return changed
}
