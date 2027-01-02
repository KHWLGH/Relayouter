//go:build !windows

package modelbackup

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

// Keep the private key in the local profile, never beside a snapshot in
// the user's chosen backup directory. The profile locks guard creation.
func protectUndo(raw []byte, context string, seal bool) ([]byte, error) {
	path := filepath.Join(settings.Dir(), "relayouter-restore.key")
	if edit.IsLink(path) || edit.IsHardLink(path) {
		return nil, backup.ErrCorrupt
	}
	key, err := os.ReadFile(path)
	if seal && errors.Is(err, os.ErrNotExist) {
		key = []byte(rand.Text())
		err = edit.WritePrivate(path, key)
	}
	if err != nil {
		return nil, err
	}
	if len(key) < 26 {
		return nil, backup.ErrCorrupt
	}
	if seal {
		return backup.SealData(raw, string(key)+context)
	}
	return backup.OpenData(raw, string(key)+context)
}
