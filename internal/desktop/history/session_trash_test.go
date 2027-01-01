package history

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func TestSessionTrashSelection(t *testing.T) {
	rows := []sessions.Trashed{{Key: "1", Title: "same", Agent: "codex", Size: 2}, {Key: "2", Title: "same", Agent: "codex", Size: 4}, {Key: "3", Title: "else", Agent: "claude"}}
	var view sessionTrash
	view.query = "same"
	view.update(&rows)
	view.sel.All()
	view.sort = "size"
	view.update(&rows)
	selected := view.selected()
	if len(selected) != 2 || selected[0].Key != "2" {
		t.Fatal("unexpected selection", selected)
	}
	view.query = ""
	view.update(&rows)
	if view.sel.Count() != 0 {
		t.Fatal("hidden selection survived search")
	}
	view.sel.All()
	other := slices.Clone(rows)
	view.update(&other)
	if view.sel.Count() != 0 {
		t.Fatal("old snapshot survived refresh")
	}
	var sent []string
	client := magpieapi.Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Key string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || r.URL.Path != "/api/sessions/restore" {
			t.Fatal("restore", err, r.URL.Path)
		}
		sent = append(sent, in.Key)
		if in.Key == "2" {
			http.Error(w, "file is there again; nothing was restored", 400)
		}
	})}
	out := restoreSessions(t.Context(), selected, client, nil)
	if !slices.Equal(sent, []string{"2", "1"}) || out.done != 1 || len(out.issues) != 1 || !strings.Contains(out.issues[0], "原位置已被占用") {
		t.Fatal("failed restore blocked next row", out, sent)
	}
}
