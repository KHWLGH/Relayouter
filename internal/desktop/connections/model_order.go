package connections

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// Keep the view order separate from ExposedOf, PicksOf and the saved list.
// Magpie uses the vendor's original order to cap the default selection.
func modelMakerRank(icon string) int {
	icon = strings.TrimSuffix(icon, "-color")
	switch icon {
	case "anthropic":
		icon = "claude"
	case "google":
		icon = "gemini"
	}
	order := []string{"claude", "openai", "gemini", "deepseek", "xai", "qwen", "kimi", "zhipu", "minimax", "mistral", "mimocode", "stepfun"}
	if i := slices.Index(order, icon); i >= 0 {
		return i
	}
	return len(order)
}

func modelNameOrder() func(string, string) int {
	// A collator has mutable scratch space. Use one per sort.
	return collate.New(language.Make(i18n.Lang()), collate.Numeric, collate.IgnoreCase).CompareString
}

func modelVersion(name, id string) catalog.Family {
	if name != "" && name != id {
		if f := catalog.FamilyOf(name); len(f.Version) != 0 {
			return f
		}
	}
	return catalog.FamilyOf(id)
}

func compareModelVersion(a, b catalog.Family) int {
	if n := slices.Compare(b.Version, a.Version); n != 0 {
		return n
	}
	if a.Preview != b.Preview {
		if a.Preview {
			return 1
		}
		return -1
	}
	if a.Snapshot == "" || b.Snapshot == "" {
		return strings.Compare(a.Snapshot, b.Snapshot)
	}
	return strings.Compare(b.Snapshot, a.Snapshot)
}
