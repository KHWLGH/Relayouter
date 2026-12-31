package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/update"
	"github.com/yetone/magpie/relayouter/changelog"
)

func testKey(t *testing.T) (ed25519.PublicKey, string) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, base64.StdEncoding.EncodeToString(key)
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFeedsAndLinkerFlags(t *testing.T) {
	pub, _ := testKey(t)
	for _, tc := range []struct{ repo, url, feed, assets string }{
		{"owner/project", "", "https://github.com/owner/project/releases/latest/download/", "https://github.com/owner/project/releases/download/v0.1.0-preview.2/"},
		{"", "https://example.org/my app/", "https://example.org/my%20app/", "https://example.org/my%20app/"},
		{"", "http://localhost:8080", "http://localhost:8080/", "http://localhost:8080/"},
		{"", "http://127.0.0.1:9999/dev", "http://127.0.0.1:9999/dev/", "http://127.0.0.1:9999/dev/"},
		{"", "http://[::1]/", "http://[::1]/", "http://[::1]/"},
	} {
		c := config{version: "0.1.0-preview.2", repository: tc.repo, baseURL: tc.url}
		feed, base, err := c.urls()
		wantFeed := tc.feed + "update-windows-amd64.json"
		if err != nil || feed != wantFeed || base != tc.assets {
			t.Fatalf("feed %q, assets %q: %v", feed, base, err)
		}
		want := "-X github.com/egoist/mygo.packageUpdateFeed=" + wantFeed +
			" -X github.com/egoist/mygo.packageUpdateKey=" + base64.StdEncoding.EncodeToString(pub) +
			" -X github.com/yetone/magpie/relayouter/internal/appupdate.Repository=" + tc.repo +
			" -X github.com/yetone/magpie/relayouter/internal/appupdate.Feed=" + wantFeed
		if got := linkerFlags(feed, c.repository, pub); got != want {
			t.Fatalf("flags: %s", got)
		}
		resolved, err := update.ResolvePrereleaseFeed(t.Context(), feed, func(_ context.Context, u string) (io.ReadCloser, error) {
			if tc.repo == "" || !strings.HasPrefix(u, "https://api.github.com/repos/owner/project/releases?") {
				t.Fatalf("unexpected GitHub request %q", u)
			}
			return io.NopCloser(strings.NewReader(`[{"tag_name":"v0.1.0","draft":true},{"tag_name":"v0.1.0-preview.2","prerelease":true},{"tag_name":"v0.0.9"}]`)), nil
		})
		if err != nil || resolved != tc.assets+"update-windows-amd64.json" {
			t.Fatalf("resolved preview URL %q: %v", resolved, err)
		}
	}
}

func TestConfigurationErrors(t *testing.T) {
	for _, c := range []config{
		{}, {repository: "owner/repo", baseURL: "https://example.org"},
		{repository: "owner"}, {repository: "owner/.."}, {repository: "owner/x -X bad"},
		{baseURL: "http://example.org"}, {baseURL: "http://localhost.example.org"},
		{baseURL: "https://example.org/?token=value"}, {baseURL: "https://example.org/#"},
		{baseURL: "https://user@example.org"},
	} {
		if _, _, err := c.urls(); err == nil {
			t.Errorf("accepted invalid source %+v", c)
		}
	}
	for _, version := range []string{"", "v0.1.0", "0.1", "0.1.0-preview.02", "../other", "0.1.0 -X bad"} {
		if validVersion(version) {
			t.Errorf("accepted version %q", version)
		}
	}

	dir := t.TempDir()
	pub, secret := testKey(t)
	c := config{version: "0.1.0", repository: "owner/project", publicKeyFile: filepath.Join(dir, "test.pub")}
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", "")
	writeFile(t, c.publicKeyFile, []byte(base64.StdEncoding.EncodeToString(pub)+"\n"))
	if got, key, err := c.keys(); err != nil || key != nil || !got.Equal(pub) {
		t.Fatalf("public-only build: %v", err)
	}
	c.out = dir
	if err := c.run(""); err == nil {
		t.Fatal("signing preflight succeeded without private key")
	}
	c.keyFile = filepath.Join(dir, "test.key")
	writeFile(t, c.keyFile, []byte(secret+"\n"))
	if _, _, err := c.keys(); err != nil {
		t.Fatal(err)
	}
	_, other := testKey(t)
	writeFile(t, c.keyFile, []byte(other))
	if _, _, err := c.keys(); err == nil {
		t.Fatal("accepted mismatched signing key")
	}
}

func TestSignedReleaseAndDirectDeltas(t *testing.T) {
	pub, secret := testKey(t)
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", secret)
	root := t.TempDir()
	exe := filepath.Join(root, "arbitrary sample.bin")
	writeFile(t, filepath.Join(root, "README.md"), []byte("must stay local"))
	payload := make([]byte, 32<<10)
	rand.Read(payload)
	history := t.TempDir()
	c := config{repository: "owner/project", out: history}
	versions := []string{"0.1.0-preview.10", "0.1.0-preview.9", "0.1.0-preview.2"}
	bases := map[string]string{}
	for i, version := range versions {
		old := bytes.Clone(payload)
		old[100+i] ^= 0xff
		bases[version] = t.TempDir()
		writeFile(t, filepath.Join(bases[version], executable), old)
		if i == 2 {
			// A trusted executable from a ZIP-only release.
			if err := copyExecutable(filepath.Join(bases[version], executable), filepath.Join(history, version)); err != nil {
				t.Fatal(err)
			}
			continue
		}
		c.version = version
		writeFile(t, exe, old)
		if err := c.run(exe); err != nil {
			t.Fatal(err)
		}
	}
	// These directories must be skipped by semantic version and count.
	for _, v := range []string{"0.1.0-preview.1", "0.1.0", "unrelated"} {
		if err := os.Mkdir(filepath.Join(history, v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c.history = history
	c.version = "0.1.0-preview.11"
	writeFile(t, exe, payload)
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(history, c.version)
	var m update.Manifest
	if err := json.Unmarshal(readFile(t, filepath.Join(dir, manifestName)), &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != c.version || len(m.Deltas) != 3 || len(m.Previous) != 2 {
		t.Fatalf("manifest: %+v", m)
	}
	base := "https://github.com/owner/project/releases/download/v0.1.0-preview.11/"
	verify := func(name, u string, size int64, sig string) *bytes.Reader {
		t.Helper()
		data := readFile(t, filepath.Join(dir, name))
		digest := sha256.Sum256(data)
		if u != base+name || int64(len(data)) != size || update.Verify(pub, digest[:], sig) != nil {
			t.Fatalf("invalid signed asset %s", u)
		}
		return bytes.NewReader(data)
	}
	check := func(dir string) {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != executable ||
			!bytes.Equal(readFile(t, filepath.Join(dir, executable)), payload) {
			t.Fatalf("expected only the new executable in %s: %v", dir, err)
		}
	}
	full := verify(archiveName(c.version), m.URL, m.Size, m.Signature)
	unpacked := t.TempDir()
	if err := update.ExtractArchive(full, unpacked); err != nil {
		t.Fatal(err)
	}
	check(unpacked)
	for i, d := range m.Deltas {
		if d.From != versions[i] || d.Size >= m.Size {
			t.Fatalf("unexpected delta %d: %+v", i, d)
		}
		if i < 2 && m.Previous[i].Version != d.From {
			t.Fatalf("wrong previous archive: %+v", m.Previous[i])
		}
		name := "Relayouter-" + d.From + "-to-" + c.version + "-windows-amd64.delta"
		patch := verify(name, d.URL, d.Size, d.Signature)
		dest := filepath.Join(t.TempDir(), "applied")
		if err := update.ApplyDelta(patch, d.Size, d.From, c.version, bases[d.From], dest); err != nil {
			t.Fatal(err)
		}
		check(dest)
	}
}

func TestEmbeddedReleaseNotes(t *testing.T) {
	_, secret := testKey(t)
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", secret)
	release := changelog.History()[0]
	c := config{version: release.Version, repository: "owner/project", out: t.TempDir()}
	exe := filepath.Join(t.TempDir(), executable)
	writeFile(t, exe, []byte("sample"))
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	var m update.Manifest
	if err := json.Unmarshal(readFile(t, filepath.Join(c.out, c.version, manifestName)), &m); err != nil {
		t.Fatal(err)
	}
	zh, en, ok := strings.Cut(m.Notes, changelog.EnglishHeading)
	if !ok || zh != release.Chinese || en != release.English || zh == "" || en == "" {
		t.Fatal("manifest is missing the bilingual release notes")
	}
}

func TestReleaseOmitsLargerDelta(t *testing.T) {
	_, secret := testKey(t)
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", secret)
	root := t.TempDir()
	c := config{version: "0.1.1", repository: "owner/project", out: root, history: root, changelog: filepath.Join(root, "notes.md")}
	writeFile(t, c.changelog, []byte("## 0.1.1\n\n- Current release\n\n## 0.1.0\n\n- Old release\n"))
	exe := filepath.Join(root, executable)
	writeFile(t, exe, []byte("old"))
	if err := copyExecutable(exe, filepath.Join(root, "0.1.0")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, exe, []byte("new"))
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, c.version)
	var m update.Manifest
	if err := json.Unmarshal(readFile(t, filepath.Join(dir, manifestName)), &m); err != nil {
		t.Fatal(err)
	}
	if m.Notes != "- Current release" || len(m.Deltas) != 0 {
		t.Fatalf("unexpected notes or delta: %+v", m)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("expected only manifest and full archive: %v %v", entries, err)
	}
}

func TestRejectCorruptHistory(t *testing.T) {
	_, secret := testKey(t)
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", secret)
	root := t.TempDir()
	c := config{version: "0.1.0-preview.1", baseURL: "http://localhost:8080", out: root}
	exe := filepath.Join(t.TempDir(), "sample")
	writeFile(t, exe, []byte("small sample"))
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, c.version)
	path := filepath.Join(dir, archiveName(c.version))
	data := readFile(t, path)
	data[0] ^= 1
	writeFile(t, path, data)
	writeFile(t, filepath.Join(dir, executable), []byte("no fallback"))
	c.history = root
	c.version = "0.1.0-preview.2"
	if err := c.run(exe); err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Fatalf("expected a signature failure: %v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
		t.Fatalf("partial release after failure: %v %v", entries, err)
	}
}
