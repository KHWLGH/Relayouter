package connections

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func keySettingsFixture(t *testing.T) func() *provider.Provider {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	preset := provider.Preset("volcengine")
	const primary, second, off = "synthetic-first-0000", "synthetic-second-0000", "synthetic-paused-0000"
	p := provider.Provider{
		ID: "key-settings", Name: "测试供应商", Preset: preset.ID, NoBalanceProbe: true,
		Chat: preset.Chat, Responses: preset.Responses, Anthropic: preset.Anthropic,
		Key: primary, KeyName: "首选密钥", Keys: []provider.KeyAccount{
			{Key: second, Name: "备用密钥", Plan: "agent"},
			{Key: off, Name: "已停用", Off: true, Plan: "retired"},
		},
		Proxy: "http://user:parent-password@proxy.invalid:8190",
		AccountProxies: map[string]string{
			provider.KeyID(primary): "direct",
			provider.KeyID(second):  "socks5://user:private-password@proxy.invalid:8191",
		},
		AccessKeyID: "parent-id", SecretAccessKey: "parent-secret",
		KeyAccessKeys: map[string]provider.KeyAccessKey{
			provider.KeyID(second): {ID: "private-id", Secret: "private-secret"},
		},
	}
	if provider.Save(p) != nil {
		t.Fatal("could not create synthetic provider")
	}
	return func() *provider.Provider {
		t.Helper()
		v, err := provider.Find(p.ID)
		if err != nil || v.ID != p.ID {
			t.Fatal("could not read synthetic provider")
		}
		return v
	}
}

func fixtureKeyTarget(p *provider.Provider, i int) keyTarget {
	info := ProviderInfo{ID: p.ID, Name: p.Shown(), Host: p.Host(), off: p.Off, Keys: p.KeyList()}
	k := info.Keys[i]
	target := keyTarget{info: info, key: k, ref: k.ID}
	target.snapshot(p)
	return target
}

// Execute Magpie's real setters in the isolated profile, without the
// handler's follow-up model fetch or discovery of installed agents.
func keySettingsClient(t *testing.T, target keyTarget) magpieapi.Client {
	t.Helper()
	return magpieapi.Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID, Ref, Plan, AccessKeyID, Secret string
			Clear                              bool
		}
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.ID != target.info.ID || in.Ref != target.ref {
			t.Fatal("wrong credential target or request")
		}
		var err error
		switch r.URL.Path {
		case "/api/keys/plan":
			if in.AccessKeyID != "" || in.Secret != "" || in.Clear {
				t.Fatal("plan change sent access credentials")
			}
			err = provider.SetKeyPlan(in.ID, in.Ref, in.Plan)
		case "/api/keys/accesskey":
			if in.Clear && (in.AccessKeyID != "" || in.Secret != "") || in.Secret == "private-secret" {
				t.Fatal("copied a stored secret into the management action")
			}
			err = provider.SetKeyAccessKey(in.ID, in.Ref, in.AccessKeyID, in.Secret, in.Clear)
		default:
			t.Fatal("unexpected management action")
		}
		if err != nil {
			t.Fatal("isolated setter rejected a valid edit")
		}
	})}
}

func TestKeySettingsPlans(t *testing.T) {
	read := keySettingsFixture(t)
	p := read()
	first, second, off := fixtureKeyTarget(p, 0), fixtureKeyTarget(p, 1), fixtureKeyTarget(p, 2)
	if first.key.Masked != second.key.Masked || !p.PlansMixed() {
		t.Fatal("expected two equally masked keys on different plans")
	}
	if _, err := first.savePlan(t.Context(), keySettingsClient(t, first), "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := second.savePlan(t.Context(), keySettingsClient(t, second), ""); err != nil {
		t.Fatal(err)
	}
	got := read()
	on := got.KeysOn()
	if got.KeyPlan != "api" || got.Keys[0].Plan != "" || got.Keys[1].Plan != "retired" || !got.Keys[1].Off ||
		!strings.HasSuffix(got.WithKey(on[0]).Chat, "/api/v3") || got.WithKey(on[1]).Chat != got.Chat ||
		!maps.Equal(got.AccountProxies, p.AccountProxies) || !maps.Equal(got.KeyAccessKeys, p.KeyAccessKeys) {
		t.Fatal("plan change lost a sibling, changed unrelated settings or routed to the wrong endpoints")
	}
	if _, err := first.savePlan(t.Context(), keySettingsClient(t, first), "agent"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale plan update was accepted")
	}
	if _, err := off.savePlan(t.Context(), keySettingsClient(t, off), "unknown"); err == nil {
		t.Fatal("accepted an unknown new plan")
	}
	if _, err := off.savePlan(t.Context(), keySettingsClient(t, off), "retired"); err != nil || read().Keys[1].Plan != "retired" {
		t.Fatal("an unknown saved plan was silently normalized")
	}
	if _, err := off.savePlan(t.Context(), keySettingsClient(t, off), ""); err != nil || read().Keys[1].Plan != "" || !read().Keys[1].Off {
		t.Fatal("could not explicitly restore inheritance on a disabled key")
	}
	p.Chat, p.Responses, p.Anthropic = "https://mirror.invalid/api/plan/v3", "https://mirror.invalid/api/plan/v3", "https://mirror.invalid/api/plan"
	choices := keyPlanChoices(p, "")
	if !strings.Contains(choices[0].Name, "Agent Plan") || widgets.NameOf(choices, "coding") != "Coding Plan" {
		t.Fatal("used the first preset region instead of the mirrored provider's plan")
	}
}

func TestKeySettingsSingleAndLegacy(t *testing.T) {
	read := keySettingsFixture(t)
	p := read()
	p.Keys = nil
	p.KeyPlan = "retired"
	ref := provider.KeyID(p.Key)
	p.KeyAccessKeys[ref] = provider.KeyAccessKey{ID: "legacy-id", Secret: "legacy-secret"}
	if provider.Save(*p) != nil {
		t.Fatal("could not prepare single-key profile")
	}
	p = read()
	target := fixtureKeyTarget(p, 0)
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	if len(d.keySettings(target.info, target.key, p)) != 3 {
		t.Fatal("single remaining key lost access to its overrides")
	}
	if err := saveKeyDetails(target.info, target.key, "新名称", "2.4", "chat"); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.KeyPlan != p.KeyPlan || !maps.Equal(got.AccountProxies, p.AccountProxies) || !maps.Equal(got.KeyAccessKeys, p.KeyAccessKeys) {
		t.Fatal("basic edit rewrote legacy routing details")
	}
	got.KeyPlan, got.AccountProxies, got.KeyAccessKeys = "", nil, nil
	if provider.Save(*got) != nil {
		t.Fatal("could not prepare default single-key profile")
	}
	got = read()
	target = fixtureKeyTarget(got, 0)
	if len(d.keySettings(target.info, target.key, got)) != 0 {
		t.Fatal("plain single-key profile should use the provider defaults")
	}
	got.Preset, got.Chat, got.Responses, got.Anthropic = "", "https://relay.invalid/v1", "", ""
	got.Keys = []provider.KeyAccount{{Key: "another-key"}}
	got.KeyAccessKeys = p.KeyAccessKeys
	if provider.Save(*got) != nil {
		t.Fatal("could not prepare legacy credentials on a custom provider")
	}
	got = read()
	target = fixtureKeyTarget(got, 0)
	options := d.keySettings(target.info, target.key, got)
	if len(options) != 2 || options[1].summary != "已保留旧设置" || keyTakesAccess(got, "") {
		t.Fatal("legacy access pair should only be removable on a different vendor")
	}
	client := keySettingsClient(t, target)
	if _, err := target.saveAccess(t.Context(), client, keyAccessDraft{mode: "edit", secret: "other"}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("unsupported provider accepted a replacement")
	}
	if _, err := target.saveAccess(t.Context(), client, keyAccessDraft{mode: "clear"}); err != nil || len(read().KeyAccessKeys) != 0 {
		t.Fatal("could not remove a legacy access pair")
	}
}

func TestKeySettingsAccessKey(t *testing.T) {
	read := keySettingsFixture(t)
	p := read()
	first, second := fixtureKeyTarget(p, 0), fixtureKeyTarget(p, 1)
	if !keyTakesAccess(p, "") || !keyTakesAccess(p, "agent") || keyTakesAccess(p, "api") {
		t.Fatal("incorrect per-plan access key support")
	}
	for _, draft := range []keyAccessDraft{
		{mode: "edit", id: "new-id"}, {mode: "edit", secret: "bad secret"},
		{mode: "edit", id: "bad\nid", secret: "new-secret"},
	} {
		if _, err := second.saveAccess(t.Context(), keySettingsClient(t, second), draft); err == nil {
			t.Fatal("invalid replacement accepted")
		}
	}
	if _, err := second.saveAccess(t.Context(), keySettingsClient(t, second), keyAccessDraft{mode: "edit", id: "private-id"}); err != nil {
		t.Fatal("same ID with an empty secret should retain the original")
	}
	if read().KeyAccessKeys[second.ref] != p.KeyAccessKeys[second.ref] {
		t.Fatal("an incomplete pair changed the stored secret")
	}
	if _, err := second.saveAccess(t.Context(), keySettingsClient(t, second), keyAccessDraft{mode: "edit", secret: "rotated-secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.saveAccess(t.Context(), keySettingsClient(t, second), keyAccessDraft{mode: "clear"}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("overwrote a concurrent secret-only rotation")
	}
	pair := keyAccessDraft{mode: "edit", id: "new-id", secret: "new-secret"}
	if _, err := first.saveAccess(t.Context(), keySettingsClient(t, first), pair); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.KeyAccessKeys[first.ref].ID != pair.id || got.KeyAccessKeys[second.ref].ID != "private-id" ||
		got.KeyAccessKeys[second.ref].Secret != "rotated-secret" || got.AccessKeyID != p.AccessKeyID || got.SecretAccessKey != p.SecretAccessKey ||
		got.Key != p.Key || !slices.Equal(got.Keys, p.Keys) || !maps.Equal(got.AccountProxies, p.AccountProxies) {
		t.Fatal("access credential edits affected another key or its inference settings")
	}
	second = fixtureKeyTarget(got, 1)
	if _, err := second.saveAccess(t.Context(), keySettingsClient(t, second), keyAccessDraft{mode: "clear"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got.KeyAccessKeys) != 1 || got.KeyAccessKeys[first.ref].Secret != pair.secret || got.KeyList()[1].AccessKey != nil {
		t.Fatal("clearing one override did not restore the provider default")
	}
}

func TestKeySettingsFailureAndReadback(t *testing.T) {
	read := keySettingsFixture(t)
	target := fixtureKeyTarget(read(), 1)
	draft := keyAccessDraft{mode: "edit", id: "changed-id", secret: "changed-secret"}
	calls := 0
	client := magpieapi.Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			// Failure without a write.
		case 2:
			// A misleading success without a write.
			return
		case 3:
			keySettingsClient(t, target).Handler.ServeHTTP(w, r)
		default:
			t.Fatal("retried a committed edit")
		}
		http.Error(w, "Authorization: Bearer changed-secret private-id private-password", http.StatusInternalServerError)
	})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := target.saveAccess(ctx, client, draft); !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatal("canceled operation reached the handler")
	}
	for range 2 {
		message, err := target.saveAccess(t.Context(), client, draft)
		if err == nil || message != "" || strings.Contains(err.Error(), "Authorization") || strings.Contains(err.Error(), "changed-secret") ||
			strings.Contains(err.Error(), "private-") || read().KeyAccessKeys[target.ref].ID != "private-id" {
			t.Fatal("unconfirmed edit reported success, leaked a response or changed the profile")
		}
	}
	message, err := target.saveAccess(t.Context(), client, draft)
	if err != nil || !strings.Contains(message, "已保存") || !strings.Contains(message, "核对") || strings.Contains(message, "secret") {
		t.Fatal("failure after persistence did not report the verified change safely")
	}
	if _, err := target.saveAccess(t.Context(), client, draft); !errors.Is(err, core.ErrChanged) || calls != 3 {
		t.Fatal("replayed a prior partial success")
	}
}
