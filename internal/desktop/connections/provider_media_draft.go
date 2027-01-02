package connections

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func savedMediaKinds(pid string) map[string]string {
	var kinds map[string]string
	for ref, kind := range settings.Ref().ModelKinds {
		if id, ok := strings.CutPrefix(ref, pid+"/"); ok {
			if kinds == nil {
				kinds = make(map[string]string)
			}
			kinds[id] = kind
		}
	}
	return kinds
}

func originalKinds(all []catalog.Model) map[string]string {
	native := make(map[string]string)
	for _, model := range all {
		switch {
		case model.Draws:
			native[model.ID] = provider.KindImage
		case model.Films:
			native[model.ID] = provider.KindVideo
		case model.Serves == provider.KindSpeech || model.Serves == provider.KindTranscription:
			native[model.ID] = model.Serves
		}
	}
	return native
}

func mediaOutput(kind string) bool {
	switch kind {
	case provider.KindImage, provider.KindVideo, provider.KindSpeech, provider.KindTranscription:
		return true
	}
	return false
}

func (m providerMedia) currentKind(id string) string {
	if kind, ok := m.kinds[id]; ok {
		return kind
	}
	return m.baseKinds[id]
}

func (m *providerMedia) setKind(id, kind string) {
	if !m.marksKinds || id == "" || id == "*" || kind != "" && !mediaOutput(kind) {
		return
	}
	if m.kinds == nil {
		m.kinds = make(map[string]string)
	}
	if m.baseKinds[id] == kind {
		delete(m.kinds, id)
	} else {
		m.kinds[id] = kind
	}
	m.regroup()
}

// Always rebuild from the unedited groups. Undoing a change restores its
// original label, position and visibility, even after a second fetch.
func (m *providerMedia) regroup() {
	if !m.hasKindEdits() && len(m.added) == 0 {
		m.groups = m.listed
		return
	}
	m.groups = make(map[string][]widgets.Item)
	moved := make(map[string]bool)
	for _, section := range mediaKinds {
		for _, item := range m.listed[section.kind] {
			target := section.kind
			if kind, changed := m.kinds[item.ID]; changed && mediaOutput(target) {
				if moved[item.ID] {
					continue
				}
				moved[item.ID] = true
				target = widgets.Fallback(kind, widgets.Fallback(m.autoKinds[item.ID], target))
			}
			m.groups[target] = append(m.groups[target], item)
		}
	}
	// Keep changed models accessible even if a later fetch drops them.
	// A pending reset to Auto uses the last saved group until then.
	for _, id := range slices.Sorted(maps.Keys(m.kinds)) {
		if kind := widgets.Fallback(m.kinds[id], m.baseKinds[id]); mediaOutput(kind) && !moved[id] {
			m.groups[kind] = append(m.groups[kind], widgets.Item{ID: id})
		}
	}
	for _, id := range m.added {
		if !m.has(gateway.KindDecision, id) {
			m.groups[gateway.KindDecision] = append(m.groups[gateway.KindDecision], widgets.Item{ID: id})
		}
	}
}

func (m providerMedia) has(kind, id string) bool {
	return slices.ContainsFunc(m.groups[kind], func(item widgets.Item) bool { return item.ID == id })
}

// Reject edits whose model disappeared on a subsequent fetch before the
// provider's live catalog (or a new provider's ID) can be published.
func (d *providerModelDraft) checkMediaTargets(p *provider.Provider) error {
	m := d.view.media
	if len(m.added) > 0 && !takesDecisionIDs(p) {
		return core.ErrChanged
	}
	if !m.hasKindEdits() {
		return nil
	}
	listed := make(map[string]bool)
	if d.fetched != nil {
		for _, model := range d.fetched {
			listed[model.ID] = true
		}
	} else {
		for _, group := range m.listed {
			for _, item := range group {
				listed[item.ID] = true
			}
		}
	}
	for id, kind := range m.kinds {
		if kind == "" {
			continue
		}
		if !p.MarksKinds() {
			return core.ErrChanged
		}
		if !listed[id] && !d.view.Allowed[id] && (d.view.modelState == nil || !d.view.modelState.vendor[id]) {
			return errors.New(i18n.F("模型 %s 已不在列表中，请恢复该模型或撤销它的设置", id))
		}
	}
	return nil
}

// Prepare the patch before taking the settings lock. Consult only the
// snapshot. Leave unrelated preferences on the same model intact.
func (m providerMedia) mergePrefs(pid string, cfg *settings.Settings, prefs map[string]provider.ModelPref) error {
	if !m.hasKindEdits() {
		return nil
	}
	if !m.marksKinds || cfg == nil || prefs == nil {
		return core.ErrChanged
	}
	for id, kind := range m.kinds {
		if id == "" || id == "*" || kind != "" && !mediaOutput(kind) || cfg.ModelKinds[pid+"/"+id] != m.baseKinds[id] {
			return core.ErrChanged
		}
		if prev := prefs[id].Kind; prev != nil && *prev != kind {
			return core.ErrChanged
		}
	}
	for id, kind := range m.kinds {
		pref := prefs[id]
		pref.Kind = &kind
		prefs[id] = pref
	}
	return nil
}

// Matches Magpie's OpenAIDecisionModels eligibility without reading a
// provider's saved catalog for an unfinished form with the same ID.
func takesDecisionIDs(p *provider.Provider) bool {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() || p.IsAzure() || p.IsVertex() {
		return false
	}
	if p.Decides() {
		return p.DecideVia() == provider.ViaOpenAI
	}
	return p.Decisions != "" || provider.HostOf(p.Base(provider.Chat)) == "api.openai.com"
}

func (e modelEditor) mediaCount() int {
	n := e.draft.view.media.count()
	if e.creating == nil || e.draft.fetched != nil || len(e.draft.view.media.groups[gateway.KindDecision]) != 0 {
		return n
	}
	p := e.mediaTarget()
	if takesDecisionIDs(&p) {
		n++ // default OpenAI Decisions model, available even before fetching
	}
	return n
}

func (e modelEditor) mediaTarget() provider.Provider {
	v := e.creating
	p := *v.before
	p.ID = ""
	for _, field := range v.fields {
		if field.private && !field.replace {
			continue
		}
		switch field.api {
		case "chat":
			p.Chat = v.addressURL(field)
		case "responses":
			p.Responses = v.addressURL(field)
		case "decide":
			p.Decide = v.addressURL(field)
		case "decisions":
			p.Decisions = v.addressURL(field)
		}
	}
	return p
}

func (m *providerMedia) appendDecisions(ids []string) {
	for _, id := range ids {
		if !m.has(gateway.KindDecision, id) && !slices.Contains(m.added, id) {
			m.added = append(m.added, id)
		}
		// Typing an unticked ID checks it again without duplicating it.
		m.setVisible(mediaKey{mediaAPIs, id}, true)
	}
	m.regroup()
}
