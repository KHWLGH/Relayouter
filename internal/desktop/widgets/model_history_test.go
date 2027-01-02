package widgets

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestFavoriteIntentAcrossWindows(t *testing.T) {
	testenv.IsolateAccounts(t)
	path := ModelPreferencesPath()
	if err := SetAgentModelGrouping("maker"); err != nil {
		t.Fatal(err)
	}
	before := pickerPreferences(path)
	if err := os.WriteFile(path, []byte(`{"groupBy":"maker","favorites":{"demo/a":true},"future":{"starred":[]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := setModelFavorite(path, "demo/a", !before.Favorites["demo/a"]); err != nil {
		t.Fatal(err)
	}
	RememberModel("demo/b")
	InvalidateModelPreferences()
	got := pickerPreferences(path)
	if AgentModelGrouping() != "maker" || !got.Favorites["demo/a"] || len(got.Recent) != 1 {
		t.Fatal("stale click inverted a newer action", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "starred") {
		t.Fatal("lost unknown data")
	}
}
