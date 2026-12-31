//go:build !packedassets

package datadir

import (
	"errors"
	"os"
	"testing"

	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestStorageDevFirstRun(t *testing.T) {
	testenv.IsolateAccounts(t)
	s := state(t)
	source := s.Dir(Shared)
	for _, desktop := range []bool{true, false} {
		if _, err := Start(desktop); !errors.Is(err, errProfilesUnavailable) {
			t.Fatal("expected an explicit build requirement", err)
		}
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("created Magpie data", err)
	}
	put(t, source, "settings.json", "{}")
	for _, desktop := range []bool{true, false} {
		firstChoice(t, desktop)
	}
	for _, path := range []string{s.path(), s.path() + ".lock", s.ProfilesDir()} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("wrote a development profile", path, err)
		}
	}
	if files, err := os.ReadDir(source); err != nil || len(files) != 1 || contents(t, source, "settings.json") != "{}" {
		t.Fatal("changed Magpie data", files, err)
	}
}

func TestStorageDevPreservesPrivateSelection(t *testing.T) {
	testenv.IsolateAccounts(t)
	s := state(t)
	for _, record := range []string{
		`{"active":"0123456789abcdef","profiles":[{"id":"0123456789abcdef","name":"Private"}]}`,
		`{"active":"shared","pending":"0123456789abcdef","profiles":[{"id":"0123456789abcdef","name":"Private"}]}`,
	} {
		put(t, s.root, "storage.json", record)
		for _, desktop := range []bool{true, false} {
			_, err := Start(desktop)
			if !errors.Is(err, errProfilesUnavailable) || contents(t, s.root, "storage.json") != record {
				t.Fatal("ignored or changed private selection", err)
			}
		}
	}
}
