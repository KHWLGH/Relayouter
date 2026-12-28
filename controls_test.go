package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
)

// These tests exercise the same save calls as the native controls. Fail
// before the first write if Magpie resolved a portable or installed home.
func temporaryConfig(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	for _, variable := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(variable, root)
	}
	target := filepath.Join(root, "magpie")
	if appdir.Config() != target || appdir.Cache() != target || settings.Dir() != target || filepath.Dir(access.Path()) != target {
		t.Fatal("expected an isolated Magpie configuration")
	}
}

func TestProviderControls(t *testing.T) {
	temporaryConfig(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Gemini: "https://relay.test/v1beta", Key: "sample-first-1111", Models: []string{"one", "two"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.AddKey(p.ID, "Backup", "sample-second-2222", provider.Gemini); err != nil {
		t.Fatal(err)
	}
	load := func() providerInfo {
		t.Helper()
		v, err := provider.Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo{id: v.ID, host: v.Host(), keys: v.KeyList(), picks: v.Picks(), mode: providerMode(v), patterns: v.Match}
	}
	info := load()
	if len(info.keys) != 2 {
		t.Fatal("expected two keys")
	}
	if err := saveKeyDetails(info, info.keys[0], "Primary", "0.5", "chat"); err != nil {
		t.Fatal(err)
	}
	if err := saveKeyDetails(info, info.keys[1], "Standby", "2.7", "gemini"); err != nil {
		t.Fatal(err)
	}
	if err := saveKeyDetails(info, info.keys[1], "Stale", "1", ""); !errors.Is(err, errChanged) {
		t.Fatal("concurrent edit was not rejected")
	}
	updated := load()
	one, two := updated.keys[0], updated.keys[1]
	if one.Name != "Primary" || one.Weight != .5 || two.Name != "Standby" || two.Weight != 2.7 || two.Protocol != provider.Gemini {
		t.Fatal("key protocol, name or fractional weight lost")
	}
	if err := provider.UseKey(info.id, two.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := currentKey(info, two); !errors.Is(err, errChanged) {
		t.Fatal("did not detect a changed active key")
	}
	if err := provider.SetKeyOn(info.id, one.ID, false); err != nil {
		t.Fatal(err)
	}
	updated = load()
	if !updated.keys[0].Active || updated.keys[0].ID != two.ID || updated.keys[1].On {
		t.Fatal("switches did not persist")
	}
	if err := saveSelection(updated, "selected", []string{"two"}, nil); err != nil {
		t.Fatal(err)
	}
	updated = load()
	if len(updated.picks) != 1 || updated.picks[0] != "two" {
		t.Fatal("wrong model selection")
	}
	if err := saveSelection(updated, "selected", nil, nil); err != nil {
		t.Fatal(err)
	}
	if load().mode != "none" {
		t.Fatal("empty selection must not expose all models")
	}
}

func TestGatewayControls(t *testing.T) {
	temporaryConfig(t)
	secret, err := access.Update("add-key", access.Change{Name: "Test workspace"})
	if err != nil {
		t.Fatal(err)
	}
	load := func() caller {
		t.Helper()
		list, err := access.List()
		if err != nil || len(list) != 1 || list[0].Secret != "" {
			t.Fatal("expected one redacted key", err)
		}
		return caller{Key: list[0]}
	}
	k := load()
	if _, err = k.update("off-key", access.Change{}); err != nil || !load().Off {
		t.Fatal("disable", err)
	}
	if _, err = k.update("rename-key", access.Change{Name: "Old view"}); !errors.Is(err, errChanged) {
		t.Fatal("stale key update accepted")
	}
	if _, err = load().update("on-key", access.Change{}); err != nil || load().Off {
		t.Fatal("enable", err)
	}
	if got, err := load().update("copy-key", access.Change{}); err != nil || got != secret {
		t.Fatal("copy did not return the selected key")
	}
}

func TestAgentChoice(t *testing.T) {
	temporaryConfig(t)
	value := "first"
	writes := 0
	a := &agent.Agent{ID: "test", Fields: []agent.Field{{
		Key: "model",
		Get: func() string { return value },
		Options: func(map[string]string) []agent.Option {
			return []agent.Option{{Value: "first", Label: "Model"}, {Value: "second", Label: "Model"}}
		},
		Rewire: func(v string) error { writes++; value = v; return nil },
	}}}
	options := agentChoices(a.Picks(a.Fields[0], a.Values()))
	if options[0].name == options[1].name {
		t.Fatal("duplicate model labels")
	}
	state := agentInfo{id: a.ID, connected: a.Wired()}
	field := item{id: "model", note: "first"}
	if err := saveAgentChoice(a, state, field, "second"); err != nil || value != "second" || writes != 1 {
		t.Fatal("model selection did not write exactly once", err)
	}
	if err := saveAgentChoice(a, state, field, "first"); !errors.Is(err, errChanged) || writes != 1 {
		t.Fatal("stale model selection accepted")
	}
}

func TestInlineSetting(t *testing.T) {
	temporaryConfig(t)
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
	if err := saveSetting("noBird", old, raw); !errors.Is(err, errChanged) {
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

func TestGroupChanges(t *testing.T) {
	temporaryConfig(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sample-key", Models: []string{"one", "two"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	g := provider.Group{ID: "example", Name: "Example", Members: []string{"relay/one", "relay/two"}}
	if _, err := saveGroup(provider.Group{}, g, false); err != nil {
		t.Fatal(err)
	}
	load := func() provider.Group {
		t.Helper()
		list, err := provider.StoredGroups()
		if err != nil || len(list) != 1 {
			t.Fatal("missing group", err)
		}
		return list[0]
	}
	original := load()
	next := original
	next.Routing = provider.Ordered
	next.Off = []string{"relay/one"}
	next.Members = []string{"relay/two", "relay/one"}
	if _, err := saveGroup(original, next, true); err != nil {
		t.Fatal(err)
	}
	if _, err := saveGroup(original, g, true); !errors.Is(err, errChanged) {
		t.Fatal("concurrent route edit was overwritten", err)
	}
	live := load()
	if live.Routing != provider.Ordered || !live.IsOff("relay/one") || live.Members[0] != "relay/two" {
		t.Fatal("route edit failed")
	}
	next = live
	next.Routing = provider.Manual
	next.Off = nil
	if _, err := saveGroup(live, next, true); err != nil {
		t.Fatal(err)
	}
	if err := provider.PickGroup(live.ID, "relay/one"); err != nil || load().Pick != "relay/one" {
		t.Fatal("manual pick", err)
	}
}
