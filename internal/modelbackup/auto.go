package modelbackup

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

var automatic sync.Mutex

// Magpie's automatic snapshot schema. Its writer cannot accept an already
// sanitised bundle. Construct the entire file here so neither an unredacted
// intermediate file nor a file lacking the selection records is published.
type snapshotFile struct {
	Format       string          `json:"format"`
	Version      int             `json:"version"`
	Reason       string          `json:"reason"`
	Made         time.Time       `json:"made"`
	App          string          `json:"app,omitempty"`
	Providers    int             `json:"providers"`
	Library      bool            `json:"library"`
	Sum          string          `json:"sum"`
	Bundle       json.RawMessage `json:"bundle"`
	SignIns      []byte          `json:"signIns,omitempty"`
	SignInsSum   string          `json:"signInsSum,omitempty"`
	ModelVersion int             `json:"relayouterModelVersion,omitempty"`
	Models       []byte          `json:"relayouterModels,omitempty"`
	Undo         []byte          `json:"relayouterUndo,omitempty"`
	Integrity    string          `json:"relayouterDigest,omitempty"`
}

type autoExtra struct {
	Records Records  `json:"records"`
	Digest  [32]byte `json:"digest"`
}

func snapshotDigest(r Records, sum string) [32]byte {
	b, _ := json.Marshal(r)
	return sha256.Sum256(append(b, sum...))
}

func sum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Include the metadata, optional protected undo fields and sign-in envelope
// in addition to the checksums expected by older versions.
func (f snapshotFile) digest() string {
	f.Integrity = ""
	raw, _ := json.Marshal(f)
	return sum(raw)
}

func parseSnapshot(data []byte) (snapshotFile, Records, error) {
	var f snapshotFile
	if json.Unmarshal(data, &f) != nil || f.Format != "magpie-auto-backup" || f.Version < 1 || f.Version > 3 ||
		(f.Reason != backup.ReasonAuto && f.Reason != backup.ReasonRestore) || f.Sum != sum(f.Bundle) {
		return f, Records{}, backup.ErrCorrupt
	}
	if f.ModelVersion != 0 || f.Integrity != "" || len(f.Undo) > 0 {
		if f.ModelVersion != 1 || f.Models == nil || f.Integrity != f.digest() || (len(f.Undo) > 0 && f.Reason != backup.ReasonRestore) {
			return f, Records{}, backup.ErrCorrupt
		}
	}
	if f.Models == nil {
		return f, Records{}, nil
	}
	var extra autoExtra
	if decode(f.Models, &extra) != nil || !extra.Records.valid() || extra.Digest != snapshotDigest(extra.Records, f.Sum) {
		return f, Records{}, backup.ErrCorrupt
	}
	return f, extra.Records, nil
}

func Snapshot(data []byte) (Records, error) {
	_, r, err := parseSnapshot(data)
	return r, err
}

func loadStatus() (backup.AutoConfig, backup.AutoView, error) {
	cfg, err := backup.LoadAuto()
	if err != nil {
		return cfg, backup.AutoView{}, err
	}
	v := backup.AutoStatus()
	if v.Error != "" || backup.ICloudGone(v.Dir) || cfg.Dir != "" && cfg.Dir != v.Dir {
		return cfg, v, backup.ErrCorrupt
	}
	return cfg, v, nil
}

func readSnapshot(dir, name string) (snapshotFile, Records, error) {
	path := filepath.Join(dir, name)
	if !filepath.IsLocal(name) || filepath.Base(name) != name || edit.IsLink(path) || edit.IsHardLink(path) {
		return snapshotFile{}, Records{}, backup.ErrCorrupt
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return snapshotFile{}, Records{}, err
	}
	return parseSnapshot(data)
}

func capture(app, reason string, now time.Time, cfg backup.AutoConfig, r Records) (snapshotFile, error) {
	b, err := backup.Collect(false, app)
	if err != nil {
		return snapshotFile{}, err
	}
	b = keyless(b)
	if reason == backup.ReasonAuto {
		b.Library = b.Library.Leaving(backup.LibraryOff(new(!cfg.NoSkills), new(!cfg.NoMCP))...)
	}
	f := snapshotFile{Format: "magpie-auto-backup", Version: 1, Reason: reason, Made: now.UTC(), App: app, Providers: len(b.Providers), Library: b.Library != nil, ModelVersion: 1}
	if b.Library != nil && len(b.Library.Without) > 0 {
		f.Version = 2
	}
	b.App, b.Created = "", time.Time{}
	if s := b.Settings; s != nil {
		s.Proxy, s.ProxyCustom = "", ""
		s.PluginProxy, s.PluginProxyCustom = "", ""
		s.UpdateProxy, s.UpdateProxyCustom = "", ""
		s.SyncProxy, s.SyncProxyCustom = "", ""
		s.Proxies = nil
		s.OTel = settings.OTel{}
	}
	f.Bundle, err = json.Marshal(b)
	if err != nil {
		return f, err
	}
	f.Sum = sum(f.Bundle)
	f.Models, err = json.Marshal(autoExtra{r, snapshotDigest(r, f.Sum)})
	if err != nil {
		return f, err
	}
	if cfg.SignIns {
		accounts, err := provider.CollectSignIns()
		if err != nil {
			return f, err
		}
		raw, err := json.Marshal(accounts)
		if err != nil {
			return f, err
		}
		f.SignInsSum = sum(raw)
		f.SignIns, err = backup.SealData(raw, cfg.Passphrase)
		if err != nil {
			return f, err
		}
	}
	return f, nil
}

func ours(b backup.AutoBackup) bool {
	return strings.HasPrefix(b.Name, snapshotPrefix) && (b.App == "Relayouter" || strings.HasPrefix(b.App, "Relayouter "))
}

func prune(v backup.AutoView, written backup.AutoBackup) {
	reason := written.Reason
	kept := 0
	for _, item := range v.Backups {
		if item.Reason != reason || !ours(item) {
			continue
		}
		// Do not count a file with a missing extension towards retention,
		// and leave damaged, foreign and offline files alone.
		f, _, err := readSnapshot(v.Dir, item.Name)
		if err != nil || f.App != item.App || f.Reason != reason || !f.Made.Equal(item.Made) {
			continue
		}
		if kept < v.Keep {
			kept++
			continue
		}
		// The system clock can go backwards. Never prune the checkpoint
		// about to be used as this restore's only recovery path.
		if item.Name != written.Name {
			_ = os.Remove(filepath.Join(v.Dir, item.Name))
		}
	}
}

func (f snapshotFile) write(v backup.AutoView) (backup.AutoBackup, error) {
	var none backup.AutoBackup
	f.Integrity = f.digest()
	data, err := json.Marshal(f)
	if err != nil {
		return none, err
	}
	if _, _, err := parseSnapshot(data); err != nil {
		return none, err
	}
	if err := os.MkdirAll(v.Dir, 0700); err != nil {
		return none, err
	}
	temp, err := appdir.CreateTemp(v.Dir, ".relayouter-backup-*.tmp")
	if err != nil {
		return none, err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	if e := temp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return none, err
	}
	stamp := snapshotPrefix + f.Made.Format("20060102-150405")
	suffix := "-" + f.Reason + ".json"
	name := stamp + suffix
	for n := 2; ; n++ {
		free := true
		for _, candidate := range []string{name, "." + name + ".icloud"} {
			if _, err := os.Lstat(filepath.Join(v.Dir, candidate)); err == nil {
				free = false
				break
			} else if !errors.Is(err, os.ErrNotExist) {
				return none, err
			}
		}
		if free {
			break
		}
		name = fmt.Sprintf("%s-%d%s", stamp, n, suffix)
	}
	path := filepath.Join(v.Dir, name)
	if err := os.Rename(temp.Name(), path); err != nil {
		return none, err
	}
	verified, err := os.ReadFile(path)
	if err != nil || sum(verified) != sum(data) {
		return none, backup.ErrCorrupt
	}
	next := backup.AutoStatus()
	if next.Dir != v.Dir {
		return none, backup.ErrCorrupt
	}
	for _, item := range next.Backups {
		if item.Name == name {
			prune(next, item)
			return item, nil
		}
	}
	return none, backup.ErrCorrupt
}

func AutoNow(app string) (backup.AutoBackup, error) {
	made, err := scheduled(time.Now(), app, true)
	if made == nil {
		return backup.AutoBackup{}, err
	}
	return *made, err
}

func AutoTick(now time.Time, app string) (*backup.AutoBackup, error) {
	return scheduled(now, app, false)
}

func scheduled(now time.Time, app string, force bool) (*backup.AutoBackup, error) {
	automatic.Lock()
	defer automatic.Unlock()
	cfg, v, err := loadStatus()
	if err != nil || (!force && cfg.Off) {
		return nil, err
	}
	var prior backup.AutoBackup
	if !force {
		for _, b := range v.Backups {
			if b.Reason == backup.ReasonAuto && ours(b) {
				prior = b
				break
			}
		}
		if !prior.Made.IsZero() && !now.Before(prior.Made) && now.Sub(prior.Made) < time.Duration(v.Hours)*time.Hour {
			return nil, nil
		}
	}
	var made *backup.AutoBackup
	err = locked(func(_ localFiles, r Records) error {
		f, err := capture(app, backup.ReasonAuto, now, cfg, r)
		if err != nil {
			return err
		}
		live, err := backup.LoadAuto()
		if err != nil || live != cfg {
			return ErrChanged
		}
		if prior.Name != "" {
			old, last, err := readSnapshot(v.Dir, prior.Name)
			if err == nil && old.ModelVersion == f.ModelVersion && old.Sum == f.Sum && old.SignInsSum == f.SignInsSum && reflect.DeepEqual(r, last) {
				return nil
			}
		}
		item, err := f.write(v)
		if err == nil {
			made = &item
		}
		return err
	})
	return made, err
}
