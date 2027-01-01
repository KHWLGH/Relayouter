package resources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
)

func TestMCPIdleReview(t *testing.T) {
	d, h := editorFixture(t, &library.Library{MCPHub: true, MCP: []*library.Server{
		{Name: "idle", Transport: "stdio", Command: "fixture"},
		{Name: "direct", Transport: "stdio", Command: "fixture", Hub: library.HubDirect},
		{Name: "recent", Transport: "stdio", Command: "fixture"},
	}})
	lib := readCatalog(t)
	if rows, note, err := lib.idleRows(t.Context()); err != nil || note != "" || len(rows) != 0 {
		t.Fatal("new servers must not be treated as idle", note, err)
	}
	setAge := func(days int) {
		t.Helper()
		old := time.Now().AddDate(0, 0, -40)
		data, err := json.Marshal(map[string]any{"since": old, "servers": map[string]time.Time{
			"idle": time.Now().AddDate(0, 0, -days), "direct": old, "recent": time.Now(),
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), "mcp-seen.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	setAge(35)
	d.hubSettings(lib)
	clickAccount(t, h, "检查闲置服务")
	if rows, _, err := lib.idleRows(t.Context()); err != nil || len(rows) != 1 || rows[0].Name != "idle" {
		t.Fatal("should exclude direct and recent servers", rows, err)
	}
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("allowed an empty selection")
	}
	clickAccount(t, h, "选择服务 idle")
	h.sheet.SubmitLocal()
	setAge(2)
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("a server no longer idle must not be disabled")
	}
	setAge(35)
	h.submit("确认禁用")
	for _, name := range []string{"idle", "recent", "direct"} {
		if server, err := storedServer(name); err != nil || server.Hidden != (name == "idle") {
			t.Fatal("wrong server disabled", name, err)
		}
	}
}
