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

// Automatic snapshots contain no model credentials. A pre-restore copy
// can need the old credentials in order to undo a replacement, so store
// just the affected sections in a separately protected attachment.
func (f *snapshotFile) saveUndo(in backup.Bundle, parts backup.Parts, live *settings.Settings) error {
	setup := parts.Settings && hasKeys(in)
	sources := parts.Providers && scope(in.ProvidersKeys, in.Keys)
	library := parts.Library && scope(in.LibraryKeys, in.Keys)
	private := backup.Bundle{SettingsKeys: &setup, ProvidersKeys: &sources, LibraryKeys: &library}
	if setup || sources || library {
		prev, err := backup.Collect(true, f.App)
		if err != nil {
			return err
		}
		if setup {
			private.Settings, private.GatewayKeys, private.AccountGroups = prev.Settings, prev.GatewayKeys, prev.AccountGroups
		}
		if sources {
			private.Providers, private.Proxies, private.Searches = prev.Providers, prev.Proxies, prev.Searches
		}
		if library {
			private.Library = prev.Library
		}
	}
	if !setup && (len(live.ModelHeaders) > 0 || len(live.ModelProxies) > 0) {
		private.Settings = &settings.Settings{ModelHeaders: live.ModelHeaders, ModelProxies: live.ModelProxies}
	}
	if private.Settings == nil && !setup && !sources && !library {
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

func (f snapshotFile) bundle() (backup.Bundle, error) {
	var b backup.Bundle
	if json.Unmarshal(f.Bundle, &b) != nil {
		return b, backup.ErrCorrupt
	}
	b.Created, b.App = f.Made, f.App
	if len(f.Undo) == 0 {
		return b, nil
	}
	blob := f.Undo
	f.Undo = nil
	raw, err := protectUndo(blob, f.digest(), false)
	if err != nil {
		return b, err
	}
	defer clear(raw)
	var p backup.Bundle
	if json.Unmarshal(raw, &p) != nil {
		return b, backup.ErrCorrupt
	}
	b.SettingsKeys, b.ProvidersKeys, b.LibraryKeys = p.SettingsKeys, p.ProvidersKeys, p.LibraryKeys
	if hasKeys(p) {
		b.Settings, b.GatewayKeys, b.AccountGroups = p.Settings, p.GatewayKeys, p.AccountGroups
	} else if p.Settings != nil && b.Settings != nil {
		b.Settings.ModelHeaders, b.Settings.ModelProxies = p.Settings.ModelHeaders, p.Settings.ModelProxies
	}
	if scope(p.ProvidersKeys, false) {
		b.Providers, b.Proxies, b.Searches = p.Providers, p.Proxies, p.Searches
	}
	if scope(p.LibraryKeys, false) {
		b.Library = p.Library
	}
	return b, nil
}
