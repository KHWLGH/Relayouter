package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderAgentAccess(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{
		ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true,
		Models: []string{"demo"}, Key: "first", Keys: []provider.KeyAccount{{Key: "second", Name: "Work"}},
		OnlyAgents:    []string{"Old-Plugin", "codex#work", "codex@wsl:ubuntu"},
		AgentAccounts: map[string]string{"old-plugin": "retired", "claude": provider.KeyID("first")},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	read := func() *provider.Provider {
		t.Helper()
		live, err := provider.Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return live
	}
	row := func(e *providerAccess, id string) *accessAgent {
		t.Helper()
		e.query = id
		e.filter()
		var result *accessAgent
		for _, i := range e.filtered {
			if e.clients[i].id == id {
				if result != nil {
					t.Fatalf("duplicate Agent %s", id)
				}
				result = &e.clients[i]
			}
		}
		if result == nil {
			t.Fatalf("missing Agent %s", id)
		}
		return result
	}
	edit := newProviderAccess(read(), nil, false)
	if !edit.limited || !row(edit, "codex").allowed || !row(edit, "old-plugin").allowed || row(edit, "claude").allowed {
		t.Fatal("profile or retired plugin selection lost")
	}
	row(edit, "codex").allowed = false
	row(edit, "old-plugin").allowed = false
	row(edit, "codex").account = provider.KeyID("second")
	if _, err := edit.save(t.Context()); err == nil || !read().KeptToSome() || read().AgentAccounts["codex"] != "" {
		t.Fatal("empty selection lifted the restriction or partially saved an assignment", err)
	}
	row(edit, "old-plugin").allowed = true
	row(edit, "codex").allowed = true
	if err := provider.SetRouting(p.ID, provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if _, err := edit.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved := read()
	if saved.Routing != provider.Ordered || !slices.Equal(saved.OnlyAgents, []string{"codex", "old-plugin"}) ||
		saved.AgentAccounts["old-plugin"] != "retired" || saved.AgentAccounts["claude"] != provider.KeyID("first") ||
		!slices.Equal(provider.AgentAccounts("codex"), []string{"relay/" + provider.KeyID("second")}) {
		t.Fatal("saved credentials, offline settings or unrelated routing changed")
	}
	edit.limited = false
	if _, err := edit.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("outdated editor could overwrite newer assignments", err)
	}
	edit = newProviderAccess(saved, nil, false)
	edit.limited = false
	row(edit, "codex").account = ""
	if _, err := edit.save(t.Context()); err != nil || read().KeptToSome() || len(provider.AgentAccounts("codex")) != 0 {
		t.Fatal("failed to restore the default scope and routing", err)
	}
	edit = newProviderAccess(read(), nil, false)
	row(edit, "claude").account = "missing-key"
	if _, err := edit.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a missing key", err)
	}
	row(edit, "claude").account = provider.KeyID("second")
	if err := provider.UseKey(p.ID, provider.KeyID("second")); err != nil {
		t.Fatal(err)
	}
	if _, err := edit.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("did not notice a changed key list", err)
	}
}

func TestAgentAccessAccountPrivacy(t *testing.T) {
	testenv.IsolateAccounts(t)
	const email = "private@example.test"
	p := provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: email},
		AgentAccounts: map[string]string{"claude": email, "other": "old@example.test"}}
	e := newProviderAccess(&p, nil, false)
	if len(e.choices) != 2 || e.choices[1].Value == email || e.labels[email] != e.choices[1].Name {
		t.Fatal("expected stable ID and masked legacy assignment")
	}
	for _, name := range e.labels {
		if name == "" || strings.Contains(name, "@") {
			t.Fatal("private account appeared on a picker")
		}
	}
	e.query = email
	e.filter()
	if len(e.filtered) != 0 {
		t.Fatal("hidden login matched search")
	}
	if _, labels := accessChoices(&p, true); labels[email] != email {
		t.Fatal("account visibility preference was ignored")
	}
	p.AccountNames = map[string]string{email: "Work"}
	if _, labels := accessChoices(&p, false); labels[email] != "Work" {
		t.Fatal("account alias not used")
	}
	keys := provider.Provider{Key: "first-key", KeyName: "Office", Keys: []provider.KeyAccount{{Key: "second-key", Name: "Office", Off: true}}}
	options, _ := accessChoices(&keys, false)
	if len(options) != 3 || options[1].Name == strings.TrimSuffix(options[2].Name, "（已停用）") || !strings.HasSuffix(options[2].Name, "（已停用）") {
		t.Fatal("identically named or paused keys cannot be distinguished")
	}
}
