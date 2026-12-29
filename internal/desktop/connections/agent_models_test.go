package connections

import (
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentModelList(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sample",
		Models: []string{"first", "second", "locked"}, NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	visible := []string{"relay"}
	order := []string{"relay/second", "relay/first"}
	if _, err := provider.SetModelLists(map[string]provider.ModelList{
		"codex": {Visible: &visible, Hidden: []string{"relay/offline"}, Order: order},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentsOff([]string{"relay/locked"}, true); err != nil {
		t.Fatal(err)
	}
	read := func() *agentModelList {
		t.Helper()
		list, err := readAgentModels(t.Context(), "codex")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	save := func(l *agentModelList) {
		t.Helper()
		if _, err := l.save(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	list, stale := read(), read()
	if len(list.models) != 3 || list.models[0].ID != "relay/second" {
		t.Fatalf("lost model order: %v", list.models)
	}
	list.query = "FIRST"
	list.filter()
	list.selectMatching(false)
	save(list)
	off := provider.HiddenModels("codex")
	if len(off) != 2 || !off["relay/offline"] || !off["relay/first"] || provider.ModelOff("claude")("relay/first") {
		t.Fatalf("changed unrelated rows or dropped unavailable picks: %v", off)
	}
	if _, err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("an outdated model editor could revert newer picks", err)
	}
	list = read()
	list.only = true
	list.selectMatching(false)
	save(list)
	keep := provider.ModelListOf("codex")
	if !keep.Only || !slices.Equal(keep.Picked, []string{"relay/locked"}) || keep.Visible == nil ||
		!slices.Equal(*keep.Visible, visible) || !slices.Equal(keep.Order, order) {
		t.Fatalf("lost global exclusions, family filter or ordering: %+v", keep)
	}
	if len(provider.ShownFor("codex")) != 0 {
		t.Fatal("empty list restored all models")
	}
	if err := provider.SetAgentsOff([]string{"relay/locked"}, false); err != nil {
		t.Fatal(err)
	}
	p.Models = append(p.Models, "next")
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if got := provider.ShownFor("codex"); len(got) != 1 || got[0].ID != "relay/locked" {
		t.Fatal("fixed picks included a new model or lost a globally hidden pick")
	}
	list = read()
	list.selectMatching(true)
	save(list)
	list = read()
	list.only = false
	save(list)
	if got := provider.ModelListOf("codex"); got.Only || len(got.Hidden) != 0 || len(provider.ShownFor("codex")) != 4 {
		t.Fatal("could not restore automatic inclusion", got)
	}
}
