package history

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func projectFixture(t *testing.T, list ...sessions.Session) []*projectNode {
	t.Helper()
	book := &Conversations{ByID: map[string]sessions.Session{}}
	for _, s := range list {
		book.Items = append(book.Items, widgets.Item{ID: s.ID, Name: s.Title, Note: "match " + s.ID})
		book.ByID[s.ID] = s
	}
	initial := slices.Clone(book.Items)
	tree := buildProjectTree(book, book.Items)
	if !slices.Equal(initial, book.Items) {
		t.Fatal("building the project tree modified the source rows")
	}
	keys, items := map[string]bool{}, map[string]bool{}
	var check func([]*projectNode) int
	check = func(nodes []*projectNode) int {
		total := 0
		for _, n := range nodes {
			if keys[n.Key] || n.Name == "" {
				t.Fatal("empty label or duplicate folding key", n.Key)
			}
			keys[n.Key] = true
			for _, item := range n.Items {
				if items[item.ID] || item.Note != "match "+item.ID {
					t.Fatal("duplicated an item or dropped a matching snippet", item)
				}
				items[item.ID] = true
			}
			if n.Count != len(n.Items)+check(n.Children) || n.Count == 0 {
				t.Fatal("wrong descendant count for", n.Key)
			}
			total += n.Count
		}
		return total
	}
	if check(tree) != len(list) {
		t.Fatal("lost session")
	}
	return tree
}

func TestProjectTreeHierarchy(t *testing.T) {
	older := time.Unix(100, 0)
	recent := time.Unix(200, 0)
	nodes := projectFixture(t,
		sessions.Session{ID: "old", Cwd: "/home/m/code/app", Last: older},
		sessions.Session{ID: "other", Cwd: "/home/m/other", Last: older},
		sessions.Session{ID: "peer", Cwd: "/home/m/code/api"},
		sessions.Session{ID: "active", Cwd: "/home/m/code/app/lib/core/src", Last: recent},
		sessions.Session{ID: "second", Cwd: "/home/m/code/app", Last: recent},
		sessions.Session{ID: "same", Cwd: "/home/m/code/app", Last: recent},
	)
	if len(nodes) != 2 || nodes[0].Name != "code" || nodes[0].Count != 5 || nodes[1].Name != "other" {
		t.Fatal("the most recently active descendant must lead its siblings")
	}
	code := nodes[0]
	if len(code.Items) != 0 || code.Path != "/home/m/code" || len(code.Children) != 2 || code.Children[1].Name != "api" {
		t.Fatal("branch without direct sessions was dropped or flattened", code)
	}
	app := code.Children[0]
	if app.Key != "/home/m/code/app" || app.Name != "app" || len(app.Children) != 1 || app.Children[0].Name != "lib/core/src" {
		t.Fatal("expected one compressed subfolder below the project", app)
	}
	if len(app.Items) != 3 || app.Items[0].ID != "second" || app.Items[1].ID != "same" || app.Items[2].ID != "old" {
		t.Fatal("direct sessions are not stably ordered", app.Items)
	}
}

func TestProjectTreeFramesAndNames(t *testing.T) {
	if len(projectFixture(t)) != 0 {
		t.Fatal("empty tree showed projects")
	}
	nodes := projectFixture(t,
		sessions.Session{ID: "first", Cwd: "/Users/m/work/src/first"},
		sessions.Session{ID: "second", Cwd: "/Users/m/work/src/second"},
	)
	if len(nodes) != 2 || nodes[0].Name != "first" || nodes[1].Name != "second" {
		t.Fatal("a redundant common parent is still visible")
	}
	nodes = projectFixture(t,
		sessions.Session{ID: "home", Cwd: "/home/alice"},
		sessions.Session{ID: "one", Cwd: "/home/alice/work/service/api"},
		sessions.Session{ID: "two", Cwd: "/home/bob/work/service/api"},
		sessions.Session{ID: "three", Cwd: "/mnt/c/Users/Chris/work/api"},
		sessions.Session{ID: "relative", Cwd: "Relayouter"},
		sessions.Session{ID: "upper", Cwd: "/home/bob/Work"},
	)
	want := []string{"alice", "alice/work/service/api", "bob/work/service/api", "work/api", "Relayouter", "Work"}
	if len(nodes) != len(want) {
		t.Fatal("home, drive or Linux case boundaries were lost", len(nodes))
	}
	for i, name := range want {
		if nodes[i].Name != name {
			t.Fatalf("top-level row %d = %q, want %q", i, nodes[i].Name, name)
		}
	}
	if nodes[4].Key != "Relayouter" {
		t.Fatal("changed a relative project's navigation key")
	}
}

func TestProjectTreeWindowsAndWSL(t *testing.T) {
	nodes := projectFixture(t,
		sessions.Session{ID: "child", Cwd: "c:/USERS/Me/App/packages/web"},
		sessions.Session{ID: "windows", Cwd: `C:\Users\Me\app\`},
		sessions.Session{ID: "alias", Cwd: `\\?\c:\users\ME\APP`},
		sessions.Session{ID: "linux", Cwd: "/home/me/demo"},
		sessions.Session{ID: "ubuntu", Cwd: "/home/me/demo", WSL: "Ubuntu"},
		sessions.Session{ID: "unc1", Cwd: `\\wsl$\ubuntu\home\me\demo`},
		sessions.Session{ID: "unc2", Cwd: `\\wsl.localhost\Ubuntu\home\me\demo`},
		sessions.Session{ID: "case", Cwd: "/home/me/Demo", WSL: "Ubuntu"},
		sessions.Session{ID: "debian", Cwd: "/home/me/demo", WSL: "Debian"},
		sessions.Session{ID: "share", Cwd: `\\NAS\shared\Repo`},
		sessions.Session{ID: "same", Cwd: "//nas/SHARED/repo/"},
		sessions.Session{ID: "distinct", Cwd: "//nas/other/Repo"},
	)
	if len(nodes) != 7 {
		t.Fatalf("got %d top-level folders, want 7", len(nodes))
	}
	if n := nodes[0]; n.Key != `C:\Users\Me\app\` || n.Path != n.Key || n.Count != 3 || len(n.Items) != 2 || n.Children[0].Name != "packages/web" {
		t.Fatal("failed to preserve the original Windows directory", n)
	}
	if nodes[1].Key != "/home/me/demo" || nodes[2].Count != 3 || !strings.Contains(nodes[2].Name, "Ubuntu") || nodes[3].Count != 1 || !strings.Contains(nodes[4].Name, "Debian") {
		t.Fatal("WSL distro or Linux case boundary lost")
	}
	if nodes[5].Count != 2 || nodes[5].Key != `\\NAS\shared\Repo` || nodes[5].Name == nodes[6].Name {
		t.Fatal("UNC sharing or labels lost")
	}
}

func TestProjectTreeScratchAndMissing(t *testing.T) {
	nodes := projectFixture(t,
		sessions.Session{ID: "root", Cwd: "/"},
		sessions.Session{ID: "tmp", Cwd: "/private/var/folders/ab/cd"},
		sessions.Session{ID: "temp", Cwd: `C:\Users\Alice\AppData\Local\Temp\sample`},
		sessions.Session{ID: "hidden", Cwd: "/home/m/.local/share/example"},
		sessions.Session{ID: "auto", Agent: "codex", Cwd: "/Users/m/Documents/Codex/2026-07-11/some-chat"},
		sessions.Session{ID: "worktree", Agent: "codex", Cwd: "/Users/m/.codex/worktrees/abc/demo"},
		sessions.Session{ID: "doc", Agent: "zcode", Cwd: "/home/m/.zcode/workspace/recent"},
		sessions.Session{ID: "absent"},
		sessions.Session{ID: "proxy", Gateway: true},
		sessions.Session{ID: "real", Agent: "codex", Cwd: "/work/source/.hidden"},
		sessions.Session{ID: "buddy", Agent: "workbuddy-ai", Cwd: "/home/m/WorkBuddy/2026-07-10-11-23-42"},
	)
	if len(nodes) != 6 || nodes[0].Key != projectChats || nodes[1].Key != "" || nodes[2].Key != projectGateway || nodes[3].Key != "/work/source/.hidden" {
		t.Fatal("projectless sessions, gateway and projects were conflated")
	}
	if nodes[4].Key != projectDrafts || len(nodes[4].Items) != 3 || nodes[5].Key != projectScratch || nodes[5].Count != 4 || len(nodes[5].Items) != 0 {
		t.Fatal("draft and scratch sessions not grouped correctly")
	}
	for _, i := range []int{0, 1, 2, 4, 5} {
		if nodes[i].Path != "" {
			t.Fatal("synthetic group advertised a filesystem path")
		}
	}
}

func TestProjectTreeDistinctFolds(t *testing.T) {
	nodes := projectFixture(t,
		sessions.Session{ID: "real", Cwd: "/private"},
		sessions.Session{ID: "mac-temp", Cwd: "/private/tmp/project"},
		sessions.Session{ID: "mac-var", Cwd: "/private/var/tmp/project"},
		sessions.Session{ID: "elsewhere", Cwd: "/tmp"},
	)
	if len(nodes) != 2 || nodes[0].Key != "/private" || nodes[1].Children[0].Path != "/private" {
		t.Fatal("unrelated virtual and direct folder merged")
	}
}

func TestProjectTreeDeepFolder(t *testing.T) {
	base := `C:\Users\me\src`
	deep := strings.Repeat(`nested\`, 1200)
	nodes := projectFixture(t,
		sessions.Session{ID: "real", Cwd: base + `\library`},
		sessions.Session{ID: "deep", Cwd: base + `\library\` + deep + "leaf"},
		sessions.Session{ID: "other", Cwd: base + `\other`},
		sessions.Session{ID: "peer", Cwd: "D:/projects/app"},
	)
	if len(nodes) != 2 || nodes[0].Path != base || len(nodes[0].Children) != 2 {
		t.Fatal("a virtual Windows parent lost its original path")
	}
	library := nodes[0].Children[0]
	if len(library.Children) != 1 || library.Children[0].Name != strings.Repeat("nested/", 1200)+"leaf" {
		t.Fatal("long single-child chain did not compress to one row")
	}
}
