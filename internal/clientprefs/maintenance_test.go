package clientprefs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPortableMaintenance(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows portable copy")
	}
	root := testenv.IsolateAccounts(t)
	t.Cleanup(func() { datadir.UseExecutable(filepath.Join(root, "Relayouter.exe")) })
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "portable.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if datadir.UseExecutable(filepath.Join(dir, "Relayouter.exe")) == "" {
		t.Fatal("expected portable mode")
	}
	if _, err := datadir.Start(false); err != nil {
		t.Fatal(err)
	}
	p, err := ReadMaintenance("test")
	if err != nil || p.Enabled {
		t.Fatal("unexpected initial permission", err)
	}
	if err := p.Set(true); err != nil {
		t.Fatal(err)
	}
	on, err := ReadMaintenance("test")
	if err != nil || !on.Enabled {
		t.Fatal("permission did not survive a refresh", err)
	}
	if err := p.Set(false); err == nil {
		t.Fatal("accepted stale permission")
	}
	if _, err := os.Stat(p.name); !os.IsNotExist(err) {
		t.Fatal("portable permission was written to disk", err)
	}
	portableMaintenance.Lock()
	delete(portableMaintenance.grants, p.name+"/test")
	portableMaintenance.Unlock()
	if next, err := ReadMaintenance("test"); err != nil || next.Enabled {
		t.Fatal("permission survived restart", err)
	}
}
