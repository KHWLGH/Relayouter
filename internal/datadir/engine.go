//go:build packedassets

package datadir

import "github.com/yetone/magpie/internal/appdir"

func installedDir() string { return appdir.InstalledConfig() }
func Independent() bool    { return Portable() || appdir.RelayouterConfig != "" }

const supportsProfiles = true

func selectDir(dir string) {
	appdir.RelayouterConfig = dir
}
