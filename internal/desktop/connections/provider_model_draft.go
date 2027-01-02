package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// The provider catalog is a read-only UI projection. Keep credentials and
// private endpoints out of it, including during a fetch on the add form.
type modelState struct {
	target            endpointDigest
	tests             modelProbeOptions
	memory            modelMemory
	stored            modelMemory
	memoryErr         error
	auto, from        []string
	available         []string
	latest, reasoning map[string]bool
	free              map[string]bool // Only a vendor's own free flag counts for rules.
	vendor            map[string]bool
	noAPI, autoNoAPI  map[string]bool
	offered           map[string]bool
	originals         map[string]string
	unavailable       map[string]bool
	presentation      map[string]modelPresentation
	protocols         []widgets.NamedValue
	apis              map[string]string
	images            map[string]bool
	listedAt          time.Time
}

func makerOf(id, name string) string {
	if icon := agent.ModelIcon(id); icon != "" {
		return icon
	}
	return agent.ModelIcon(name)
}

func (p *ProviderInfo) attachModelState(s *provider.Provider, cfg *settings.Settings, list provider.Listing) {
	available := list.Available
	st := &modelState{
		protocols: modelProtocolOptions(s), apis: cfg.ModelAPIs, images: cfg.ModelImages,
		stored: modelMemory{Picks: s.Models, Rules: s.Match, Hand: s.ByHand, Away: s.Delisted, Since: s.DelistedAt},
		auto:   s.AutoInclude, from: s.PickedFrom, originals: s.ModelIDs(),
		vendor:    make(map[string]bool, len(available)),
		available: make([]string, 0, len(available)),
		free:      make(map[string]bool),
	}
	if s.Account == nil {
		st.target = modelTargetDigest(s)
	}
	st.tests = modelProbeOptionsFor(s, available)
	st.memory, st.memoryErr = readModelMemory(s)
	p.modelState = st
	if s.ID != "" {
		st.listedAt, _ = s.Listed()
	}
	p.refreshOnly = s.Account != nil || s.IsPlugin() || s.DecideOnly()
	p.listing = ""
	if s.Unlisted {
		p.listing = "only"
	} else if s.HideGrouped {
		p.listing = "grouped"
	}
	p.makers = make(map[string]string, len(p.AllModels))
	p.hand = modelIDSet(st.memory.Hand)
	for _, id := range s.ByHand {
		p.hand[id] = true
	}
	p.away = modelIDSet(s.Delisted)
	p.free = make(map[string]bool)
	// Never reconstruct a preset from a filter. Magpie's actual offer can
	// include account models, provider-specific caps and subscription rules.
	st.offered = p.Allowed
	for _, m := range s.FreeOf(cfg, available) {
		p.free[m.ID] = true
	}
	var reset map[string]provider.Protocol
	st.latest = make(map[string]bool)
	for _, m := range s.BestOf(available) {
		st.latest[m.ID] = true
	}
	// Read the same capability signals as Magpie's Entry from this
	// snapshot. Calling Thinks per row would rebuild the provider list.
	st.reasoning = make(map[string]bool)
	recordReasoning := func(m catalog.Model) {
		ref := s.ID + "/" + m.ID
		if cfg.ModelReasonless[ref] {
			return
		}
		if m.Reasoning || m.AlwaysThinks || len(s.Sayable(m.ID, cfg.ModelEffortOverrides[ref])) != 0 ||
			len(s.Sayable(m.ID, cfg.ModelEfforts[ref])) != 0 || catalog.Thinks(m.ID) {
			st.reasoning[m.ID] = true
		} else if levels, ok := catalog.CodexLevels(m.Codex); ok && (len(levels) > 0 || s.IsRemoteMagpie()) {
			st.reasoning[m.ID] = len(levels) > 0
		} else if len(s.ListedEfforts(m)) > 0 {
			st.reasoning[m.ID] = true
		}
	}
	for _, m := range available {
		recordReasoning(m)
		ref := s.ID + "/" + m.ID
		if cfg.ModelAPIs[ref] != "" {
			if reset == nil {
				reset = map[string]provider.Protocol{}
			}
			reset[m.ID] = ""
		}
		st.vendor[m.ID] = true
		st.available = append(st.available, m.ID)
		if m.Free {
			st.free[m.ID] = true
		}
		p.makers[m.ID] = makerOf(m.ID, m.Name)
	}
	// Magpie supplies its own inferred levels for explicit IDs missing
	// from the vendor list. Keep those entries out of vendor selection.
	for _, m := range list.Exposed {
		if !st.vendor[m.ID] {
			recordReasoning(m)
		}
	}
	seen := modelIDSet(modelIDs(p.AllModels))
	for _, id := range p.picks {
		if !st.vendor[id] && p.Allowed[id] {
			p.hand[id] = true
		} else if !st.vendor[id] && !p.noAPI[id] && s.Account != nil {
			if st.unavailable == nil {
				st.unavailable = map[string]bool{}
			}
			st.unavailable[id] = true
			p.away[id] = true
		}
	}
	// A pick filtered out by a subscription's own list still belongs to
	// the user. It is different from an ID explicitly added by hand.
	for _, ids := range [][]string{p.picks, s.Delisted, st.memory.Hand, st.memory.Away} {
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				p.AllModels = append(p.AllModels, widgets.Item{ID: id, Name: widgets.Fallback(cfg.ModelNames[p.ID+"/"+id], id)})
				recordReasoning(catalog.Model{ID: id})
			}
			if !st.vendor[id] {
				p.makers[id] = makerOf(id, "")
			}
		}
	}
	st.presentation = p.presentation(available)
	st.noAPI = p.noAPI
	// An explicit protocol may be the only reason a model is usable.
	// Ask Magpie what Auto would do before returning to the UI thread.
	if len(reset) > 0 {
		auto := s.WithModelAPIs(reset)
		blocked := auto.NoAPIListed()
		st.autoNoAPI = map[string]bool{}
		for id := range reset {
			st.autoNoAPI[id] = blocked(id, s.ListedAPIs(id))
		}
	}
	if !s.Picking() {
		for _, id := range st.memory.Away {
			if !st.vendor[id] {
				p.away[id] = true
			}
		}
	}
}

func (p ProviderInfo) sameModelState(other ProviderInfo) bool {
	a, b := p.modelState, other.modelState
	if a == nil || b == nil {
		return a == b
	}
	return a.target == b.target && p.media.sameBase(other.media) && p.listing == other.listing && a.stored.equal(b.stored) &&
		a.memory.equal(b.memory) && slices.Equal(a.auto, b.auto) &&
		slices.Equal(a.from, b.from) && maps.Equal(a.originals, b.originals) && maps.Equal(a.vendor, b.vendor)
}

// Every change replaces slices/maps in view. The loaded ProviderInfo and
// a clone sent to a background request therefore stay immutable.
type providerModelDraft struct {
	base, view     ProviderInfo
	selection      modelMemory
	initial        modelMemory
	restore        *modelState // exact stored selection before a reversible edit
	revision       uint64
	disableAuto    bool
	added, missing []string
	fetched        []catalog.Model
	partitions     *modelPublication // immutable, service-specific list as previewed
	newTarget      endpointDigest
	included       map[string]bool
	excluded       map[string]bool // user exclusions survive a second preview
}

func newProviderModelDraft(p ProviderInfo) *providerModelDraft {
	if p.Mode == "" {
		p.Mode = "listed"
	}
	d := &providerModelDraft{base: p, view: p}
	if s := p.modelState; s != nil {
		d.selection = s.memory
		if p.Mode == "selected" || len(s.stored.Picks)+len(s.stored.Rules) > 0 || len(s.stored.Away) > 0 {
			d.selection = s.stored
			d.selection.Picks = p.picks
			d.selection.Previous = s.memory.Previous
		}
	} else {
		d.selection.Picks, d.selection.Rules = p.picks, p.patterns
		d.view.modelState = &modelState{vendor: make(map[string]bool), free: p.free}
		for _, m := range p.AllModels {
			d.view.modelState.vendor[m.ID] = true
			d.view.modelState.available = append(d.view.modelState.available, m.ID)
		}
		d.view.modelState.offered = modelIDSet(modelIDs(p.Models))
	}
	d.selection.Hand = slices.Sorted(maps.Keys(p.hand))
	d.initial = d.selection
	return d
}

func (d *providerModelDraft) clone() *providerModelDraft {
	next := *d
	next.excluded = maps.Clone(d.excluded)
	next.included = maps.Clone(d.included)
	next.view.preferences = maps.Clone(d.view.preferences)
	next.view.media = d.view.media.clone()
	return &next
}

func (d *providerModelDraft) dirty() bool {
	return d.disableAuto || len(d.view.preferences) != 0 || d.view.media.dirty() || d.fetched != nil || d.view.Mode != d.base.Mode || d.view.listing != d.base.listing || d.revision > 0 && !d.selection.equal(d.initial)
}

func (d *providerModelDraft) setListing(listing string) {
	if d.view.listing == listing {
		return
	}
	d.view.listing = listing
	d.revision++
}

func (st *modelState) matches(id string, patterns []string) map[string]bool {
	avail := make([]catalog.Model, len(st.available))
	for i, model := range st.available {
		avail[i] = catalog.Model{ID: model, Free: st.free[model]}
	}
	source := provider.Provider{ID: id, Match: patterns}
	return modelIDSet(source.MatchedOf(avail, nil))
}

func (d *providerModelDraft) rebuild() {
	d.revision++
	p := &d.view
	st := p.modelState
	p.hand = modelIDSet(d.selection.Hand)
	p.away = modelIDSet(d.selection.Away)
	for id := range st.unavailable {
		if !p.hand[id] {
			p.away[id] = true
		}
	}
	rules, matched := p.patterns, p.matched
	p.picks, p.patterns = nil, nil
	p.matched = map[string]bool{}
	p.Allowed = map[string]bool{}
	switch p.Mode {
	case "listed", "best", "free":
		maps.Copy(p.Allowed, st.offered)
	case "selected":
		p.picks, p.patterns = d.selection.Picks, d.selection.Rules
		p.Allowed = modelIDSet(p.picks)
		if slices.Equal(rules, p.patterns) {
			p.matched = matched
		} else if len(p.patterns) > 0 {
			p.matched = st.matches(p.ID, p.patterns)
		}
		maps.Copy(p.Allowed, p.matched)
		// Magpie waits for the missing picks before it exposes even an
		// account-only model. Do not promote those IDs into Models.
		if len(p.picks)+len(p.patterns) > 0 {
			for id := range p.accountAdded {
				if st.vendor[id] {
					p.Allowed[id] = true
				}
			}
		}
	}
	if st.noAPI != nil {
		p.noAPI = st.noAPI
		if len(p.preferences) != 0 {
			p.noAPI = maps.Clone(st.noAPI)
		}
		for id, edit := range p.preferences {
			if edit.before.api == edit.after.api {
				continue
			}
			if edit.after.api == "" && st.autoNoAPI[id] {
				p.noAPI[id] = true
			} else {
				delete(p.noAPI, id)
			}
		}
	}
	for id := range p.noAPI {
		delete(p.Allowed, id)
	}
	for id := range p.away {
		delete(p.Allowed, id)
	}
	all := make([]widgets.Item, 0, len(p.AllModels))
	seen := make(map[string]bool, len(p.AllModels))
	for _, m := range p.AllModels {
		if st.vendor[m.ID] || p.hand[m.ID] || p.away[m.ID] || p.Allowed[m.ID] {
			all = append(all, m)
			seen[m.ID] = true
		}
	}
	newMakers := false
	for _, ids := range [][]string{p.picks, d.selection.Hand, d.selection.Away} {
		for _, id := range ids {
			if !seen[id] {
				all = append(all, widgets.Item{ID: id, Name: id})
				if !newMakers {
					newMakers = true
					p.makers = maps.Clone(p.makers)
					if p.makers == nil {
						p.makers = map[string]string{}
					}
				}
				p.makers[id] = makerOf(id, "")
				seen[id] = true
			}
		}
	}
	p.AllModels = all
	p.Models = make([]widgets.Item, 0, len(p.Allowed))
	for _, m := range all {
		if p.Allowed[m.ID] {
			p.Models = append(p.Models, m)
		}
	}
}

// Preserve imported records without reactivating dormant rules.
func (d *providerModelDraft) currentSelection() modelMemory {
	if d.view.Mode == "selected" {
		return d.selection
	}
	old := d.selection
	next := modelMemory{Hand: old.Hand, Previous: old.Previous}
	if d.hasSelection() {
		next.Previous = &old
	}
	for _, m := range d.view.Models {
		if !d.view.accountAdded[m.ID] {
			next.Picks = append(next.Picks, m.ID)
		}
	}
	return next
}

func (d *providerModelDraft) toggle(ids []string, on bool) {
	v := d.view
	if len(ids) == 0 {
		return
	}
	sel := d.currentSelection()
	changed := false
	if on {
		set := modelIDSet(sel.Picks)
		sel.Picks = slices.Grow(slices.Clone(sel.Picks), len(ids))
		for _, id := range ids {
			if id == "" || set[id] || v.fixedModel(id) {
				continue
			}
			sel.Picks = append(sel.Picks, id)
			set[id] = true
			changed = true
		}
	} else {
		remove := modelIDSet(ids)
		sel.Picks = slices.DeleteFunc(slices.Clone(sel.Picks), func(id string) bool {
			clear := remove[id] && v.Allowed[id] && !v.fixedModel(id)
			changed = changed || clear
			return clear
		})
	}
	if !changed {
		return
	}
	d.trackPicks(sel.Picks)
	d.selection = sel
	d.selected()
}

func (d *providerModelDraft) trackPicks(next []string) {
	if d.fetched == nil {
		return
	}
	was, now := modelIDSet(d.selection.Picks), modelIDSet(next)
	if d.excluded == nil {
		d.excluded = map[string]bool{}
	}
	for id := range was {
		if !now[id] {
			d.excluded[id] = true
			delete(d.included, id)
		}
	}
	for id := range now {
		if !was[id] {
			delete(d.excluded, id)
		}
	}
}

func (d *providerModelDraft) selected() {
	d.view.Mode = "selected"
	if !d.hasSelection() {
		d.view.Mode = "none"
		d.disableAuto = len(d.view.modelState.auto) != 0
	}
	d.rebuild()
}

func (d *providerModelDraft) addInput(input string) error {
	ids := widgets.SplitList(input)
	if len(ids) == 0 {
		return errors.New("请填写模型 ID")
	}
	next := d.currentSelection()
	picks := slices.Clone(next.Picks)
	seen := modelIDSet(picks)
	var known map[string]bool
	var typed []string
	for _, id := range ids {
		// A vendor or manually added ID may itself contain the gateway prefix.
		if own, ok := strings.CutPrefix(id, d.view.ID+"/"); ok && d.view.ID != "" {
			if known == nil {
				known = modelIDSet(modelIDs(d.view.AllModels))
			}
			if !known[id] && (known[own] || seen[own]) {
				id = own
			}
		}
		if d.view.accountAdded[id] {
			continue
		}
		if !seen[id] && !d.view.matched[id] {
			picks = append(picks, id)
			seen[id] = true
			typed = append(typed, id)
		} else if d.view.modelState.unavailable[id] && !d.view.hand[id] {
			// Recover an older pick typed before ByHand was recorded.
			typed = append(typed, id)
		}
	}
	if len(typed) == 0 {
		return errors.New("所填模型均已选择")
	}
	if err := d.view.validateModelIDs(picks, d.view.modelState.originals); err != nil {
		return err
	}
	// Explicit IDs survive a transient listing. Never expand Match into picks.
	next.Hand = distinctRefs(append(slices.Clone(next.Hand), typed...))
	next.Picks = picks
	next.Away = slices.DeleteFunc(slices.Clone(next.Away), func(id string) bool { return seen[id] })
	d.trackPicks(picks)
	d.selection = next
	d.selected()
	return nil
}

func (d *providerModelDraft) setRules(patterns []string) error {
	clean, err := provider.CleanPatterns(patterns)
	if err != nil {
		return fmt.Errorf("自动匹配条件无效，%w", err)
	}
	if !slices.Equal(clean, d.view.patterns) {
		d.selection = d.currentSelection()
		d.selection.Rules = clean
		d.selected()
	}
	return nil
}

func (d *providerModelDraft) remove(id string) {
	without := func(ids []string) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(m string) bool { return m == id })
	}
	d.trackPicks(without(d.selection.Picks))
	d.selection.Picks = without(d.selection.Picks)
	d.selection.Hand = without(d.selection.Hand)
	d.selection.Away = without(d.selection.Away)
	if d.view.Mode == "selected" {
		d.selected()
	} else {
		d.rebuild()
	}
}

func (d *providerModelDraft) applyNew(p *provider.Provider) error {
	if d.fetched != nil && d.newTarget != modelTargetDigest(p) {
		return core.ErrChanged
	}
	if err := d.checkPreferenceTargets(p); err != nil {
		return err
	}
	if _, err := d.applyWindows(p); err != nil {
		return err
	}
	if d.partitions != nil {
		// The form's proposed ID may belong to an existing provider. Seed
		// key restrictions from the preview without consulting that ID.
		blank := *p
		blank.ID = ""
		if d.partitions.mergeKeyModels(&blank) {
			p.AccountModels = blank.AccountModels
		}
	}
	return d.apply(p)
}

func (d *providerModelDraft) hasSelection() bool {
	return len(d.selection.Picks)+len(d.selection.Rules)+len(d.selection.Away) > 0
}

func (d *providerModelDraft) emptySelection() bool {
	return d.view.Mode == "selected" && !d.hasSelection()
}

func (d *providerModelDraft) apply(p *provider.Provider) error {
	mode := d.view.Mode
	switch mode {
	case "selected":
		if d.emptySelection() {
			return errors.New("请先选择模型")
		}
	case "none", "listed", "best", "free":
	default:
		return errors.New("请选择有效的模型范围")
	}
	if err := d.applyListing(p); err != nil {
		return err
	}
	p.NoModels, p.BestInFamily, p.FreeOnly = mode == "none", mode == "best", mode == "free"
	p.Models, p.Match, p.ByHand = nil, nil, nil
	p.DropAway()
	if mode == "selected" {
		p.Models, p.Match = slices.Clone(d.selection.Picks), slices.Clone(d.selection.Rules)
		p.Delisted, p.DelistedAt = append([]string{}, d.selection.Away...), d.selection.Since
		if len(p.Delisted) > 0 && len(p.Models) == 0 && p.DelistedAt.IsZero() {
			p.DelistedAt = time.Now()
		}
		chosen := modelIDSet(p.Models)
		for _, id := range d.selection.Hand {
			if chosen[id] {
				p.ByHand = append(p.ByHand, id)
			}
		}
	}
	return nil
}

func (d *providerModelDraft) applyListing(p *provider.Provider) error {
	if d.view.listing != "" && d.view.listing != "only" && d.view.listing != "grouped" {
		return core.ErrChanged
	}
	if err := d.view.media.apply(p); err != nil {
		return err
	}
	// Older configurations can carry both flags. Keep their exact values
	// unless the user changed the client list policy.
	if d.view.listing != d.base.listing {
		p.Unlisted, p.HideGrouped = d.view.listing == "only", d.view.listing == "grouped"
	}
	return nil
}

// save checks the original provider and list again, including changes made
// by another client while the editor was open.
func (d *providerModelDraft) save(ctx context.Context) error {
	if err := d.persist(ctx, false); err != nil {
		return err
	}
	_, err := joinModelPicks(d.base.ID, d.newPicks(d.base), nil)
	return err
}

// JoinPicks appends to client settings. Pass only new, explicit picks,
// excluding even the IDs Magpie inferred from a previous select-all.
func (d *providerModelDraft) newPicks(before ProviderInfo) []string {
	if d.view.Mode != "selected" || slices.Equal(before.picks, d.selection.Picks) {
		return nil
	}
	had := modelIDSet(before.picks)
	if d.fetched != nil {
		// AutoInclude can pin the newly fetched default list alongside
		// its matches. Neither came from an explicit user click.
		maps.Copy(had, d.view.modelState.offered)
	}
	var added []string
	for _, id := range d.selection.Picks {
		if !had[id] && !before.Allowed[id] && d.view.Allowed[id] && !d.included[id] && !d.view.accountAdded[id] {
			added = append(added, id)
		}
	}
	return added
}

// Use Magpie's JoinPicks rules, but read and append under one checked
// settings lock. An undo may have arrived while waiting for that lock.
func joinModelPicks(id string, added []string, updates <-chan *providerModelDraft) (bool, error) {
	if len(added) == 0 {
		return true, nil
	}
	p := provider.Provider{ID: id}
	refs := make([]string, len(added))
	for i, model := range added {
		refs[i] = id + "/" + p.ListedModelID(model)
	}
	unchanged := errors.New("skip client write")
	superseded := false
	err := settings.Edit(func(cfg *settings.Settings) error {
		changed := false
		for _, client := range cfg.PicksJoin {
			current, only := cfg.PickedModels[client]
			if !only {
				continue
			}
			next := slices.Concat(current, refs)
			slices.Sort(next)
			next = slices.Compact(next)
			if !slices.Equal(next, current) {
				cfg.PickedModels[client] = next
				changed = true
			}
		}
		superseded = len(updates) > 0
		if !changed || superseded {
			return unchanged
		}
		return nil
	})
	if err == unchanged {
		return !superseded, nil
	}
	if err != nil {
		return false, fmt.Errorf(i18n.T("模型已保存，未能同步客户端自选，%w"), err)
	}
	catalog.Touched()
	return true, nil
}

func (d *providerModelDraft) persist(ctx context.Context, selectionOnly bool) error {
	if d.emptySelection() {
		return errors.New("请先选择模型")
	}
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	p, err := d.base.checkedModelSource(ctx, selectionOnly)
	if err != nil {
		return err
	}
	return d.commitProvider(ctx, p, nil)
}
