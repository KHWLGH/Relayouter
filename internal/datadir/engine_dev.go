//go:build !packedassets

package datadir

import "github.com/yetone/magpie/internal/appdir"

// Plain go test uses the untouched upstream module. Refuse to silently
// substitute the installed configuration for a selected private directory.
func installedDir() string { return appdir.Config() }
func Independent() bool    { return false }

const supportsProfiles = false

func selectDir(string) {
}
