package connections

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Like Magpie's modelsSeen, this is only a display preference. Keep it
// separate from picks, including when the cache is missing or unreadable.
type seenModels map[string][]string

func seenPath() string { return filepath.Join(settings.Dir(), "relayouter-models-seen.json") }

func readSeen() seenModels {
	seen, _ := filememo.ReadNow("relayouter.models-seen", seenPath(), func(raw []byte) (seenModels, error) {
		var entries seenModels
		err := json.Unmarshal(raw, &entries)
		return entries, err
	})
	return seen
}

func (changes seenModels) save(initial bool) {
	if len(changes) == 0 {
		return
	}
	path := seenPath()
	unlock, ok := filelock.Lock(path+".lock", time.Second)
	if !ok {
		return
	}
	defer unlock()
	all := seenModels{}
	raw, err := steady.ReadFile(path)
	if err == nil {
		if json.Unmarshal(raw, &all) != nil || all == nil {
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return
	}
	for id, ids := range changes {
		if _, known := all[id]; !initial || !known {
			all[id] = ids
		}
	}
	if raw, err = json.Marshal(all); err == nil && steady.WriteFile(path, raw, 0600) == nil {
		filememo.Look(path)
	}
}

func (st *modelState) ownID(id string) string {
	if original := st.originals[id]; original != "" {
		return original
	}
	return id
}

func (st *modelState) seenIDs(except map[string]bool) []string {
	ids := make([]string, 0, len(st.available))
	for _, id := range st.available {
		if !except[id] {
			ids = append(ids, st.ownID(id))
		}
	}
	return ids
}

func (p *ProviderInfo) readSeenModels(source *provider.Provider, seen, first seenModels) {
	st := p.modelState
	if st.listedAt.IsZero() || source.DecideOnly() {
		return
	}
	ids, ok := seen[p.ID]
	for _, old := range source.Was {
		if ok {
			break
		}
		ids, ok = seen[old]
	}
	if !ok {
		// On first use keep Magpie's seven-day recent models visible.
		ids = st.seenIDs(p.fresh)
	}
	if _, exists := seen[p.ID]; !exists {
		first[p.ID] = ids
	}
	st.seen = modelIDSet(ids)
	p.updateFresh()
}

func (p *ProviderInfo) updateFresh() {
	st := p.modelState
	if st.seen == nil {
		return
	}
	p.fresh = map[string]bool{}
	for _, id := range st.available {
		if !st.seen[st.ownID(id)] && !p.noAPI[id] && !p.hand[id] && !p.accountAdded[id] && !(p.Mode == "selected" && p.Allowed[id]) {
			p.fresh[id] = true
		}
	}
}

func (d *providerModelDraft) markSeen(id string) {
	st := d.view.modelState
	if st != nil && (d.partitions != nil && !d.partitions.builtin || !st.listedAt.IsZero()) {
		seenModels{id: st.seenIDs(nil)}.save(false)
	}
}

func modelFetchNote(count int, change *provider.ListChange, names []string) string {
	parts := []string{i18n.F("已读取 %d 个模型", count)}
	if len(names) > 0 {
		label := strings.Join(names[:min(3, len(names))], ", ")
		if len(names) > 3 {
			label += " " + i18n.F("另有 %d 个", len(names)-3)
		}
		parts = append(parts, i18n.T("新发现")+" "+label)
	} else if change != nil {
		if len(change.Added) > 0 {
			parts = append(parts, i18n.F("新增 %d 个模型", len(change.Added)))
		} else if len(change.Removed) == 0 {
			parts = append(parts, i18n.T("与上次相同"))
		}
	}
	if change != nil && len(change.Removed) > 0 {
		parts = append(parts, i18n.F("减少 %d 个模型", len(change.Removed)))
	}
	return strings.Join(parts, " · ")
}

func (d *providerModelDraft) fetchNote() string {
	var change *provider.ListChange
	if base := d.base.modelState; base != nil && !base.listedAt.IsZero() {
		change = &provider.ListChange{Added: d.added, Removed: d.missing}
	}
	var names []string
	for _, m := range d.view.AllModels {
		if d.view.fresh[m.ID] {
			names = append(names, d.view.chipLabel(m))
		}
	}
	note := modelFetchNote(len(d.fetched), change, names)
	if plan := d.partitions; plan != nil && plan.unread > 0 {
		note += " · " + i18n.F("%d/%d 把密钥未读，已保留上次的模型。", plan.unread, plan.keys)
	}
	return note
}
