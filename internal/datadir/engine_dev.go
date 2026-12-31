//go:build !packedassets

package datadir

import "github.com/yetone/magpie/internal/appdir"

// The untouched upstream module supports portable profiles through
// UseExecutable. Installed private profiles need the packed engine.
func installedDir() string { return appdir.Config() }
func Independent() bool    { return Portable() }

const supportsProfiles = false

func selectDir(string) {
}
