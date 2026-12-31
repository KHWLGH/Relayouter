package appupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPortableDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := checkDirectory(dir); err != nil {
		t.Fatal(err)
	}
	for text, ok := range map[string]bool{
		"Relayouter.exe\n":                                 true,
		"Relayouter-Guide\nRelayouter.exe\n":               true,
		"other.exe\n":                                      false,
		"Relayouter.exe\nREADME.md\n":                      false,
		"Relayouter-Guide\nRelayouter.exe\ndata\n":         false,
		"Relayouter-Guide\nRelayouter.exe\nportable.txt\n": false,
	} {
		if err := os.WriteFile(filepath.Join(dir, ".mygo-files"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if (checkDirectory(dir) == nil) != ok {
			t.Fatal(text)
		}
	}
	if err := os.Remove(filepath.Join(dir, ".mygo-files")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, guideDir), 0700); err != nil || checkDirectory(dir) == nil {
		t.Fatal("unexpected claim on an unmanaged directory", err)
	}
}

func TestPreviousVersion(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Relayouter.exe")
	if err := os.WriteFile(exe, []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	prev, err := keepPrevious(exe, "1.0.0", "1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keepPrevious(exe, "1.0.0", "1.1.0"); err == nil {
		t.Fatal("overwrote pending recovery")
	}
	if err := os.WriteFile(exe, []byte("new"), 0700); err != nil {
		t.Fatal(err)
	}
	pending, restart, skipped, err := startup(exe, "1.1.0")
	if err != nil || restart || skipped != "" || pending == nil {
		t.Fatal("first launch", err)
	}
	if err := os.WriteFile(prev.program(), []byte("modified"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, restart, _, err := startup(exe, "1.1.0"); err == nil || restart {
		t.Fatal("unverified rollback")
	}
	if got, _ := os.ReadFile(exe); string(got) != "new" {
		t.Fatal("lost installed program")
	}
	pending.Confirm()
	if _, err := os.Stat(prev.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale recovery directory", err)
	}
}
