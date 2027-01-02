package connections

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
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
	Previous *modelMemory `json:"previous,omitempty"`
	Picks    []string     `json:"picks,omitempty"`
	Rules    []string     `json:"match,omitempty"`
	Hand     []string     `json:"manual,omitempty"`
	Away     []string     `json:"delisted,omitempty"`
	Since    time.Time    `json:"delistedAt,omitzero"`
}

func (m modelMemory) equal(other modelMemory) bool {
	if (m.Previous == nil) != (other.Previous == nil) || m.Previous != nil && !m.Previous.equal(*other.Previous) {
		return false
	}
	return slices.Equal(m.Picks, other.Picks) && slices.Equal(m.Rules, other.Rules) &&
		slices.Equal(m.Hand, other.Hand) && slices.Equal(m.Away, other.Away) && m.Since.Equal(other.Since)
}

func memoryPath() string { return filepath.Join(settings.Dir(), "relayouter-models.json") }

type modelMemories map[string]modelMemory

func readModelMemories() (modelMemories, error) {
	data, err := filememo.ReadNow("relayouter.model-memory", memoryPath(), func(raw []byte) (modelMemories, error) {
		var entries modelMemories
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&entries); err != nil {
			return nil, err
		}
		if decoder.Decode(new(any)) != io.EOF {
			return nil, errors.New("invalid model memory")
		}
		return entries, nil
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
	// Magpie can start a new manual selection while an older one is
	// parked at the root. Its active IDs and rules live in providers.json.
	if !adding && d.base.Mode == "selected" && (d.view.Mode == "selected" || d.view.Mode == "none") &&
		len(before.Picks)+len(before.Rules) > 0 {
		next.Picks, next.Rules = before.Picks, before.Rules
		next.Away, next.Since = before.Away, before.Since
	}
	// Changing visibility, a capability or a price must never rewrite a
	// parked legacy selection, even if its IDs now appear in the catalog.
	if !adding && d.base.Mode == d.view.Mode && d.initial.equal(d.selection) {
		next = before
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
	record := mm.remembered(p)
	// A newly allocated ID was verified unused before Add. Another
	// process can still restore or create a record before we get here.
	if adding && !record.equal(modelMemory{}) && !record.equal(next) || !adding && !before.equal(record) {
		return core.ErrChanged
	}
	// The preview or an API validation may have taken seconds. Check
	// the stored options again under the same lock as other windows.
	current, err := provider.Find(p.ID)
	if err != nil {
		return err
	}
	if !sameProviderForSave(current, p) {
		return core.ErrChanged
	}
	if record.equal(next) {
		return save()
	}
	old, err := os.ReadFile(memoryPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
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
		var restore error
		if old == nil {
			restore = os.Remove(memoryPath())
		} else {
			restore = edit.WritePrivate(memoryPath(), old)
		}
		filememo.Look(memoryPath())
		if restore != nil {
			return errors.Join(err, restore)
		}
		return err
	}
	return nil
}

func sameProviderForSave(a, b *provider.Provider) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}
