package datadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
)

var (
	portableRoot string
	magpieSource string
	pathErr      error
)

// UseExecutable fixes the location before either the desktop or a helper
// opens a profile. It returns the portable root for the desktop framework.
func UseExecutable(exe string) string {
	appdir.UseExecutable("")
	selectDir("")
	if runtime.GOOS != "windows" {
		return ""
	}
	portableRoot, pathErr = portableDir(exe)
	if Portable() {
		// The engine's installed path also follows UseExecutable once we
		// select a portable profile. Keep the real path for explicit imports.
		magpieSource = installedDir()
	}
	return portableRoot
}

func portableDir(exe string) (string, error) {
	if !filepath.IsAbs(exe) {
		return "", errors.New("无法确定 Relayouter 所在目录")
	}
	base := filepath.Dir(exe)
	// During an update the running window launches its matching indexer
	// from the saved copy of the executable.
	if strings.EqualFold(filepath.Base(base), ".relayouter-previous") && strings.EqualFold(filepath.Base(exe), "Relayouter.exe") {
		base = filepath.Dir(base)
	}
	marker := filepath.Join(base, "portable.txt")
	info, err := os.Lstat(marker)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	root := filepath.Join(base, "data")
	if !appdir.TrustBeside(exe, marker) || !appdir.TrustBeside(exe, root) {
		return "", fmt.Errorf("请检查便携版标记和数据目录的所有者：%s", base)
	}
	if info, err := os.Lstat(root); err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
		return "", fmt.Errorf("便携数据目录不可用：%s", root)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return root, nil
}

func Portable() bool { return portableRoot != "" }

// ConfigDir holds the profile selector and preferences shared by its profiles.
func ConfigDir() (string, error) {
	if Portable() || pathErr != nil {
		return portableRoot, pathErr
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Relayouter"), nil
}

// Give each profile its own engine data/cache tree. UseExecutable resolves
// the data folder next to the supplied path without changing Agent homes.
func selectPortable(dir string) error {
	appdir.UseExecutable(filepath.Join(filepath.Dir(dir), "Relayouter.exe"))
	if !strings.EqualFold(appdir.Portable(), dir) {
		return fmt.Errorf("无法使用便携数据目录：%s", dir)
	}
	return nil
}
