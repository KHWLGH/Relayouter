package connections

import (
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func TestAgentPluginOptionLanguage(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	opt := agentplug.SettingOption{Value: "inherited", Label: "Built-in", Labels: map[string]string{
		"zh": "内置", "zh-TW": "內建", "de": "Integriert", "ja": "内蔵",
	}}
	f := agent.Field{Setting: &agentplug.Setting{Type: "choice", Options: []agentplug.SettingOption{opt}}}
	for lang, want := range map[string]string{"zh": "内置", "en": "Built-in", "zh-TW": "內建", "de": "Integriert", "ja": "内蔵", "ko": "Built-in"} {
		i18n.Set(lang)
		choices := agentChoices([]agent.Option{{Value: opt.Value, Label: opt.Label}}, agentOptionNames("plugin", f))
		if len(choices) != 1 || choices[0].Name != want || choices[0].Value != opt.Value {
			t.Errorf("%s: label or stored value changed: %+v", lang, choices)
		}
	}
}
