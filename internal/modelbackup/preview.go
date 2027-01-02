package modelbackup

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

var ErrChanged = errors.New("model settings changed since preview")
var ErrTarget = errors.New("credentials would cross provider addresses")

// Only stable model IDs and counts reach the UI. Do not retain local
// settings or credentials in the preview.
type Review struct {
	ModelChanges
	ExistingProviders             []string
	RemovedProviders              []string
	ProviderCount                 int
	ScopedProviders               bool
	ExactHistory, Undo, Protected bool
	local, file                   string
}

type state struct {
	settings  settings.Settings
	providers []provider.Provider
	digest    string
}

func inspect(records Records) (state, error) {
	var s state
	var err error
	if s.settings, err = settings.LoadChecked(); err != nil {
		return s, err
	}
	if s.providers, err = provider.Stored(); err != nil {
		return s, err
	}
	groups, err := provider.StoredGroups()
	if err != nil {
		return s, err
	}
	raw, err := json.Marshal([]any{s.settings, s.providers, groups, records})
	if err != nil {
		return s, err
	}
	s.digest = sum(raw)
	return s, nil
}

func Preview(b backup.Bundle) (Review, error) {
	return preview(keyless(b), Review{}, nil)
}

func PreviewSnapshot(data []byte) (Review, error) {
	f, _, err := parseSnapshot(data)
	if err != nil {
		return Review{}, err
	}
	b, after, err := f.bundle()
	if err != nil {
		return Review{}, err
	}
	if !f.exactSettings() {
		b = keyless(b)
	} else if b.Settings == nil {
		defaults := settings.Defaults()
		b.Settings = &defaults
	}
	return preview(b, Review{file: sum(data), Protected: len(f.Undo) > 0, ExactHistory: f.exactHistory(), Undo: f.exactSettings()}, after)
}

func preview(b backup.Bundle, v Review, after providerState) (Review, error) {
	err := locked(func(_ localFiles, current Records) error {
		here, err := inspect(current)
		if err != nil {
			return err
		}
		v.local = here.digest
		v.RemovedProviders, err = after.plan(&b, here.providers)
		if err != nil {
			return err
		}
		v.ProviderCount, v.ScopedProviders = len(b.Providers), after != nil
		_, v.ModelChanges = mergeSettings(b.Settings, &here.settings)
		for _, p := range b.Providers {
			if slices.ContainsFunc(here.providers, func(old provider.Provider) bool { return old.ID == p.ID }) {
				v.ExistingProviders = append(v.ExistingProviders, p.ID)
			}
		}
		return nil
	})
	return v, err
}

func sameDestination(a, b *provider.Provider) bool {
	return a.Chat == b.Chat && a.Anthropic == b.Anthropic && a.Responses == b.Responses &&
		a.Gemini == b.Gemini && a.Decisions == b.Decisions && a.MediaURL == b.MediaURL &&
		a.Preset == b.Preset && a.ModelsURL == b.ModelsURL && a.BalanceURL == b.BalanceURL &&
		a.KeysURL == b.KeysURL && a.ServerPin == b.ServerPin && a.BaseAPI == b.BaseAPI &&
		slices.Equal(a.Addresses, b.Addresses) && reflect.DeepEqual(a.Resolve, b.Resolve)
}

func protectedModel(s *settings.Settings, id string) bool {
	if s == nil {
		return false
	}
	for ref := range s.ModelHeaders {
		if strings.HasPrefix(ref, id+"/") {
			return true
		}
	}
	for ref, v := range s.ModelProxies {
		if strings.HasPrefix(ref, id+"/") && !safeSelector(v) {
			return true
		}
	}
	return false
}

// Magpie keeps this computer's provider keys for a keyless import. Never
// pair them (or model-specific headers) with a different service just
// because both use the same local provider ID.
func (s *state) verifyDestinations(b backup.Bundle, parts backup.Parts) error {
	if !parts.Providers && !parts.Settings {
		return nil
	}
	for _, p := range b.Providers {
		i := slices.IndexFunc(s.providers, func(old provider.Provider) bool { return old.ID == p.ID })
		if i < 0 {
			if parts.Providers && protectedModel(&s.settings, p.ID) {
				return ErrTarget
			}
			continue
		}
		old := &s.providers[i]
		if sameDestination(old, &p) {
			continue
		}
		if parts.Settings && !parts.Providers && protectedModel(b.Settings, p.ID) {
			return ErrTarget
		}
		if parts.Providers {
			ownSecrets := old.Key != "" || len(old.Keys) > 0 || old.AccessKeyID != "" || old.BalanceToken != "" || len(old.Headers) > 0
			if protectedModel(&s.settings, p.ID) || ownSecrets && (p.Key == "" && len(p.Keys) == 0 || old.Key != "" && old.Key == p.Key) {
				return ErrTarget
			}
		}
	}
	return nil
}
