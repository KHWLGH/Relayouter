package preferences

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestInlineSetting(t *testing.T) {
	testenv.IsolateMagpie(t)
	initial, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	old, ok := settingsapi.Value(initial, "noBird")
	if !ok {
		t.Fatal("missing boolean setting")
	}
	raw, _ := json.Marshal(!old.(bool))
	if err := saveSetting("noBird", old, raw); err != nil {
		t.Fatal(err)
	}
	if err := saveSetting("noBird", old, raw); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale setting update accepted", err)
	}
	current, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	theme, _ := settingsapi.Value(current, "theme")
	if err := saveSetting("theme", theme, json.RawMessage(`"dark"`)); err != nil {
		t.Fatal(err)
	}
	current, err = settings.LoadChecked()
	if err != nil || current.Theme != "dark" {
		t.Fatal("picker value not saved", err)
	}
}
