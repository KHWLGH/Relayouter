package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestFirstStorageWindow(t *testing.T) {
	options := []string{"直接共用"}
	if datadir.CanUseProfiles() {
		options = append(options, "独立空白")
	}
	for _, option := range options {
		t.Run(option, func(t *testing.T) {
			testenv.IsolateAccounts(t)
			dir := settings.Dir()
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			var choice *datadir.ChoiceRequired
			if _, err := datadir.Start(true); !errors.As(err, &choice) {
				t.Fatal(err)
			}
			widgets.LoadDesign()
			d := newDesktop()
			d.Ctx = t.Context()
			opened := false
			tt := ui.NewTester(func(c *ui.Context) {
				d.firstStorageView(c, choice.State, func(string) { opened = true })
			}, 600, 510)
			for _, label := range []string{dir, "直接共用", "取消并退出"} {
				if !tt.HasText(label) {
					t.Fatal(label, tt.Texts())
				}
			}
			for _, label := range []string{"导入副本（推荐）", "独立空白"} {
				if slices.Contains(tt.Texts(), label) != datadir.CanUseProfiles() {
					t.Fatal(label, tt.Texts())
				}
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Frame()
			}
			click(option)
			click("取消")
			if d.Dialog != nil || opened {
				t.Fatal("cancellation did not return to the chooser")
			}
			if _, err := datadir.Start(true); !errors.As(err, &choice) {
				t.Fatal("cancellation persisted a choice", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Fatal("chooser modified Magpie", files, err)
			}
			click(option)
			sheet := d.Dialog
			value, err := sheet.Apply(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			d.finishSheet(sheet, value, nil)
			s, err := datadir.Read()
			if err != nil || !opened || s.Active == "" || s.Pending != "" || (s.Active == datadir.Shared) != (option == "直接共用") {
				t.Fatal(s, err)
			}
		})
	}
}
