package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func isolateDiscovery(t *testing.T) {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	t.Setenv("PATH", root)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
}

func TestDiscoveryRequiresScan(t *testing.T) {
	isolateDiscovery(t)
	host := &resourceDialog{t: t}
	d := &Library{Host: host}
	d.Discover()
	if host.sheet == nil || host.sheet.Submit != "开始扫描" || host.sheet.Apply == nil || host.sheet.Success == nil {
		t.Fatal("missing explicit scan step")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := host.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled scan", err)
	}
	s := newDiscovery(&library.View{}, nil).selection(host)
	if s.Apply != nil || s.SubmitLocal != nil {
		t.Fatal("empty results must not be importable")
	}
}

func TestDiscoveryProjectsOnlyUnmanagedMetadata(t *testing.T) {
	isolateDiscovery(t)
	const private = "private-fixture"
	view := &library.View{
		Agents: []library.AgentView{{ID: "a", Name: "Agent One"}},
		Skills: []library.SkillView{{Name: "managed"}},
		FoundSkills: []library.FoundSkill{
			{Name: "managed"}, {Name: "demo", Description: private, Agents: []string{"a"}, Others: []string{"b"}, Copies: []string{"c"}, Shared: private, Link: private, Path: private},
			{Name: "demo"},
		},
		Servers: []library.ServerView{{Server: &library.Server{Name: "managed"}}},
		FoundServers: []library.Found{
			{}, {Server: &library.Server{Name: "managed"}}, {Server: &library.Server{Name: "own"}, Own: true},
			{Server: &library.Server{Name: "demo", Agents: []string{"b"}, Transport: "http", URL: private, Command: private, Headers: map[string]string{"Authorization": private}, Env: map[string]string{"SAMPLE": private}}, Others: []string{"a"}},
		},
		Hooks: []library.HookView{{Hook: &library.Hook{Name: "managed"}}},
		FoundHooks: []library.FoundHook{
			{Key: "own", Own: "magpie", Hook: &library.Hook{}}, {Key: "shape", Why: "shape"},
			{Key: "managed", Hook: &library.Hook{Name: "managed"}}, {Key: "joined", Joins: "existing", Hook: &library.Hook{}},
			{Key: "entry", Agent: "b", Event: "PostToolUse", File: private, Matcher: private, Commands: []string{private}, Hook: &library.Hook{Command: private}},
		},
		Commands: []library.CommandView{{Command: &library.Command{Name: "managed"}}},
	}
	probe := &library.CommandProbe{Candidates: []library.CommandCandidate{
		{Name: "managed", Path: "managed"}, {Name: "same", State: "same", Path: "same"}, {Name: "taken", State: "taken", Path: "taken"},
		{Name: "format", Path: private, Prompt: private, Description: private, Agents: []string{"a"}},
	}}
	scan := newDiscovery(view, probe)
	if len(scan.items) != 6 {
		t.Fatalf("expected unmanaged entries including skipped and mergeable hooks, got %d", len(scan.items))
	}
	for i, item := range scan.items {
		if strings.Contains(item.title()+item.source+item.warning, private) {
			t.Fatal("private values copied into display metadata", i)
		}
	}
	if !strings.Contains(scan.items[0].source, "Agent One") || !strings.Contains(scan.items[0].source, "相同副本 c") || !strings.Contains(scan.items[0].warning, "b") || !strings.Contains(scan.items[1].warning, "Agent One") {
		t.Fatal("source or conflict lost")
	}
	if scan.items[2].skip == "" || scan.items[3].joins != "existing" || !strings.Contains(scan.items[3].warning, "沿用已有 Hook，补分配") {
		t.Fatal("missing hook skip reason or merge target")
	}
	if scan.items[4].key != "entry" || scan.items[5].key != private {
		t.Fatal("hook or command imported by display label")
	}
}

func TestDiscoverySelectionAndConfirmation(t *testing.T) {
	isolateDiscovery(t)
	view := &library.View{
		FoundSkills:  []library.FoundSkill{{Name: "demo", Agents: []string{"alpha"}}, {Name: "other", Agents: []string{"beta"}}},
		FoundServers: []library.Found{{Server: &library.Server{Name: "demo", Agents: []string{"beta"}}, Others: []string{"alpha"}}},
	}
	commands := &library.CommandProbe{Candidates: []library.CommandCandidate{
		{Name: "format", Path: "private-a", Agents: []string{"alpha"}, Clash: true},
		{Name: "format", Path: "private-b", Agents: []string{"beta"}, Clash: true},
	}}
	scan := newDiscovery(view, commands)
	scan.catalog = ResourceLibrary{dir: settings.Dir(), revision: sha256.Sum256(nil)}
	var calls []string
	scan.importBatch = func(kind string, keys []string) (*library.Result, error) {
		calls = append(calls, kind+":"+strings.Join(keys, ","))
		if kind == "mcp" {
			return nil, errors.New("private-error")
		}
		return &library.Result{Commands: &library.CommandsImported{Added: []string{"format"}}}, nil
	}
	host := &recycleDialog{}
	selection := scan.selection(host)
	host.PromptSheet(selection)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c.Key(host.sheet.Title)).Fill().Children(func() { host.sheet.Body(c) })
	}, 458, 650)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	selection.SubmitLocal()
	if host.sheet != selection || selection.Issue == "" {
		t.Fatal("empty selection advanced")
	}
	click("筛选发现")
	tt.Type("ALPHA")
	if tt.HasText("技能  other") {
		t.Fatal("search missed source filter")
	}
	click("全选无提示项")
	if !tt.HasText("已选 1 / 5") || selection.Issue != "" {
		t.Fatal("bulk selection included hidden or conflicting entries", tt.Texts())
	}
	click("筛选发现")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	click("选择 MCP 服务  demo beta")
	click("选择 命令  format alpha")
	click("选择 命令  format beta")
	if !tt.HasText("已选 3 / 5") {
		t.Fatal("same-name command choice was not exclusive", tt.Texts())
	}
	selection.SubmitLocal()
	tt.Frame()
	if host.sheet.Submit != "确认导入" || host.sheet.Apply == nil || len(calls) != 0 || strings.Contains(strings.Join(tt.Texts(), " "), "private") {
		t.Fatal("expected a private, read-only review")
	}
	host.back(t)
	tt.Frame()
	if host.sheet != selection || !tt.HasText("已选 3 / 5") {
		t.Fatal("lost choices on return", tt.Texts())
	}
	selection.SubmitLocal()
	confirm := host.sheet
	if _, err := confirm.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	confirm.Success("")
	tt.Frame()
	if !slices.Equal(calls, []string{"skill:demo", "mcp:demo", "command:private-b"}) || !tt.HasText("已导入 2 项，未导入 1 项") || !tt.HasText("同步结果") || strings.Contains(strings.Join(tt.Texts(), " "), "private") {
		t.Fatal("incorrect batch outcome", calls, tt.Texts())
	}
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "library.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := confirm.Apply(t.Context()); err == nil || len(calls) != 3 {
		t.Fatal("imported a stale scan")
	}
}

func TestDiscoveryPartialResults(t *testing.T) {
	isolateDiscovery(t)
	picked := []discoveryItem{
		{kind: "skill", key: "first", name: "first"}, {kind: "skill", key: "second", name: "second"},
		{kind: "mcp", key: "first", name: "first"}, {kind: "hook", key: "key1", name: "before"}, {kind: "hook", key: "key2", name: "after"},
	}
	var batches int
	scan := discovery{importBatch: func(kind string, keys []string) (*library.Result, error) {
		batches++
		switch kind {
		case "skill":
			if !slices.Equal(keys, []string{"first", "second"}) {
				t.Fatal("skills not grouped", keys)
			}
			return &library.Result{
				Unimported: []library.Problem{{What: "skill:second", Error: "private"}},
				Changed:    []string{"agent"}, Backup: "private", Problems: []library.Problem{{What: "private", Error: "private"}, {Unfit: true}},
			}, nil
		case "mcp":
			return &library.Result{}, errors.New("private")
		case "hook":
			return &library.Result{
				Brought:    map[string]string{"key2": "private"},
				Unimported: []library.Problem{{What: "hook:key1", Error: "private"}},
				Problems:   []library.Problem{{What: "hook:private", Error: "private"}},
			}, nil
		}
		t.Fatal("unexpected batch", kind)
		return nil, nil
	}}
	r := scan.importItems(t.Context(), picked)
	if batches != 3 || r.succeeded != 3 || len(r.items) != 5 || len(r.syncs) != 3 || !strings.Contains(r.syncs[0], "写入失败 1 项，不支持 1 项") || !strings.Contains(r.syncs[1], "同步记录保存失败") {
		t.Fatal("lost import or sync result", r)
	}
	if !strings.Contains(r.items[1], "导入失败") || !strings.Contains(r.items[3], "导入失败") || strings.Contains(strings.Join(r.items, " ")+strings.Join(r.syncs, " "), "private") {
		t.Fatal("wrong or unredacted failure details")
	}
	if !strings.Contains(r.items[4], "已导入，同步写入受阻") {
		t.Fatal("sync issue missing on the imported hook")
	}
	if len(r.failed) != 2 || r.failed[0].key != "second" || r.failed[1].key != "key1" {
		t.Fatal("a retry would replay committed imports")
	}
	host := &recycleDialog{}
	d := &Library{Host: host}
	scan.items = picked
	retry := d.discoverySelection(&scan, "", r.failed)
	if !groupTestView(retry).HasText("已选 2 / 5") {
		t.Fatal("incorrect retry selection")
	}
	retry.SubmitLocal()
	if groupTestView(host.sheet).HasText("first") {
		t.Fatal("committed item in retry preview")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if cancelled := scan.importItems(ctx, picked); batches != 3 || cancelled.succeeded != 0 || len(cancelled.items) != 5 {
		t.Fatal("cancelled import reached a writer")
	}
}
