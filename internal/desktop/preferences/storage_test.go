package preferences

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestStorageFirstImportWizard(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := settings.Save(settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	source := settings.Dir()
	if err := os.WriteFile(filepath.Join(source, "autobackup.json"), []byte(`{"hours":6}`), 0600); err != nil {
		t.Fatal(err)
	}
	var choice *datadir.ChoiceRequired
	if _, err := datadir.Start(true); !errors.As(err, &choice) {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	h := &backupTestHost{t: t}
	d := Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	opened := false
	tt := ui.NewTester(func(c *ui.Context) {
		d.FirstStorage(c, choice.State, func(string) { opened = true })
	}, 530, 520)
	if !datadir.CanUseProfiles() {
		if !tt.HasText(profileBuildNote) || slices.Contains(tt.Texts(), "导入副本（推荐）") || slices.Contains(tt.Texts(), "独立空白") {
			t.Fatal(tt.Texts())
		}
		return
	}
	if err := tt.Click("导入副本（推荐）"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	selection := h.sheet
	if selection == nil || selection.Title != "选择导入内容" {
		t.Fatal("missing initial import preview")
	}
	if _, err := selection.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	confirm := selection.Next()
	if confirm.Submit != "导入副本并启动" || !confirm.Back {
		t.Fatal(confirm.Title, confirm.Submit)
	}
	if _, err := datadir.Start(false); !errors.As(err, &choice) || opened {
		t.Fatal("preview committed a profile", err)
	}
	// Hold the selector until the copy is complete, then cancel while the
	// writer is waiting. The same confirmation must accept a retry.
	synctest.Test(t, func(t *testing.T) {
		root, err := datadir.ConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		unlock, held := filelock.Lock(filepath.Join(root, "storage.json.lock"), filelock.Wait)
		if !held {
			t.Fatal("could not lock selector")
		}
		result := make(chan error, 1)
		go func() {
			_, err := confirm.Apply(t.Context())
			result <- err
		}()
		synctest.Wait()
		progress := ui.NewTester(confirm.Progress, 450, 240)
		clickErr := progress.Click("取消复制")
		unlock()
		if err := <-result; err == nil || clickErr != nil {
			t.Fatal("could not cancel import", clickErr, err)
		}
	})
	if _, err := datadir.Start(true); !errors.As(err, &choice) {
		t.Fatal("cancelled copy committed a profile", err)
	}
	value, err := confirm.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	confirm.Success(value)
	s, err := datadir.Read()
	if err != nil || !opened || s.Active == datadir.Shared || s.Active == "" || s.Pending != "" {
		t.Fatal(s, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(s.Active), "settings.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(s.Active), "autobackup.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected import of an optional backup plan")
	}
}

func TestStorageWizard(t *testing.T) {
	d, h := backupTestPage(t)
	shared, err := datadir.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := shared.Select(datadir.Shared); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	d.OpenStorage()
	if !datadir.CanUseProfiles() {
		tt := ui.NewTester(h.sheet.Body, 342, 720)
		if !tt.HasText(profileBuildNote) || tt.HasText("从 Magpie 导入") || tt.HasText("新建空白目录") {
			t.Fatal(tt.Texts())
		}
		return
	}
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

func TestPortableStorageWizard(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows portable mode")
	}
	d, h := backupTestPage(t)
	if err := settings.Save(settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "portable.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	datadir.UseExecutable(filepath.Join(base, "Relayouter.exe"))
	t.Cleanup(func() { datadir.UseExecutable(filepath.Join(base, "other", "Relayouter.exe")) })
	if _, err := datadir.Start(true); err != nil {
		t.Fatal(err)
	}
	d.OpenStorage()
	tt := ui.NewTester(h.sheet.Body, 450, 760)
	if tt.HasText("共用 Magpie 目录") || tt.HasText("切换数据目录") || !tt.HasText("选择其他目录") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("从 Magpie 导入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.sheet.Title != "选择导入内容" {
		t.Fatal(h.sheet.Title)
	}
}
