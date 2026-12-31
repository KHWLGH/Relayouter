package resources

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func fixtureMarketServer(t *testing.T, id string) marketEntry {
	t.Helper()
	entries, err := readMarket("MCP 服务", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range entries {
		if item.server.ID == id {
			return item
		}
	}
	t.Fatal("missing bundled market entry", id)
	return marketEntry{}
}

func TestResourceMarketCLIRecommendations(t *testing.T) {
	const source = "magpie-community/plugins"
	skills := []library.MarketSkill{
		{Source: source, SkillID: "magpie-setup", Featured: true},
		{Source: source, SkillID: "magpie-quota", Featured: true},
		{Source: source, SkillID: "magpie-sessions", Featured: true},
		{Source: source, SkillID: "magpie-api", Featured: true},
		{Source: "other/plugins", SkillID: "magpie-quota"},
	}
	rows := marketSkillEntries("  ", skills)
	if len(rows) != 2 || rows[0].skill.SkillID != "magpie-api" || rows[1].skill.Source != "other/plugins" {
		t.Fatal("default recommendations must keep API and independent skills", rows)
	}
	rows = marketSkillEntries("magpie", skills)
	if len(rows) != len(skills) || !strings.Contains(rows[2].note, "Magpie CLI") || strings.Contains(rows[4].note, "Magpie CLI") {
		t.Fatal("explicit search lost a skill or mislabelled its requirements", rows)
	}
	skills[1].Have = "local-copy"
	if rows = marketSkillEntries("", skills); len(rows) != 3 || rows[0].have != "local-copy" {
		t.Fatal("installed skill lost its management action")
	}
	isolateResources(t)
	if item := fixtureMarketServer(t, "magpie-sessions"); item.server == nil {
		t.Fatal("the supported MCP helper was hidden with the CLI skill")
	}
}

func TestResourceMarketPartialResults(t *testing.T) {
	partial := errors.New("private-fixture")
	for _, rows := range [][]marketEntry{
		marketSkillEntries("review", []library.MarketSkill{{SkillID: "review", Source: "owner/example"}}),
		marketServerEntries("review", []library.MarketServer{{Name: "review", Transport: "http"}}),
		marketServerEntries("https://mcp.example.org/mcp", nil),
	} {
		page, err := marketResponse(rows, partial)
		if err != nil || !page.partial || len(page.entries) != 1 || page.entries[0].title == "" {
			t.Fatal("partial search discarded usable entries", err)
		}
	}
	if _, err := marketResponse(nil, partial); err == nil || strings.Contains(err.Error(), "private-fixture") {
		t.Fatal("empty failed search needs a safe retry")
	}
	page, err := marketResponse(nil, nil)
	if err != nil || page.partial {
		t.Fatal("empty successful search offered a retry", err)
	}
}

func TestResourceMarketVisibleDetails(t *testing.T) {
	d, _ := editorFixture(t, &library.Library{})
	rows := marketSkillEntries("", []library.MarketSkill{
		{Name: "review", ID: "org/repo/review", Icon: "fixture"},
		{Name: "later", ID: "org/repo/later", Icon: "later"},
	})
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	mark, err := widgets.DecodeBrand(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	details := marketDetails{
		"about:org/repo/review": {Data: &marketDetail{description: "Review changes"}, Stop: cancel},
		"icon:fixture":          {Data: &marketDetail{icon: mark}},
	}
	item := rows[0]
	var icon ui.ImageSource
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			item.row(c.Key(0), "技能", icon, func() {})
			rows[1].row(c.Key(1), "技能", nil, func() {})
		})
	}, 460, 180)
	before, ok := view.Find("later")
	icon = details.populate(d.Runtime, &item, false)
	view.Frame()
	if after, found := view.Find("later"); !ok || !found || before != after {
		t.Fatal("loading market details moved the next item", before, after)
	}
	if len(details) != 2 || icon == nil || item.skill.Description != "Review changes" || !view.HasText("Review changes") || rows[0].skill.Description != "" {
		t.Fatal("visible row lost description or changed the source list", view.Texts())
	}
	details.discard()
	if canceled.Err() == nil || len(details) != 0 {
		t.Fatal("old search callbacks still active")
	}
}

func TestResourceMarketProjectServerFailure(t *testing.T) {
	p := &library.Project{Dir: t.TempDir()}
	_, _ = editorFixture(t, &library.Library{Projects: []*library.Project{p}})
	lib := readCatalog(t)
	// Simulate removal between Magpie's two writes. The first one has
	// committed, so its result must refresh the library instead of retrying.
	message, err := installServer(t.Context(), lib, p.Dir, "test", "http", []string{"codex"}, func(global []string) (*library.Result, error) {
		if global == nil || len(global) > 0 {
			t.Fatal("installer received implicit or global grants")
		}
		writeCatalog(t, &library.Library{MCP: []*library.Server{{Name: "test", Transport: "http", URL: "https://test.invalid"}}})
		return &library.Result{}, nil
	})
	if err != nil || !strings.Contains(message, "已入库") || !strings.Contains(message, "项目分配") {
		t.Fatal("missing recoverable partial result", err, message)
	}
	if s, err := storedServer("test"); err != nil || len(s.Agents) != 0 {
		t.Fatal("lost the saved service or expanded assignments", err)
	}
}

func TestResourceMarketCustomDraft(t *testing.T) {
	for _, test := range []struct {
		query, command, address string
		args                    []string
	}{
		{"https://docs.example.org/mcp", "", "https://docs.example.org/mcp", nil},
		{"http://localhost:8765/mcp", "", "http://localhost:8765/mcp", nil},
		{"https://www.npmjs.com/package/@demo/reader", "npx", "", []string{"-y", "@demo/reader"}},
		{"https://pypi.org/project/demo-reader/", "uvx", "", []string{"demo-reader"}},
	} {
		entries := marketServerEntries(test.query, nil)
		if len(entries) != 1 || entries[0].custom == nil {
			t.Fatal("no prefill", test.query)
		}
		e := serverDraft(entries[0].custom)
		server, err := e.server()
		if err != nil || e.original.Name != "" || !e.showDetails || server.URL != test.address || server.Command != test.command || !slices.Equal(server.Args, test.args) {
			t.Fatal("draft not editable as a new service", test.query, server, err)
		}
		matched := marketServerEntries(test.query, []library.MarketServer{{Name: "official", Match: true}})
		if len(matched) != 1 || matched[0].server == nil {
			t.Fatal("matched address offered duplicate manual entry")
		}
	}
	url := "https://docs.example.org/mcp?token=private-fixture"
	entries, err := readMarket("MCP 服务", url)
	if err != nil || len(entries) != 1 || entries[0].custom.URL != url || strings.Contains(entries[0].note, "private-fixture") {
		t.Fatal("private endpoint prefill failed")
	}
}

func TestResourceMarketProjectServer(t *testing.T) {
	p := &library.Project{Dir: t.TempDir(), Servers: map[string][]string{"context7": {"codex"}}, ServersOff: map[string][]string{"context7": {"claude"}}}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{p}, MCP: []*library.Server{
		{Name: "context7", Transport: "http", URL: "https://other.invalid/mcp", Agents: []string{"claude"}},
	}})
	lib := readCatalog(t)
	d.OpenResourceKind("MCP 服务")
	d.SetResourceFilters(p.Dir, "")
	d.addServer(lib)
	market := h.sheet
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { market.FullBody(c) })
	}, 560, 440)
	if !view.HasText(p.Dir) {
		t.Fatal("add server lost the selected project", view.Texts())
	}
	groupTestClick(t, view, "手动填写")
	if !editorView(h.sheet).HasText(p.Dir) {
		t.Fatal("manual add lost the project")
	}
	h.back(t)
	item := fixtureMarketServer(t, "context7")
	d.marketInputs(lib, item)
	d.projectFilter = ""
	h.sheet.SubmitLocal()
	if !editorView(h.sheet).HasText(p.Dir) || !editorView(h.sheet).HasText("context7-2") {
		t.Fatal("market form lost captured scope or name collision")
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("project install accepted an empty list")
	}
	clickAccount(t, h, "选择 codex")
	h.submit("确认安装")
	saved, err := storedLibrary()
	if err != nil || len(saved.MCP) != 2 {
		t.Fatal("project MCP install", err, d.Notice)
	}
	project := saved.Projects[0]
	server, err := storedServer("context7-2")
	if err != nil || len(server.Agents) != 0 || !slices.Equal(project.Servers["context7-2"], []string{"codex"}) ||
		!slices.Equal(project.Servers["context7"], []string{"codex"}) || !slices.Equal(project.ServersOff["context7"], []string{"claude"}) {
		t.Fatal("market install changed global or prior grants", err, project.Servers, project.ServersOff, d.Notice)
	}
	existing, err := storedServer("context7")
	if err != nil || !slices.Equal(existing.Agents, []string{"claude"}) {
		t.Fatal("renamed market service changed the original one", err)
	}
	lib = readCatalog(t)
	item = fixtureMarketServer(t, "context7")
	d.openMarketEntry(lib, lib.projects[0], item, d.Tell)
	if h.sheet.Title != "项目分配" || !editorView(h.sheet).HasText("context7-2") {
		t.Fatal("installed MCP opened as a skill or global edit")
	}
	clickAccount(t, h, "选择 claude")
	h.submit("应用到项目")
	saved, err = storedLibrary()
	if err != nil || !sameAgents(saved.Projects[0].Servers["context7-2"], []string{"codex", "claude"}) {
		t.Fatal("reopening an existing market service dropped the previous project grant", err)
	}
}

func TestResourceMarketOnlyAndCustomProject(t *testing.T) {
	p := &library.Project{Dir: t.TempDir()}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{p}})
	d.reviewMarket(readCatalog(t), fixtureMarketServer(t, "deepwiki"), nil, "", d.Tell)
	h.submit("确认安装")
	saved, err := storedServer("deepwiki")
	if err != nil || len(saved.Agents) != 0 {
		t.Fatal("empty market selection expanded to all agents", err)
	}
	lib := readCatalog(t)
	item := marketServerEntries("https://mcp.example.org/mcp", nil)[0]
	d.openMarketEntry(lib, lib.projects[0], item, d.Tell)
	if len(readCatalog(t).Categories["MCP 服务"]) != 1 {
		t.Fatal("prefill persisted before confirmation")
	}
	clickAccount(t, h, "选择 codex")
	h.submit("确认添加")
	s, err := storedServer("example")
	if err != nil || len(s.Agents) != 0 || s.URL != "https://mcp.example.org/mcp" || !slices.Equal(readCatalog(t).projects[0].Servers["example"], []string{"codex"}) {
		t.Fatal("custom server escaped project", err, d.Notice)
	}
	file, err := os.ReadFile(filepath.Join(p.Dir, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(file), "example") {
		t.Fatal("project config missing", err)
	}
}

func TestResourceMarketStaleAndSharedTargets(t *testing.T) {
	dir := t.TempDir()
	d, h := editorFixture(t, &library.Library{})
	lib := readCatalog(t)
	d.projectFilter = dir
	d.addServer(lib)
	d.OpenResourceImport(lib, "子 Agent")
	if h.sheet != nil || d.Notice == "" {
		t.Fatal("missing project fell back to global")
	}
	p := &library.Project{Dir: dir, ServersOff: map[string][]string{"test": {"claude"}}}
	lib.projects = []*library.Project{p}
	lib.Agents = []widgets.Item{{ID: "claude"}, {ID: "codebuddy"}, {ID: "codex"}, {ID: "agy"}, {ID: "antigravity"}}
	if err := checkInstallTargets(lib, "MCP 服务", dir, []string{"claude"}); err == nil {
		t.Fatal("ignored other reader of .mcp.json")
	}
	if err := checkProjectServer(p, "test", "http", []string{"claude", "codebuddy"}); err == nil {
		t.Fatal("ignored project exception")
	}
	if err := checkProjectServer(p, "test", "sse", []string{"codex"}); err == nil {
		t.Fatal("unsupported project transport accepted")
	}
	if err := checkInstallTargets(lib, "子 Agent", dir, []string{"agy"}); err == nil {
		t.Fatal("ignored shared project subagent path")
	}
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkInstallTargets(lib, "MCP 服务", dir, []string{"claude"}); err != nil {
		t.Fatal("CodeBuddy has a separate project file", err)
	}
}
