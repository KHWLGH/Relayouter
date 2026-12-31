package datadir

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestUninstallReviewProfile(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Cleanup(func() { selectDir("") })
	s := state(t)
	if _, err := StartUninstallReview(); err == nil {
		t.Fatal("opened a missing data directory")
	}
	if _, err := os.Stat(s.path()); !os.IsNotExist(err) {
		t.Fatal("created a selector on first review", err)
	}
	const pending = `{"active":"shared","pending":"0123456789abcdef","profiles":[{"id":"0123456789abcdef","name":"Other"}]}`
	put(t, s.root, "storage.json", pending)
	put(t, s.Dir(Shared), "stash.json", "shared data")
	put(t, s.Dir("0123456789abcdef"), "stash.json", "private data")
	name, err := StartUninstallReview()
	if err != nil || name != s.Name(Shared) || appdir.Config() != s.Dir(Shared) {
		t.Fatal("review switched away from the active shared profile", name, err)
	}
	if contents(t, s.root, "storage.json") != pending || contents(t, s.Dir(Shared), "stash.json") != "shared data" ||
		contents(t, s.Dir("0123456789abcdef"), "stash.json") != "private data" {
		t.Fatal("review modified the selector or a profile")
	}
	put(t, s.root, "storage.json", "{")
	if _, err := StartUninstallReview(); err == nil {
		t.Fatal("fell back to shared data on a corrupt selector")
	}
}

func previewHome(t *testing.T) State {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Cleanup(func() { selectDir("") })
	for _, key := range agentenv.Vars {
		t.Setenv(key, "")
	}
	root := filepath.Join(t.TempDir(), "magpie-preview-123")
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "MAGPIE_TEST_SANDBOX"} {
		t.Setenv(key, root)
	}
	put(t, root, ".magpie-dry-providers", "")
	t.Setenv("MAGPIE_DRY_PROVIDERS", filepath.Join(root, ".magpie-dry-providers"))
	return state(t)
}

func TestAgentPreviewCopy(t *testing.T) {
	s := previewHome(t)
	if err := StartAgentPreview(); err == nil {
		t.Fatal("accepted a missing copy")
	}
	put(t, s.Dir(Shared), "stash.json", "{}")
	if err := StartAgentPreview(); err != nil || appdir.Config() != s.Dir(Shared) {
		t.Fatal("shared copy unavailable", err)
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	if err := StartAgentPreview(); err == nil {
		t.Fatal("accepted an agent directory outside the temporary home")
	}
	t.Setenv("CODEX_HOME", "")
	t.Setenv("MAGPIE_DRY_PROVIDERS", "")
	if err := StartAgentPreview(); err == nil {
		t.Fatal("accepted a direct dry-run command")
	}
}

func TestAgentPreviewPrivateCopy(t *testing.T) {
	s := previewHome(t)
	dir := s.Dir("0123456789abcdef")
	put(t, dir, "stash.json", "{}")
	err := StartAgentPreview()
	if supportsProfiles {
		if err != nil || appdir.Config() != dir {
			t.Fatal("preview missed the copied private stash", appdir.Config(), err)
		}
	} else if err == nil {
		t.Fatal("used the shared directory for a private copy")
	}
	if _, err := os.Stat(s.path()); !os.IsNotExist(err) {
		t.Fatal("created a selector for the copy", err)
	}
	put(t, s.Dir("fedcba9876543210"), "stash.json", "{}")
	if err := StartAgentPreview(); err == nil {
		t.Fatal("chose between ambiguous profiles")
	}
}
