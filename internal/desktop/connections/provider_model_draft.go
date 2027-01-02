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
)

// The provider catalog is a read-only UI projection. Keep credentials and
// private endpoints out of it, including during a fetch on the add form.
type modelState struct {
	target           endpointDigest
	tests            modelProbeOptions
	memory           modelMemory
	stored           modelMemory
	memoryErr        error
	auto, from       []string
	available        []string
	free             map[string]bool // Only a vendor's own free flag counts for rules.
	vendor           map[string]bool
	seen             map[string]bool
	noAPI, autoNoAPI map[string]bool
	listed, best     []string
	originals        map[string]string
	unavailable      map[string]bool
	presentation     map[string]modelPresentation
	protocols        []widgets.NamedValue
	apis             map[string]string
	images           map[string]bool
	listedAt         time.Time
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
	// Let Magpie calculate the capped lists (including exceptions such as
	// remote providers and additional account picks) outside the UI thread.
	q := *s
	q.Models, q.Match, q.Delisted = nil, nil, nil
	q.NoModels, q.BestInFamily, q.FreeOnly = false, false, false
	listed := list.Exposed
	if p.Mode != "listed" {
		listed = q.ExposedOf(available)
	}
	for _, m := range listed {
		st.listed = append(st.listed, m.ID)
	}
	for _, m := range list.Newest {
		st.best = append(st.best, m.ID)
	}
	for _, m := range q.FreeOf(cfg, available) {
		p.free[m.ID] = true
	}
	var reset map[string]provider.Protocol
	for _, m := range available {
		if len(cfg.ModelAPIs) > 0 && cfg.ModelAPIs[s.ID+"/"+m.ID] != "" {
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
	revision       uint64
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
		d.view.modelState.listed = modelIDs(p.Models)
	}
	d.selection.Hand = slices.Sorted(maps.Keys(p.hand))
	if p.Mode != "selected" {
		d.recheckParked()
	}
	d.initial = d.selection
	return d
}

// Parked lists can outlive several refreshes. Normalize both directions
// before drawing them or sending them to SavePicks. In particular, saving
// a last missing ID as a pick would implicitly select the vendor defaults.
func (d *providerModelDraft) recheckParked() {
	s, st := &d.selection, d.view.modelState
	hand := modelIDSet(s.Hand)
	gone := modelIDSet(st.stored.Away)
	known := d.fetched != nil || !st.listedAt.IsZero()
	var picks, away []string
	for _, id := range s.Picks {
		if (known || gone[id]) && !st.vendor[id] && !hand[id] && !d.view.accountAdded[id] {
			away = append(away, id)
		} else {
			picks = append(picks, id)
		}
	}
	for _, id := range s.Away {
		if st.vendor[id] {
			picks = append(picks, id)
		} else {
			away = append(away, id)
		}
	}
	s.Picks, s.Away = distinctRefs(picks), distinctRefs(away)
	if len(s.Picks) != 0 || len(s.Away) == 0 {
		s.Since = time.Time{}
	}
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
	return len(d.view.preferences) != 0 || d.view.media.dirty() || d.fetched != nil || d.view.Mode != d.base.Mode || d.view.listing != d.base.listing || d.revision > 0 && !d.selection.equal(d.initial)
}

func (d *providerModelDraft) mode(mode string) {
	if d.view.Mode == mode {
		return
	}
	if mode == "selected" {
		d.recheckParked()
		d.selection.Since = time.Time{}
	}
	d.view.Mode = mode
	d.rebuild()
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
	case "listed":
		p.Allowed = modelIDSet(st.listed)
	case "best":
		p.Allowed = modelIDSet(st.best)
	case "free":
		p.Allowed = maps.Clone(p.free)
		if p.Allowed == nil {
			p.Allowed = map[string]bool{}
		}
	case "selected":
		p.picks, p.patterns = d.selection.Picks, d.selection.Rules
		p.Allowed = modelIDSet(p.picks)
		if slices.Equal(rules, p.patterns) {
			p.matched = matched
		} else if len(p.patterns) > 0 {
			p.matched = st.matches(p.ID, p.patterns)
		}
		maps.Copy(p.Allowed, p.matched)
	}
	if p.Mode != "none" {
		for id := range p.accountAdded {
			p.Allowed[id] = true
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
	p.updateFresh()
	p.Models = make([]widgets.Item, 0, len(p.Allowed))
	for _, m := range all {
		if p.Allowed[m.ID] {
			p.Models = append(p.Models, m)
		}
	}
}

// Begin with the active scope and keep the old custom selection available
// for an explicit restore. A dormant rule must never make a chip read-only.
func (d *providerModelDraft) fromOffer(keep bool) modelMemory {
	old := d.selection
	next := modelMemory{Hand: old.Hand, Previous: old.Previous}
	if d.hasSelection() {
		next.Previous = &old
	}
	if keep {
		for _, m := range d.view.Models {
			if !d.view.accountAdded[m.ID] {
				next.Picks = append(next.Picks, m.ID)
			}
		}
	}
	return next
}

func (d *providerModelDraft) toggle(ids []string, on bool) {
	d.toggleFrom(ids, on, len(ids) == 1)
}

func (d *providerModelDraft) toggleBatch(ids []string, on bool) {
	d.toggleFrom(ids, on, false)
}

func (d *providerModelDraft) toggleFrom(ids []string, on, single bool) {
	v := d.view
	if len(ids) == 0 {
		return
	}
	sel := d.selection
	if v.Mode != "selected" {
		// Magpie picks a dashed chip alone. Clicking an unserved ID adds
		// it to the current offer, as do edits of a filtered batch.
		sel = d.fromOffer(!on || !single || !v.Allowed[ids[0]])
	}
	changed := false
	set := modelIDSet(sel.Picks)
	if on {
		sel.Picks = slices.Grow(slices.Clone(sel.Picks), len(ids))
		for _, id := range ids {
			if id == "" || set[id] || v.matched[id] || v.noAPI[id] || v.away[id] || v.accountAdded[id] {
				continue
			}
			sel.Picks = append(sel.Picks, id)
			set[id] = true
			changed = true
		}
	} else {
		remove := modelIDSet(ids)
		sel.Picks = slices.DeleteFunc(slices.Clone(sel.Picks), func(id string) bool {
			clear := remove[id] && v.Allowed[id] && !v.accountAdded[id] && !v.matched[id]
			changed = changed || clear
			return clear
		})
		if changed && len(sel.Picks)+len(sel.Rules)+len(sel.Away) == 0 && len(v.accountAdded) > 0 {
			for _, m := range v.Models {
				if v.accountAdded[m.ID] {
					sel.Picks = append(sel.Picks, m.ID)
				}
			}
		}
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

func (d *providerModelDraft) restorePrevious() {
	if prev := d.selection.Previous; prev != nil {
		current := d.selection
		current.Previous = nil
		// Rotate through earlier sets without modifying a shared snapshot.
		// This also lets the user come back to the current set.
		head := *prev
		tail := &head
		for tail.Previous != nil {
			copy := *tail.Previous
			tail.Previous = &copy
			tail = &copy
		}
		tail.Previous = &current
		d.selection = head
		d.recheckParked()
		d.included, d.excluded = nil, nil
		d.selected()
	}
}

func (d *providerModelDraft) selected() {
	d.view.Mode = "selected"
	if !d.hasSelection() {
		d.view.Mode = "none"
	}
	d.rebuild()
}

func (d *providerModelDraft) add(ids []string) error {
	if len(ids) == 0 {
		return errors.New("请填写模型 ID")
	}
	old := d.selection
	next := old
	fromDefaults := d.view.Mode != "selected"
	if fromDefaults {
		next = d.fromOffer(true)
	}
	picks := slices.Clone(next.Picks)
	seen := modelIDSet(picks)
	var typed []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if own, ok := strings.CutPrefix(id, d.view.ID+"/"); ok && d.view.ID != "" && !d.view.modelState.vendor[id] && (seen[own] || d.view.modelState.vendor[own]) {
			id = own
		}
		if id != "" && !seen[id] && !d.view.matched[id] {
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
	// A typed ID can appear in a transient preview but be absent again
	// by the next one. Record the explicit intent before reclassifying.
	next.Hand = append(slices.Clone(next.Hand), typed...)
	d.selection = next
	if err := d.replace(picks, next.Rules); err != nil {
		d.selection = old
		return err
	}
	return nil
}

func (d *providerModelDraft) replace(ids, patterns []string) error {
	clean, err := provider.CleanPatterns(patterns)
	if err != nil {
		return fmt.Errorf("自动匹配条件无效，%w", err)
	}
	st := d.view.modelState
	if err := d.view.validateModelIDs(ids, st.originals); err != nil {
		return err
	}
	ids = distinctRefs(ids)
	hand := modelIDSet(d.selection.Hand)
	old := modelIDSet(d.selection.Picks)
	for _, id := range ids {
		if !st.vendor[id] && !old[id] {
			hand[id] = true
		}
	}
	d.selection.Hand = slices.Sorted(maps.Keys(hand))
	d.trackPicks(ids)
	d.selection.Picks, d.selection.Rules = ids, clean
	chosen := modelIDSet(ids)
	d.selection.Away = slices.DeleteFunc(slices.Clone(d.selection.Away), func(id string) bool { return chosen[id] })
	d.selected()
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
	// An empty Selected-only tab is an unfinished choice. Only an explicit
	// bulk clear or the Usage-only mode should turn off a working provider.
	if d.emptySelection() {
		return errors.New("请先选择模型")
	}
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	p, err := d.base.currentModels(ctx)
	if err != nil {
		return err
	}
	if st := d.base.modelState; st != nil && st.memoryErr != nil {
		return st.memoryErr
	}
	if d.view.Mode == "selected" {
		if err := d.base.validateModelIDs(d.selection.Picks, p.ModelIDs()); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.commit(ctx, p)
}
