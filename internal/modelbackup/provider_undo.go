package modelbackup

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

var ErrProviderChanged = errors.New("provider changed since restore")

// Only in the protected attachment. An empty fingerprint means absent.
// A nil map is a legacy snapshot and never authorizes removal.
type providerState map[string]string

func fingerprint(p provider.Provider) string {
	if p.ID == "" {
		return ""
	}
	p.Edited = time.Time{} // stamped on every user edit by the store
	raw, err := json.Marshal(p)
	if err != nil {
		// Unencodable providers cannot be written or match a stored entry.
		return "invalid"
	}
	return sum(raw)
}

func byID(ps []provider.Provider) map[string]provider.Provider {
	out := make(map[string]provider.Provider, len(ps))
	for _, p := range ps {
		out[p.ID] = p
	}
	return out
}

// Mirror provider.Restore's merge to seal the expected result *before*
// writing any changes. A later edit must never be mistaken for our import.
func mergedProvider(p, here provider.Provider) provider.Provider {
	p.IconURL = ""
	p.KeepSelf = here.KeepSelf
	p.ThisDevice = p.ThisDevice || here.ThisDevice
	if here.ID != "" {
		p = provider.KeepSecrets(p, here, p.Key == "" && len(p.Keys) == 0)
	}
	return p
}

func changesToProviders(local, incoming []provider.Provider, remove []string, exact bool) (providerState, []provider.Provider) {
	after := providerState{}
	before := byID(local)
	next := maps.Clone(before)
	for _, p := range incoming {
		if p.ID == "" || p.ID != provider.Slug(p.ID) || p.ID == "magpie" {
			continue
		}
		if !exact {
			p = mergedProvider(p, next[p.ID])
		}
		next[p.ID] = p
		after[p.ID] = fingerprint(p)
	}
	for _, id := range remove {
		after[id] = ""
	}
	var originals []provider.Provider
	for _, p := range local {
		if want, ok := after[p.ID]; ok {
			if fingerprint(p) == want {
				delete(after, p.ID)
			} else {
				originals = append(originals, p)
			}
		}
	}
	return after, originals
}

// Scope both preview and apply to this operation. Entries already at their
// original value (e.g. after a partial import) need no work.
func (after providerState) plan(b *backup.Bundle, local []provider.Provider) ([]string, error) {
	if after == nil {
		return nil, nil
	}
	current, original := byID(local), byID(b.Providers)
	var remove []string
	var replace []provider.Provider
	for _, id := range slices.Sorted(maps.Keys(after)) {
		got := fingerprint(current[id])
		if got == fingerprint(original[id]) {
			continue
		}
		if got != after[id] {
			return nil, ErrProviderChanged
		}
		if p, ok := original[id]; ok {
			replace = append(replace, p)
		} else {
			remove = append(remove, id)
		}
	}
	b.Providers = replace
	return remove, nil
}

// Restore normally fills empty credentials from the current entry. Only a
// verified local undo can explicitly clear them. Save first in that case,
// then let Restore write the original stored fields and the other sections.
func restoreProviders(b backup.Bundle, parts backup.Parts, local []provider.Provider, remove []string) (result backup.Result, err error) {
	here := byID(local)
	err = edit.Atomically(func() error {
		for _, p := range b.Providers {
			if fingerprint(mergedProvider(p, here[p.ID])) != fingerprint(p) {
				if err := provider.Save(p); err != nil {
					return err
				}
			}
		}
		for _, id := range remove {
			if provider.OnlyPicks(here[id]) {
				removed, err := provider.ForgetPicks([]string{id})
				if err != nil {
					return err
				}
				if len(removed) == 0 {
					return ErrProviderChanged
				}
			} else if err := provider.Delete(id); err != nil {
				return err
			}
		}
		var err error
		result, err = backup.Restore(b, parts)
		if err != nil {
			return err
		}
		saved, err := provider.Stored()
		if err != nil {
			return err
		}
		actual := byID(saved)
		for _, id := range remove {
			if _, ok := actual[id]; ok {
				return ErrProviderChanged
			}
		}
		for _, p := range b.Providers {
			if fingerprint(actual[p.ID]) != fingerprint(p) {
				return ErrProviderChanged
			}
		}
		return nil
	}, provider.Path())
	if err != nil {
		filememo.Look(provider.Path())
		provider.Changed()
	}
	return result, err
}
