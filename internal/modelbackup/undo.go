package modelbackup

import (
	"encoding/json"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/settings"
)

func scope(enabled *bool, keys bool) bool {
	if enabled != nil {
		return *enabled
	}
	return keys
}

type undoAttachment struct {
	backup.Bundle
	After providerState `json:"providerAfter"`
}

// Automatic snapshots contain no model credentials. A pre-restore copy
// can need the old credentials in order to undo a replacement, so store
// just the affected sections in a separately protected attachment.
func (f *snapshotFile) saveUndo(in backup.Bundle, parts backup.Parts, old state, remove []string, exactProviders bool) error {
	setup := parts.Settings && hasKeys(in)
	sources := parts.Providers && scope(in.ProvidersKeys, in.Keys)
	library := parts.Library && scope(in.LibraryKeys, in.Keys)
	private := undoAttachment{Bundle: backup.Bundle{SettingsKeys: &setup, ProvidersKeys: &sources, LibraryKeys: &library}}
	private.After = providerState{}
	if parts.Providers {
		private.After, private.Providers = changesToProviders(old.providers, in.Providers, remove, exactProviders)
	}
	if setup || sources || library {
		prev, err := backup.Collect(true, f.App)
		if err != nil {
			return err
		}
		if setup {
			private.Settings, private.GatewayKeys, private.AccountGroups = prev.Settings, prev.GatewayKeys, prev.AccountGroups
		}
		if sources {
			private.Proxies, private.Searches = prev.Proxies, prev.Searches
		}
		if library {
			private.Library = prev.Library
		}
	}
	live := &old.settings
	if !setup && (len(live.ModelHeaders) > 0 || len(live.ModelProxies) > 0) {
		private.Settings = &settings.Settings{ModelHeaders: live.ModelHeaders, ModelProxies: live.ModelProxies}
	}
	if private.Settings == nil && !setup && !sources && !library && len(private.After) == 0 && len(old.providers) == 0 {
		return nil
	}
	raw, err := json.Marshal(private)
	if err != nil {
		return err
	}
	defer clear(raw)
	f.Undo, err = protectUndo(raw, f.digest(), true)
	return err
}

func (f snapshotFile) bundle() (backup.Bundle, providerState, error) {
	var b backup.Bundle
	if json.Unmarshal(f.Bundle, &b) != nil {
		return b, nil, backup.ErrCorrupt
	}
	b.Created, b.App = f.Made, f.App
	if len(f.Undo) == 0 {
		return b, nil, nil
	}
	blob := f.Undo
	f.Undo = nil
	raw, err := protectUndo(blob, f.digest(), false)
	if err != nil {
		return b, nil, err
	}
	defer clear(raw)
	var p undoAttachment
	if json.Unmarshal(raw, &p) != nil {
		return b, nil, backup.ErrCorrupt
	}
	b.SettingsKeys, b.ProvidersKeys, b.LibraryKeys = p.SettingsKeys, p.ProvidersKeys, p.LibraryKeys
	if hasKeys(p.Bundle) {
		b.Settings, b.GatewayKeys, b.AccountGroups = p.Settings, p.GatewayKeys, p.AccountGroups
	} else if p.Settings != nil && b.Settings != nil {
		b.Settings.ModelHeaders, b.Settings.ModelProxies = p.Settings.ModelHeaders, p.Settings.ModelProxies
	}
	if p.After != nil || scope(p.ProvidersKeys, false) {
		b.Providers = p.Providers
	}
	if scope(p.ProvidersKeys, false) {
		b.Proxies, b.Searches = p.Proxies, p.Searches
	}
	if scope(p.LibraryKeys, false) {
		b.Library = p.Library
	}
	return b, p.After, nil
}
