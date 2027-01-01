package connections

import (
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Both routing groups and per-model effort use Magpie's decision catalog.
// PickerDeciders includes previously selected models outside the current
// provider picks. Served includes chat models reserved for use in groups.
func classifierChoices(excludeGroupID string) []widgets.NamedValue {
	defer provider.Hold()()
	seen := map[string]bool{"": true}
	var out []widgets.NamedValue
	add := func(e provider.Entry, kind string) {
		ref := e.ID
		if e.Group != "" {
			if strings.EqualFold(e.Group, excludeGroupID) {
				return
			}
			ref = provider.GroupPrefix + e.Group
			kind = "路由组"
		}
		if seen[ref] {
			return
		}
		seen[ref] = true
		label := ref
		if e.Name != "" && e.Name != ref && e.Name != e.Model {
			label = e.Name + "（" + ref + "）"
		}
		if kind != "" {
			label = "[" + kind + "] " + label
		}
		out = append(out, widgets.NamedValue{Value: ref, Name: label})
	}
	for _, e := range provider.PickerDeciders() {
		add(e, "决策模型")
	}
	for _, e := range provider.Served() {
		add(e, "")
	}
	return out
}
