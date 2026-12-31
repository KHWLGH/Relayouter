package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/internal/update"
	"github.com/yetone/magpie/relayouter/changelog"
)

const deltaCount = 3

func earlierVersions(history, version string) ([]string, error) {
	if history == "" {
		return nil, nil
	}
	dirs, err := os.ReadDir(history)
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, dir := range dirs {
		v := dir.Name()
		if dir.IsDir() && validVersion(v) && update.Compare(v, version) < 0 {
			versions = append(versions, v)
		}
	}
	slices.SortFunc(versions, func(a, b string) int { return update.Compare(b, a) })
	return versions[:min(len(versions), deltaCount)], nil
}

func archiveName(version string) string {
	return "Relayouter-" + version + "-" + target + ".tar.gz"
}

func (c config) writeRelease(exe, dest, base string, key ed25519.PrivateKey, versions []string) error {
	if err := os.MkdirAll(c.out, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(c.out, ".update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	// All payloads use the same snapshot, even if the input changes during a build.
	current := filepath.Join(work, "current")
	if err := copyExecutable(exe, current); err != nil {
		return err
	}
	files := filepath.Join(work, "release")
	if err := os.Mkdir(files, 0o755); err != nil {
		return err
	}
	entries := []string{executable}
	name := archiveName(c.version)
	m := update.Manifest{
		Version: c.version,
		Date:    time.Now().UTC().Format(time.RFC3339),
		URL:     base + name,
	}
	if c.changelog != "" {
		notes, err := os.ReadFile(c.changelog)
		if err != nil {
			return err
		}
		m.Notes = update.ReleaseNotes(string(notes), c.version)
	} else {
		m.Notes = changelog.UpdateNotes(c.version)
	}
	m.Size, m.Signature, err = writeSigned(filepath.Join(files, name), key, func(w io.Writer) error {
		return update.WriteArchive(w, current, entries)
	})
	if err != nil {
		return err
	}
	for _, from := range versions {
		old := filepath.Join(work, from)
		archive, err := readBase(filepath.Join(c.history, from), from, old, key.Public().(ed25519.PublicKey))
		if err != nil {
			return fmt.Errorf("history %s: %w", from, err)
		}
		// MyGo's next build uses this archive and up to two earlier signed ones.
		if archive != nil && len(m.Previous) < deltaCount-1 {
			m.Previous = append(m.Previous, *archive)
		}
		name := "Relayouter-" + from + "-to-" + c.version + "-" + target + ".delta"
		d := update.Delta{From: from, URL: base + name}
		d.Size, d.Signature, err = writeSigned(filepath.Join(files, name), key, func(w io.Writer) error {
			return update.WriteDelta(w, from, c.version, old, current, entries)
		})
		if err != nil {
			return fmt.Errorf("delta from %s: %w", from, err)
		}
		if d.Size >= m.Size {
			if err := os.Remove(filepath.Join(files, name)); err != nil {
				return err
			}
			continue
		}
		m.Deltas = append(m.Deltas, d)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(files, manifestName), append(data, '\n'), 0o644); err != nil {
		return err
	}
	// Expose only the finished set, together, without stale files from another build.
	if err := os.Rename(files, dest); err != nil {
		return err
	}
	fmt.Printf("Signed %s (%d direct deltas)\n", filepath.Join(dest, manifestName), len(m.Deltas))
	return nil
}

func copyExecutable(src, dir string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("expected a nonempty file: %s", src)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(filepath.Join(dir, executable), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func writeSigned(path string, key ed25519.PrivateKey, write func(io.Writer) error) (int64, string, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, "", err
	}
	sum := sha256.New()
	err = write(io.MultiWriter(f, sum))
	if err := errors.Join(err, f.Close()); err != nil {
		return 0, "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, "", err
	}
	if info.Size() > update.MaxArchiveSize {
		return 0, "", fmt.Errorf("%s exceeds MyGo's download limit", path)
	}
	return info.Size(), update.Sign(key, sum.Sum(nil)), nil
}

// readBase never fetches a URL. A directory with a manifest must have a valid
// signed archive. Older ZIP-only releases can supply just the trusted executable.
func readBase(dir, version, old string, pub ed25519.PublicKey) (*update.Archive, error) {
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, copyExecutable(filepath.Join(dir, executable), old)
	}
	if err != nil {
		return nil, err
	}
	var m update.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Version != version || m.URL == "" || m.Size <= 0 || m.Size > update.MaxArchiveSize {
		return nil, errors.New("invalid archive metadata or wrong version")
	}
	f, err := os.Open(filepath.Join(dir, archiveName(version)))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(f, m.Size+1))
	if err != nil {
		return nil, err
	}
	if n != m.Size {
		return nil, errors.New("archive size does not match the manifest")
	}
	if err := update.Verify(pub, sum.Sum(nil), m.Signature); err != nil {
		return nil, err
	}
	if err := update.ExtractArchive(io.NewSectionReader(f, 0, n), old); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(old)
	if err != nil {
		return nil, err
	}
	if len(entries) != 1 || entries[0].Name() != executable || !entries[0].Type().IsRegular() {
		return nil, fmt.Errorf("expected only %s in the update archive", executable)
	}
	return &update.Archive{Version: version, URL: m.URL, Size: m.Size, Signature: m.Signature}, nil
}
