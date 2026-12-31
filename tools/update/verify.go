package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/internal/update"
	"github.com/yetone/magpie/relayouter/changelog"
)

// Only return upload names after validating the entire set. This also lets a
// failed upload resume from disk without signing a different build or date.
func (c config) verifyRelease(portable string) ([]string, error) {
	if !validVersion(c.version) {
		return nil, errors.New("invalid release version")
	}
	_, base, err := c.urls()
	if err != nil {
		return nil, err
	}
	key, err := os.ReadFile(c.publicKeyFile)
	if err != nil {
		return nil, err
	}
	pub, err := update.ParsePublicKey(string(key))
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(c.history, c.version)
	raw, err := os.ReadFile(filepath.Join(dir, c.manifestName()))
	if err != nil {
		return nil, err
	}
	var m update.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	archive := c.archiveName(c.version)
	if m.URL != base+archive || m.Notes != changelog.UpdateNotes(c.version) {
		return nil, errors.New("unexpected download URL or release notes")
	}
	unpacked, err := os.MkdirTemp("", "relayouter-verify-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(unpacked)
	if _, err := c.readBase(historyBase{version: c.version}, unpacked, pub); err != nil {
		return nil, err
	}
	got, err := payloadDigests(unpacked)
	if err != nil {
		return nil, err
	}
	want, err := payloadDigests(portable)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(got, want) {
		return nil, errors.New("signed executable or guide differs from the portable package")
	}
	names := []string{archive}
	for _, d := range m.Deltas {
		name := "Relayouter-" + d.From + "-to-" + c.version + "-" + c.target() + ".delta"
		if !validVersion(d.From) || d.URL != base+name || d.Size <= 0 || d.Size >= m.Size {
			return nil, errors.New("invalid delta metadata")
		}
		digest, size, err := fileDigest(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if size != d.Size || update.Verify(pub, digest[:], d.Signature) != nil {
			return nil, fmt.Errorf("invalid signed delta %s", name)
		}
		names = append(names, name)
	}
	return append(names, c.manifestName()), nil
}

func payloadDigests(dir string) (map[string][sha256.Size]byte, error) {
	files := make(map[string][sha256.Size]byte)
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || name == "portable.txt" || name == ".mygo-files" {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected entry %s", name)
		}
		files[name], _, err = fileDigest(filepath.Join(dir, name))
		return err
	})
	return files, err
}

func fileDigest(path string) (digest [sha256.Size]byte, size int64, err error) {
	file, err := os.Open(path)
	if err != nil {
		return digest, 0, err
	}
	defer file.Close()
	sum := sha256.New()
	size, err = io.Copy(sum, file)
	sum.Sum(digest[:0])
	return digest, size, err
}
