package datadir

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/appdir"
)

// StartUninstallReview reads the committed selection without initializing a
// first profile, switching directories or consuming a pending choice.
func StartUninstallReview() (string, error) {
	if Portable() {
		return "", errors.New("请在便携版的「Agents」中检查接入")
	}
	if _, err := appdir.Home(); err != nil {
		return "", err
	}
	s, err := Read()
	if err != nil {
		return "", err
	}
	if s.Active == "" {
		return "", errors.New("请先打开 Relayouter 核对数据目录和接入记录")
	}
	if err := s.openAgentProfile(); err != nil {
		return "", err
	}
	return s.Name(s.Active), nil
}

func (s State) openAgentProfile() error {
	if err := s.check(s.Active); err != nil {
		return err
	}
	if s.Active == Shared {
		if info, err := os.Stat(installedDir()); err != nil || !info.IsDir() {
			return errors.New("找不到共用 Magpie 目录，请核对数据目录和接入记录")
		}
		selectDir("")
		return nil
	}
	if !supportsProfiles {
		return errors.New("当前版本无法加载独立数据目录")
	}
	selectDir(s.Dir(s.Active))
	return nil
}

// DisconnectPreview copies the active engine directory, but not the
// storage.json above profiles/<id>. Resolve only the copy in its temporary
// home so the dry run uses the same stash as the confirmed disconnect.
func StartAgentPreview() error {
	invalid := errors.New("无法确认 Agent 预览副本")
	home, err := os.UserHomeDir()
	if err != nil || Portable() || !filepath.IsAbs(home) || !strings.HasPrefix(filepath.Base(home), "magpie-preview-") ||
		os.Getenv("MAGPIE_TEST_SANDBOX") != home || os.Getenv("MAGPIE_DRY_PROVIDERS") != filepath.Join(home, ".magpie-dry-providers") {
		return invalid
	}
	// Windows environment names are case-insensitive. Reject an override
	// the dry run's environment remapping might have passed through.
	inside := func(path string) bool {
		rel, err := filepath.Rel(home, path)
		return err == nil && filepath.IsLocal(rel)
	}
	dirs := []string{"HOME", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"}
	for _, key := range append(dirs, agentenv.Vars...) {
		if value := os.Getenv(key); value != "" && !agentenv.NotPaths[key] && !inside(value) {
			return invalid
		}
	}
	root, err := ConfigDir()
	if err != nil || !inside(root) || !inside(installedDir()) {
		return invalid
	}
	s := State{root: root}
	profiles, err := os.ReadDir(s.ProfilesDir())
	if errors.Is(err, os.ErrNotExist) {
		s.Active = Shared
		return s.openAgentProfile()
	}
	if err != nil || len(profiles) != 1 {
		return invalid
	}
	if _, err := os.Lstat(installedDir()); !errors.Is(err, os.ErrNotExist) {
		return invalid
	}
	s.Active = profiles[0].Name()
	s.Profiles = []Profile{{ID: s.Active, Name: "预览"}}
	if !s.valid() {
		return invalid
	}
	return s.openAgentProfile()
}
