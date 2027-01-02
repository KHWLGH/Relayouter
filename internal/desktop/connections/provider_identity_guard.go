package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Magpie's FreeID reserves active IDs and Was. It does not reserve a
// deleted provider's per-model overrides, including outbound headers.
// Never assign an unrelated connection an ID that still owns state.
var errProviderHistory = errors.New("此 ID 仍有关联的模型、授权或历史配置，请换一个 ID")

type providerNamespace struct {
	held    map[string]bool
	records []modelRefFile
}

func (ns *providerNamespace) reserve(ref string) string {
	id, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(ref, "member:"), "magpie/"), "/")
	if ok && id != "" {
		ns.held[strings.ToLower(id)] = true
	}
	return ref
}

func (ns *providerNamespace) list(ids []string) {
	for _, ref := range ids {
		ns.reserve(ref)
	}
}

// Provider.Rename migrates these per-provider sign-ins before settings.
func providerSessionPaths() []string {
	var paths []string
	for _, name := range []string{"stepfun-auth.json", "qianwen-auth.json", "qianfan-auth.json"} {
		paths = append(paths, filepath.Join(settings.Dir(), name))
	}
	return paths
}

func currentNamespace() (*providerNamespace, error) {
	ns := &providerNamespace{held: map[string]bool{"group": true, "auto": true}}
	cfg, err := settings.RefChecked()
	if err != nil {
		return nil, err
	}
	settings.PerModelKeys(cfg, func(_ string, m reflect.Value) {
		iter := m.MapRange()
		for iter.Next() {
			ns.reserve(iter.Key().String())
		}
	})
	for _, m := range modelPickerLists(cfg) {
		for _, ids := range m {
			ns.list(ids)
		}
	}
	for _, contexts := range cfg.AgentContexts {
		for id := range contexts {
			ns.reserve(id)
		}
	}
	ns.list(cfg.Fallback)
	ns.list(cfg.DisabledModels)
	ns.list(modelJobRefs(cfg))
	for _, name := range append([]string{cfg.Searcher}, cfg.SearcherThen...) {
		if !strings.Contains(name, "/") {
			ns.held[strings.ToLower(name)] = true
		}
	}
	for _, visible := range cfg.Visible {
		for _, id := range visible {
			ns.held[strings.ToLower(id)] = true
			ns.reserve(id)
		}
	}
	for id := range cfg.TranslateSkills {
		ns.held[id] = true
	}
	for id := range cfg.RelayCheckins {
		ns.held[id] = true
	}
	keys, err := access.List()
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		ns.list(key.Models)
		for _, limit := range key.Limits() {
			ns.list(limit.Models)
			ns.reserve(limit.Account)
		}
		ns.list(key.Accounts)
		for _, ref := range key.Aliases {
			ns.reserve(ref)
		}
	}
	accounts, err := access.AccountGroups()
	if err != nil {
		return nil, err
	}
	for _, group := range accounts {
		ns.list(group.Accounts)
	}
	stored, err := provider.Stored()
	if err != nil {
		return nil, err
	}
	for _, p := range stored {
		ns.list(p.Fallback)
	}
	groups, err := provider.StoredGroups()
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		ns.list(groupModelRefs(g))
	}
	for _, path := range providerSessionPaths() {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var owners map[string]json.RawMessage
		if err != nil || json.Unmarshal(edit.TrimBOM(data), &owners) != nil {
			return nil, core.ErrChanged
		}
		for entry := range owners {
			pid, _, _ := strings.Cut(entry, "#")
			ns.held[pid] = true
		}
	}
	for _, path := range modelProfilePaths() {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var f refFields
		if err != nil || json.Unmarshal(data, &f) != nil || f == nil {
			return nil, errors.New("无法读取本地模型记录，未更改供应商")
		}
		switch path {
		case memoryPath():
			for id := range f {
				ns.held[id] = true
			}
		case offlineModelsFile():
			_, err = f.moveEntries("", ns.reserve, "hidden", "picked")
		case widgets.ModelPreferencesPath():
			_, err = f.movePicker(ns.reserve)
		}
		if err != nil {
			return nil, err
		}
		ns.records = append(ns.records, modelRefFile{path: path, before: data})
	}
	return ns, nil
}

func providerCatalogPaths(id string) []string {
	return []string{catalog.LivePath(id), catalog.LivePath(id + ".decisions"), catalog.LivePath(id + ".bedrock")}
}

func (ns *providerNamespace) occupied(id string) (bool, error) {
	if ns.held[id] {
		return true, nil
	}
	if _, deleted := provider.UsageRenames().Gone(id); deleted {
		return true, nil
	}
	for _, path := range providerCatalogPaths(id) {
		if _, err := os.Stat(path); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

// Match Magpie's name / endpoint fallback before FreeID so even a blank
// form ID is checked before provider.Add can persist it.
func requestedProviderID(p provider.Provider) string {
	if id := strings.ToLower(strings.TrimSpace(p.ID)); id != "" {
		return id
	}
	if id := provider.Slug(p.Name); id != "" {
		return id
	}
	for _, addr := range []string{p.Chat, p.Responses, p.Anthropic, p.Gemini} {
		u, err := url.Parse(addr)
		if err != nil || u.Hostname() == "" || net.ParseIP(u.Hostname()) != nil {
			continue
		}
		labels := strings.Split(u.Hostname(), ".")
		if len(labels) > 1 {
			labels = labels[:len(labels)-1]
		}
		for len(labels) > 1 && (labels[0] == "api" || labels[0] == "www") {
			labels = labels[1:]
		}
		if id := provider.Slug(strings.Join(labels, "-")); id != "" {
			return id
		}
	}
	return "custom"
}

// The caller holds keySettingsMu. All three local records are checked
// under the same locks as a rename and a restore.
func addWithModelIdentity(p provider.Provider) (id string, err error) {
	err = withModelProfileLocks(func() error {
		ns, e := currentNamespace()
		if e != nil {
			return e
		}
		base := requestedProviderID(p)
		if base == "" || provider.Slug(base) != base {
			return errors.New("invalid provider id")
		}
		candidate := provider.FreeID(base)
		for n := 2; ; n++ {
			busy, e := ns.occupied(candidate)
			if e != nil {
				return e
			}
			if !busy {
				break
			}
			candidate = provider.FreeID(fmt.Sprintf("%s-%d", base, n))
		}
		p.ID = candidate
		id, e = provider.Add(p)
		return e
	})
	return
}

func (ns *providerNamespace) migrate(p *provider.Provider, next string) ([]modelRefFile, error) {
	ref := func(id string) string {
		s := provider.MovedRef(id, p.ID, next, false)
		for _, old := range p.Was {
			s = provider.MovedRef(s, old, next, false)
		}
		return s
	}
	var changes []modelRefFile
	for _, file := range ns.records {
		var f refFields
		if err := json.Unmarshal(file.before, &f); err != nil {
			return nil, err
		}
		var changed bool
		var err error
		switch file.path {
		case memoryPath():
			// An older version may have kept the only copy under Was.
			for _, key := range append([]string{p.ID}, p.Was...) {
				if data, ok := f[key]; ok {
					f[next] = data
					delete(f, key)
					changed = true
					break
				}
			}
		case offlineModelsFile():
			changed, err = f.moveEntries("", ref, "picked", "hidden")
		case widgets.ModelPreferencesPath():
			changed, err = f.movePicker(ref)
		}
		if err != nil {
			return nil, err
		}
		if changed {
			file.after, err = json.MarshalIndent(f, "", "  ")
			if err != nil {
				return nil, err
			}
			changes = append(changes, file)
		}
	}
	return changes, nil
}

func checkedProviderDestination(next string, source *provider.Provider) (*providerNamespace, error) {
	if provider.FreeID(next) != next && (source == nil || !slices.Contains(source.Was, next)) {
		return nil, errProviderHistory
	}
	ns, err := currentNamespace()
	if err != nil {
		return nil, err
	}
	busy, err := ns.occupied(next)
	if err != nil {
		return nil, err
	}
	if busy {
		return nil, errProviderHistory
	}
	return ns, nil
}

func copyWithModelIdentity(p provider.Provider, from string) (id string, err error) {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	err = withModelProfileLocks(func() error {
		if _, e := checkedProviderDestination(p.ID, nil); e != nil {
			return e
		}
		var e error
		id, e = provider.AddCopy(p, from)
		return e
	})
	return
}

// RenamePerModel handles canonical IDs. Older Agent lists also stored
// magpie/provider/model. Leave the spelling of each entry intact.
func migrateLegacyProviderLists(from, to string) error {
	return moveLegacyPickerRefs(func(id string) string { return provider.MovedRef(id, from, to, false) })
}

func (p ProviderInfo) moveProvider(ctx context.Context, before *provider.Provider, next string) (moved []string, err error) {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	err = withModelProfileLocks(func() error {
		// Use the same lock order as an individual model rename.
		groupWriteMu.Lock()
		defer groupWriteMu.Unlock()
		gatewayKeyMu.Lock()
		defer gatewayKeyMu.Unlock()
		if _, e := p.identitySource(before); e != nil {
			return e
		}
		ns, e := checkedProviderDestination(next, before)
		if e != nil {
			return e
		}
		if e = checkModelSettingsWritable(); e != nil {
			return e
		}
		files, e := ns.migrate(before, next)
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		_, e = withModelReferences(files, func() (bool, error) {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			var committed bool
			moved, committed, e = p.renameFiles(next, agent.RenameProvider)
			return committed, e
		})
		return e
	})
	return
}

// A failed rename can mean either a settings failure before Agent files
// are touched, or a downstream hook failure after the migration. Restoring
// the provider in the latter case would invalidate already-moved clients.
func (p ProviderInfo) renameFiles(next string, rename func(string, string) ([]string, error)) (moved []string, committed bool, err error) {
	src, dst := providerCatalogPaths(p.ID), providerCatalogPaths(next)
	paths := slices.Concat(src, dst, providerSessionPaths(), []string{provider.Path()})
	var partial error
	err = edit.Atomically(func() error {
		var cause error
		moved, cause = rename(p.ID, next)
		if cause != nil {
			filememo.Forget()
			live, _ := provider.Find(next)
			if live == nil || live.ID != next {
				return cause
			}
			cfg, readErr := settings.RefChecked()
			if readErr == nil && unmovedModelSettings(cfg, p.ID) {
				// The settings write did not finish. Leave settings alone
				// and roll back the earlier provider, groups and caches.
				return cause
			}
			partial = cause
		}
		return nil
	}, paths...)
	filememo.Forget()
	if err != nil {
		provider.Changed()
		return moved, false, err
	}
	partial = errors.Join(partial, migrateLegacyProviderLists(p.ID, next))
	for i, path := range src {
		if _, stat := os.Stat(path); stat == nil {
			// Upstream ignores list file rename errors. Do not replace
			// a new list while attempting to finish an interrupted move.
			if _, stat = os.Stat(dst[i]); errors.Is(stat, os.ErrNotExist) {
				partial = errors.Join(partial, os.Rename(path, dst[i]))
			} else {
				partial = errors.Join(partial, core.ErrChanged)
			}
		}
	}
	return moved, true, partial
}

func unmovedModelSettings(s *settings.Settings, id string) bool {
	belongs := func(ref string) bool { return strings.HasPrefix(ref, id+"/") }
	found := false
	settings.PerModelKeys(s, func(_ string, m reflect.Value) {
		it := m.MapRange()
		for !found && it.Next() {
			found = belongs(it.Key().String())
		}
	})
	if found || slices.ContainsFunc(s.Fallback, belongs) {
		return true
	}
	for _, lists := range modelPickerLists(s) {
		for _, ids := range lists {
			if slices.ContainsFunc(ids, belongs) {
				return true
			}
		}
	}
	return false
}
