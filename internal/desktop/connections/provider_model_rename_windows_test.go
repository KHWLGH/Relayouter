package connections

import (
	"bytes"
	"os"
	"syscall"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestModelIDMoveLateWriteFailure(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	ref := read().ID + "/old"
	if err := provider.SetModelNote(ref, "retained"); err != nil {
		t.Fatal(err)
	}
	if err := provider.RestoreGroups([]provider.Group{{ID: "pool", Members: []string{ref}}}); err != nil {
		t.Fatal(err)
	}
	p := read()
	live, err := p.currentModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(provider.Path())
	if err != nil {
		t.Fatal(err)
	}
	// Hold settings.json after the normal preflight and exercise the
	// rollback of providers.json when Magpie cannot finish its second save.
	if err := checkModelSettingsWritable(); err != nil {
		t.Fatal(err)
	}
	path, err := syscall.UTF16PtrFromString(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	if changed, err := p.writeModelID(live, "old", "new", "new"); changed || err == nil {
		t.Fatal("expected settings write failure", changed, err)
	}
	if b, err := os.ReadFile(provider.Path()); err != nil || !bytes.Equal(b, raw) {
		t.Fatal("provider or group changes survived a failed write", err)
	}
	if !read().Allowed["old"] || settings.Ref().ModelNotes[ref] != "retained" {
		t.Fatal("failed mapping still affects active configuration")
	}
}
