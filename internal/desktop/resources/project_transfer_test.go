package resources

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestProjectTransfer(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	source := &library.Project{Dir: from, Instr: "project instructions", Copy: true, Servers: map[string][]string{"notes": {"claude"}}, Skills: map[string][]string{"not-installed": {"claude"}}}
	target := &library.Project{Dir: to, Instr: "target text"}
	const private = "private-header-fixture"
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{source, target}, MCP: []*library.Server{
		{Name: "notes", Transport: "http", URL: "https://example.invalid", Headers: map[string]string{"Authorization": private}},
	}})
	lib := readCatalog(t)
	start, err := library.ExportProject(from)
	if err != nil {
		t.Fatal(err)
	}
	_, data, err := projectPreview(start)
	if err != nil || bytes.Contains(data, []byte(private)) {
		t.Fatal("export included credentials", err)
	}
	path := filepath.Join(t.TempDir(), "sample.json")
	if err := saveProjectFile(path, data); err != nil {
		t.Fatal(err)
	}
	if err := saveProjectFile(path, []byte("bad")); err == nil {
		t.Fatal("overwrote an existing export")
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{`{"kind":"magpie-project","version":2}`, `{"kind":"other","version":1}`, `null`} {
		if _, err := d.importProject(lib, lib.projects[1], []byte(invalid)); err == nil {
			t.Fatal("accepted invalid import", invalid)
		}
	}
	for n := 0; n < 2; n++ {
		lib = readCatalog(t)
		s, err := d.importProject(lib, lib.projects[1], data)
		if err != nil {
			t.Fatal(err)
		}
		h.PromptSheet(s)
		if !editorView(s).HasText("notes") {
			t.Fatal("missing preview")
		}
		h.submit("确认合并")
		if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "not-installed") {
			t.Fatal("missing result for absent skill")
		}
		if n == 0 {
			if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
				t.Fatal("stale import", err)
			}
		}
		dest, err := library.ExportProject(to)
		if err != nil || dest.Instr != "target text" || !dest.Copy || len(dest.Servers["notes"]) != 1 || len(dest.Skills) != 0 {
			t.Fatal("incorrect target merge", err)
		}
	}
}

func TestProjectTransferReviewsNewInstructions(t *testing.T) {
	dir := t.TempDir()
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{{Dir: dir}}})
	lib := readCatalog(t)
	data := []byte(`{"kind":"magpie-project","version":1,"instr":"review these instructions"}`)
	sheet, err := d.importProject(lib, lib.projects[0], data)
	if err != nil {
		t.Fatal(err)
	}
	h.PromptSheet(sheet)
	h.submit("确认合并")
	if !editorView(h.sheet).HasText("review these instructions") {
		t.Fatal("missing exact instruction preview")
	}
	if _, err := lib.current(); err != nil {
		t.Fatal("library changed before approval", err)
	}
	h.submit("信任并合并")
	after, err := library.ExportProject(dir)
	if err != nil || after.Instr != "review these instructions" {
		t.Fatal("approved instruction not applied", err)
	}
}
