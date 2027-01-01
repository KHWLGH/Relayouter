package resources

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestSkillOrders(t *testing.T) {
	d, _ := editorFixture(t, &library.Library{
		SkillGroups: []*library.SkillGroup{{Name: "Z", Skills: []string{"Zebra", "paper"}}, {Name: "A", Skills: []string{"apple"}}},
		Skills: []*library.Skill{
			{Name: "local"},
			{Name: "Zebra", Source: &library.Source{Kind: "github", Repo: "acme/demo"}},
			{Name: "apple"},
			{Name: "paper"},
			{Name: "Book", From: "acme/demo", Note: "desk"},
			{Name: "desk", Source: &library.Source{Kind: "github", Repo: "acme/demo"}},
			{Name: "chair", Source: &library.Source{Kind: "git", Repo: "https://private-fixture@domain.invalid/team/repo"}},
			{Name: "folder", Source: &library.Source{Kind: "folder", Dir: "private-fixture"}},
		},
	})
	lib := readCatalog(t)
	for _, r := range lib.Categories["技能"] {
		if strings.Contains(lib.SearchTerms(r), "private-fixture") || lib.matches(r, "private-fixture") {
			t.Fatal("private source metadata entered search")
		}
	}
	view := compactResourceView(&core.Sheet{Body: func(c *ui.Context) {
		d.resourceSearch(c, lib, "技能", "搜索", lib.orderedSkills(d.skillOrder))
	}})
	checkCompactActions(t, view, "技能排序", "资源分配")
	groupTestClick(t, view, "技能排序")
	groupTestClick(t, view, "选择技能排序 source")
	check := func(order, want string) {
		t.Helper()
		var names []string
		for _, row := range d.filtered("技能", lib, lib.orderedSkills(order)) {
			names = append(names, row.Name)
		}
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("%s order = %s, want %s", order, got, want)
		}
	}
	check(d.skillOrder, "paper,Zebra,apple,Book,desk,chair,folder,local")
	check("name", "apple,Book,chair,desk,folder,local,paper,Zebra")
	check("reverse", "Zebra,paper,local,folder,desk,chair,Book,apple")
	check("", "local,Zebra,apple,paper,Book,desk,chair,folder")
	d.ResourceQuery = "acme/demo"
	check("source", "Zebra,Book,desk")
	d.ResourceQuery = "desk"
	check("name", "desk,Book")
}

func TestResourceMarketInstallRanking(t *testing.T) {
	widgets.LoadDesign()
	skills := []library.MarketSkill{
		{Name: "unknown"}, {Name: "few", Installs: 2}, {Name: "top", Installs: 199}, {Name: "tie", Installs: 2},
	}
	page, err := marketResponse(marketSkillEntries("", skills), nil)
	if err != nil {
		t.Fatal(err)
	}
	var enabled bool
	var entries []marketEntry
	view := compactResourceView(&core.Sheet{Body: func(c *ui.Context) {
		entries = page.skillRanking(c, &enabled)
	}})
	groupTestClick(t, view, "按安装量排序")
	for i, index := range []int{2, 1, 3, 0} {
		if entries[i].skill != &skills[index] || page.entries[i].skill != &skills[i] {
			t.Fatal("ranking changed cached order or selected another skill")
		}
	}
	groupTestClick(t, view, "按安装量排序")
	if entries[0].skill != &skills[0] || skills[0].Name != "unknown" {
		t.Fatal("provider ranking was not restored")
	}
}

type serverStatsHost struct {
	*resourceDialog
	server string
}

func (h *serverStatsHost) OpenMCPStats(server string) { h.server = server }

func TestMCPServiceStatsLink(t *testing.T) {
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{{Name: "notes", Command: "demo", Transport: "stdio"}}})
	host := &serverStatsHost{resourceDialog: h}
	d.Host = host
	lib := readCatalog(t)
	d.serverOverview(lib, onlyRow(t, lib, "MCP 服务"))
	view := compactResourceView(h.sheet)
	checkCompactActions(t, view, "MCP 工具统计")
	groupTestClick(t, view, "MCP 工具统计")
	if host.server != "notes" {
		t.Fatal("wrong MCP service", host.server)
	}
}
