package modelbackup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func (f snapshotFile) exactHistory() bool {
	return f.ModelVersion != 0 || f.Reason == backup.ReasonRestore && f.Models != nil
}
func (f snapshotFile) exactSettings() bool {
	return f.ModelVersion != 0 && f.Reason == backup.ReasonRestore
}

func AutoRestore(dir, name, app string, r Records, reviews ...Review) (backup.Result, backup.AutoBackup, error) {
	automatic.Lock()
	defer automatic.Unlock()
	var empty backup.Result
	var none backup.AutoBackup
	cfg, v, err := loadStatus()
	if err != nil {
		return empty, none, err
	}
	path := filepath.Join(dir, name)
	if dir != v.Dir || !slices.ContainsFunc(v.Backups, func(b backup.AutoBackup) bool { return b.Name == name }) || edit.IsLink(path) || edit.IsHardLink(path) {
		return empty, none, backup.ErrCorrupt
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return empty, none, err
	}
	if len(reviews) > 0 && reviews[0].file != sum(raw) {
		return empty, none, ErrChanged
	}
	f, actual, err := parseSnapshot(raw)
	if err != nil || !reflect.DeepEqual(actual, r) {
		return empty, none, backup.ErrCorrupt
	}
	b, after, err := f.bundle()
	if err != nil {
		return empty, none, err
	}
	lockedLogins := false
	if len(f.SignIns) > 0 {
		raw, err := backup.OpenData(f.SignIns, cfg.Passphrase)
		var logins provider.SignIns
		if err != nil || json.Unmarshal(raw, &logins) != nil {
			lockedLogins = true
		} else {
			b.SignIns = &logins
		}
	}
	parts := backup.All
	parts.Plugins = b.NewPlugins()
	result, before, err := restore(b, r, parts, app, cfg, v, f.exactHistory(), f.exactSettings(), after, reviews)
	result.SignInsLocked = lockedLogins
	return result, before, err
}

// Restore creates and verifies an undo point even for a settings-only file
// import. An empty before.Name on error means no import was attempted.
func Restore(b backup.Bundle, r Records, parts backup.Parts, app string, reviews ...Review) (backup.Result, backup.AutoBackup, error) {
	automatic.Lock()
	defer automatic.Unlock()
	cfg, v, err := loadStatus()
	if err != nil {
		return backup.Result{}, backup.AutoBackup{}, err
	}
	return restore(b, r, parts, app, cfg, v, false, false, nil, reviews)
}

func restore(b backup.Bundle, r Records, parts backup.Parts, app string, cfg backup.AutoConfig, v backup.AutoView, exact, undo bool, after providerState, reviews []Review) (backup.Result, backup.AutoBackup, error) {
	if !r.valid() {
		return backup.Result{}, backup.AutoBackup{}, errInvalid
	}
	var result backup.Result
	var before backup.AutoBackup
	err := locked(func(raw localFiles, current Records) error {
		old, err := inspect(current)
		if err != nil {
			return err
		}
		if len(reviews) > 0 && old.digest != reviews[0].local {
			return ErrChanged
		}
		if !undo {
			b = keyless(b)
		}
		remove, err := after.plan(&b, old.providers)
		if err != nil {
			return err
		}
		if err = old.verifyDestinations(b, parts); err != nil {
			return err
		}
		if parts.Providers && !exact {
			r = r.withPrior(b.Providers, old.providers)
		}
		if !undo {
			if parts.Settings && b.Settings != nil {
				b.Settings, _ = mergeSettings(b.Settings, &old.settings)
			}
		} else if b.Settings == nil {
			defaults := settings.Defaults()
			b.Settings = &defaults
		}
		point, err := capture(app, backup.ReasonRestore, time.Now(), cfg, current)
		if err != nil {
			return err
		}
		if err := point.saveUndo(b, parts, old, remove, after != nil); err != nil {
			return err
		}
		if _, _, err := point.bundle(); err != nil {
			return err
		}
		cfgNow, err := backup.LoadAuto()
		if err != nil || cfgNow != cfg {
			return ErrChanged
		}
		saved, err := point.write(v)
		if err != nil {
			return err
		}
		// Collect can be slow. A concurrent settings edit during that
		// interval must not be overwritten by a stale merge.
		fresh, err := inspect(current)
		if err != nil {
			return err
		}
		if old.digest != fresh.digest {
			return ErrChanged
		}
		before = saved
		if after != nil && len(remove)+len(b.Providers) > 0 {
			result, err = restoreProviders(b, parts, old.providers, remove)
		} else {
			result, err = backup.Restore(b, parts)
		}
		if err != nil {
			return err
		}
		return r.write(parts, exact, raw, current)
	})
	return result, before, err
}
