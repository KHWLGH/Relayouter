package preferences

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/modelbackup"
)

func TestBackupModelRestorePreview(t *testing.T) {
	p, _ := backupTestPage(t)
	if err := backup.SaveAuto(backup.AutoConfig{Dir: t.TempDir(), Off: true}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{
		ModelNames:   map[string]string{"alpha/a": "current", "beta/extra": "keep"},
		ModelOutputs: map[string]int{"beta/extra": 4096},
		ModelHeaders: map[string]map[string]string{"alpha/a": {"X-Example": "synthetic-header"}},
		HiddenModels: map[string][]string{"codex": {"beta/extra"}},
	}); err != nil {
		t.Fatal(err)
	}
	archive := backup.Bundle{Version: 1, Settings: &settings.Settings{ModelNames: map[string]string{"alpha/a": "archived"}}}
	data, err := modelbackup.Seal(archive, "sample")
	if err != nil {
		t.Fatal(err)
	}
	b, r, err := modelbackup.Open(data, "sample")
	if err != nil {
		t.Fatal(err)
	}
	form := p.modelBackupImportSheet("fixture"+backup.Ext, b, r)
	defer form.Dismiss()
	tt := ui.NewTester(form.Body, 500, 850)
	for _, label := range []string{"偏好设置", "查看受影响的供应商和模型 ID"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	if !tt.HasText("更新模型设置") || !tt.HasText("保留模型设置") || !tt.HasText("beta/extra") || strings.Contains(strings.Join(tt.Texts(), ""), "synthetic-header") {
		t.Fatal("unsafe or missing model preview", tt.Texts())
	}
	report, err := form.Apply(t.Context())
	if err != nil || !strings.Contains(report, "恢复前副本") {
		t.Fatal(report, err)
	}
	cfg := settings.Ref()
	if cfg.ModelNames["alpha/a"] != "archived" || cfg.ModelOutputs["beta/extra"] != 4096 || cfg.ModelHeaders["alpha/a"]["X-Example"] != "synthetic-header" || len(cfg.HiddenModels["codex"]) != 1 {
		t.Fatal("settings-only UI restore did not merge model settings")
	}
	if _, err := form.Apply(t.Context()); err == nil {
		t.Fatal("accepted stale import preview")
	}
}
