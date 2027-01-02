package connections

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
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
	raw, _ := json.Marshal([]any{addresses(p).digest(), p.Preset, p.Key, keys, headers, p.ListOff, p.Proxy,
		p.Vertex, p.AccessKeyID, p.SecretAccessKey, p.SessionToken})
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
	before, had := live.ListedIDs()
	ms, dropped, taken, err := live.RefetchTaking(ctx)
	if err != nil {
		return "", err
	}
	note := modelFetchNote(len(ms), live.ListChangeSince(before, had), nil)
	if len(dropped)+len(taken) > 0 {
		note += i18n.F("，新增自选 %d 个，暂时下架 %d 个", len(taken), len(dropped))
	}
	if keys.Unread > 0 {
		note += i18n.F("，%d 把密钥读取失败", keys.Unread)
	}
	return note, nil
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
	plan, err := discoverModels(ctx, &p, newProvider == nil)
	if err != nil {
		return nil, err
	}
	return d.previewModels(ctx, p, plan, newProvider != nil)
}

// The connection editor may already have fetched this exact target.
// Importing the results uses the same draft comparison as Fetch models.
func (d *providerModelDraft) previewModels(ctx context.Context, p provider.Provider, plan *modelPublication, adding bool) (*providerModelDraft, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !adding && (d.base.ID != p.ID || d.base.modelState == nil || d.base.modelState.target != modelTargetDigest(&p)) {
		return nil, core.ErrChanged
	}
	ms := plan.list
	if len(ms) == 0 {
		return nil, errors.New("供应商返回了空列表，保留原有模型")
	}
	next := d.clone()
	next.fetched = ms
	next.partitions = plan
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
	next.view.readModelCatalog(&p, &cfg, provider.Listing{
		Available: avail, Exposed: p.ExposedOf(avail), Newest: p.NewestInFamily(avail),
	})
	next.view.media = d.view.media.refreshed(&p, ms)
	next.view.ID = targetID
	checked := p.NoAPIListed()
	next.view.noAPI = map[string]bool{}
	for _, m := range avail {
		var apis []provider.Protocol
		for _, api := range m.APIs {
			apis = append(apis, provider.Protocol(api))
		}
		if _, set := next.view.modelState.autoNoAPI[m.ID]; set {
			auto := p.WithModelAPIs(map[string]provider.Protocol{m.ID: ""})
			next.view.modelState.autoNoAPI[m.ID] = auto.NoAPIListed()(m.ID, apis)
		}
		if checked(m.ID, apis) {
			next.view.noAPI[m.ID] = true
		}
	}
	next.view.modelState.noAPI = next.view.noAPI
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
	if base := d.base.modelState; base != nil {
		st.seen = base.seen
	}
	d.view.fresh = nil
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
	// currentModels already checked the local selection and target. Publish
	// exactly what the user saw without asking the vendor a second time.
	plan := d.partitions
	if plan != nil && !plan.builtin {
		reviewed := *plan
		raw, err := liveBytes(p.ID)
		if err != nil {
			return err
		}
		if stamp, _ := p.Listed(); !stamp.Equal(d.base.modelState.listedAt) {
			return core.ErrChanged
		}
		reviewed.before = raw
		plan = &reviewed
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
	d.markSeen(p.ID)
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
	if !sameAddedTarget(id, p, submitted) {
		return core.ErrChanged
	}
	patch, err := d.preferencePatch(ctx, p)
	if err != nil {
		return err
	}
	err = d.withMemory(p, true, func() error {
		return patch.save(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return d.partitions.publish(p.ID, func() error { return nil })
		})
	})
	if err == nil {
		d.markSeen(p.ID)
	}
	return err
}
