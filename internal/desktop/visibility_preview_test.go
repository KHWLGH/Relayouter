package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Exercise real catalog lookups, with the same local sample providers as
// the rest of the guide. No accounts or profile files from the host.
func TestModelVisibilityPages(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	defer i18n.Set(i18n.Lang())
	i18n.Set("zh")
	widgets.LoadDesign()
	if err := os.WriteFile(filepath.Join(root, "config.toml"), []byte("model = \"openai/gpt-6.3-astra\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	d := fixture()
	for _, sample := range previewProviders {
		preset, err := provider.FromPreset(sample.id)
		if err != nil {
			t.Fatal(err)
		}
		p := provider.Provider{ID: sample.id, Name: preset.Name, Icon: preset.Icon, Key: "sample", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true, Contexts: map[string]int{}}
		for _, m := range sample.models {
			p.Models = append(p.Models, m.ID)
			p.Contexts[m.ID] = m.Context
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		for _, m := range sample.models {
			if err := provider.SetModelName(p.ID+"/"+m.ID, m.Name); err != nil {
				t.Fatal(err)
			}
		}
	}
	images := true
	for _, id := range []string{"openai/gpt-6.2-sol", "anthropic/claude-sonnet-5-6"} {
		if err := provider.SetModelEfforts(id, []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelImage(id, &images); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelOutput(id, 64000); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(d.Providers.Data.Groups["group-1"]); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentsOff([]string{"openai/gpt-6-luna"}, true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetHiddenModels("codex", []string{"openai/gpt-6.1-terra", "anthropic/claude-haiku-5-5"}); err != nil {
		t.Fatal(err)
	}
	catalog, err := connections.ReadAgents(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, ok := catalog.Agents["codex"]
	if !ok {
		t.Fatal("Codex not found in test profile")
	}
	a.Connected = true
	d.Agents.Data.Items[0].ID = a.ID
	d.Agents.Data.Agents[a.ID] = a
	d.Agents.Data.Quick[0] = a.ID
	d.OpenAgentModels(a.ID, "")
	tt := ui.NewTester(d.view, 1000, 804)
	if !tt.HasText("全局隐藏") || !tt.HasText("只显示我勾选的模型") {
		t.Fatal("agent model list was not loaded", tt.Texts())
	}
	saveUIPreview(t, tt, "agent-model-list")
	visibilitySizes(t, d, "agent-model-list", func() { d.OpenAgentModels(a.ID, "") })
	clickOn(t, tt, "全局隐藏")
	if d.Section != "Gateway" || d.Sub != "模型列表" || !tt.HasText("openai/gpt-6-luna") || tt.HasText("openai/gpt-6.1-terra") {
		t.Fatal("global hide did not link to the matching gateway row", tt.Texts())
	}
	clickOn(t, tt, "清除全局模型搜索")
	tt.SetSize(810, 658)
	tt.Move(0, 0)
	tt.Frame()
	if !tt.HasText("路由组") || !tt.HasText("Codex 在用") {
		t.Fatal("gateway model list was not loaded", tt.Texts())
	}
	saveUIPreview(t, tt, "gateway-models")
	visibilitySizes(t, d, "gateway-models", func() { d.OpenGatewayModels("") })
}

func visibilitySizes(t *testing.T, d *desktop, page string, open func()) {
	t.Helper()
	if os.Getenv("RELAYOUTER_PREVIEWS") == "" {
		return
	}
	open()
	saveUIPreview(t, ui.NewTester(d.view, 560, 420), page+"-small")
	open()
	saveUIPreview(t, ui.NewTester(d.view, 1440, 840), page+"-wide")
	defer i18n.Set(i18n.Lang())
	defer widgets.Theme(d.Night)
	defer func(night bool) { d.Night = night }(d.Night)
	d.Night = true
	widgets.Theme(true)
	i18n.Set("de")
	open()
	saveUIPreview(t, ui.NewTester(d.view, 660, 535), page+"-de-night")
}
