package connections

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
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
	raw, _ := json.Marshal([]any{addresses(p).digest(), p.Preset, p.Key, p.Keys, p.Headers, p.ListOff, p.Proxy})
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
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q := p.WithKey(k)
		ms, err := q.ListAll(ctx)
		if err != nil {
			return nil, err
		}
		all = append(all, ms...)
	}
	return catalog.Unique(all), nil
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
	ms, err := discoverModels(ctx, &p)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, errors.New("供应商返回了空列表，保留原有模型")
	}
	next := d.clone()
	next.fetched = ms
	if newProvider != nil {
		next.newTarget = modelTargetDigest(&p)
	}
	cfg, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	avail := slices.Clone(catalog.Chat(ms))
	if newProvider == nil {
		for i := range avail {
			avail[i].ID = p.ListedModelID(avail[i].ID)
		}
	}
	// A new form may name an existing ID. provider.Add will allocate the
	// final ID later, so don't mix in that provider's mappings or history.
	targetID := p.ID
	if newProvider != nil {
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
	next.compare()
	return next, ctx.Err()
}

// Always compare to the last saved list, not to another uncommitted
// preview. In particular an ID dropped and then listed again stays picked.
func (d *providerModelDraft) compare() {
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
			if shown[id] && !explicit[id] {
				picks = append(picks, id)
				d.included[id] = true
			}
		}
	}
	for _, id := range d.selection.Picks {
		if old[id] && !st.vendor[id] && !hand[id] && !d.view.accountAdded[id] {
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
			if !d.view.Allowed[id] && slices.ContainsFunc(st.auto, func(rule string) bool { return provider.PatternMatches(rule, id) }) {
				take = append(take, id)
				d.included[id] = true
			}
		}
		if len(take) > 0 {
			d.toggle(take, true)
		}
	}
}

// The plain single-base API path can keep the preview exactly as returned,
// including media and retrieval models. Magpie owns endpoint partitions,
// multiple-key permissions, automatic selections and the Delisted lifecycle.
// Delegate these refreshes to it and compare the result before merging edits.
func (d *providerModelDraft) keepList(ctx context.Context, p *provider.Provider) error {
	if d.fetched == nil {
		return nil
	}
	base := strings.TrimSpace(p.ModelsURL)
	if base == "" {
		for _, api := range p.Speaks() {
			b := p.Base(api)
			if base != "" && b != base {
				base = ""
				break
			}
			base = b
		}
	}
	simple := base != "" && p.Preset == "" && !p.Decides() && !p.IsRemoteMagpie() && len(p.KeysOn()) <= 1 &&
		len(p.Delisted) == 0 && len(d.selection.Away) == 0
	if simple {
		missing := modelIDSet(d.missing)
		for _, id := range p.Models {
			if missing[id] {
				simple = false
				break
			}
		}
	}
	if simple {
		return catalog.SaveLive(p.ID, base, d.fetched)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Refresh only the list and move unavailable picks to Delisted.
	// AutoInclude is already in the preview. Letting it run here, before
	// checking for a changed list, can rewrite Models from Exposed and
	// drop unavailable picks or freeze a Match rule into explicit IDs.
	refresh := *p
	refresh.AutoInclude = nil
	ms, dropped, _, err := refresh.RefetchTaking(ctx)
	if err != nil {
		return err
	}
	live, err := provider.Find(p.ID)
	if err != nil {
		return err
	}
	if !refreshPreservedPicks(p, live, dropped) {
		return core.ErrChanged
	}
	ids := func(list []catalog.Model) map[string]bool {
		out := make(map[string]bool, len(list))
		for _, m := range list {
			out[m.ID] = true
		}
		return out
	}
	if !maps.Equal(ids(ms), ids(catalog.Chat(d.fetched))) {
		return errors.New("供应商列表已更新，与预览不一致，请重新检查选择")
	}
	// Later checks compare to the expected post-refresh state.
	p.Models, p.Delisted, p.DelistedAt = live.Models, live.Delisted, live.DelistedAt
	return nil
}

// Magpie moves dropped IDs from Models to Delisted, and appends restored
// IDs in their previous Delisted order. Reject every other change, including
// an edit to an unrelated manual ID while the network request was in flight.
func refreshPreservedPicks(before, live *provider.Provider, dropped []string) bool {
	if !slices.Equal(live.ByHand, before.ByHand) || !slices.Equal(live.Match, before.Match) ||
		!slices.Equal(live.AutoInclude, before.AutoInclude) || !slices.Equal(live.PickedFrom, before.PickedFrom) ||
		live.NoModels != before.NoModels || live.BestInFamily != before.BestInFamily || live.FreeOnly != before.FreeOnly {
		return false
	}
	if len(dropped)+len(before.Delisted) == 0 {
		return slices.Equal(live.Models, before.Models) && len(live.Delisted) == 0
	}
	remove := modelIDSet(dropped)
	picks := slices.DeleteFunc(slices.Clone(before.Models), func(id string) bool { return remove[id] })
	now := map[string]bool{}
	for _, m := range live.Available() {
		now[m.ID] = true
	}
	var away []string
	for _, id := range before.Delisted {
		if now[id] {
			picks = append(picks, id)
		} else {
			away = append(away, id)
		}
	}
	away = append(away, dropped...)
	return slices.Equal(live.Models, distinctRefs(picks)) && slices.Equal(live.Delisted, distinctRefs(away))
}

func (d *providerModelDraft) commit(ctx context.Context, p *provider.Provider) error {
	if err := d.checkPreferenceTargets(p); err != nil {
		return err
	}
	before := *p
	if d.fetched != nil {
		refreshed := *p
		if err := d.keepList(ctx, &refreshed); err != nil {
			return err
		}
		live, err := d.base.requestTarget()
		if err != nil {
			return err
		}
		// Only the launch of the refresh may account for changes here.
		// Another editor's new rule, credentials or visibility must win.
		if !slices.Equal(live.Models, refreshed.Models) || !slices.Equal(live.ByHand, before.ByHand) ||
			!slices.Equal(live.Delisted, refreshed.Delisted) || !live.DelistedAt.Equal(refreshed.DelistedAt) ||
			!slices.Equal(live.PickedFrom, before.PickedFrom) || !maps.Equal(live.ModelIDs(), before.ModelIDs()) ||
			live.NoModels != before.NoModels || live.BestInFamily != before.BestInFamily || live.FreeOnly != before.FreeOnly ||
			!slices.Equal(live.Match, before.Match) || !slices.Equal(live.AutoInclude, before.AutoInclude) ||
			!slices.EqualFunc(live.KeyList(), before.KeyList(), sameKey) ||
			live.Unlisted != before.Unlisted || live.HideGrouped != before.HideGrouped {
			return core.ErrChanged
		}
		p = live
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	next := *p
	save := func() error { return provider.SavePicks(next) }
	if d.view.Mode == d.base.Mode && d.initial.equal(d.selection) && len(d.included) == 0 {
		// A listing-only change or a plain refresh must not stamp today's
		// list over PickedFrom. Leave newly listed models to the engine.
		if d.view.listing == d.base.listing && !d.view.media.changedListing() {
			patch, err := d.preferencePatch(ctx, p)
			if err != nil {
				return err
			}
			return patch.save(func() error { return nil })
		}
		if err := d.applyListing(&next); err != nil {
			return err
		}
		save = func() error { return provider.Save(next) }
	} else if err := d.apply(&next); err != nil {
		return err
	}
	patch, err := d.preferencePatch(ctx, &next)
	if err != nil {
		return err
	}
	if err := d.withMemory(p, false, func() error { return patch.save(save) }); err != nil {
		return err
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
		!slices.Equal(p.Models, submitted.Models) || !slices.Equal(p.Match, submitted.Match) || !sameAddedTarget(p, submitted) {
		return core.ErrChanged
	}
	if err := d.withMemory(p, true, func() error { return nil }); err != nil {
		return err
	}
	// addedProviderNotice already handles multi-key fetches.
	if d.fetched != nil && len(p.KeysOn()) <= 1 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := d.keepList(ctx, p); err != nil {
			return err
		}
	}
	patch, err := d.preferencePatch(ctx, p)
	if err != nil {
		return err
	}
	return patch.save(func() error { return nil })
}
