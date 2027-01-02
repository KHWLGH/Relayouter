package connections

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Magpie treats a non-empty Models or Match as active, even with a default
// mode set. Park inactive IDs and rules outside providers.json. Keep hand
// entries here too so unchecking an unlisted ID is not the same as deleting
// it. Credentials, endpoints, and runtime model lists are never serialized.
type modelMemory struct {
	Picks []string  `json:"picks,omitempty"`
	Rules []string  `json:"match,omitempty"`
	Hand  []string  `json:"manual,omitempty"`
	Away  []string  `json:"delisted,omitempty"`
	Since time.Time `json:"delistedAt,omitzero"`
}

func (m modelMemory) equal(other modelMemory) bool {
	return slices.Equal(m.Picks, other.Picks) && slices.Equal(m.Rules, other.Rules) &&
		slices.Equal(m.Hand, other.Hand) && slices.Equal(m.Away, other.Away) && m.Since.Equal(other.Since)
}

func memoryPath() string { return filepath.Join(settings.Dir(), "relayouter-models.json") }

type modelMemories map[string]modelMemory

func readModelMemories() (modelMemories, error) {
	data, err := filememo.ReadNow("relayouter.model-memory", memoryPath(), func(raw []byte) (modelMemories, error) {
		var entries modelMemories
		err := json.Unmarshal(raw, &entries)
		return entries, err
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || data == nil {
		return nil, errors.New("无法读取模型选择记录，请检查 relayouter-models.json")
	}
	return data, nil
}

func (mm modelMemories) remembered(p *provider.Provider) modelMemory {
	if m, ok := mm[p.ID]; ok {
		return m
	}
	for _, old := range p.Was {
		if m, ok := mm[old]; ok {
			return m
		}
	}
	return modelMemory{}
}

func readModelMemory(p *provider.Provider) (modelMemory, error) {
	mm, err := readModelMemories()
	return mm.remembered(p), err
}

func (d *providerModelDraft) memory() modelMemory {
	m := d.selection
	if d.view.Mode == "selected" {
		// Live selections are authoritative in Magpie. Only retain the
		// extra state it cannot record for us.
		m.Picks, m.Rules = nil, nil
		if len(d.selection.Picks) > 0 {
			m.Away, m.Since = nil, time.Time{}
		}
	}
	if len(m.Away) == 0 {
		m.Since = time.Time{}
	}
	return m
}

// Store the recovery record before a write that can clear Magpie's picks.
// Holding the per-profile lock across both writes prevents two windows
// overwriting each other's parked selections.
func (d *providerModelDraft) withMemory(p *provider.Provider, adding bool, save func() error) error {
	var before modelMemory
	if st := d.base.modelState; st != nil {
		before = st.memory
	}
	next := d.memory()
	if !adding && before.equal(next) {
		return save()
	}
	unlock, ok := filelock.Lock(memoryPath()+".lock", time.Second)
	if !ok {
		return core.ErrChanged
	}
	defer unlock()
	mm, err := readModelMemories()
	if err != nil {
		return err
	}
	if !adding && !before.equal(mm.remembered(p)) {
		return core.ErrChanged
	}
	if adding && mm.remembered(p).equal(next) {
		return save()
	}
	write := func(m modelMemory) error {
		updated := make(modelMemories, len(mm)+1)
		for id, value := range mm {
			updated[id] = value
		}
		updated[p.ID] = m
		if m.equal(modelMemory{}) && len(p.Was) == 0 {
			delete(updated, p.ID)
		}
		raw, err := json.MarshalIndent(updated, "", "  ")
		if err != nil {
			return err
		}
		if err = edit.WritePrivate(memoryPath(), raw); err == nil {
			filememo.Look(memoryPath())
		}
		return err
	}
	if err := write(next); err != nil {
		return err
	}
	if err := save(); err != nil {
		if restore := write(before); restore != nil {
			return errors.Join(err, restore)
		}
		return err
	}
	return nil
}
