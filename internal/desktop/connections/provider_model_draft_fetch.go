package connections

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A different key, protocol, tenant path, or custom list endpoint invalidates
// an add form's earlier preview. Keep only a digest of the request inputs.
func modelTargetDigest(p *provider.Provider) endpointDigest {
	// Empty maps/slices become nil when Magpie reloads omitempty fields.
	headers, keys := p.Headers, p.Keys
	if len(headers) == 0 {
		headers = nil
	}
	if len(keys) == 0 {
		keys = nil
	}
	raw, _ := json.Marshal([]any{addresses(p).digest(), p.Preset, p.Key, keys, headers, p.ListOff, p.Proxy})
	return sha256.Sum256(raw)
}

// Subscription and plugin lists are maintained by the sign-in itself.
// There is no stateless query for these, so the UI confirms an explicit
// refresh separately, and only offers it without pending edits.
func (p ProviderInfo) refreshModels(ctx context.Context) (string, error) {
	live, err := p.currentModels(ctx)
	if err != nil {
		return "", err
	}
	if live.ListsOff() {
		return "", provider.ErrListOff
	}
	ctx, cancel := context.WithTimeout(plugin.UserRefresh(ctx), 30*time.Second)
	defer cancel()
	ctx, keys := provider.CountKeysRead(ctx)
	ms, dropped, taken, err := live.RefetchTaking(ctx)
	if err != nil {
		return "", err
	}
	note := i18n.F("已读取 %d 个模型", len(ms))
	if len(dropped)+len(taken) > 0 {
		note += i18n.F("，新增自选 %d 个，暂时下架 %d 个", len(taken), len(dropped))
	}
	if keys.Unread > 0 {
		note += i18n.F("，%d 把密钥读取失败", keys.Unread)
	}
	return note, nil
}

// ListAll, unlike Fetch/RefetchTaking, does not publish the fetched list,
// change the provider's picks or notify agents. Don't apply partial results
// when a key's list fails.
func discoverModels(ctx context.Context, p *provider.Provider) ([]catalog.Model, error) {
	if p.ListsOff() {
		return nil, provider.ErrListOff
	}
	if p.Account != nil || p.IsPlugin() || p.DecideOnly() {
		return nil, core.ErrChanged
	}
	// fetchOne can learn /v1 from the reply and persist a corrected URL
	// under the provider ID. Never let discovery name an existing entry.
	query := *p
	query.ID = ""
	p = &query
	keys := p.KeysOn()
	if len(keys) < 2 {
		return p.ListAll(ctx)
	}
	var all []catalog.Model
	members := map[string][]string{}
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q := p.WithKey(k)
		ms, err := q.ListAll(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			members[m.ID] = append(members[m.ID], provider.KeyID(k.Key))
		}
		all = append(all, ms...)
	}
	all = catalog.Unique(all)
	for i := range all {
		all[i].Keys = distinctRefs(members[all[i].ID])
	}
	return all, nil
}

func (d *providerModelDraft) preview(ctx context.Context, newProvider *provider.Provider) (*providerModelDraft, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var p provider.Provider
	if newProvider == nil {
		live, err := d.base.currentModels(ctx)
		if err != nil {
			return nil, err
		}
		p = *live
	} else {
		p = *newProvider
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if len(p.KeysOn()) > 1 && p.ListAsks() && !p.ListsOff() && p.Account == nil && !p.IsPlugin() && !p.DecideOnly() {
		plan, err := fetchPartitions(ctx, &p, newProvider == nil)
		if err != nil {
			return nil, err
		}
		if plan != nil {
			next, err := d.previewModels(ctx, p, plan.list, newProvider != nil)
			if err != nil {
				return nil, err
			}
			next.partitions = plan
			return next, nil
		}
	}
	ms, err := discoverModels(ctx, &p)
	if err != nil {
		return nil, err
	}
	return d.previewModels(ctx, p, ms, newProvider != nil)
}

// The connection editor may already have fetched this exact target.
// Importing the results uses the same draft comparison as Fetch models.
func (d *providerModelDraft) previewModels(ctx context.Context, p provider.Provider, ms []catalog.Model, adding bool) (*providerModelDraft, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !adding && (d.base.ID != p.ID || d.base.modelState == nil || d.base.modelState.target != modelTargetDigest(&p)) {
		return nil, core.ErrChanged
	}
	if len(ms) == 0 {
		return nil, errors.New("供应商返回了空列表，保留原有模型")
	}
	next := d.clone()
	next.fetched = ms
	next.partitions = nil
	if adding {
		next.newTarget = modelTargetDigest(&p)
	}
	cfg, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	avail := slices.Clone(catalog.Chat(ms))
	if !adding {
		for i := range avail {
			avail[i].ID = p.ListedModelID(avail[i].ID)
		}
	}
	// A new form may name an existing ID. provider.Add will allocate the
	// final ID later, so don't mix in that provider's mappings or history.
	targetID := p.ID
	if adding {
		p.ID = ""
	}
	next.view.ID = p.ID
	next.view.readModelCatalog(&p, &cfg, avail)
	next.view.attachModelState(&p, &cfg, avail)
	next.view.media = d.view.media.refreshed(&p, ms)
	next.view.ID = targetID
	checked := p.NoAPIListed()
	next.view.noAPI = map[string]bool{}
	for _, m := range avail {
		var apis []provider.Protocol
		for _, api := range m.APIs {
			apis = append(apis, provider.Protocol(api))
		}
		if checked(m.ID, apis) {
			next.view.noAPI[m.ID] = true
		}
	}
	next.view.Mode, next.view.listing = d.view.Mode, d.view.listing
	next.compare(d)
	return next, ctx.Err()
}

// Always compare to the last saved list, not to another uncommitted
// preview. In particular an ID dropped and then listed again stays picked.
func (d *providerModelDraft) compare(previous *providerModelDraft) {
	var old map[string]bool
	if s := d.base.modelState; s != nil {
		old = s.vendor
	}
	st := d.view.modelState
	d.added, d.missing = nil, nil
	for _, id := range st.available {
		if !old[id] {
			d.added = append(d.added, id)
		}
	}
	for id := range old {
		if !st.vendor[id] {
			d.missing = append(d.missing, id)
		}
	}
	slices.Sort(d.missing)
	d.view.fresh = modelIDSet(d.added)
	hand := modelIDSet(d.selection.Hand)
	// PicksOf may include models added since a select-all. Include them
	// in the preview but never present them to JoinPicks as manual picks.
	d.included = map[string]bool{}
	var picks, away []string
	if d.view.Mode == "selected" {
		shown := modelIDSet(d.view.picks)
		explicit := modelIDSet(st.stored.Picks)
		for _, id := range d.added {
			if shown[id] && !explicit[id] && !d.excluded[id] {
				picks = append(picks, id)
				d.included[id] = true
			}
		}
	}
	for _, id := range d.selection.Picks {
		if previous.included[id] && !old[id] && !hand[id] && !slices.Contains(d.initial.Away, id) {
			if !st.vendor[id] {
				continue
			}
			d.included[id] = true
		}
		listedBefore := old[id] || previous.fetched != nil && previous.view.modelState.vendor[id]
		if listedBefore && !st.vendor[id] && !hand[id] && !d.view.accountAdded[id] {
			away = append(away, id)
		} else {
			picks = append(picks, id)
		}
	}
	for _, id := range d.selection.Away {
		if st.vendor[id] {
			picks = append(picks, id)
			d.included[id] = true
		} else {
			away = append(away, id)
		}
	}
	d.selection.Picks, d.selection.Away = distinctRefs(picks), distinctRefs(away)
	if len(away) == 0 || len(picks) > 0 {
		d.selection.Since = time.Time{}
	}
	d.rebuild()
	// AutoInclude takes new IDs into the explicit picks on refresh; Match
	// stays a rule and must never be expanded into a fixed list.
	if len(st.auto) > 0 && d.view.Mode != "none" {
		var take []string
		for _, id := range d.added {
			if !d.excluded[id] && !d.view.Allowed[id] && slices.ContainsFunc(st.auto, func(rule string) bool { return provider.PatternMatches(rule, id) }) {
				take = append(take, id)
				d.included[id] = true
			}
		}
		if len(take) > 0 {
			d.toggle(take, true)
		}
	}
}

func sameSavedSelection(a, b *provider.Provider) bool {
	return providerMode(a) == providerMode(b) && slices.Equal(a.Models, b.Models) &&
		slices.Equal(a.Match, b.Match) && slices.Equal(a.Delisted, b.Delisted)
}

func (d *providerModelDraft) commit(ctx context.Context, p *provider.Provider) error {
	if err := d.checkPreferenceTargets(p); err != nil {
		return err
	}
	plan, err := d.publication(ctx, p)
	if err != nil {
		return err
	}
	if d.fetched != nil {
		// A key, a rule or picks may have changed while rechecking.
		if plan != nil {
			plan.before, err = liveBytes(p.ID)
			if err != nil {
				return err
			}
		}
		p, err = d.base.currentModels(ctx)
		if err != nil {
			return err
		}
		if st := d.base.modelState; st != nil {
			if stamp, _ := p.Listed(); !stamp.Equal(st.listedAt) {
				return core.ErrChanged
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	before, next := *p, *p
	keys := plan.mergeKeyModels(&next)
	windows, err := d.applyWindows(&next)
	if err != nil {
		return err
	}
	save := func() error { return provider.SavePicks(next) }
	if d.view.Mode == d.base.Mode && d.initial.equal(d.selection) && len(d.included) == 0 && len(d.excluded) == 0 {
		// Never stamp PickedFrom for a listing or preference-only change.
		if !keys && !windows && d.view.listing == d.base.listing && !d.view.media.changedListing() {
			save = func() error { return nil }
		} else {
			if err := d.applyListing(&next); err != nil {
				return err
			}
			save = func() error { return provider.Save(next) }
		}
	} else if err := d.apply(&next); err != nil {
		return err
	}
	// SavePicks deliberately sets a previously delisted model aside if
	// the catalog still lacks it. With no other picks this would silently
	// switch to the vendor list. An explicit retry needs a fresh listing.
	if len(before.Delisted) > 0 && len(next.Models) > 0 {
		for _, id := range before.Delisted {
			if !d.view.modelState.vendor[id] && slices.Contains(next.Models, id) {
				return errors.New(i18n.F("模型 %s 仍未上架，请重新拉取或移除下架记录后再添加", id))
			}
		}
	}
	if len(before.Models) > 0 && len(next.Models) == 0 && len(next.Delisted) > 0 && d.view.Mode == "selected" {
		save = func() error { return saveWaitingPicks(before, next) }
	}
	patch, err := d.preferencePatch(ctx, &next)
	if err != nil {
		return err
	}
	if err := d.withMemory(p, false, func() error {
		return patch.save(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return plan.publish(p.ID, save)
		})
	}); err != nil {
		return err
	}
	if !sameSavedSelection(&next, &before) {
		saved, err := provider.Find(next.ID)
		if err != nil || !sameSavedSelection(saved, &next) {
			return errors.New(i18n.T("保存后的模型范围与预览不一致，请重新打开供应商核对"))
		}
	}
	if len(next.Models) > 0 && !slices.Equal(next.Models, before.Models) {
		manual := next
		if len(d.included) > 0 {
			manual.Models = slices.DeleteFunc(slices.Clone(next.Models), func(id string) bool { return d.included[id] })
		}
		if _, err := provider.JoinPicks(manual, &before); err != nil {
			return fmt.Errorf(i18n.T("模型已保存，未能同步客户端自选，%w"), err)
		}
	}
	return nil
}

// Called only after provider.Add allocated the final ID. Never publish an
// add-form preview into the cache of a pre-existing provider with that ID.
func (d *providerModelDraft) afterAdd(ctx context.Context, id string, submitted *provider.Provider) error {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	p, err := provider.Find(id)
	if err != nil {
		return err
	}
	if p.ID != id || p.Hidden || p.Forgot || p.Account != nil || submitted == nil ||
		p.Preset != submitted.Preset || p.Key != submitted.Key || !slices.Equal(p.Keys, submitted.Keys) ||
		!sameSavedSelection(p, submitted) || !sameAddedTarget(p, submitted) || !maps.Equal(p.Contexts, submitted.Contexts) {
		return core.ErrChanged
	}
	// Publish only the key/endpoint partitions reviewed on the Add form.
	// The ordinary unpreviewed path still asks new keys after registration.
	plan := d.partitions
	if d.fetched != nil && plan == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		if plan, err = d.publication(ctx, p); err != nil {
			return err
		}
	}
	patch, err := d.preferencePatch(ctx, p)
	if err != nil {
		return err
	}
	return d.withMemory(p, true, func() error {
		return patch.save(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return plan.publish(p.ID, func() error { return nil })
		})
	})
}
