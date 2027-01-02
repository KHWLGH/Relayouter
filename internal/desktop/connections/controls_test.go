package connections

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentOrdering(t *testing.T) {
	testenv.IsolateMagpie(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.AgentOrder = []string{"remote", "codex", "cli"}
		s.AgentsHidden = []string{"codex", "other"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a := AgentInfo{ID: "codex", Hidden: true}
	if err := a.moveFirst(); err != nil {
		t.Fatal(err)
	}
	got := settings.Ref()
	if !slices.Equal(got.AgentOrder, []string{"codex", "remote", "cli"}) || !slices.Equal(got.AgentsHidden, []string{"other"}) {
		t.Fatal("moving an Agent lost other preferences", got.AgentOrder, got.AgentsHidden)
	}
	if err := a.moveFirst(); !errors.Is(err, core.ErrChanged) {
		t.Fatal("expected stale visibility guard", err)
	}
}

func TestProviderControls(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Gemini: "https://relay.test/v1beta", Key: "sample-first-1111", Models: []string{"one", "two"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.AddKey(p.ID, "Backup", "sample-second-2222", provider.Gemini); err != nil {
		t.Fatal(err)
	}
	load := func() ProviderInfo {
		t.Helper()
		v, err := provider.Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return ProviderInfo{ID: v.ID, Name: v.Shown(), Host: v.Host(), Keys: v.KeyList(), picks: v.Picks(), Mode: providerMode(v), patterns: v.Match}
	}
	info := load()
	if len(info.Keys) != 2 {
		t.Fatal("expected two keys")
	}
	if err := saveKeyDetails(info, info.Keys[0], "Primary", "0.5", "chat"); err != nil {
		t.Fatal(err)
	}
	if err := saveKeyDetails(info, info.Keys[1], "Standby", "2.7", "gemini"); err != nil {
		t.Fatal(err)
	}
	if err := saveKeyDetails(info, info.Keys[1], "Stale", "1", ""); !errors.Is(err, core.ErrChanged) {
		t.Fatal("concurrent edit was not rejected")
	}
	updated := load()
	one, two := updated.Keys[0], updated.Keys[1]
	if one.Name != "Primary" || one.Weight != .5 || two.Name != "Standby" || two.Weight != 2.7 || two.Protocol != provider.Gemini {
		t.Fatal("key protocol, name or fractional weight lost")
	}
	if err := provider.UseKey(info.ID, two.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := currentKey(info, two); !errors.Is(err, core.ErrChanged) {
		t.Fatal("did not detect a changed active key")
	}
	if err := provider.SetKeyOn(info.ID, one.ID, false); err != nil {
		t.Fatal(err)
	}
	updated = load()
	if !updated.Keys[0].Active || updated.Keys[0].ID != two.ID || updated.Keys[1].On {
		t.Fatal("switches did not persist")
	}
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	draft := newProviderModelDraft(cat.Sources[p.ID])
	draft.toggle([]string{"one"}, false)
	commitDraft(t, draft)
	updated = load()
	if len(updated.picks) != 1 || updated.picks[0] != "two" {
		t.Fatal("wrong model selection")
	}
	cat, err = ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	draft = newProviderModelDraft(cat.Sources[p.ID])
	draft.toggle([]string{"two"}, false)
	commitDraft(t, draft)
	if load().Mode != "none" {
		t.Fatal("empty selection must not expose all models")
	}
	if err := info.removeProvider(); !errors.Is(err, core.ErrChanged) {
		t.Fatal("deletion ignored a changed key list", err)
	}
	if err := load().removeProvider(); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Find(p.ID); err == nil {
		t.Fatal("deleted API provider is still available")
	}
}

func TestProviderPauses(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{
		ID: "studio", Name: "Studio", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true,
		Key: "first-1111", Keys: []provider.KeyAccount{{Key: "second-2222"}}, Models: []string{"sample"},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	load := func() ProviderInfo {
		t.Helper()
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		info := cat.Sources[p.ID]
		if len(info.Keys) != 2 {
			t.Fatal("missing key")
		}
		return info
	}
	initial := load()
	if err := initial.setKeyEnabled(initial.Keys[0], false, time.Hour); err != nil {
		t.Fatal(err)
	}
	paused := load()
	first, old := paused.Keys[0], paused.Keys[1]
	if first.ID != initial.Keys[1].ID || !first.Active || !first.On || old.On || old.OffUntil == nil {
		t.Fatal("pausing the primary did not promote the standby")
	}
	if paused.canPauseKey(first) || paused.setKeyEnabled(first, false, time.Hour) == nil {
		t.Fatal("cannot stop the only available key")
	}
	if err := paused.setKeyEnabled(old, false, 4*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := paused.setKeyEnabled(old, true, 0); !errors.Is(err, core.ErrChanged) {
		t.Fatal("an older switch canceled a newer key pause", err)
	}
	fresh := load()
	if err := fresh.setKeyEnabled(fresh.Keys[1], true, 0); err != nil {
		t.Fatal(err)
	}
	if err := fresh.setEnabled(false, time.Hour); err != nil {
		t.Fatal(err)
	}
	stopped := load()
	if !stopped.off || stopped.Ready || stopped.offUntil == nil || !stopped.Keys[1].On || stopped.Keys[1].OffUntil != nil {
		t.Fatal("provider and key pauses were not independent")
	}
	if err := stopped.setEnabled(false, 12*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := stopped.setEnabled(true, 0); !errors.Is(err, core.ErrChanged) {
		t.Fatal("an older switch canceled a newer provider pause", err)
	}
	if err := load().setEnabled(true, 0); err != nil {
		t.Fatal(err)
	}
	restored := load()
	if !restored.Ready || restored.offUntil != nil || restored.Keys[0].ID != first.ID || !restored.canPauseKey(first) {
		t.Fatal("early resume lost the preferred key or the provider deadline")
	}
}

func TestProviderStaleEndpointActions(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"demo"}, nil)
	info := read()
	live, err := provider.Find(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit := newProviderAccess(live, nil, false)
	edit.limited, edit.clients[0].allowed = true, true
	live.Chat += "/replaced"
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if _, err := readProviderKeys(info); !errors.Is(err, core.ErrChanged) {
		t.Errorf("old provider row still opens the new endpoint's permissions: %v", err)
	}
	if _, err := edit.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Errorf("old agent permissions applied to the new endpoint: %v", err)
	}
	if err := info.setEnabled(false, time.Hour); !errors.Is(err, core.ErrChanged) {
		t.Errorf("old switch paused the new endpoint: %v", err)
	}
	if current := read(); current.off || current.allowedAgents != 0 {
		t.Fatal("stale edits changed the live provider")
	}
}

func TestGatewayControls(t *testing.T) {
	testenv.IsolateMagpie(t)
	secret, err := access.Update("add-key", access.Change{Name: "Test workspace"})
	if err != nil {
		t.Fatal(err)
	}
	load := func() Caller {
		t.Helper()
		list, err := access.List()
		if err != nil || len(list) != 1 || list[0].Secret != "" {
			t.Fatal("expected one redacted key", err)
		}
		return Caller{Key: list[0]}
	}
	k := load()
	if _, err = k.update("off-key", access.Change{}); err != nil || !load().Off {
		t.Fatal("disable", err)
	}
	if _, err = k.update("rename-key", access.Change{Name: "Old view"}); !errors.Is(err, core.ErrChanged) {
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
	testenv.IsolateMagpie(t)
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
	options := agentChoices(a.Picks(a.Fields[0], a.Values()), nil)
	if options[0].Name == options[1].Name {
		t.Fatal("duplicate model labels")
	}
	state := AgentInfo{ID: a.ID, Connected: a.Wired()}
	field := widgets.Item{ID: "model", Note: "first"}
	if err := saveAgentChoice(a, state, field, "second"); err != nil || value != "second" || writes != 1 {
		t.Fatal("model selection did not write exactly once", err)
	}
	if err := saveAgentChoice(a, state, field, "first"); !errors.Is(err, core.ErrChanged) || writes != 1 {
		t.Fatal("stale model selection accepted")
	}
}

func TestAgentDefaults(t *testing.T) {
	testenv.IsolateMagpie(t)
	a := &agent.Agent{ID: "claude#work"}
	choices := []agent.Option{{Value: "relay/fast", Ref: "relay/fast"}}
	f := agent.Field{Key: "haiku", Options: func(map[string]string) []agent.Option { return choices }}
	picks := agentPicks(a, f, nil)
	if len(picks) != 2 || picks[0].Value != "" || picks[0].Label != "跟随主模型" || picks[1].Value != choices[0].Value {
		t.Fatal("missing tier reset or changed provider models")
	}
	f.Key = "model"
	if picks := agentPicks(a, f, nil); len(picks) != 1 || picks[0].Value == "" {
		t.Fatal("offered to clear the main model and disconnect the Agent")
	}
	a.ID, f.Key = "codex", "effort"
	choices = []agent.Option{{Takes: "medium"}, {Value: "high"}}
	if picks := agentPicks(a, f, nil); len(picks) != 2 || picks[0].Takes != "medium" {
		t.Fatal("duplicate or lost the catalog's own effort default")
	}
	a.ID, f.Key = "codex@wsl:Ubuntu", "subagent_model"
	choices = nil
	if picks := agentPicks(a, f, nil); len(picks) != 2 || picks[0].Value != "" || picks[1].Value != provider.CodexSubagentLead {
		t.Fatal("explicit subagent route cannot be reset with its provider offline")
	}
	a.ID = "plugin"
	if len(agentPicks(a, f, nil)) != 0 {
		t.Fatal("offered Codex-only values to a plugin")
	}
}

func TestGroupChanges(t *testing.T) {
	testenv.IsolateMagpie(t)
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
	if _, err := saveGroup(original, g, true); !errors.Is(err, core.ErrChanged) {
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
