package modelbackup

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/settings"
)

func hasKeys(b backup.Bundle) bool {
	return scope(b.SettingsKeys, b.Keys)
}

// An arbitrary header name may carry a credential. A proxy URL may carry
// one in userinfo or a path, so only selectors without an address travel
// with a keyless bundle. Do not mutate the live settings or the preview.
func keyless(b backup.Bundle) backup.Bundle {
	if b.Settings != nil && !hasKeys(b) {
		s := *b.Settings
		s.ModelHeaders = nil
		s.ModelProxies = maps.Clone(s.ModelProxies)
		maps.DeleteFunc(s.ModelProxies, func(_ string, v string) bool { return !safeSelector(v) })
		b.Settings = &s
	}
	return b
}

func safeSelector(v string) bool {
	return v == "direct" || v == "global" || strings.HasPrefix(v, "@") && !strings.ContainsAny(v[1:], ":/@?#")
}

func union(first, rest []string) []string {
	out := slices.Clone(first)
	seen := make(map[string]bool, len(out))
	for _, id := range first {
		seen[id] = true
	}
	for _, id := range rest {
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out
}

func mergeMap[V any](first, rest map[string]V) map[string]V {
	if len(rest) == 0 {
		return first
	}
	out := maps.Clone(rest)
	maps.Copy(out, first)
	return out
}

func lists(first, rest map[string][]string) map[string][]string {
	out := mergeMap(first, rest)
	for id, others := range rest {
		if own, ok := first[id]; ok {
			out[id] = union(own, others)
		}
	}
	return out
}

func mergeVisibility(next, in, cur *settings.Settings) {
	// A picked list, even an empty one, selects allowlist mode. Hidden
	// lists in the same file may be dormant. Only switch modes for agents
	// explicitly present in the archive.
	next.HiddenModels = maps.Clone(lists(in.HiddenModels, cur.HiddenModels))
	next.PickedModels = maps.Clone(lists(in.PickedModels, cur.PickedModels))
	for id := range in.HiddenModels {
		if _, picked := in.PickedModels[id]; !picked {
			delete(next.PickedModels, id)
		}
	}
	for id := range in.PickedModels {
		delete(next.HiddenModels, id)
	}
	// The archive wins over local defaults. Within a single source the
	// hidden switch takes precedence, as in provider.OwnModelsHidden.
	next.OwnModelsHidden = slices.DeleteFunc(union(in.OwnModelsHidden, cur.OwnModelsHidden), func(id string) bool {
		return slices.Contains(in.OwnModelsShown, id) && !slices.Contains(in.OwnModelsHidden, id)
	})
	next.OwnModelsShown = slices.DeleteFunc(union(in.OwnModelsShown, cur.OwnModelsShown), func(id string) bool {
		return slices.Contains(next.OwnModelsHidden, id)
	})
}

// ModelChanges never carries a header, a URL, or a parameter value to the UI.
// One ID can be present in several setting maps.
type ModelChanges struct {
	New, Replaced, Kept []string
}

// Import updates the individual keys present in the archive. A model
// configured later on this computer may also have fields absent from the
// archive, even when both sides know its display name.
func mergeSettings(in, cur *settings.Settings) (*settings.Settings, ModelChanges) {
	if in == nil {
		return nil, ModelChanges{}
	}
	next := *in
	index := map[string]reflect.Value{}
	settings.PerModelKeys(cur, func(k string, m reflect.Value) { index[k] = m })
	// Each ID appears once, with conflicts taking precedence over
	// additions to an already configured local model.
	const (
		kept     = 1
		added    = 2
		replaced = 3
	)
	changes := map[string]int{}
	settings.PerModelKeys(&next, func(name string, dst reflect.Value) {
		src := index[name]
		if src.Len()+dst.Len() == 0 {
			return
		}
		result := reflect.MakeMapWithSize(dst.Type(), src.Len()+dst.Len())
		for it := src.MapRange(); it.Next(); {
			key := it.Key()
			result.SetMapIndex(key, it.Value())
			if !dst.MapIndex(key).IsValid() {
				changes[key.String()] = max(changes[key.String()], kept)
			}
		}
		for it := dst.MapRange(); it.Next(); {
			key, value := it.Key(), it.Value()
			prev := result.MapIndex(key)
			if !prev.IsValid() {
				changes[key.String()] = max(changes[key.String()], added)
			} else if !reflect.DeepEqual(prev.Interface(), value.Interface()) {
				changes[key.String()] = replaced
			}
			result.SetMapIndex(key, value)
		}
		dst.Set(result)
	})
	next.AgentContexts = mergeMap(in.AgentContexts, cur.AgentContexts)
	for id, prior := range cur.AgentContexts {
		if value, ok := in.AgentContexts[id]; ok {
			next.AgentContexts[id] = mergeMap(value, prior)
		}
	}
	next.AgentEfforts = mergeMap(in.AgentEfforts, cur.AgentEfforts)
	next.Visible = mergeMap(in.Visible, cur.Visible)
	mergeVisibility(&next, in, cur)
	next.OrderedModels = lists(in.OrderedModels, cur.OrderedModels)
	next.FastPicks = lists(in.FastPicks, cur.FastPicks)
	next.UltraPicks = lists(in.UltraPicks, cur.UltraPicks)
	next.DisabledModels = union(in.DisabledModels, cur.DisabledModels)
	next.PicksJoin = union(in.PicksJoin, cur.PicksJoin)
	next.PickerTiersHidden = union(in.PickerTiersHidden, cur.PickerTiersHidden)
	var info ModelChanges
	for _, id := range slices.Sorted(maps.Keys(changes)) {
		switch changes[id] {
		case kept:
			info.Kept = append(info.Kept, id)
		case added:
			info.New = append(info.New, id)
		case replaced:
			info.Replaced = append(info.Replaced, id)
		}
	}
	return &next, info
}
