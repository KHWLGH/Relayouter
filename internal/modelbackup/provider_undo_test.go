package modelbackup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func undoFixture(t *testing.T) string {
	t.Helper()
	testenv.IsolateAccounts(t)
	dir := t.TempDir()
	mustBackup(t, backup.SaveAuto(backup.AutoConfig{Dir: dir, Off: true}))
	return dir
}

func fixtureProvider(id, key string) provider.Provider {
	return provider.Provider{ID: id, Name: id, Key: key, Models: []string{"test"}, Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true}
}

func applyCopy(t *testing.T, dir string, point backup.AutoBackup, remove ...string) backup.AutoBackup {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, point.Name))
	mustBackup(t, err)
	if bytes.Contains(data, []byte("synthetic-")) || bytes.Contains(data, []byte("providerAfter")) {
		t.Fatal("unprotected credential or provider fingerprint")
	}
	records, err := Snapshot(data)
	mustBackup(t, err)
	v, err := PreviewSnapshot(data)
	mustBackup(t, err)
	if !v.Protected || !v.Undo || !slices.Equal(v.RemovedProviders, remove) {
		t.Fatal("unexpected undo preview", v)
	}
	_, redo, err := AutoRestore(dir, point.Name, "Relayouter", records, v)
	mustBackup(t, err)
	return redo
}

func TestProviderUndoCredentialsAndAdditions(t *testing.T) {
	dir := undoFixture(t)
	multi := fixtureProvider("multi", "synthetic-first")
	multi.Keys = []provider.KeyAccount{{Key: "synthetic-second", Name: "second"}}
	for _, p := range []provider.Provider{fixtureProvider("empty", ""), fixtureProvider("single", "synthetic-old"), multi, fixtureProvider("other", "")} {
		mustBackup(t, provider.Save(p))
	}
	original, err := provider.Stored()
	mustBackup(t, err)
	in := backup.Bundle{Version: 1, Keys: true}
	for _, id := range []string{"empty", "single", "multi", "added"} {
		p := fixtureProvider(id, "synthetic-import")
		p.Headers = map[string]string{"X-Api-Key": "synthetic-header"}
		in.Providers = append(in.Providers, p)
	}
	data, err := Seal(in, "test")
	mustBackup(t, err)
	b, r, err := Open(data, "test")
	mustBackup(t, err)
	_, point, err := Restore(b, r, backup.Parts{Providers: true}, "Relayouter")
	mustBackup(t, err)
	mustBackup(t, provider.Save(fixtureProvider("later", "synthetic-later")))
	mustBackup(t, provider.Save(fixtureProvider("other", "synthetic-changed")))
	imported, err := provider.Stored()
	mustBackup(t, err)
	if len(imported) != 6 || byID(imported)["empty"].Key != "synthetic-import" {
		t.Fatal("missing imported entries")
	}
	redo := applyCopy(t, dir, point, "added")
	restored, err := provider.Stored()
	mustBackup(t, err)
	here := byID(restored)
	if len(restored) != 5 || here["added"].ID != "" || here["later"].Key != "synthetic-later" || here["other"].Key != "synthetic-changed" {
		t.Fatal("removed or overwrote an unrelated provider, or failed to undo an addition")
	}
	for _, p := range original {
		if p.ID != "other" && fingerprint(here[p.ID]) != fingerprint(p) {
			t.Errorf("did not restore %s", p.ID)
		}
	}
	applyCopy(t, dir, redo)
	again, err := provider.Stored()
	mustBackup(t, err)
	for _, p := range imported {
		if fingerprint(byID(again)[p.ID]) != fingerprint(p) {
			t.Errorf("failed to undo rollback of %s", p.ID)
		}
	}
}

func TestProviderUndoRejectsLaterEdits(t *testing.T) {
	dir := undoFixture(t)
	mustBackup(t, provider.Save(fixtureProvider("existing", "synthetic-old")))
	in := backup.Bundle{Version: 1, Providers: []provider.Provider{fixtureProvider("new", ""), fixtureProvider("existing", "")}}
	in.Providers[1].Name = "Changed"
	_, point, err := Restore(in, Records{}, backup.Parts{Providers: true}, "Relayouter")
	mustBackup(t, err)
	now, err := provider.Stored()
	mustBackup(t, err)
	if byID(now)["existing"].Key != "synthetic-old" {
		t.Fatal("keyless import dropped the local credential")
	}
	raw, err := os.ReadFile(filepath.Join(dir, point.Name))
	mustBackup(t, err)
	review, err := PreviewSnapshot(raw)
	mustBackup(t, err)
	for _, p := range now {
		edited := p
		edited.Key = "synthetic-later"
		mustBackup(t, provider.Save(edited))
		if _, err := PreviewSnapshot(raw); !errors.Is(err, ErrProviderChanged) {
			t.Fatal("preview accepted a conflicting edit", err)
		}
		if _, saved, err := AutoRestore(dir, point.Name, "Relayouter", Records{}, review); !errors.Is(err, ErrChanged) || saved.Name != "" {
			t.Fatal("stale preview accepted", err)
		}
		if _, saved, err := AutoRestore(dir, point.Name, "Relayouter", Records{}); !errors.Is(err, ErrProviderChanged) || saved.Name != "" {
			t.Fatal("unreviewed rollback accepted a conflicting edit", err)
		}
		live, err := provider.Stored()
		mustBackup(t, err)
		if len(live) != 2 || byID(live)[p.ID].Key != edited.Key {
			t.Fatal("partial rollback despite conflict")
		}
		mustBackup(t, provider.Save(p))
	}
	applyCopy(t, dir, point, "new")
}

func TestVisibilityMergeByAgent(t *testing.T) {
	local := &settings.Settings{
		OwnModelsShown: []string{"a", "keep"}, OwnModelsHidden: []string{"b"},
		PickedModels: map[string][]string{"a": {"m"}, "keep": {}},
		HiddenModels: map[string][]string{"b": {"m"}, "c": {"prior"}},
	}
	in := &settings.Settings{
		OwnModelsShown: []string{"b", "both"}, OwnModelsHidden: []string{"a", "both"},
		HiddenModels: map[string][]string{"a": {"m"}, "c": {"added"}, "d": {"m"}},
		PickedModels: map[string][]string{"b": {}, "d": {"m"}},
	}
	merged, _ := mergeSettings(in, local)
	if !slices.Equal(merged.OwnModelsShown, []string{"b", "keep"}) || !slices.Equal(merged.OwnModelsHidden, []string{"a", "both"}) {
		t.Fatal("contradictory visibility switches")
	}
	if _, picked := merged.PickedModels["a"]; picked || !slices.Equal(merged.HiddenModels["a"], []string{"m"}) ||
		!slices.Equal(merged.HiddenModels["c"], []string{"added", "prior"}) || len(merged.HiddenModels) != 2 ||
		len(merged.PickedModels) != 3 || !slices.Equal(merged.PickedModels["d"], []string{"m"}) {
		t.Fatal("conflicting visibility modes or lost agent")
	}
	if len(local.PickedModels) != 2 || len(in.HiddenModels) != 3 || len(in.OwnModelsShown) != 2 {
		t.Fatal("preview mutated a source")
	}
}
