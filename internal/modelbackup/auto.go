package modelbackup

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
)

var automatic sync.Mutex

// Keep Magpie's bundle byte-for-byte intact. It uses the bundle digest
// both to validate snapshots and to avoid duplicating unchanged data.
type autoExtra struct {
	Records Records  `json:"records"`
	Digest  [32]byte `json:"digest"`
}

func snapshotDigest(r Records, sum string) [32]byte {
	b, _ := json.Marshal(r)
	return sha256.Sum256(append(b, sum...))
}
func Snapshot(data []byte) (Records, error) {
	var f struct {
		Models []byte `json:"relayouterModels"`
		Sum    string
	}
	if json.Unmarshal(data, &f) != nil {
		return Records{}, backup.ErrCorrupt
	}
	if f.Models == nil {
		return Records{}, nil
	}
	var extra autoExtra
	if decode(f.Models, &extra) != nil || extra.Digest != snapshotDigest(extra.Records, f.Sum) {
		return Records{}, backup.ErrCorrupt
	}
	return extra.Records, nil
}

func attach(dir string, made *backup.AutoBackup, records Records) error {
	if made == nil || made.Name == "" || records.Empty() && made.Reason != backup.ReasonRestore {
		return nil
	}
	path := filepath.Join(dir, made.Name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var f struct {
		Sum    string
		Made   time.Time
		Reason string
	}
	if json.Unmarshal(raw, &f) != nil || !f.Made.Equal(made.Made) || f.Reason != made.Reason || int64(len(raw)) != made.Size {
		return backup.ErrCorrupt
	}
	ext, err := json.Marshal(autoExtra{records, snapshotDigest(records, f.Sum)})
	if err != nil {
		return err
	}
	out, err := appendField(raw, ext)
	if err != nil {
		return err
	}
	if err := edit.WritePrivate(path, out); err != nil {
		return err
	}
	made.Size = int64(len(out))
	return nil
}

func AutoNow(app string) (backup.AutoBackup, error) {
	automatic.Lock()
	defer automatic.Unlock()
	records, err := Read()
	if err != nil {
		return backup.AutoBackup{}, err
	}
	made, err := backup.AutoNow(app)
	if err != nil {
		return made, err
	}
	err = attach(backup.AutoStatus().Dir, &made, records)
	return made, err
}
func AutoTick(now time.Time, app string) (*backup.AutoBackup, error) {
	automatic.Lock()
	defer automatic.Unlock()
	cfg, err := backup.LoadAuto()
	if err != nil || cfg.Off {
		return nil, err
	}
	records, err := Read()
	if err != nil {
		return nil, err
	}
	made, err := backup.AutoTick(now, app)
	if err != nil {
		return made, err
	}
	v := backup.AutoStatus()
	if made == nil {
		// A change to parked picks alone does not change the core bundle.
		for _, last := range v.Backups {
			if last.Reason != backup.ReasonAuto {
				continue
			}
			if now.Sub(last.Made) < time.Duration(v.Hours)*time.Hour {
				return nil, nil
			}
			data, err := os.ReadFile(filepath.Join(v.Dir, last.Name))
			if err != nil {
				return nil, err
			}
			prev, err := Snapshot(data)
			if err != nil {
				return nil, err
			}
			if reflect.DeepEqual(records, prev) {
				return nil, nil
			}
			fresh, err := backup.AutoNow(app)
			if err != nil {
				return nil, err
			}
			made = &fresh
			break
		}
	}
	return made, attach(v.Dir, made, records)
}

// Attach the local records to the automatic undo copy too. Do not
// replace any local selections if restoring the core bundle failed.
func AutoRestore(dir, name, app string, records Records) (backup.Result, backup.AutoBackup, error) {
	automatic.Lock()
	defer automatic.Unlock()
	local, err := Read()
	if err != nil {
		return backup.Result{}, backup.AutoBackup{}, err
	}
	status := backup.AutoStatus()
	if status.Dir != dir {
		return backup.Result{}, backup.AutoBackup{}, backup.ErrCorrupt
	}
	var found, undo bool
	for _, entry := range status.Backups {
		if entry.Name != name {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return backup.Result{}, backup.AutoBackup{}, err
		}
		actual, err := Snapshot(raw)
		if err != nil || !reflect.DeepEqual(actual, records) {
			return backup.Result{}, backup.AutoBackup{}, backup.ErrCorrupt
		}
		var extra struct {
			Models []byte `json:"relayouterModels"`
		}
		if err := json.Unmarshal(raw, &extra); err != nil {
			return backup.Result{}, backup.AutoBackup{}, err
		}
		found = true
		undo = entry.Reason == backup.ReasonRestore && len(extra.Models) > 0
		break
	}
	if !found {
		return backup.Result{}, backup.AutoBackup{}, backup.ErrCorrupt
	}
	result, before, err := backup.AutoRestore(name, app)
	if capture := attach(dir, &before, local); capture != nil {
		return result, before, errors.Join(err, capture)
	}
	if err == nil {
		err = records.restore(backup.All, undo)
	}
	return result, before, err
}
