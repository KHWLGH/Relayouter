package connections

import (
	"maps"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Magpie stores image and video visibility separately. Embeddings, rerank,
// speech and Decisions share a single list, even if an ID serves two APIs.
const (
	mediaImages = iota
	mediaVideos
	mediaAPIs
)

var mediaKinds = []struct {
	kind, title, path string
	field             int
}{
	{provider.KindImage, "图像生成", "/v1/images/generations", mediaImages},
	{provider.KindVideo, "视频生成", "/v1/videos", mediaVideos},
	{catalog.ServesEmbedding, "嵌入模型", "/v1/embeddings", mediaAPIs},
	{catalog.ServesRerank, "重排模型", "/v1/rerank", mediaAPIs},
	{catalog.ServesTranscription, "语音转文字", "/v1/audio/transcriptions", mediaAPIs},
	{catalog.ServesSpeech, "文字转语音", "/v1/audio/speech", mediaAPIs},
	{gateway.KindDecision, "决策模型列表", "/v1/decisions", mediaAPIs},
}

type mediaKey struct {
	field int
	id    string
}

// Models come and go on refresh. Keep the original lists, including IDs
// missing from the catalog, and record only explicit edits against them.
type providerMedia struct {
	groups  map[string][]widgets.Item
	base    [3][]string
	hidden  map[mediaKey]bool
	changes map[mediaKey]bool // new hidden state, copied when a sheet opens

	// Immutable catalog before applying the two editable overlays. A model
	// may also be a chat model or a decision model under the same ID.
	listed      map[string][]widgets.Item
	marksKinds  bool
	baseKinds   map[string]string
	autoKinds   map[string]string
	kinds       map[string]string
	decisionIDs []string
	added       []string
}

func (m providerMedia) count() int {
	n := 0
	for _, items := range m.groups {
		n += len(items)
	}
	return n
}

func (m providerMedia) changedListing() bool { return len(m.changes) != 0 || len(m.added) != 0 }
func (m providerMedia) hasKindEdits() bool   { return len(m.kinds) != 0 }
func (m providerMedia) dirty() bool          { return m.changedListing() || m.hasKindEdits() }

func (m providerMedia) clone() providerMedia {
	m.changes = maps.Clone(m.changes)
	m.kinds = maps.Clone(m.kinds)
	m.added = slices.Clone(m.added)
	return m
}

func (m providerMedia) sameEdits(other providerMedia) bool {
	return maps.Equal(m.changes, other.changes) && maps.Equal(m.kinds, other.kinds) && slices.Equal(m.added, other.added)
}

func (m providerMedia) sameBase(other providerMedia) bool {
	for i, ids := range m.base {
		if !slices.Equal(ids, other.base[i]) {
			return false
		}
	}
	return slices.Equal(m.decisionIDs, other.decisionIDs) && m.marksKinds == other.marksKinds &&
		maps.Equal(m.baseKinds, other.baseKinds) && maps.EqualFunc(m.listed, other.listed, slices.Equal[[]widgets.Item])
}

// Use the same catalogs as Magpie's provider editor, including models which
// have already been hidden, plugin-only models and manual kind overrides.
func readProviderMedia(p *provider.Provider, available []catalog.Model) providerMedia {
	m := providerMedia{
		base:        [3][]string{p.HiddenDrawers, p.HiddenVideomakers, p.HiddenAPIModels},
		groups:      make(map[string][]widgets.Item),
		decisionIDs: p.DecisionIDs, marksKinds: p.MarksKinds(),
	}
	for field, ids := range m.base {
		for _, id := range ids {
			if m.hidden == nil {
				m.hidden = make(map[mediaKey]bool)
			}
			m.hidden[mediaKey{field, id}] = true
		}
	}
	add := func(kind string, model catalog.Model) {
		m.groups[kind] = append(m.groups[kind], widgets.Item{ID: model.ID, Name: model.Name})
	}
	avail := func() []catalog.Model { return available }
	for _, model := range gateway.DrawersOf(*p, avail) {
		add(provider.KindImage, model)
	}
	for _, model := range gateway.VideomakersOf(*p, avail) {
		add(provider.KindVideo, model)
	}
	for _, kind := range []string{catalog.ServesEmbedding, catalog.ServesRerank} {
		for _, model := range gateway.RetrievalModels(*p, kind) {
			add(kind, model)
		}
	}
	for _, model := range p.AudioModelsWithAvailable(available) {
		add(model.Serves, model)
	}
	for _, id := range p.OpenAIDecisionModels() {
		add(gateway.KindDecision, catalog.Model{ID: id})
	}
	if m.marksKinds && p.ID != "" {
		m.baseKinds = savedMediaKinds(p.ID)
		if len(m.baseKinds) != 0 {
			all, _ := catalog.LiveAll(p.ID)
			m.autoKinds = originalKinds(all)
		}
	}
	m.listed = m.groups
	return m
}

// ListAll hasn't been published yet. Classify the fetched entries directly,
// without writing the live cache or reading another provider's list on Add.
func (m providerMedia) refreshed(p *provider.Provider, fetched []catalog.Model) providerMedia {
	// Keep built-in models (e.g. DeepSeek audio) even when /models lists
	// only chat. An empty ID excludes the previous live cache.
	preset := *p
	preset.ID = ""
	builtin := readProviderMedia(&preset, nil)
	if m.groups == nil {
		m.base, m.hidden, m.decisionIDs = builtin.base, builtin.hidden, builtin.decisionIDs
	}
	m = m.clone()
	m.marksKinds = p.MarksKinds()
	m.groups = builtin.groups
	seen := map[[2]string]bool{}
	for kind, items := range m.groups {
		for _, item := range items {
			seen[[2]string{kind, item.ID}] = true
		}
	}
	add := func(kind, id, name string) {
		key := [2]string{kind, id}
		if !seen[key] {
			seen[key] = true
			m.groups[kind] = append(m.groups[kind], widgets.Item{ID: id, Name: name})
		}
	}
	decisions := len(m.groups[gateway.KindDecision]) != 0
	if p.ID != "" && p.MarksKinds() {
		m.baseKinds = savedMediaKinds(p.ID)
	} else {
		m.baseKinds = nil
	}
	m.autoKinds = originalKinds(fetched)
	// A vendor may still list a manually classified model as chat. Its
	// override lives under the local ID, even though ListAll returned
	// the vendor ID. Resolve mappings once, including for a reset to Auto.
	local := make(map[string]string)
	if p.ID != "" {
		for alias, original := range p.ModelIDs() {
			local[original] = alias
			if native := m.autoKinds[original]; native != "" {
				m.autoKinds[alias] = native
			}
		}
	}
	for _, model := range fetched {
		if model.Decides && decisions {
			add(gateway.KindDecision, model.ID, model.Name)
		}
		id := model.ID
		if alias := local[id]; alias != "" && (model.Films || model.Serves == provider.KindSpeech || model.Serves == provider.KindTranscription || mediaOutput(m.baseKinds[alias])) {
			id = alias
		}
		kind := model.Serves
		switch {
		case model.Draws:
			kind = provider.KindImage
		case model.Films:
			kind = provider.KindVideo
		}
		if len(m.baseKinds) != 0 && kind != catalog.ServesEmbedding && kind != catalog.ServesRerank {
			switch override := m.baseKinds[id]; override {
			case provider.KindImage, provider.KindVideo, provider.KindSpeech, provider.KindTranscription:
				kind = override
			}
		}
		if kind != "" {
			add(kind, id, model.Name)
		}
	}
	m.listed = m.groups
	m.regroup()
	return m
}

func (m providerMedia) visible(key mediaKey) bool {
	if hidden, ok := m.changes[key]; ok {
		return !hidden
	}
	return !m.hidden[key]
}

func (m *providerMedia) setVisible(key mediaKey, visible bool) {
	hidden := !visible
	if hidden == m.hidden[key] {
		delete(m.changes, key)
		return
	}
	if m.changes == nil {
		m.changes = make(map[mediaKey]bool)
	}
	m.changes[key] = hidden
}

func (m providerMedia) apply(p *provider.Provider) error {
	if !m.changedListing() {
		return nil
	}
	if len(m.added) != 0 && (!slices.Equal(p.DecisionIDs, m.decisionIDs) || !takesDecisionIDs(p)) {
		return core.ErrChanged
	}
	fields := [...]*[]string{&p.HiddenDrawers, &p.HiddenVideomakers, &p.HiddenAPIModels}
	var changed [3]bool
	var added [3][]string
	for key, hidden := range m.changes {
		changed[key.field] = true
		if hidden {
			added[key.field] = append(added[key.field], key.id)
		}
	}
	// Validate every affected field before changing even the first one.
	for i, field := range fields {
		if changed[i] && !slices.Equal(*field, m.base[i]) {
			return core.ErrChanged
		}
	}
	for i, field := range fields {
		if !changed[i] {
			continue
		}
		ids := slices.DeleteFunc(slices.Clone(*field), func(id string) bool {
			hidden, changed := m.changes[mediaKey{i, id}]
			return changed && !hidden
		})
		slices.Sort(added[i])
		*field = append(ids, added[i]...)
	}
	if len(m.added) != 0 {
		p.DecisionIDs = append(slices.Clone(m.decisionIDs), m.added...)
	}
	return nil
}
