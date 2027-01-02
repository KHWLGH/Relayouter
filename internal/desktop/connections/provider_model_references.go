package connections

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func modelProfilePaths() []string {
	return []string{memoryPath(), offlineModelsFile(), widgets.ModelPreferencesPath()}
}

// Hold all three profile locks in backup/restore order for the entire move.
// The caller takes keySettingsMu before entering here.
func withModelProfileLocks(fn func() error) error {
	for _, path := range modelProfilePaths() {
		unlock, held := filelock.Lock(path+".lock", time.Second)
		if !held {
			return core.ErrChanged
		}
		defer unlock()
	}
	return fn()
}

// Mirror the non-truncating writable check in settings.Save before moving
// anything in providers.json. A sharing violation can still appear later.
func checkModelSettingsWritable() error {
	f, err := os.OpenFile(settings.Path(), os.O_WRONLY, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// These records live outside Magpie's settings and providers files. Change
// only the ID fields, preserving unknown fields and unrelated profiles. In
// particular a parked match expression is a rule, never a model reference.
type modelRefFile struct {
	path          string
	before, after []byte
}

type refFields map[string]json.RawMessage

func (f refFields) moveLists(move func(string) string, names ...string) (bool, error) {
	changed := false
	for _, name := range names {
		raw, ok := f[name]
		if !ok {
			continue
		}
		var ids []string
		if err := json.Unmarshal(raw, &ids); err != nil {
			return false, err
		}
		if next, moved := provider.MoveList(ids, move); moved {
			f[name], _ = json.Marshal(next)
			changed = true
		}
	}
	return changed, nil
}

func (f refFields) movePicker(move func(string) string) (bool, error) {
	changed, err := f.moveLists(move, "recent")
	if err != nil || f["favorites"] == nil {
		return changed, err
	}
	var stars map[string]bool
	if err := json.Unmarshal(f["favorites"], &stars); err != nil {
		return false, err
	}
	// The visitor also checks the original keys for a collision. Do not
	// visit an entry created during the move as if it already existed.
	updated := make(map[string]bool, len(stars))
	for old, on := range stars {
		next := move(old)
		updated[next] = updated[next] || on
		changed = changed || next != old
	}
	if changed {
		f["favorites"], _ = json.Marshal(updated)
	}
	return changed, nil
}

func (f refFields) moveSelection(move func(string) string, names ...string) (bool, error) {
	changed, err := f.moveLists(move, names...)
	if err != nil || f["previous"] == nil {
		return changed, err
	}
	var prev refFields
	if err := json.Unmarshal(f["previous"], &prev); err != nil {
		return false, err
	}
	updated, err := prev.moveSelection(move, names...)
	if updated {
		f["previous"], err = json.Marshal(prev)
	}
	return changed || updated, err
}

func (f refFields) moveEntries(pid string, move func(string) string, names ...string) (bool, error) {
	changed := false
	for id, raw := range f {
		if pid != "" && pid != id {
			continue
		}
		var fields refFields
		if err := json.Unmarshal(raw, &fields); err != nil {
			return false, err
		}
		moveRefs := fields.moveLists
		if pid != "" {
			moveRefs = fields.moveSelection
		}
		moved, err := moveRefs(move, names...)
		if err != nil {
			return false, err
		}
		if moved {
			f[id], _ = json.Marshal(fields)
			changed = true
		}
	}
	return changed, nil
}

func modelReferenceChanges(paths []string, live *provider.Provider, from, to string) ([]modelRefFile, error) {
	var changes []modelRefFile
	local := func(id string) string {
		if id == from {
			return to
		}
		return id
	}
	source, target := live.ID+"/"+from, live.ID+"/"+to
	occupied := false
	ref := func(id string) string {
		if id == target || id == "magpie/"+target {
			occupied = true
		}
		return provider.MovedModelRef(id, source, target)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var fields refFields
		if err != nil || json.Unmarshal(data, &fields) != nil || fields == nil {
			return nil, errors.New("无法读取本地模型记录，未更改模型 ID")
		}
		var changed bool
		switch path {
		case memoryPath():
			// Match modelMemories.remembered, including renamed providers.
			pid := live.ID
			if _, found := fields[pid]; !found {
				for _, old := range live.Was {
					if _, found := fields[old]; found {
						pid = old
						break
					}
				}
			}
			changed, err = fields.moveEntries(pid, local, "picks", "manual", "delisted")
		case offlineModelsFile():
			// An offline allowlist/exclusion is still an explicit policy.
			// Do not silently adopt it when reusing a delisted model's ID.
			changed, err = fields.moveEntries("", ref, "picked", "hidden")
		case widgets.ModelPreferencesPath():
			changed, err = fields.movePicker(ref)
		}
		if occupied {
			return nil, errModelDestination
		}
		if err != nil {
			return nil, errors.New("无法读取本地模型记录，未更改模型 ID")
		}
		if changed {
			next, err := json.MarshalIndent(fields, "", "  ")
			if err != nil {
				return nil, err
			}
			changes = append(changes, modelRefFile{path, data, next})
		}
	}
	return changes, nil
}

func (f modelRefFile) write(expected, data []byte) error {
	// Other editors need not honor our lock. In particular, rolling
	// back must not discard their work if the main save failed.
	current, err := os.ReadFile(f.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return core.ErrChanged
	}
	if err := edit.WritePrivate(f.path, data); err != nil {
		return err
	}
	if f.path == widgets.ModelPreferencesPath() {
		widgets.InvalidateModelPreferences()
	} else {
		filememo.Look(f.path)
	}
	return nil
}

// Call under all three profile locks. If Magpie declined the mapping,
// restore the exact original bytes, even for a partially written batch.
func withModelReferences(files []modelRefFile, apply func() (bool, error)) (changed bool, err error) {
	written := 0
	defer func() {
		if !changed {
			for _, f := range slices.Backward(files[:written]) {
				if e := f.write(f.after, f.before); e != nil {
					err = errors.Join(err, e)
				}
			}
		}
	}()
	for _, f := range files {
		if err := f.write(f.before, f.after); err != nil {
			return false, err
		}
		written++
	}
	return apply()
}
