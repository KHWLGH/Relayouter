package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"debug/pe"
	"encoding/base64"
	"encoding/binary"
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

// Construct a small PE32+ header without depending on the host architecture.
func testPE(t *testing.T, machine uint16, body []byte) []byte {
	t.Helper()
	var header struct {
		DOS       [64]byte
		Signature [4]byte
		File      pe.FileHeader
		Optional  pe.OptionalHeader64
	}
	copy(header.DOS[:], "MZ")
	binary.LittleEndian.PutUint32(header.DOS[0x3c:], uint32(len(header.DOS)))
	copy(header.Signature[:], "PE")
	header.File.Machine = machine
	header.File.Characteristics = pe.IMAGE_FILE_EXECUTABLE_IMAGE
	header.File.SizeOfOptionalHeader = uint16(binary.Size(header.Optional))
	header.Optional.Magic = 0x20b
	header.Optional.NumberOfRvaAndSizes = uint32(len(header.Optional.DataDirectory))
	data, err := binary.Append(nil, binary.LittleEndian, header)
	if err != nil {
		t.Fatal(err)
	}
	return append(data, body...)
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

func readManifest(t *testing.T, path string) update.Manifest {
	t.Helper()
	var m update.Manifest
	if err := json.Unmarshal(readFile(t, path), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestFeedsAndLinkerFlags(t *testing.T) {
	testFeedsAndLinkerFlags(t, "", "update-windows-amd64.json")
	testFeedsAndLinkerFlags(t, "amd64", "update-windows-amd64.json")
	testFeedsAndLinkerFlags(t, "arm64", "update-windows-arm64.json")
}

func testFeedsAndLinkerFlags(t *testing.T, arch, manifestName string) {
	t.Helper()
	pub, _ := testKey(t)
	for _, tc := range []struct{ repo, url, feed, assets string }{
		{"owner/project", "", "https://github.com/owner/project/releases/latest/download/", "https://github.com/owner/project/releases/download/v0.1.0-preview.2/"},
		{"", "https://example.org/my app/", "https://example.org/my%20app/", "https://example.org/my%20app/"},
		{"", "http://localhost:8080", "http://localhost:8080/", "http://localhost:8080/"},
		{"", "http://127.0.0.1:9999/dev", "http://127.0.0.1:9999/dev/", "http://127.0.0.1:9999/dev/"},
		{"", "http://[::1]/", "http://[::1]/", "http://[::1]/"},
	} {
		c := config{version: "0.1.0-preview.2", arch: arch, repository: tc.repo, baseURL: tc.url}
		feed, base, err := c.urls()
		wantFeed := tc.feed + manifestName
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
		if err != nil || resolved != tc.assets+manifestName {
			t.Fatalf("resolved preview URL %q: %v", resolved, err)
		}
	}
}

func TestARM64GuideAndMixedHistory(t *testing.T) {
	pub, secret := testKey(t)
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", secret)
	history := t.TempDir()
	const base = "https://example.org/updates/"
	c := config{arch: "arm64", version: "1.0.0", baseURL: base, out: history}
	body := make([]byte, 16<<10)
	rand.Read(body)
	arm := filepath.Join(t.TempDir(), executable)
	writeFile(t, arm, testPE(t, pe.IMAGE_FILE_MACHINE_ARM64, body))
	if err := c.run(arm); err != nil {
		t.Fatal(err)
	}

	// The next version adds a guide and is available for both architectures.
	c.version = "1.0.1"
	c.guide = t.TempDir()
	if err := os.Mkdir(filepath.Join(c.guide, "en"), 0o755); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(c.guide, "en", "index.html")
	writeFile(t, page, []byte("old page"))
	writeFile(t, filepath.Join(c.guide, "LICENSE"), []byte("license"))
	if err := c.run(arm); err != nil {
		t.Fatal(err)
	}
	x64 := filepath.Join(t.TempDir(), executable)
	writeFile(t, x64, testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, body))
	other := config{arch: "amd64", version: c.version, baseURL: base, out: history}
	if err := other.run(x64); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected refusal to overwrite another platform's release: %v", err)
	}
	other.out = t.TempDir()
	if err := other.run(x64); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(history, c.version), os.DirFS(filepath.Join(other.out, c.version))); err != nil {
		t.Fatal(err)
	}
	// Neither a loose EXE nor a newer amd64 release is an ARM64 base.
	if err := copyExecutable(x64, filepath.Join(history, "1.0.2")); err != nil {
		t.Fatal(err)
	}
	other.version, other.out = "1.0.3", history
	if err := other.run(x64); err != nil {
		t.Fatal(err)
	}

	c.version, c.history, c.out = "1.0.4", history, t.TempDir()
	body[0] ^= 0xff
	payload := testPE(t, pe.IMAGE_FILE_MACHINE_ARM64, body)
	writeFile(t, arm, payload)
	writeFile(t, page, []byte("new page"))
	if err := c.run(arm); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(c.out, c.version)
	m := readManifest(t, filepath.Join(dir, "update-windows-arm64.json"))
	const full = "Relayouter-1.0.4-windows-arm64.tar.gz"
	if m.URL != base+full || len(m.Deltas) != 2 || len(m.Previous) != 2 {
		t.Fatalf("unexpected ARM64 release: %+v", m)
	}
	check := func(dir string) {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 2 || !bytes.Equal(readFile(t, filepath.Join(dir, executable)), payload) ||
			string(readFile(t, filepath.Join(dir, "Relayouter-Guide", "en", "index.html"))) != "new page" ||
			string(readFile(t, filepath.Join(dir, "Relayouter-Guide", "LICENSE"))) != "license" {
			t.Fatalf("invalid EXE or guide in %s: %v", dir, err)
		}
	}
	unpacked := t.TempDir()
	if err := update.ExtractArchive(bytes.NewReader(readFile(t, filepath.Join(dir, full))), unpacked); err != nil {
		t.Fatal(err)
	}
	check(unpacked)
	verify := c
	verify.history = c.out
	verify.publicKeyFile = filepath.Join(t.TempDir(), "update.pub")
	writeFile(t, verify.publicKeyFile, []byte(base64.StdEncoding.EncodeToString(pub)))
	writeFile(t, filepath.Join(unpacked, "portable.txt"), nil)
	if files, err := verify.verifyRelease(unpacked); err != nil || len(files) != 4 {
		t.Fatalf("verify release and both deltas: %v %v", files, err)
	}
	writeFile(t, filepath.Join(unpacked, guideName, "LICENSE"), []byte("changed"))
	if _, err := verify.verifyRelease(unpacked); err == nil {
		t.Fatal("accepted a different portable guide")
	}
	for i, from := range []string{"1.0.1", "1.0.0"} {
		archive := "Relayouter-" + from + "-windows-arm64.tar.gz"
		delta := "Relayouter-" + from + "-to-1.0.4-windows-arm64.delta"
		d, prev := m.Deltas[i], m.Previous[i]
		if d.From != from || d.URL != base+delta || prev.Version != from || prev.URL != base+archive {
			t.Fatalf("wrong ARM64 base or delta: %+v %+v", prev, d)
		}
		old := t.TempDir()
		if err := update.ExtractArchive(bytes.NewReader(readFile(t, filepath.Join(history, from, archive))), old); err != nil {
			t.Fatal(err)
		}
		patch := bytes.NewReader(readFile(t, filepath.Join(dir, delta)))
		dest := filepath.Join(t.TempDir(), "applied")
		if err := update.ApplyDelta(patch, d.Size, from, c.version, old, dest); err != nil {
			t.Fatal(err)
		}
		check(dest)
	}
}

func TestConfigurationErrors(t *testing.T) {
	for _, c := range []config{
		{}, {repository: "owner/repo", baseURL: "https://example.org"},
		{repository: "owner"}, {repository: "owner/.."}, {repository: "owner/x -X bad"},
		{baseURL: "http://example.org"}, {baseURL: "http://localhost.example.org"},
		{baseURL: "https://example.org/?token=value"}, {baseURL: "https://example.org/#"},
		{baseURL: "https://user@example.org"},
		{repository: "owner/project", arch: "386"}, {baseURL: "https://example.org", arch: "x64"},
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
	body := make([]byte, 32<<10)
	rand.Read(body)
	payload := testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, body)
	history := t.TempDir()
	c := config{repository: "owner/project", out: history}
	versions := []string{"0.1.0-preview.10", "0.1.0-preview.9", "0.1.0-preview.2"}
	bases := map[string]string{}
	for i, version := range versions {
		old := bytes.Clone(payload)
		old[len(old)-1-i] ^= 0xff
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
	// These directories must be skipped by target, semantic version and count.
	for _, v := range []string{"0.1.0-preview.10.1", "0.1.0-preview.1", "0.1.0", "unrelated"} {
		if err := os.Mkdir(filepath.Join(history, v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(history, "0.1.0-preview.10.1", "update-windows-arm64.json"), []byte("other platform"))
	writeFile(t, filepath.Join(history, "0.1.0-preview.1", "update-windows-amd64.json"), []byte("too old"))
	c.history = history
	c.version = "0.1.0-preview.11"
	writeFile(t, exe, payload)
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(history, c.version)
	m := readManifest(t, filepath.Join(dir, "update-windows-amd64.json"))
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
	full := verify("Relayouter-"+c.version+"-windows-amd64.tar.gz", m.URL, m.Size, m.Signature)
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
	writeFile(t, exe, testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, nil))
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, filepath.Join(c.out, c.version, "update-windows-amd64.json"))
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
	writeFile(t, exe, testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, []byte("old")))
	if err := copyExecutable(exe, filepath.Join(root, "0.1.0")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, exe, testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, []byte("new")))
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, c.version)
	m := readManifest(t, filepath.Join(dir, "update-windows-amd64.json"))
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
	writeFile(t, exe, testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, nil))
	if err := c.run(exe); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, c.version)
	path := filepath.Join(dir, "Relayouter-"+c.version+"-windows-amd64.tar.gz")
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

func TestRejectWrongArchitecture(t *testing.T) {
	_, secret := testKey(t)
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", secret)
	const base = "https://example.org/"
	arm := filepath.Join(t.TempDir(), executable)
	x64 := filepath.Join(t.TempDir(), executable)
	writeFile(t, arm, testPE(t, pe.IMAGE_FILE_MACHINE_ARM64, nil))
	writeFile(t, x64, testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, nil))
	c := config{version: "1.0.1", baseURL: base, out: t.TempDir()}
	reject := func(exe, want string) {
		t.Helper()
		if err := c.run(exe); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q, got %v", want, err)
		}
		if entries, err := os.ReadDir(c.out); err != nil || len(entries) != 0 {
			t.Fatalf("partial release after failure: %v %v", entries, err)
		}
	}
	reject(arm, "expected windows-amd64")
	c.arch = "arm64"
	reject(x64, "expected windows-arm64")
	c.arch = "amd64"
	c.history = t.TempDir()
	if err := copyExecutable(arm, filepath.Join(c.history, "1.0.0")); err != nil {
		t.Fatal(err)
	}
	reject(x64, "expected windows-amd64")

	// Even a correctly signed ARM64 archive cannot serve as an amd64 base.
	c.history = t.TempDir()
	other := config{version: "1.0.0", arch: "arm64", baseURL: base, out: c.history}
	if err := other.run(arm); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(c.history, other.version)
	raw := readFile(t, filepath.Join(dir, "update-windows-arm64.json"))
	path := filepath.Join(dir, "update-windows-amd64.json")
	writeFile(t, path, raw)
	writeFile(t, filepath.Join(dir, "Relayouter-1.0.0-windows-amd64.tar.gz"),
		readFile(t, filepath.Join(dir, "Relayouter-1.0.0-windows-arm64.tar.gz")))
	reject(x64, "expected archive URL for Relayouter-1.0.0-windows-amd64.tar.gz")
	writeFile(t, path, bytes.ReplaceAll(raw, []byte("windows-arm64"), []byte("windows-amd64")))
	reject(x64, "expected windows-amd64")
}

func TestRejectInvalidPayload(t *testing.T) {
	_, secret := testKey(t)
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", secret)
	c := config{version: "1.0.0", repository: "owner/project", out: t.TempDir()}
	dir := t.TempDir()
	exe := filepath.Join(dir, executable)
	writeFile(t, exe, []byte("not a PE"))
	if err := c.run(exe); err == nil || !strings.Contains(err.Error(), "PE") {
		t.Fatalf("expected invalid PE error: %v", err)
	}
	writeFile(t, exe, testPE(t, pe.IMAGE_FILE_MACHINE_AMD64, nil))
	c.guide = exe
	if err := c.run(exe); err == nil {
		t.Fatal("accepted a file as the guide directory")
	}
	writeFile(t, filepath.Join(dir, "unexpected.txt"), []byte("extra"))
	if err := c.checkPayload(dir); err == nil {
		t.Fatal("accepted an extra top-level file")
	}
}
