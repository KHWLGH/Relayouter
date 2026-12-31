//go:build windows && smoke

package appupdate

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var releaseVersion = flag.String("release-version", "", "expected Relayouter product version")

func TestPackagedMetadata(t *testing.T) {
	version := *releaseVersion
	if version == "" {
		t.Skip("run build.ps1 -Task Smoke to check the packaged version")
	}
	path := filepath.Join("..", "..", "dist", "Relayouter.exe")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "Relayouter.exe")
	if err := os.WriteFile(exe, original, 0700); err != nil {
		t.Fatal(err)
	}
	if !matchesVersion(exe, version) || matchesVersion(exe, "invalid") {
		t.Fatal("version mismatch", version)
	}
	failed := version + "-failed"
	if _, err := keepPrevious(exe, version, failed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("failed release"), 0700); err != nil {
		t.Fatal(err)
	}
	if p, _, _, err := startup(exe, failed); err != nil || p == nil {
		t.Fatal("first start", err)
	}
	if _, again, _, err := startup(exe, failed); err != nil || !again || !matchesVersion(exe, version) {
		t.Fatal("startup failure was not rolled back", err)
	}
	if _, again, skipped, err := startup(exe, version); err != nil || again || skipped != failed {
		t.Fatal("restored launch", err)
	}
}
