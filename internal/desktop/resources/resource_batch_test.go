package resources

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestResourceMultiSelectScope(t *testing.T) {
	const kind = "MCP 服务"
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{
		{Name: "pick-a", Transport: "stdio", Command: "mock"},
		{Name: "pick-b", Transport: "stdio", Command: "mock"},
		{Name: "ignore", Transport: "stdio", Command: "mock"},
	}})
	lib := readCatalog(t)
	d.Section, d.ContentWidth, d.Shelf.Data = "Library", 536, lib
	d.OpenResourceKind(kind)
	d.ResourceQuery = "pick"
	page := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).Children(func() { d.LibraryView(c, lib) })
	}, 560, 490)
	groupTestClick(t, page, "多选")
	groupTestClick(t, page, "选择MCP 服务 pick-a")
	if !d.selection.checked["pick-a"] {
		t.Fatal("checkbox did not select")
	}
	d.ResourceQuery = "ignore"
	page.Frame()
	if d.selection != nil {
		t.Fatal("selection survived a filter change")
	}
	d.ResourceQuery = "pick"
	page.Frame()
	groupTestClick(t, page, "多选")
	groupTestClick(t, page, "全选匹配")
	groupTestClick(t, page, "批量操作")
	groupTestClick(t, page, "移入回收站")
	preview := strings.Join(editorView(h.sheet).Texts(), " ")
	if !strings.Contains(preview, "pick-a") || !strings.Contains(preview, "pick-b") || strings.Contains(preview, "ignore") {
		t.Fatal("wrong batch", preview)
	}
	h.submit("确认批量移入回收站")
	fresh := readCatalog(t)
	if len(fresh.Categories[kind]) != 1 || fresh.Categories[kind][0].Name != "ignore" || len(fresh.Categories[trashKind]) != 2 {
		t.Fatal("wrong removal scope", editorView(h.sheet).Texts())
	}
	for i := 0; i < 2; i++ {
		if err := fresh.restore(fresh.Categories[trashKind][0], true); err != nil {
			t.Fatal(err)
		}
		fresh = readCatalog(t)
	}
	if len(fresh.Categories[kind]) != 3 {
		t.Fatal("missing individual restores")
	}
}

func TestBatchAssignmentTargets(t *testing.T) {
	const kind = "MCP 服务"
	dir := t.TempDir()
	p := &library.Project{Dir: dir}
	editorFixture(t, &library.Library{Projects: []*library.Project{p}, MCP: []*library.Server{
		{Name: "first", Transport: "stdio", Command: "mock"},
		{Name: "second", Transport: "stdio", Command: "mock"},
		{Name: "hidden", Transport: "stdio", Command: "mock", Hidden: true},
	}})
	lib := readCatalog(t)
	ids := chosenAgents(lib.projectChoices(kind, dir, []string{"claude"}))
	plan, err := lib.planBatch(t.Context(), kind, dir, lib.Categories[kind], batchAssign, ids)
	if err != nil || len(plan.changes) != 2 || len(plan.skipped) != 1 {
		t.Fatal("wrong eligibility", err)
	}
	if _, err := lib.applyBatch(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.applyBatch(t.Context(), plan); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale batch", err)
	}
	fresh := readCatalog(t)
	for _, row := range fresh.Categories[kind] {
		if len(row.Agents) > 0 || slices.Contains(row.useIn(dir).Agents, "claude") == row.disabled {
			t.Fatal("scope changed", row.Name)
		}
	}
	plan, err = fresh.planBatch(t.Context(), kind, dir, fresh.Categories[kind], batchWithdraw, ids)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.applyBatch(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	if len(readCatalog(t).projects[0].Servers) != 0 {
		t.Fatal("withdrawal retained direct project grants")
	}
}

func TestBatchGlobalAssignment(t *testing.T) {
	for _, kind := range []string{"子 Agent", "MCP 服务", "Hooks"} {
		t.Run(kind, func(t *testing.T) {
			isolateResources(t)
			saved := &library.Library{}
			for _, name := range []string{"one", "two", "unselected"} {
				switch kind {
				case "MCP 服务":
					saved.MCP = append(saved.MCP, &library.Server{Name: name, Transport: "stdio", Command: "mock"})
				case "子 Agent":
					saved.Subagents = append(saved.Subagents, &library.Subagent{Name: name, Description: "Example", Prompt: "Test"})
				case "Hooks":
					saved.Hooks = append(saved.Hooks, &library.Hook{Name: name, Event: "prompt", Command: "mock"})
				}
			}
			writeCatalog(t, saved)
			for _, action := range []string{batchAssign, batchWithdraw} {
				lib := readCatalog(t)
				var rows []Resource
				for _, r := range lib.Categories[kind] {
					if r.Name != "unselected" {
						rows = append(rows, r)
					}
				}
				plan, err := lib.planBatch(t.Context(), kind, "", rows, action, []string{"claude"})
				if err != nil {
					t.Fatal(err)
				}
				msg, err := lib.applyBatch(t.Context(), plan)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range readCatalog(t).Categories[kind] {
					if slices.Contains(r.Agents, "claude") != (action == batchAssign && r.Name != "unselected") {
						t.Fatal("wrong target", r.Name, msg)
					}
				}
			}
		})
	}
}

func TestBatchStepRejectsReplacement(t *testing.T) {
	const kind = "MCP 服务"
	isolateResources(t)
	s := &library.Server{Name: "same", Transport: "stdio", Command: "mock"}
	libData := &library.Library{MCP: []*library.Server{s}}
	writeCatalog(t, libData)
	lib := readCatalog(t)
	plan, err := lib.planBatch(t.Context(), kind, "", lib.Categories[kind], batchRecycle, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Command = "new"
	writeCatalog(t, libData)
	if _, err := lib.applyBatch(t.Context(), plan); !errors.Is(err, core.ErrChanged) {
		t.Fatal("deleted replaced row", err)
	}
}
