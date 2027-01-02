package connections

import (
	"bytes"
	"os"
	"syscall"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestProviderRenameLateSettingsFailure(t *testing.T) {
	read, _ := seedDraftList(t, []string{"kept"}, nil, "kept", "new")
	info := read()
	if err := provider.SetModelName(info.ID+"/kept", "original"); err != nil {
		t.Fatal(err)
	}
	before := map[string][]byte{}
	for _, p := range []string{provider.Path(), settings.Path(), catalog.LivePath(info.ID)} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		before[p] = raw
	}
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
	// Inject sharing denial only after preflight. The provider transaction
	// must unwind without invoking any real Agent file handlers.
	_, committed, err := info.renameFiles("rename-interrupted", func(from, to string) ([]string, error) {
		return nil, provider.Rename(from, to)
	})
	if committed || err == nil {
		t.Fatal("rename committed despite blocked settings", err)
	}
	for p, old := range before {
		raw, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(raw, old) {
			t.Fatal("incomplete rollback", p, err)
		}
	}
	if _, err = os.Stat(catalog.LivePath("rename-interrupted")); !os.IsNotExist(err) {
		t.Fatal("abandoned catalog at destination")
	}
}
