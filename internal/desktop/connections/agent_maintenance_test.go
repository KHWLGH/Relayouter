package connections

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentMaintenanceScope(t *testing.T) {
	dsh := AgentInfo{ID: "dsh"}.maintenance()
	for _, id := range []string{"dsh", "dsh-desktop", "ds-bot", "openmausbot", agent.ScienceID, agent.ScienceID + "@wsl:Ubuntu"} {
		a := AgentInfo{ID: id}
		m := a.maintenance()
		if m.task == nil || !slices.Contains(a.advancedNames(false), m.name) {
			t.Fatalf("missing advanced field for %s", id)
		}
		if (id == "dsh-desktop" || id == "ds-bot") && m.task != dsh.task {
			t.Fatalf("independent DSH permission for %s", id)
		}
	}
	for _, id := range []string{"codex", "claude", "dsh@wsl:Ubuntu", "openmausbot@wsl:Ubuntu", agent.ScienceID + "-other"} {
		if (AgentInfo{ID: id}).maintenance().task != nil {
			t.Fatalf("unexpected field for %s", id)
		}
	}
}

func isolatedMaintenance(t *testing.T) string {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	dir, err := datadir.ConfigDir()
	if err != nil || filepath.Dir(dir) != root && filepath.Dir(dir) != os.Getenv("XDG_CONFIG_HOME") {
		t.Fatal("expected isolated preferences", dir, err)
	}
	state, err := datadir.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Select(datadir.Shared); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAgentMaintenanceConnectionChanges(t *testing.T) {
	root := isolatedMaintenance(t)
	for _, key := range []string{"DSH_HOME", "DS_BOT_HOME", "DS_BOT_SHELL_DATA"} {
		t.Setenv(key, filepath.Join(root, key))
	}
	t.Setenv("OMB_DATA_DIR", root)
	path := filepath.Join(root, "config.json")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		agent.Rescan()
	}
	t.Cleanup(agent.Rescan)
	const connected = `{"instances":{"magpie":{"driver":"claudeAgent"}}}`
	write(connected)
	a := AgentInfo{ID: "openmausbot", listID: "openmausbot", path: path, Connected: true}
	m := a.maintenance()
	settings, err := a.readAdvanced(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(*settings, func(row agentSetting) bool { return row.name == m.name })
	if i < 0 || (*settings)[i].write == nil {
		t.Fatal("missing OpenMausBot setting")
	}
	enable := (*settings)[i].write
	write("{}")
	if err := enable("true"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted disconnected client", err)
	}
	write(connected)
	if err := enable("true"); err != nil {
		t.Fatal(err)
	}
	write("{}")
	a.Connected = false
	off := m.setting(a)
	if off.write == nil || off.value != "true" {
		t.Fatal("permission cannot be revoked after disconnect")
	}
	if err := off.write("false"); err != nil {
		t.Fatal(err)
	}
	if current := m.setting(a); current.write != nil || current.value != "false" {
		t.Fatal("permission still enabled")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{}" {
		t.Fatal("edited client outside the gateway")
	}
}

func TestAgentMaintenanceConsent(t *testing.T) {
	isolatedMaintenance(t)
	widgets.LoadDesign()
	a := AgentInfo{ID: agent.ScienceID, Name: "Claude Science"}
	m := a.maintenance()
	if off := m.setting(a); off.write != nil || !strings.Contains(off.hint, "接入网关") {
		t.Fatal("can enable before connecting")
	}
	a.Connected = true
	row := m.setting(a)
	if row.value != "false" || row.write == nil {
		t.Fatal("keeper must default off")
	}
	// Keep the consent flow real, substituting only the final client operation.
	var saved string
	row.write = func(v string) error { saved = v; return nil }
	host := new(agentPageHost)
	d := Manager{Host: host, Runtime: &core.Runtime{}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Background(widgets.Paper).Padding(16).Children(func() {
			d.agentSetting(c, a, row)
			widgets.Rule(c)
			d.agentSetting(c, a, agentSetting{name: "请求脱敏", value: "false", options: agentOnOff, write: func(string) error { return nil }})
		})
	}, 330, 210)
	saveRoutePreview(t, "agent-maintenance", tt)
	if err := tt.Click("开关 " + m.name); err != nil || host.sheet == nil || saved != "" {
		t.Fatal("started without consent", err)
	}
	sheet := host.sheet
	body := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Background(widgets.Paper).Padding(16).Children(func() {
			widgets.Label(c, sheet.Title, 16, widgets.Ink).FontWeight(600).MarginBottom(10)
			sheet.Body(c)
		})
	}, 360, 320)
	saveRoutePreview(t, "agent-maintenance-confirm", body)
	text := strings.Join(body.Texts(), " ")
	for _, want := range []string{"WSL", "自动重启", "空闲", "替换", "当前数据目录"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	if _, err := sheet.Apply(t.Context()); err != nil || saved != "true" {
		t.Fatal("confirmation did not enable", err)
	}
	host.sheet = nil
	row.value = "true"
	tt.Frame()
	if err := tt.Click(m.name); err != nil || host.sheet != nil || saved != "false" {
		t.Fatal("disable must not require consent", err)
	}
}
