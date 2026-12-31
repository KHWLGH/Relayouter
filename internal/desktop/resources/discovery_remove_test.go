package resources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
)

func TestDiscoveryRemoveOriginal(t *testing.T) {
	for _, test := range []struct {
		name, filename, label, original string
	}{
		{"MCP", ".claude.json", "MCP 服务  clean",
			`{"theme":"dark","mcpServers":{"clean":{"command":"private-fixture"},"another":{"command":"keep-me"}}}`},
		{"Hook", "settings.json", "Hooks  Stop  #1",
			`{"theme":"dark","hooks":{"Stop":[{"hooks":[{"type":"prompt","prompt":"private-fixture"}]},{"hooks":[{"type":"command","command":"keep-me"}]}]}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, h, _ := skillManagerFixture(t)
			root := appdir.ClaudeDir()
			if err := edit.WritePrivate(filepath.Join(root, "claude.exe"), []byte("fixture")); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, test.filename)
			if err := edit.WritePrivate(file, []byte(test.original)); err != nil {
				t.Fatal(err)
			}
			// Exercise Magpie's settled-file cache even on a fast machine.
			settled := time.Now().Add(-time.Hour)
			if err := os.Chtimes(file, settled, settled); err != nil {
				t.Fatal(err)
			}
			open := func() {
				t.Helper()
				d.Discover()
				h.submit("开始扫描")
				groupTestClick(t, groupTestView(h.sheet), "移除原配置 "+test.label)
				preview := strings.Join(groupTestView(h.sheet).Texts(), " ")
				for _, want := range []string{"源配置", "claude", file, library.BackupDir(), "同步", "恢复"} {
					if !strings.Contains(preview, want) || strings.Contains(preview, "private-fixture") {
						t.Fatal("missing or unsafe preview", want, preview)
					}
				}
			}
			open()
			before, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			// Change an unrelated field without changing the parsed entry,
			// the file ID, its length or the last write time.
			changed := strings.Replace(test.original, "dark", "blue", 1)
			if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(file, before.ModTime(), before.ModTime()); err != nil {
				t.Fatal(err)
			}
			if _, err := h.sheet.Apply(t.Context()); err == nil {
				t.Fatal("accepted changed source")
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != changed {
				t.Fatal("stale removal changed configuration", err)
			}
			open()
			preview := h.sheet
			h.submit("确认移除")
			data, err := os.ReadFile(file)
			if err != nil || strings.Contains(string(data), "private-fixture") || !strings.Contains(string(data), "keep-me") || !strings.Contains(string(data), "blue") {
				t.Fatalf("removal failed: err=%v, original present=%t, neighbor present=%t, theme preserved=%t",
					err, strings.Contains(string(data), "private-fixture"), strings.Contains(string(data), "keep-me"),
					strings.Contains(string(data), "blue"))
			}
			backups, err := filepath.Glob(filepath.Join(library.BackupDir(), "*", "claude", test.filename))
			if err != nil || len(backups) != 1 {
				t.Fatal("missing original backup", backups, err)
			}
			if backup, err := os.ReadFile(backups[0]); err != nil || string(backup) != changed {
				t.Fatal("wrong backup", err)
			}
			result := strings.Join(groupTestView(h.sheet).Texts(), " ")
			if !strings.Contains(result, filepath.Dir(filepath.Dir(backups[0]))) || strings.Contains(result, "private-fixture") {
				t.Fatal("missing or unsafe backup result", result)
			}
			if _, err := preview.Apply(t.Context()); err == nil {
				t.Fatal("replayed removal")
			}
		})
	}
}

func TestDiscoveryRemoveRejectsAmbiguousMCP(t *testing.T) {
	d, h, _ := skillManagerFixture(t)
	root := appdir.ClaudeDir()
	file := filepath.Join(root, ".claude.json")
	const source = `{"mcpServers":{"clean":{"command":"private-fixture"}}}`
	if err := edit.WritePrivate(file, []byte(source)); err != nil {
		t.Fatal(err)
	}
	const action = "移除原配置 MCP 服务  clean"
	d.Discover()
	h.submit("开始扫描")
	groupTestClick(t, groupTestView(h.sheet), action)
	preview := h.sheet
	second := filepath.Join(appdir.CodexHome(), "config.toml")
	for _, command := range []string{"private-fixture", "other-fixture"} {
		toml := "[mcp_servers.clean]\ncommand = \"" + command + "\"\n"
		if err := edit.WritePrivate(second, []byte(toml)); err != nil {
			t.Fatal(err)
		}
		if _, err := preview.Apply(t.Context()); err == nil {
			t.Fatal("accepted additional source")
		}
		d.Discover()
		h.submit("开始扫描")
		v := groupTestView(h.sheet)
		if _, ok := v.Find(action); ok || !v.HasText("MCP 服务  clean") {
			t.Fatal("ambiguous removal available", v.Texts())
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != source {
			t.Fatal("original changed", err)
		}
		if data, err := os.ReadFile(second); err != nil || string(data) != toml {
			t.Fatal("second source changed", err)
		}
	}
}

func TestDiscoveryRemoveSourceGuards(t *testing.T) {
	for _, data := range []string{
		`{"mcpServers":{"demo":{},"demo":{}}}`,
		`{"mcp":{"demo":{},"servers":{"demo":{}}}}`,
		`{"hooks":{"Stop":[], "Stop":[]}}`,
	} {
		if unambiguousConfig("settings.json", []byte(data)) {
			t.Fatal("accepted ambiguous configuration")
		}
	}
	root := t.TempDir()
	path := filepath.Join(root, "settings.json")
	if err := edit.WritePrivate(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(root, "second.json")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{path, root, `\\wsl.localhost\Ubuntu\home\agent\.claude.json`, "https://example.invalid", "relative.json"} {
		if discoveryConfigVersion(path) != ([32]byte{}) {
			t.Fatal("accepted unverifiable configuration", path)
		}
	}
}

func TestDiscoveryRemoveHookTrustChange(t *testing.T) {
	d, h, _ := skillManagerFixture(t)
	root := appdir.CodexHome()
	hooks := filepath.Join(root, "hooks.json")
	cfg := filepath.Join(root, "config.toml")
	const original = `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"private-fixture"}]}]}}`
	for path, content := range map[string]string{
		filepath.Join(root, "codex.exe"): "fixture",
		hooks:                            original,
		cfg:                              "model = \"demo\"\n",
	} {
		if err := edit.WritePrivate(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	d.Discover()
	h.submit("开始扫描")
	// A trust-file edit between discovery and opening the preview must
	// invalidate the original plan even when the hook key is unchanged.
	if err := edit.WritePrivate(cfg, []byte("model = \"changed\"\n")); err != nil {
		t.Fatal(err)
	}
	groupTestClick(t, groupTestView(h.sheet), "移除原配置 Hooks  Stop  #1")
	preview := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(preview, hooks) || !strings.Contains(preview, cfg) || strings.Contains(preview, "private-fixture") {
		t.Fatal("missing hook or trust file", preview)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted a changed trust file")
	}
	if data, err := os.ReadFile(hooks); err != nil || string(data) != original {
		t.Fatal("stale removal changed hooks", err)
	}
}
