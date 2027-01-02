package modelbackup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func fixture(t *testing.T) Records {
	testenv.IsolateAccounts(t)
	r := Records{map[string]selection{"relay": {Picks: []string{"custom"}, Rules: []string{"gpt-*"}}}, map[string]offline{"agent": {Hidden: []string{"relay/unlisted"}}}, &history{Favorites: map[string]bool{"relay/fav": true}, Recent: []string{"relay/fav"}}}
	if err := r.Restore(backup.All); err != nil {
		t.Fatal(err)
	}
	return r
}
func TestModelBackupRoundTrip(t *testing.T) {
	want := fixture(t)
	for _, keys := range []bool{true, false} {
		b, err := backup.Collect(keys, "Relayouter")
		if err != nil {
			t.Fatal(err)
		}
		data, err := Seal(b, "example")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = backup.Open(data, "example"); err != nil {
			t.Fatal("upstream did not accept backup", err)
		}
		_, r, err := Open(data, "example")
		if err != nil || !reflect.DeepEqual(r, want) {
			t.Fatal(err, r)
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		delete(fields, "relayouterModels")
		stripped, _ := json.Marshal(fields)
		if _, _, err = Open(stripped, "example"); err == nil {
			t.Fatal("accepted stripped archive")
		}
		testenv.IsolateAccounts(t)
		if err = r.Restore(backup.Parts{Settings: true}); err != nil {
			t.Fatal(err)
		}
		partial, err := Read()
		if err != nil || partial.Providers != nil || !reflect.DeepEqual(partial.Agents, want.Agents) {
			t.Fatal(partial, err)
		}
		if err = r.Restore(backup.Parts{Providers: true}); err != nil {
			t.Fatal(err)
		}
		after, err := Read()
		if err != nil || !reflect.DeepEqual(want, after) {
			t.Fatal(err, after)
		}
	}
}
func TestModelBackupCompat(t *testing.T) {
	want := fixture(t)
	data, err := backup.Seal(backup.Bundle{App: "Magpie", Version: 1}, "pass")
	if err != nil {
		t.Fatal(err)
	}
	_, old, err := Open(data, "pass")
	if err != nil || !old.Empty() {
		t.Fatal(err)
	}
	if err := old.Restore(backup.All); err != nil {
		t.Fatal(err)
	}
	got, err := Read()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	path := filepath.Join(settings.Dir(), names[1])
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(); err == nil {
		t.Fatal("exported incomplete settings")
	}
	if err := want.Restore(backup.All); err == nil {
		t.Fatal("overwrote damaged local records")
	}
}
func TestModelBackupAutomatic(t *testing.T) {
	want := fixture(t)
	if err := backup.SaveAuto(backup.AutoConfig{Dir: t.TempDir(), Hours: 1}); err != nil {
		t.Fatal(err)
	}
	first, err := AutoNow("Relayouter")
	if err != nil {
		t.Fatal(err)
	}
	v := backup.AutoStatus()
	if len(v.Backups) != 1 || v.Backups[0].Name != first.Name {
		t.Fatal("core snapshot not readable", v)
	}
	raw, err := os.ReadFile(filepath.Join(v.Dir, first.Name))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Snapshot(raw)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(err, got)
	}
	if err := (Records{Providers: map[string]selection{"relay": {Picks: []string{"x"}}}}).Restore(backup.All); err != nil {
		t.Fatal(err)
	}
	next, err := AutoTick(time.Now().Add(2*time.Hour), "Relayouter")
	if err != nil || next == nil {
		t.Fatal("did not capture sidecar-only change", err)
	}
	_, undo, err := AutoRestore(v.Dir, first.Name, "Relayouter", got)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Read()
	if err != nil || !reflect.DeepEqual(restored, want) {
		t.Fatal(err, restored)
	}
	raw, err = os.ReadFile(filepath.Join(v.Dir, undo.Name))
	if err != nil {
		t.Fatal(err)
	}
	old, err := Snapshot(raw)
	if err != nil || old.Providers["relay"].Picks[0] != "x" {
		t.Fatal(err, old)
	}
}

func TestUndoRestoresOriginallyEmptySelections(t *testing.T) {
	want := fixture(t)
	if err := backup.SaveAuto(backup.AutoConfig{Dir: t.TempDir(), Hours: 1}); err != nil {
		t.Fatal(err)
	}
	first, err := AutoNow("Relayouter")
	if err != nil {
		t.Fatal(err)
	}
	dir := backup.AutoStatus().Dir
	for _, name := range names {
		if err := os.Remove(filepath.Join(settings.Dir(), name)); err != nil {
			t.Fatal(err)
		}
	}
	_, before, err := AutoRestore(dir, first.Name, "Relayouter", want)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := AutoRestore(dir, before.Name, "Relayouter", Records{}); err != nil {
		t.Fatal(err)
	}
	got, err := Read()
	if err != nil || len(got.Providers)+len(got.Agents) != 0 || got.Picker != nil && len(got.Picker.Favorites)+len(got.Picker.Recent) > 0 {
		t.Fatal("undo kept imported values", err)
	}
}
