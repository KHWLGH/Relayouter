package modelbackup

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func mustBackup(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSettingsOnlyLegacyImportAndUndo(t *testing.T) {
	testenv.IsolateAccounts(t)
	dir := t.TempDir()
	mustBackup(t, backup.SaveAuto(backup.AutoConfig{Dir: dir, Off: true}))
	mustBackup(t, settings.Edit(func(s *settings.Settings) error {
		s.ModelNames = map[string]string{"alpha/a": "old"}
		s.HiddenModels = map[string][]string{"codex": {"alpha/a"}}
		return nil
	}))
	b, err := backup.Collect(false, "Magpie")
	mustBackup(t, err)
	data, err := backup.Seal(b, "example")
	mustBackup(t, err)
	b, r, err := Open(data, "example")
	mustBackup(t, err)
	mustBackup(t, provider.Save(provider.Provider{ID: "beta", Name: "Beta", Models: []string{"extra"}, Key: "synthetic", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true}))
	mustBackup(t, settings.Edit(func(s *settings.Settings) error {
		s.ModelNames["alpha/a"] = "current"
		s.ModelNames["beta/extra"] = "later"
		s.ModelOutputs = map[string]int{"beta/extra": 4096}
		s.ModelProxies = map[string]string{"beta/extra": "direct"}
		s.HiddenModels = map[string][]string{"codex": {"beta/extra"}}
		s.AgentContexts = map[string]map[string]int{"codex": {"beta/extra": 32768}}
		s.PickedModels = map[string][]string{"claude": {}}
		return nil
	}))
	review, err := Preview(b)
	mustBackup(t, err)
	if !slices.Equal(review.Replaced, []string{"alpha/a"}) || !slices.Equal(review.Kept, []string{"beta/extra"}) {
		t.Fatal("wrong preview", review)
	}
	_, point, err := Restore(b, r, backup.Parts{Settings: true, KeepKeysHere: true}, "Relayouter", review)
	mustBackup(t, err)
	if point.Name == "" || point.Reason != backup.ReasonRestore {
		t.Fatal("no undo point")
	}
	p, err := provider.Find("beta")
	mustBackup(t, err)
	s := settings.Ref()
	if !slices.Equal(p.Models, []string{"extra"}) || s.ModelNames["alpha/a"] != "old" || s.ModelNames["beta/extra"] != "later" || s.ModelOutputs["beta/extra"] != 4096 || s.ModelProxies["beta/extra"] != "direct" || s.AgentContexts["codex"]["beta/extra"] != 32768 || !slices.Equal(s.HiddenModels["codex"], []string{"alpha/a", "beta/extra"}) {
		t.Fatal("lost newer model settings or did not apply archived field")
	}
	if _, ok := s.PickedModels["claude"]; !ok {
		t.Fatal("empty explicit allowlist lost")
	}
	_, _, err = AutoRestore(dir, point.Name, "Relayouter", Records{})
	mustBackup(t, err)
	if settings.Ref().ModelNames["alpha/a"] != "current" || !slices.Equal(settings.Ref().HiddenModels["codex"], []string{"beta/extra"}) {
		t.Fatal("undo did not restore original settings")
	}
}

func TestSnapshotSafetyAndPrivateUndo(t *testing.T) {
	testenv.IsolateAccounts(t)
	dir := t.TempDir()
	mustBackup(t, backup.SaveAuto(backup.AutoConfig{Dir: dir, Keep: 4, Hours: 1}))
	const ref = "test/a"
	opts := func(header string) settings.Settings {
		return settings.Settings{
			ModelHeaders: map[string]map[string]string{ref: {"X-Extra": header}},
			ModelProxies: map[string]string{ref: "http://example:synthetic-proxy@127.0.0.1:1", "test/b": "direct"},
		}
	}
	original := opts("synthetic-header")
	mustBackup(t, settings.Save(original))
	for _, keys := range []bool{true, false} {
		b, err := backup.Collect(keys, "Relayouter")
		mustBackup(t, err)
		data, err := Seal(b, "sample")
		mustBackup(t, err)
		legacy, err := backup.Open(data, "sample")
		mustBackup(t, err)
		if (len(legacy.Settings.ModelHeaders) > 0) != keys || (legacy.Settings.ModelProxies[ref] != "") != keys || legacy.Settings.ModelProxies["test/b"] != "direct" || len(b.Settings.ModelHeaders) == 0 {
			t.Fatal("export credential scope was not respected")
		}
	}
	validate := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		mustBackup(t, err)
		if bytes.Contains(data, []byte("synthetic-header")) || bytes.Contains(data, []byte("synthetic-proxy")) {
			t.Fatal("exposed a secret in a snapshot")
		}
		return data
	}
	first, err := AutoNow("Relayouter")
	mustBackup(t, err)
	data := validate(first.Name)
	if next, err := AutoTick(time.Now().Add(3*time.Hour), "Relayouter"); err != nil || next != nil {
		t.Fatal("unchanged snapshot repeated", err)
	}
	var fields map[string]json.RawMessage
	mustBackup(t, json.Unmarshal(data, &fields))
	delete(fields, "relayouterModels")
	stripped, err := json.Marshal(fields)
	mustBackup(t, err)
	if _, err := Snapshot(stripped); err == nil {
		t.Fatal("stripped extension accepted")
	}
	newer := opts("imported")
	delete(newer.ModelProxies, ref)
	b := backup.Bundle{Version: 1, Keys: true, Settings: &newer}
	_, point, err := Restore(b, Records{}, backup.Parts{Settings: true, KeepKeysHere: true}, "Relayouter")
	mustBackup(t, err)
	if settings.Ref().ModelHeaders[ref]["X-Extra"] != "imported" {
		t.Fatal("missing replacement")
	}
	raw := validate(point.Name)
	review, err := PreviewSnapshot(raw)
	mustBackup(t, err)
	if !review.Protected || !review.Undo {
		t.Fatal("missing protected undo")
	}
	_, _, err = AutoRestore(dir, point.Name, "Relayouter", Records{}, review)
	mustBackup(t, err)
	got := settings.Ref()
	if !reflect.DeepEqual(got.ModelHeaders, original.ModelHeaders) || !reflect.DeepEqual(got.ModelProxies, original.ModelProxies) {
		t.Fatal("private fields lost on undo")
	}
}

func TestEncryptedPreferencesMergeAndUndo(t *testing.T) {
	dir := undoFixture(t)
	saved := Records{Picker: &history{Favorites: map[string]bool{"a/old": true}, Recent: []string{"a/old", "a/both"}}}
	mustBackup(t, saved.Restore(backup.All))
	data, err := Seal(backup.Bundle{Version: 1, Settings: &settings.Settings{
		OwnModelsShown: []string{"codex"}, HiddenModels: map[string][]string{"codex": {"a/hidden"}},
	}}, "sample")
	mustBackup(t, err)
	mustBackup(t, settings.Edit(func(s *settings.Settings) error {
		s.OwnModelsHidden = []string{"codex"}
		s.PickedModels = map[string][]string{"codex": {"a/hidden"}}
		return nil
	}))
	local := Records{Picker: &history{Favorites: map[string]bool{"a/local": true}, Recent: []string{"a/local", "a/both"}}}
	raw, err := json.Marshal(local.Picker)
	mustBackup(t, err)
	mustBackup(t, os.WriteFile(filepath.Join(settings.Dir(), names[2]), raw, 0600))
	b, r, err := Open(data, "sample")
	mustBackup(t, err)
	_, point, err := Restore(b, r, backup.Parts{Settings: true}, "Relayouter")
	mustBackup(t, err)
	got, err := Read()
	mustBackup(t, err)
	if got.Picker == nil || !got.Picker.Favorites["a/old"] || !got.Picker.Favorites["a/local"] ||
		!slices.Equal(got.Picker.Recent, []string{"a/old", "a/both", "a/local"}) {
		t.Fatal("favorites or recent model order lost")
	}
	s := settings.Ref()
	if _, ok := s.PickedModels["codex"]; ok || provider.OwnModelsHidden("codex") ||
		!slices.Equal(s.HiddenModels["codex"], []string{"a/hidden"}) || !slices.Contains(s.OwnModelsShown, "codex") {
		t.Fatal("import did not apply the archived visibility mode")
	}
	_, _, err = AutoRestore(dir, point.Name, "Relayouter", local)
	mustBackup(t, err)
	got, err = Read()
	mustBackup(t, err)
	if !reflect.DeepEqual(got, local) || !provider.OwnModelsHidden("codex") {
		t.Fatal("rollback did not restore local history and visibility")
	}
}

func TestEmptyHistoryRoundtripAndPickerMerge(t *testing.T) {
	testenv.IsolateAccounts(t)
	dir := t.TempDir()
	mustBackup(t, backup.SaveAuto(backup.AutoConfig{Dir: dir}))
	b, err := AutoNow("Relayouter")
	mustBackup(t, err)
	now := Records{Providers: map[string]selection{"p": {Picks: []string{"late"}}}, Picker: &history{GroupBy: "maker", Favorites: map[string]bool{"p/b": true}, Recent: []string{"p/b"}}}
	mustBackup(t, now.Restore(backup.All))
	another := Records{Picker: &history{Favorites: map[string]bool{"p/a": true}, Recent: []string{"p/a"}}}
	mustBackup(t, another.Restore(backup.Parts{Settings: true}))
	r, err := Read()
	mustBackup(t, err)
	if r.Picker.GroupBy != "maker" || !r.Picker.Favorites["p/b"] || !slices.Equal(r.Picker.Recent, []string{"p/a", "p/b"}) {
		t.Fatal("import replaced favorites")
	}
	_, point, err := AutoRestore(dir, b.Name, "Relayouter", Records{})
	mustBackup(t, err)
	empty, err := Read()
	mustBackup(t, err)
	if !empty.Empty() {
		t.Fatal("did not restore explicit empty history")
	}
	_, _, err = AutoRestore(dir, point.Name, "Relayouter", r)
	mustBackup(t, err)
	got, err := Read()
	mustBackup(t, err)
	if !reflect.DeepEqual(got, r) {
		t.Fatal("could not recover overwritten history")
	}
}

func TestImportRefusesDifferentServiceAndStalePreview(t *testing.T) {
	testenv.IsolateAccounts(t)
	mustBackup(t, backup.SaveAuto(backup.AutoConfig{Dir: t.TempDir()}))
	p := provider.Provider{ID: "p", Name: "p", Models: []string{"a"}, Key: "synthetic", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true}
	mustBackup(t, provider.Save(p))
	mustBackup(t, provider.SetModelHeaders("p/a", map[string]string{"X-Test": "marker"}))
	b, err := backup.Collect(false, "Relayouter")
	mustBackup(t, err)
	review, err := Preview(b)
	mustBackup(t, err)
	b.Providers[0].Chat = "http://127.0.0.1:2/v1"
	if _, _, err := Restore(b, Records{}, backup.Parts{Providers: true}, "Relayouter", review); !errors.Is(err, ErrTarget) {
		t.Fatal("accepted key reuse", err)
	}
	mustBackup(t, provider.SetModelName("p/a", "new"))
	if _, _, err := Restore(b, Records{}, backup.Parts{Settings: true}, "Relayouter", review); !errors.Is(err, ErrChanged) {
		t.Fatal("stale review accepted", err)
	}
	if settings.Ref().ModelNames["p/a"] != "new" || len(backup.AutoStatus().Backups) != 0 {
		t.Fatal("rejected restore wrote state")
	}
}

func TestManualProviderRestoreParksCurrentPicks(t *testing.T) {
	testenv.IsolateAccounts(t)
	mustBackup(t, backup.SaveAuto(backup.AutoConfig{Dir: t.TempDir()}))
	p := provider.Provider{ID: "vendor", Name: "Vendor", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true, Key: "synthetic", Models: []string{"a"}}
	mustBackup(t, provider.Save(p))
	b, err := backup.Collect(false, "Magpie")
	mustBackup(t, err)
	p.Models = []string{"a", "later"}
	p.Match = []string{"example-*"}
	mustBackup(t, provider.Save(p))
	local := Records{Providers: map[string]selection{"vendor": {Previous: &selection{Picks: []string{"even-older"}}}}}
	mustBackup(t, local.Restore(backup.All))
	_, point, err := Restore(b, Records{}, backup.Parts{Providers: true}, "Relayouter")
	mustBackup(t, err)
	if point.Name == "" {
		t.Fatal("missing checkpoint")
	}
	active, err := provider.Find("vendor")
	mustBackup(t, err)
	if !slices.Equal(active.Models, []string{"a"}) {
		t.Fatal("restored active picks do not match file")
	}
	history, err := Read()
	mustBackup(t, err)
	last := history.Providers["vendor"].Previous
	if last == nil || !slices.Equal(last.Picks, p.Models) || !slices.Equal(last.Rules, p.Match) || last.Previous == nil || !slices.Equal(last.Previous.Picks, []string{"even-older"}) {
		t.Fatal("discarded the local selection history")
	}
}
