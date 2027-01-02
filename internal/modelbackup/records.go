// Package modelbackup extends Relayouter backups with the model choices
// which Magpie's provider and settings files cannot represent.
package modelbackup

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Only these schemas are exportable. A new field must not silently become
// part of a keyless snapshot or be discarded during restore.
type selection struct {
	Previous *selection `json:"previous,omitempty"`
	Picks    []string   `json:"picks,omitempty"`
	Rules    []string   `json:"match,omitempty"`
	Hand     []string   `json:"manual,omitempty"`
	Away     []string   `json:"delisted,omitempty"`
	Since    time.Time  `json:"delistedAt,omitzero"`
}
type offline struct {
	Hidden []string `json:"hidden,omitempty"`
	Picked []string `json:"picked,omitempty"`
}
type history struct {
	GroupBy   string          `json:"groupBy,omitempty"`
	Favorites map[string]bool `json:"favorites,omitempty"`
	Recent    []string        `json:"recent,omitempty"`
}
type Records struct {
	Providers map[string]selection `json:"providers,omitempty"`
	Agents    map[string]offline   `json:"agents,omitempty"`
	Picker    *history             `json:"picker,omitempty"`
}

func (r Records) Empty() bool {
	return len(r.Providers) == 0 && len(r.Agents) == 0 && (r.Picker == nil || r.Picker.GroupBy == "" && len(r.Picker.Favorites)+len(r.Picker.Recent) == 0)
}

var names = [...]string{"relayouter-models.json", "relayouter-agent-lists.json", "relayouter-model-picker.json"}
var errInvalid = errors.New("invalid model selection records")

func decode(raw []byte, value any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || dec.Decode(value) != nil || dec.Decode(new(any)) != io.EOF {
		return errInvalid
	}
	return nil
}

type localFiles [3][]byte

func locked(fn func(localFiles, Records) error) error {
	var raw localFiles
	var records Records
	targets := []any{&records.Providers, &records.Agents, &records.Picker}
	for i, name := range names {
		path := filepath.Join(settings.Dir(), name)
		unlock, ok := filelock.Lock(path+".lock", 2*time.Second)
		if !ok {
			return errors.New("model settings in use")
		}
		defer unlock()
		if edit.IsLink(path) || edit.IsHardLink(path) {
			return errInvalid
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := decode(data, targets[i]); err != nil {
			return err
		}
		raw[i] = data
	}
	// Empty objects are the on-disk representation of a cleared section.
	if len(records.Providers) == 0 {
		records.Providers = nil
	}
	if len(records.Agents) == 0 {
		records.Agents = nil
	}
	if h := records.Picker; h != nil {
		if !records.valid() {
			return errInvalid
		}
		if h.GroupBy == "" && len(h.Favorites)+len(h.Recent) == 0 {
			records.Picker = nil
		}
	}
	return fn(raw, records)
}

func Read() (Records, error) {
	var r Records
	err := locked(func(_ localFiles, stored Records) error { r = stored; return nil })
	return r, err
}

// Restore only the sections selected in the preview. Old archives without
// this extension and local entries outside the archive are left alone.
func (r Records) Restore(parts backup.Parts) error {
	if r.Empty() {
		return nil
	}
	return locked(func(before localFiles, here Records) error { return r.write(parts, false, before, here) })
}

func (r Records) valid() bool {
	return r.Picker == nil || r.Picker.GroupBy == "" || r.Picker.GroupBy == "maker"
}

// A manual provider restore can replace its active picks even if the file
// predates Relayouter. Keep those picks available via Switch to last picks
// instead of turning them back on or requiring a full settings rollback.
func (r Records) withPrior(from, local []provider.Provider) Records {
	r.Providers = maps.Clone(r.Providers)
	for _, p := range from {
		i := slices.IndexFunc(local, func(old provider.Provider) bool { return old.ID == p.ID })
		if i < 0 || !sameDestination(&p, &local[i]) {
			continue
		}
		old := local[i]
		if len(old.Models)+len(old.Match)+len(old.Delisted) == 0 ||
			slices.Equal(old.Models, p.Models) && slices.Equal(old.Match, p.Match) && slices.Equal(old.Delisted, p.Delisted) && slices.Equal(old.ByHand, p.ByHand) {
			continue
		}
		if r.Providers == nil {
			r.Providers = map[string]selection{}
		}
		earlier := selection{Picks: old.Models, Rules: old.Match, Away: old.Delisted, Hand: old.ByHand, Since: old.DelistedAt}
		archived := r.Providers[p.ID]
		earlier.Previous = archived.Previous
		archived.Previous = &earlier
		r.Providers[p.ID] = archived
	}
	return r
}

// Restoring a parked set takes it to the top of the history. A local set
// already under this provider stays reachable without enabling its models.
func histories(top, local selection) selection {
	var first *selection
	tail := &first
	seen := map[string]bool{}
	for _, head := range []*selection{&top, &local} {
		for x := head; x != nil; x = x.Previous {
			entry := *x
			entry.Previous = nil
			b, _ := json.Marshal(entry)
			if !seen[string(b)] {
				seen[string(b)] = true
				*tail = &entry
				tail = &entry.Previous
			}
		}
	}
	return *first
}

// A current local snapshot has explicit empty sections. A file import or
// legacy snapshot describes only the entries it carries. All three locks
// are held from reading the originals until the final write or rollback.
func (r Records) write(parts backup.Parts, undo bool, before localFiles, here Records) error {
	if r.Empty() && !undo || !parts.Providers && !parts.Settings {
		return nil
	}
	var next localFiles
	if undo {
		// Empty objects are valid even when the original file was absent.
		for i := range next {
			next[i] = []byte("{}")
		}
		here = Records{}
	}
	var err error
	if parts.Providers && len(r.Providers) > 0 {
		merged := mergeMap(r.Providers, here.Providers)
		for id, v := range here.Providers {
			if archived, ok := r.Providers[id]; ok {
				merged[id] = histories(archived, v)
			}
		}
		if next[0], err = json.MarshalIndent(merged, "", "  "); err != nil {
			return err
		}
	}
	if parts.Settings {
		if len(r.Agents) > 0 {
			merged := mergeMap(r.Agents, here.Agents)
			for id, v := range here.Agents {
				if archived, ok := r.Agents[id]; ok {
					merged[id] = offline{Hidden: union(archived.Hidden, v.Hidden), Picked: union(archived.Picked, v.Picked)}
				}
			}
			if next[1], err = json.MarshalIndent(merged, "", "  "); err != nil {
				return err
			}
		}
		if r.Picker != nil {
			if !r.valid() {
				return errInvalid
			}
			h := *r.Picker
			if here.Picker != nil {
				if h.GroupBy == "" {
					h.GroupBy = here.Picker.GroupBy
				}
				h.Favorites = maps.Clone(here.Picker.Favorites)
				if h.Favorites == nil {
					h.Favorites = map[string]bool{}
				}
				maps.Copy(h.Favorites, r.Picker.Favorites)
				h.Recent = union(h.Recent, here.Picker.Recent)
			}
			next[2], err = json.MarshalIndent(h, "", "  ")
			if err != nil {
				return err
			}
		}
	}
	for i, data := range next {
		if data == nil || bytes.Equal(data, before[i]) {
			next[i] = nil
			continue
		}
		path := filepath.Join(settings.Dir(), names[i])
		if err := edit.WritePrivate(path, data); err != nil {
			// Locks are still held. Unwind only the extension files we wrote.
			for j := i - 1; j >= 0; j-- {
				if next[j] == nil {
					continue
				}
				old := filepath.Join(settings.Dir(), names[j])
				if before[j] == nil {
					err = errors.Join(err, os.Remove(old))
				} else {
					err = errors.Join(err, edit.WritePrivate(old, before[j]))
				}
				filememo.Look(old)
			}
			return err
		}
		filememo.Look(path)
	}
	return nil
}
