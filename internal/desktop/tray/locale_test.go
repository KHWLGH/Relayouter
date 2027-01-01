package tray

import (
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func TestTrayLocaleChange(t *testing.T) {
	t.Cleanup(func() { i18n.Set("zh") })
	models := []agent.Option{{Value: "sample", Label: "设置", Ref: "provider/sample"}, {Value: "other", Direct: "local"}}
	field := widgets.Item{ID: "model", Note: "sample"}
	catalog := &connections.AgentCatalog{Agents: map[string]connections.AgentInfo{
		"example": {Options: map[string][]agent.Option{"model": models}},
	}}
	var s Switcher
	s.Select("example", field.ID)
	i18n.Set("en")
	s.search = "게이트웨이"
	s.filterOptions(catalog, field, models)
	if len(s.visible) != 0 {
		t.Fatal("unexpected match before language change")
	}

	// The catalog pointer and search text stay unchanged during a language switch.
	i18n.Set("ko")
	s.filterOptions(catalog, field, models)
	if len(s.visible) != 1 || s.visible[0] != 0 || optionName(models[0], field.ID) != "设置" {
		t.Fatal("localized source search did not preserve the model label", s.visible)
	}
	if current(catalog.Agents["example"], field) != "设置" || models[0].Value != field.Note {
		t.Fatal("selection changed with language")
	}
}
