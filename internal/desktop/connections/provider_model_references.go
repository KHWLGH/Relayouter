package connections

import (
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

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
	for old, on := range stars {
		if next := move(old); next != old {
			stars[next] = stars[next] || on
			delete(stars, old)
			changed = true
		}
	}
	if changed {
		f["favorites"], _ = json.Marshal(stars)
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
	ref := func(id string) string { return provider.MovedModelRef(id, live.ID+"/"+from, live.ID+"/"+to) }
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
			occupied := false
			changed, err = fields.moveEntries("", func(id string) string {
				if id == live.ID+"/"+to || id == "magpie/"+live.ID+"/"+to {
					occupied = true
				}
				return ref(id)
			}, "picked", "hidden")
			if occupied {
				return nil, errModelDestination
			}
		case widgets.ModelPreferencesPath():
			changed, err = fields.movePicker(ref)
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

func (f modelRefFile) write(data []byte) error {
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
				if e := f.write(f.before); e != nil {
					err = errors.Join(err, e)
				}
			}
		}
	}()
	for _, f := range files {
		if err := f.write(f.after); err != nil {
			return false, err
		}
		written++
	}
	return apply()
}
