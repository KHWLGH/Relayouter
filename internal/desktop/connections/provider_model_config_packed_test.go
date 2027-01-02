//go:build packedassets

package connections

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Exercise the same engine overlay used for the desktop executable.
func TestAutosaveKeepsMagpieExtensions(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	optIntoModelPicks(t)
	if err := provider.Save(provider.Provider{ID: "other-review", Name: "Other", Chat: "http://127.0.0.1:45/v1", Key: "synthetic", NoBalanceProbe: true, Models: []string{"s"}}); err != nil {
		t.Fatal(err)
	}
	paths := []string{provider.Path(), settings.Path()}
	for _, path := range paths {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(readSelectionFile(t, path), &raw); err != nil {
			t.Fatal(err)
		}
		raw["futureTop"] = json.RawMessage(`{"id":9876543210123456789,"flag":false}`)
		if path == provider.Path() {
			var rows []map[string]json.RawMessage
			if err := json.Unmarshal(raw["providers"], &rows); err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				row["futureOwner"] = row["id"]
			}
			data, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			raw["providers"] = data
		}
		data, err := json.Marshal(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	filememo.Forget()
	e, h := queuedEditor(t, read())
	e.toggleModels([]string{"b"}, true)
	h.drain()
	for _, path := range paths {
		var doc struct {
			FutureTop struct {
				ID   uint64
				Flag *bool
			}
			Providers []struct{ ID, FutureOwner string }
		}
		if err := json.Unmarshal(readSelectionFile(t, path), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.FutureTop.ID != 9876543210123456789 || doc.FutureTop.Flag == nil || *doc.FutureTop.Flag {
			t.Error("lost extension", path)
		}
		if path == provider.Path() && len(doc.Providers) != 2 {
			t.Fatal("lost another provider")
		}
		for _, p := range doc.Providers {
			if p.ID == "" || p.FutureOwner != p.ID {
				t.Error("lost provider extension", p.ID)
			}
		}
	}
	if !read().Allowed["b"] || !slices.Contains(settings.Load().PickedModels["linked"], e.info.ID+"/b") {
		t.Fatal("changes were not saved")
	}
}
