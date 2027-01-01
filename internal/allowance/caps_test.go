package allowance

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestCapAccountIdentity(t *testing.T) {
	refs := []provider.AccountRef{{ID: "first", User: "a@example.invalid"}, {ID: "second", User: "b@example.invalid"}}
	q := provider.SubscriptionQuota{Provider: "codex", User: "B@example.invalid"}
	if got, ok := capTarget(q, refs); !ok || got.ID != "second" || got.Ref != refs[1].User {
		t.Fatal("login not matched by its canonical identity")
	}
	q.User = ""
	if _, ok := capTarget(q, refs); ok {
		t.Fatal("anonymous card with multiple accounts was matched")
	}
	refs = []provider.AccountRef{{ID: "one", Key: true, User: "same"}, {ID: "two", Key: true, User: "same"}}
	q.User = "same"
	if _, ok := capTarget(q, refs); ok {
		t.Fatal("a key label is not an identity")
	}
	q.Key = "two"
	if got, ok := capTarget(q, refs); !ok || got.Ref != "two" || !got.Key {
		t.Fatal("key not matched by fingerprint")
	}
	q.From = "remote"
	if _, ok := capTarget(q, refs); ok {
		t.Fatal("remote card exposed a local setting")
	}
	q.From, q.GatewayKey = "", &provider.GatewayKeyLimit{}
	if _, ok := capTarget(q, refs); ok {
		t.Fatal("gateway key card exposed a provider setting")
	}
}

func TestCapAccountReplaced(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Key: "fixture-a"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	q := provider.SubscriptionQuota{Provider: "go"}
	target := capTargets([]provider.SubscriptionQuota{q}, provider.All())[CardID(q)]
	if _, ok := target.Current(q); !ok || target.Ref == p.Key || !target.Key {
		t.Fatal("anonymous single key was not identified by fingerprint")
	}
	p.Key = "fixture-b"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, ok := target.Current(q); ok {
		t.Fatal("a replaced key accepted settings for the previous key")
	}
}
