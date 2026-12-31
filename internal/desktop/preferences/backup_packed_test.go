//go:build packedassets

package preferences

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestBackupRelayouterMigration(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(settings.Dir(), "autobackup.json")
	local := filepath.Join(settings.Dir(), "relayouter-autobackup.json")
	for _, invalid := range []string{"", "null", "{", `{"signIns":true}`, `{"dir":"relative"}`} {
		if err := os.WriteFile(legacy, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := backup.LoadAuto(); err == nil {
			t.Fatal("accepted invalid legacy schedule")
		}
		if _, err := os.Stat(local); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("failed migration persisted defaults")
		}
	}
	cfg := backup.AutoConfig{
		Off: true, Hours: 6, Keep: 3, Dir: t.TempDir(), NoSkills: true, NoMCP: true,
		SignIns: true, Passphrase: "  fixture passphrase  ",
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data = append([]byte("\xef\xbb\xbf"), data...)
	if err := os.WriteFile(legacy, data, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := backup.LoadAuto(); err != nil || got != cfg {
		t.Fatal("did not import the complete schedule", err)
	}
	if made, err := backup.AutoTick(time.Now(), "Relayouter"); err != nil || made != nil {
		t.Fatal("ran a disabled schedule", err)
	}
	cfg.Hours = 168
	if err := backup.SaveAuto(cfg); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(legacy); err != nil || !bytes.Equal(got, data) {
		t.Fatal("changed the original client's schedule")
	}
	if err := os.WriteFile(legacy, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := backup.LoadAuto(); err != nil || got != cfg {
		t.Fatal("reimported another client's edits", err)
	}
	if err := os.WriteFile(local, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.AutoTick(time.Now(), "Relayouter"); err == nil {
		t.Fatal("a damaged local schedule fell back to the original")
	}
}

func TestBackupRelayouterFirstRun(t *testing.T) {
	testenv.IsolateAccounts(t)
	if got, err := backup.LoadAuto(); err != nil || got != (backup.AutoConfig{}) {
		t.Fatal("failed to initialize defaults", err)
	}
	legacy := filepath.Join(settings.Dir(), "autobackup.json")
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created another client's schedule")
	}
	if err := os.WriteFile(legacy, []byte(`{"off":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := backup.LoadAuto(); err != nil || got.Off {
		t.Fatal("defaults were not persisted independently", err)
	}
}

func TestBackupRelayouterSharedFolder(t *testing.T) {
	p, host := backupTestPage(t)
	root := t.TempDir()
	dir := filepath.Join(root, "[a]")
	cfg := backup.AutoConfig{Dir: dir, Keep: 1}
	if err := backup.SaveAuto(cfg); err != nil {
		t.Fatal(err)
	}
	s := settings.Settings{
		DayStart: 2, UpdateProxy: "http://private-proxy.invalid:8800",
		OTel: settings.OTel{Endpoint: "https://private-otel.invalid", Headers: map[string]string{"X-Token": "private-token"}},
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	export, err := (backupOptions{keys: true}).collect()
	if err != nil || export.Settings == nil || export.Settings.UpdateProxy != "" || export.Settings.UpdateProxyCustom != "" ||
		export.Settings.OTel.Endpoint != "" || len(export.Settings.OTel.Headers) != 0 {
		t.Fatal("local credentials in encrypted export", err)
	}
	seed, err := backup.AutoNow("Relayouter")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readAutoFile(dir, seed)
	if err != nil || bytes.Contains(raw, []byte("private-")) {
		t.Fatal("snapshot unreadable or contains local credentials", err)
	}
	// The outer metadata is separate from the checksummed bundle. Simulate
	// both generations of clients in one folder with identical content.
	old := bytes.Replace(raw, []byte(`"app":"Relayouter"`), []byte(`"app":"magpie"`), 1)
	if err := os.Remove(filepath.Join(dir, seed.Name)); err != nil {
		t.Fatal(err)
	}
	const oldName = "magpie-20050101-010203-auto.json"
	retained := map[string][]byte{
		oldName:                                old,
		"magpie-20050101-010204-restore.json":  bytes.Replace(old, []byte(`"reason":"auto"`), []byte(`"reason":"restore"`), 1),
		"magpie-20050101-010205-auto.json":     raw,
		"relayouter-20050101-010206-auto.json": old,
		"relayouter-20050101-010207-auto.json": []byte("{"),
		".magpie-backup-123.tmp":               []byte("other client"),
		".relayouter-backup-notes.tmp":         []byte("unrelated"),
	}
	aged := time.Now().Add(-2 * time.Hour)
	for name, data := range retained {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, aged, aged); err != nil {
			t.Fatal(err)
		}
	}
	// A glob containing the configured directory would match this sibling.
	other := filepath.Join(root, "a", ".relayouter-backup-123.tmp")
	if err := os.MkdirAll(filepath.Dir(other), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("other folder"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(other, aged, aged); err != nil {
		t.Fatal(err)
	}
	if err := backup.SaveAuto(cfg); err != nil {
		t.Fatal(err)
	}
	first, err := backup.AutoTick(time.Now(), "Relayouter")
	if err != nil || first == nil || !strings.HasPrefix(first.Name, "relayouter-") || first.App != "Relayouter" {
		t.Fatal("another client's snapshot suppressed the schedule", err)
	}
	s.DayStart = 5
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.AutoNow("Relayouter 1.0.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, first.Name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("retention did not prune the previous Relayouter snapshot")
	}
	v := backup.AutoStatus()
	i := slices.IndexFunc(v.Backups, func(b backup.AutoBackup) bool { return b.Name == oldName && b.App == "magpie" })
	if i < 0 {
		t.Fatal("legacy snapshot not listed")
	}
	p.previewAuto(dir, v.Backups[i])
	if _, err := host.sheet.Apply(t.Context()); err != nil || settings.Load().DayStart != 2 {
		t.Fatal("could not restore legacy snapshot", err)
	}
	if !slices.ContainsFunc(backup.AutoStatus().Backups, func(b backup.AutoBackup) bool {
		return b.Reason == backup.ReasonRestore && b.App == "Relayouter" && strings.HasPrefix(b.Name, "relayouter-")
	}) {
		t.Fatal("missing Relayouter restore point")
	}
	for name, want := range retained {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(got, want) {
			t.Fatal("pruned or edited unrelated file", name, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("pruned another directory", err)
	}
}
