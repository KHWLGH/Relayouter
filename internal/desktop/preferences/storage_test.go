package preferences

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/datadir"
)

func TestStorageWizard(t *testing.T) {
	d, h := backupTestPage(t)
	if err := settings.Save(settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	d.OpenStorage()
	click := func(key string) {
		t.Helper()
		tt := ui.NewTester(h.sheet.Body, 342, 720)
		if err := tt.Click(key); err != nil {
			t.Fatal(h.sheet.Title, err)
		}
		tt.Frame()
	}
	click("从 Magpie 导入")
	selection := h.sheet
	click("设置与配置方案")
	if _, err := selection.Apply(t.Context()); err == nil {
		t.Fatal("accepted empty selection")
	}
	click("设置与配置方案")
	if _, err := selection.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	confirm := selection.Next()
	if !confirm.Back {
		t.Fatal("missing back navigation")
	}
	value, err := confirm.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	confirm.Success(value)
	s, err := datadir.Read()
	if err != nil || s.Pending == "" || s.Active != datadir.Shared {
		t.Fatal(s, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(s.Pending), "plugins.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected plugin import")
	}
	click("取消切换")
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s, err := datadir.Read(); err != nil || s.Pending != "" || len(s.Profiles) != 1 {
		t.Fatal(s, err)
	}
}
