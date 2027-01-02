// Package modelbackup extends Relayouter backups with the model choices
// which Magpie's provider and settings files cannot represent.
package modelbackup

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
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
	Favorites map[string]bool `json:"favorites,omitempty"`
	Recent    []string        `json:"recent,omitempty"`
}
type Records struct {
	Providers map[string]selection `json:"providers,omitempty"`
	Agents    map[string]offline   `json:"agents,omitempty"`
	Picker    *history             `json:"picker,omitempty"`
}

func (r Records) Empty() bool { return len(r.Providers) == 0 && len(r.Agents) == 0 && r.Picker == nil }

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
	return r.restore(parts, false)
}

// Only an explicit undo of a local restore replaces the whole extension.
// An imported backup must leave unrelated providers on this machine alone.
func (r Records) restore(parts backup.Parts, undo bool) error {
	if r.Empty() && !undo || !parts.Providers && !parts.Settings {
		return nil
	}
	return locked(func(before localFiles, here Records) error {
		var next localFiles
		if undo {
			// Empty objects are valid even when the original file was absent.
			for i := range next {
				next[i] = []byte("{}")
			}
			here = Records{}
		}
		merge := func(i int, dst, src any) error {
			raw, err := json.Marshal(src)
			if err != nil {
				return err
			}
			if err := decode(raw, dst); err != nil {
				return err
			}
			next[i], err = json.MarshalIndent(dst, "", "  ")
			return err
		}
		if parts.Providers && len(r.Providers) > 0 {
			if err := merge(0, &here.Providers, r.Providers); err != nil {
				return err
			}
		}
		if parts.Settings {
			if len(r.Agents) > 0 {
				if err := merge(1, &here.Agents, r.Agents); err != nil {
					return err
				}
			}
			if r.Picker != nil {
				var err error
				next[2], err = json.MarshalIndent(r.Picker, "", "  ")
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
	})
}
