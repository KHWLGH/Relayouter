package connections

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentModelPopupRebind(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	host := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	f := widgets.Item{ID: "model", Name: "主模型", Note: "active"}
	load := func(ref string, fast bool) {
		opts := []agent.Option{{Value: "active"}, {Value: "other", Ref: ref, FastFor: "demo", Fast: fast}}
		a := AgentInfo{ID: "demo", Fields: []widgets.Item{f}, Options: map[string][]agent.Option{"model": opts}}
		d.Agents.Data = &AgentCatalog{Agents: map[string]AgentInfo{a.ID: a}}
	}
	load("cloud/model", false)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			a := d.Agents.Data.Agents["demo"]
			d.agentFieldControl(c, a, f, 380)
		})
	}, 380, 380)
	if err := tt.Click("主模型"); err != nil {
		t.Fatal(err)
	}
	tt.Type("other")
	tt.Frame()
	if !tt.HasText("开启快速 cloud/model") || tt.HasText("选择主模型 active") {
		t.Fatal("initial model search missing", tt.Texts())
	}
	d.Agents.Busy = true
	tt.Frame()
	d.Agents.Busy = false
	load("cloud/model", true)
	tt.Frame()
	if !tt.HasText("关闭加速 cloud/model") || tt.HasText("选择主模型 active") {
		t.Fatal("tier refresh dismissed the picker or lost the search", tt.Texts())
	}
	load("new/model", true)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if host.err != nil || !tt.HasText("关闭加速 new/model") {
		t.Fatal("Enter applied a different source after refresh", host.err, tt.Texts())
	}
}

func TestAgentChoicePreview(t *testing.T) {
	read := isolatedAgentCatalog(t)
	d := Manager{Runtime: &core.Runtime{}}
	base := read()
	d.Agents.Data = base
	history := filepath.Join(settings.Dir(), "relayouter-model-picker.json")
	const before = `{"favorites":{"saved/model":true},"recent":["original/model"]}`
	if err := os.WriteFile(history, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	checkFile := func(path, want string) {
		t.Helper()
		if b, err := os.ReadFile(path); err != nil || string(b) != want {
			t.Fatalf("unexpected change to %s: %q, %v", filepath.Base(path), b, err)
		}
	}
	a := base.Agents["codex"]
	field := a.Primary()
	const next = "localtest/demo"
	save := d.PrepareAgentChoice(a, field, next)
	d.Saving = true
	projected := d.DisplayAgents(base)
	if projected == base || projected.Agents["codex"].Primary().Note != next || base.Agents["codex"].Primary() != field {
		t.Fatal("pending model did not stay separate from the original catalog")
	}
	checkFile(history, before)
	checkFile(a.path, "model = \"initial\"\n")
	const external = "model = \"external\"\n"
	if err := os.WriteFile(a.path, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	if err := save(); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale model write was not rejected", err)
	}
	d.Saving, d.Agents.Busy = false, true
	if d.DisplayAgents(base) != base || d.agentPreview != nil {
		t.Fatal("failed choice persisted through refresh")
	}
	checkFile(a.path, external)
	checkFile(history, before)

	d.Agents.Data, d.Agents.Busy = read(), false
	a = d.Agents.Data.Agents["codex"]
	save = d.PrepareAgentChoice(a, a.Primary(), next)
	d.Saving = true
	if err := save(); err != nil {
		t.Fatal(err)
	}
	d.Saving, d.Agents.Busy = false, true
	if d.DisplayAgents(d.Agents.Data).Agents["codex"].Primary().Note != next {
		t.Fatal("saved preview disappeared before the refreshed model arrived")
	}
	refreshed := read()
	if d.DisplayAgents(refreshed) != refreshed || d.agentPreview != nil || refreshed.Agents["codex"].Primary().Note != next {
		t.Fatal("new catalog did not replace the pending model")
	}
	if b, err := os.ReadFile(history); err != nil || !strings.Contains(string(b), `"saved/model":true`) || !strings.Contains(string(b), `"recent":["localtest/demo","original/model"]`) {
		t.Fatal("successful change did not preserve favorites and recents", string(b), err)
	}
}
