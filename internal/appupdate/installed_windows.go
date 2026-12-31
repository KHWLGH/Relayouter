package appupdate

import (
	"log"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Keep the existing name-based MyGo login item and instance lock. The
// installer's separate ID is only used by Windows Settings. Publish a new
// version there once the desktop has confirmed startup in that installation.
func refreshInstalledVersion(dir, version string) {
	const path = `Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.khwlgh.relayouter`
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	location, _, err := key.GetStringValue("InstallLocation")
	if err != nil || !strings.EqualFold(filepath.Clean(location), dir) {
		return
	}
	if err := key.SetStringValue("DisplayVersion", version); err != nil {
		log.Printf("updating installed version: %v", err)
	}
}
