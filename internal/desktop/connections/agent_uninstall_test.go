package connections

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentUninstallRequiresPreview(t *testing.T) {
	widgets.LoadDesign()
	host := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	a := AgentInfo{ID: "fixture#two", Name: "Fixture", Connected: true}
	const title = "断开接入（Fixture）"
	for _, preview := range []*agentRestore{{unavailable: true}, {}} {
		sheet := d.disconnectSheet(title, a, preview, true)
		tt := ui.NewTester(sheet.Body, 458, 255)
		if sheet.Apply != nil || sheet.Submit != "重新预览" || sheet.SubmitLocal == nil || tt.HasText("无预览断开…") {
			t.Fatal("uninstall offered to write without a reviewable change")
		}
	}
	preview := &agentRestore{
		name: a.Name, id: a.ID,
		related: []widgets.Item{{ID: "linked", Name: "Linked"}},
		files:   []widgets.Item{{Name: "fixture.json", Note: "删除文件"}},
	}
	sheet := d.disconnectSheet(title, a, preview, true)
	tt := ui.NewTester(sheet.Body, 458, 355)
	for _, text := range []string{a.ID, "同时断开 Linked（linked）", "fixture.json", "删除文件"} {
		if !tt.HasText(text) {
			t.Error("missing disconnect detail", text)
		}
	}
	if sheet.Submit != "断开接入" || sheet.Apply == nil || sheet.SubmitLocal != nil || d.Saving {
		t.Fatal("preview must wait for explicit confirmation")
	}
	sheet.Issue = core.ErrChanged.Error()
	tt.Frame()
	if sheet.Apply != nil || sheet.Submit != "重新预览" || sheet.SubmitLocal == nil {
		t.Fatal("old confirmation still available after a conflict")
	}
}

func TestAgentRestorePortable(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Relayouter portable mode is Windows only")
	}
	root := testenv.IsolateAccounts(t)
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "portable.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { datadir.UseExecutable(filepath.Join(root, "Relayouter.exe")) })
	if datadir.UseExecutable(filepath.Join(base, "Relayouter.exe")) == "" {
		t.Fatal("expected portable mode")
	}
	if _, err := datadir.Start(false); err != nil || appdir.Portable() == "" {
		t.Fatal("missing portable engine directory", err)
	}
	if _, err := datadir.StartUninstallReview(); err == nil {
		t.Fatal("installed uninstaller opened a portable profile")
	}

	widgets.LoadDesign()
	host := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	a := AgentInfo{ID: "fixture", Name: "Fixture", Connected: true}
	live := &agent.Agent{ID: a.ID, Name: a.Name, Path: filepath.Join(root, "agent", "fixture.json")}
	preview, err := readAgentRestore(live)
	if err != nil || !preview.unavailable {
		t.Fatal("expected portable file preview to be unavailable", err)
	}
	sheet := d.disconnectSheet("断开接入", a, preview, false)
	tt := ui.NewTester(sheet.Body, 458, 300)
	if err := tt.Click("无预览断开…"); err != nil || host.sheet == nil || host.sheet.Submit != "确认无预览断开" {
		t.Fatal("ordinary disconnect lost its separate confirmation", err)
	}
	live.Native = &agent.NativeConnection{Disconnect: func() (*agent.DisconnectPlan, error) {
		return &agent.DisconnectPlan{Settings: []agent.PlannedSetting{{Key: "fixture"}}}, nil
	}}
	preview, err = readAgentRestore(live)
	if err != nil || preview.unavailable || preview.settings != 1 {
		t.Fatal("portable native plan should remain available", err)
	}
}
