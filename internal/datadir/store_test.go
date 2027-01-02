package datadir

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func state(t *testing.T) State {
	t.Helper()
	s, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func put(t *testing.T, dir, name, data string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func firstChoice(t *testing.T, desktop bool) State {
	t.Helper()
	var choice *ChoiceRequired
	_, err := Start(desktop)
	if !errors.As(err, &choice) || choice.Active != "" || choice.Pending != "" {
		t.Fatalf("expected a data choice, got %v", err)
	}
	return choice.State
}

func TestStorageFirstChoice(t *testing.T) {
	testenv.IsolateAccounts(t)
	s := state(t)
	source := s.Dir(Shared)
	put(t, s.root, "window.json", "{}")
	put(t, s.root, "display.json", "{}")
	put(t, source, "providers.json", "unreadable configuration")
	for _, desktop := range []bool{false, true, true, false} {
		firstChoice(t, desktop)
	}
	for _, path := range []string{s.path(), s.path() + ".lock", s.ProfilesDir()} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("wrote before a choice", path, err)
		}
	}
	if err := s.Select(Shared); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(t.Context()); err == nil {
		t.Fatal("stale choice overwrote explicit sharing")
	}
	for _, desktop := range []bool{false, true} {
		if _, err := Start(desktop); err != nil || Independent() || state(t).Active != Shared {
			t.Fatal("explicit shared selection was ignored", err)
		}
	}
	if files, err := os.ReadDir(source); err != nil || len(files) != 1 || contents(t, source, "providers.json") != "unreadable configuration" {
		t.Fatal("selection changed Magpie data", files, err)
	}
}

func TestStorageFirstBlank(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Cleanup(func() { selectDir("") })
	source := installedDir()
	put(t, source, "settings.json", `{"noWSLAgents":true}`)
	s := firstChoice(t, true)
	if !supportsProfiles {
		if err := s.Create(t.Context()); !errors.Is(err, errProfilesUnavailable) {
			t.Fatal(err)
		}
		firstChoice(t, true)
		return
	}
	if err := s.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := state(t)
	if after.Active == Shared || after.Pending != "" || len(after.Profiles) != 1 || after.Active != after.Profiles[0].ID {
		t.Fatal(after)
	}
	if files, err := os.ReadDir(after.Dir(after.Active)); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	if err := s.Select(Shared); err == nil {
		t.Fatal("stale dialog overrode initial blank choice")
	}
	if _, err := Start(true); err != nil || !Independent() {
		t.Fatal("did not open initial blank directory", err)
	}
}

func TestStorageSelection(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := state(t).Select(Shared); err != nil {
		t.Fatal(err)
	}
	s := state(t)
	if !supportsProfiles {
		if err := s.Create(t.Context()); !errors.Is(err, errProfilesUnavailable) {
			t.Fatal(err)
		}
		const existing = `{"active":"shared","profiles":[{"id":"0123456789abcdef","name":"Private"}]}`
		put(t, s.root, "storage.json", existing)
		put(t, s.Dir("0123456789abcdef"), "settings.json", "{}")
		if err := state(t).Select("0123456789abcdef"); !errors.Is(err, errProfilesUnavailable) || contents(t, s.root, "storage.json") != existing {
			t.Fatal("scheduled an unsupported switch", err)
		}
		return
	}
	if err := s.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := state(t)
	if first.Active != Shared || first.Pending == "" {
		t.Fatal(first)
	}
	if err := s.Create(t.Context()); err == nil {
		t.Fatal("stale dialog overwrote pending switch")
	}
	if err := first.Select(Shared); err != nil {
		t.Fatal(err)
	}
	now := state(t)
	if now.Pending != "" || len(now.Profiles) != 1 {
		t.Fatal(now)
	}
	if err := now.Select(first.Pending); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(first.Dir(first.Pending)); err != nil {
		t.Fatal(err)
	}
	notice, err := Start(true)
	if err != nil || notice == "" || state(t).Active != Shared || state(t).Pending != "" {
		t.Fatal(notice, err)
	}
}

func TestStorageRejectInvalidRecord(t *testing.T) {
	testenv.IsolateAccounts(t)
	s := state(t)
	put(t, s.root, "storage.json", `{"active":"../other","profiles":[{"id":"../other","name":"bad"}]}`)
	if _, err := Start(true); err == nil {
		t.Fatal("invalid selector fell back to shared")
	}
}

func TestStorageImport(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := state(t).Select(Shared); err != nil {
		t.Fatal(err)
	}
	s := state(t)
	source := s.Dir(Shared)
	const config = `{"updateHook":"legacy","otel":{"enabled":true},"noUsageStats":false,"custom":123}`
	put(t, source, "settings.json", config)
	modelFiles := []string{"relayouter-agent-lists.json", "relayouter-models.json", "relayouter-model-picker.json"}
	for _, name := range modelFiles {
		put(t, source, name, `{"sample":{}}`)
	}
	put(t, source, "providers.json", `{"providers":[{"name":"example"}]}`)
	put(t, source, "icons/vendor.png", "asset")
	put(t, source, "library/skills/a/SKILL.md", "sample")
	const page = "artifacts/example/v1/index.html"
	put(t, source, page, "local page")
	put(t, source, "usage.jsonl", "{}\n")
	put(t, source, "plugins.yml", "preset: all\nplugins:\n  - id: otel\n  - id: gateway\n")
	put(t, source, "plugins.json", `{"plugins":[{"spec":"demo","autoUpdate":"on","options":{"n":1}}]}`)
	put(t, source, "plugins/node_modules/demo/index.js", "sample")
	put(t, source, "relayouter-plugin-permissions.json", `{"npm:demo":["url.open"]}`)
	put(t, source, "relayouter-autobackup.json", `{"hours":3,"dir":"original"}`)
	put(t, source, "gateway-paused.json", "{}")
	put(t, source, "install-id", "skip")
	put(t, source, "logins.json", "{}")
	p, err := Scan(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := p.Total()
	if n != 6+len(modelFiles) || p.Skipped != 3 {
		t.Fatalf("selected=%d skipped=%d groups=%+v", n, p.Skipped, p.Groups)
	}
	for i, g := range p.Groups {
		if g.Issue != "" {
			t.Fatal(g.Issue)
		}
		p.Groups[i].Selected = !strings.HasPrefix(g.Title, "登录")
	}
	if !supportsProfiles {
		if err := s.Import(t.Context(), p); !errors.Is(err, errProfilesUnavailable) || state(t).Pending != "" {
			t.Fatal("scheduled an unsupported import", err)
		}
		return
	}
	if err := s.Import(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	after := state(t)
	to := after.Dir(after.Pending)
	if after.Active != Shared || after.Pending == "" || contents(t, source, "settings.json") != config {
		t.Fatal("original changed")
	}
	if _, err := os.Stat(filepath.Join(to, "artifacts")); !os.IsNotExist(err) || contents(t, source, page) != "local page" {
		t.Fatal("import must ignore the old page store and leave the original intact")
	}
	for _, name := range append(modelFiles, "providers.json", "icons/vendor.png", "library/skills/a/SKILL.md", "plugins/node_modules/demo/index.js", "relayouter-plugin-permissions.json", "usage.jsonl") {
		if contents(t, to, name) != contents(t, source, name) {
			t.Fatal(name)
		}
	}
	settings := contents(t, to, "settings.json")
	if strings.Contains(settings, "otel") || strings.Contains(settings, "updateHook") || !strings.Contains(settings, `"noUsageStats": true`) || !strings.Contains(settings, "custom") {
		t.Fatal(settings)
	}
	if strings.Contains(contents(t, to, "plugins.yml"), "otel") || !strings.Contains(contents(t, to, "plugins.yml"), "gateway") {
		t.Fatal("incorrect built-ins")
	}
	plugin := contents(t, to, "plugins.json")
	if !strings.Contains(plugin, `"off": true`) || !strings.Contains(plugin, `"autoUpdate": "off"`) || !strings.Contains(plugin, "options") {
		t.Fatal(plugin)
	}
	if strings.Contains(contents(t, to, "relayouter-autobackup.json"), "original") {
		t.Fatal("schedule still points at shared backups")
	}
	for _, name := range []string{"gateway-paused.json", "install-id", "logins.json"} {
		if _, err := os.Stat(filepath.Join(to, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
}

func TestStorageImportRouting(t *testing.T) {
	home := testenv.IsolateAccounts(t)
	if !supportsProfiles {
		base := t.TempDir()
		put(t, base, "portable.txt", "")
		UseExecutable(filepath.Join(base, "Relayouter.exe"))
		t.Cleanup(func() { UseExecutable(filepath.Join(home, "Relayouter.exe")) })
	}
	s := state(t)
	src := s.Dir(Shared)
	const pause = `{"agents":["previous-client"]}`
	const affinity = `{"a|sess":{"rest":"a","who":"a#one","at":"2026-12-31T10:00:00Z","summed":"18446744073709551615"}}`
	const rules = `{"group/g|sess|hash":{"turn":2,"at":"2026-12-31T10:00:00Z","by":{"model":"a/m","effort":"high"},"future":true}}`
	put(t, src, "providers.json", "{}")
	put(t, src, "affinity.json", affinity)
	put(t, src, "turn-rules.json", rules)
	put(t, src, "affinity.json.magpie-tmp", "unrelated")
	scan := func() *Preview {
		t.Helper()
		p, err := Scan(t.Context(), src)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := scan()
	put(t, src, "gateway-paused.json", pause)
	if err := s.Import(t.Context(), p); !errors.Is(err, errChanged) || state(t).Active != "" {
		t.Fatal("missed a pause during import", err)
	}
	p = scan()
	if len(p.Groups) != 2 || p.Groups[1].Title != routingGroup || p.Groups[1].Selected || p.Groups[1].Count() != 2 {
		t.Fatal("routing should be a separate opt-in", p.Groups)
	}
	p.Groups[1].Selected = true
	p.Groups[0].Selected = false
	if err := s.Import(t.Context(), p); err == nil || state(t).Active != "" {
		t.Fatal("imported routing without its providers")
	}
	p.Groups[0].Selected = true
	put(t, src, "affinity.json", strings.Replace(affinity, "#one", "#two", 1))
	if err := s.Import(t.Context(), p); !errors.Is(err, errChanged) {
		t.Fatal("accepted changed routing data", err)
	}
	put(t, src, "affinity.json", affinity)
	p = scan()
	p.Groups[1].Selected = true
	if err := s.Import(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	now := state(t)
	dst := now.Dir(now.Active)
	if !ImportedGatewayPaused() || contents(t, src, "gateway-paused.json") != pause ||
		strings.Contains(contents(t, s.root, "storage.json"), "previous-client") {
		t.Fatal("expected only the pause intent")
	}
	for _, name := range []string{"gateway-paused.json", "affinity.json.magpie-tmp"} {
		if _, err := os.Lstat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	if err := now.Import(t.Context(), scan()); err != nil {
		t.Fatal(err)
	}
	later := state(t)
	if later.Profiles[1].ImportedPause {
		t.Fatal("later import inherited the startup preference")
	}
	for name, want := range map[string]string{"affinity.json": affinity, "turn-rules.json": rules} {
		if contents(t, src, name) != want || contents(t, dst, name) != want {
			t.Fatal("routing data changed", name)
		}
		if _, err := os.Lstat(filepath.Join(later.Dir(later.Pending), name)); !os.IsNotExist(err) {
			t.Fatal("imported unselected file", name, err)
		}
	}
}

func TestStorageRoutingFormat(t *testing.T) {
	src := t.TempDir()
	put(t, src, "affinity.json", `{"s":{"who":"subscription","at":"2026-12-31T10:00:00Z"}}`)
	p, err := Scan(t.Context(), src)
	if err != nil || len(p.Groups) != 1 {
		t.Fatal("subscription-only profile", err)
	}
	p.Groups[0].Selected = true
	if err := p.ValidateSelection(); err != nil {
		t.Fatal(err)
	}
	put(t, src, "providers.json", "{}")
	for _, bad := range []string{"null", "[]", `{"s":null}`, `{"s":{"who":"a","at":"broken"}}`} {
		put(t, src, "affinity.json", bad)
		p, err := Scan(t.Context(), src)
		if err != nil || len(p.Groups) != 2 || p.Groups[1].Issue == "" || p.ValidateSelection() != nil {
			t.Fatal("bad routing file should only block its own group", err)
		}
	}
}

func TestStorageImportInterrupted(t *testing.T) {
	testenv.IsolateAccounts(t)
	s := state(t)
	src := s.Dir(Shared)
	put(t, src, "settings.json", `{"unknown":1}`)
	put(t, src, "plugins.json", "[broken")
	p, err := Scan(t.Context(), src)
	if err != nil || len(p.Groups) != 2 || p.Groups[1].Issue == "" || p.Groups[1].Selected {
		t.Fatal(p, err)
	}
	if !supportsProfiles {
		if err := s.Import(t.Context(), p); !errors.Is(err, errProfilesUnavailable) {
			t.Fatal(err)
		}
		firstChoice(t, true)
		if _, err := os.Stat(s.ProfilesDir()); !os.IsNotExist(err) {
			t.Fatal("created an unsupported profile", err)
		}
		return
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Import(ctx, p); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	firstChoice(t, true)
	path := filepath.Join(src, "settings.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	put(t, src, "settings.json", `{"unknown":2}`)
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := s.Import(t.Context(), p); !errors.Is(err, errChanged) {
		t.Fatal(err)
	}
	items, err := os.ReadDir(s.ProfilesDir())
	if err != nil || len(items) > 0 || state(t).Active != "" || state(t).Pending != "" {
		t.Fatal("partial directory", items, err)
	}
	firstChoice(t, false)
	s = firstChoice(t, true)
	p, err = Scan(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Import(t.Context(), p); err != nil || state(t).Active == "" {
		t.Fatal("could not retry a failed first import", err)
	}
}

func TestStorageRejectLinks(t *testing.T) {
	testenv.IsolateAccounts(t)
	src := state(t).Dir(Shared)
	put(t, src, "library/a", "sample")
	if err := os.Symlink(t.TempDir(), filepath.Join(src, "library", "link")); err != nil {
		t.Skip(err)
	}
	p, err := Scan(t.Context(), src)
	if err != nil || len(p.Groups) != 1 || p.Groups[0].Issue == "" || p.Groups[0].Selected {
		t.Fatal(p, err)
	}
}
