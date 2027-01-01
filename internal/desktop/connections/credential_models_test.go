package connections

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func credentialModelsFixture(t *testing.T) (*provider.Provider, keyTarget, detectAgents, *string) {
	t.Helper()
	read := modelFixture(t, "http://127.0.0.1:1", []string{"active", "long", "fast"}, nil)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	p := savedProviderOptions(t, read().ID)
	p.Keys = []provider.KeyAccount{{Key: "synthetic-second-4321"}, {Key: "synthetic-off-5678", Off: true}}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	p = savedProviderOptions(t, p.ID)
	target := fixtureKeyTarget(p, 1)
	value := "magpie/" + p.ID + "/active"
	detect := func() ([]*agent.Agent, error) {
		return []*agent.Agent{{ID: "codex", Name: "Codex", Fields: []agent.Field{{Key: "model", Get: func() string { return value }}}}}, nil
	}
	return p, target, detect, &value
}

func openCredentialModels(t *testing.T, target keyTarget, extra bool, detect detectAgents) (*core.Sheet, *ui.Tester) {
	t.Helper()
	name := "账号 02"
	if target.account == nil {
		name = target.keyName()
	}
	s, err := credentialModelSheet(t.Context(), target, name, extra, detect)
	if err != nil {
		t.Fatal(err)
	}
	tt := trafficTester(s, 312)
	text := strings.Join(tt.Texts(), " ")
	for _, secret := range []string{"@test.invalid", "synthetic-second-", "private-password", "parent-password"} {
		if strings.Contains(text, secret) {
			t.Fatal("credential editor exposed sensitive value")
		}
	}
	return s, tt
}

func TestCredentialModelsScope(t *testing.T) {
	p, target, detect, _ := credentialModelsFixture(t)
	s, tt := openCredentialModels(t, target, false, detect)
	checkFormDirty(t, s, false)
	applyModelSheet(t, s)
	if savedProviderOptions(t, p.ID).AccountModelsAll[target.ref] {
		t.Fatal("unchanged automatic key silently switched to manual")
	}
	editorClick(t, tt, "使用范围 自选模型")
	if s.Problem() == "" {
		t.Fatal("empty custom list enabled save")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("long")
	tt.Frame()
	editorClick(t, tt, "全选结果")
	editorClick(t, tt, "清除范围搜索")
	if s.Problem() != "" {
		t.Fatal(s.Problem())
	}
	applyModelSheet(t, s)
	q := savedProviderOptions(t, p.ID)
	if !slices.Equal(q.AccountModels[target.ref], []string{"long"}) || !q.AccountServes(target.ref, "long") || q.AccountServes(target.ref, "fast") || !q.AccountServes(provider.KeyID(q.Key), "fast") {
		t.Fatal("scope applied to wrong key")
	}
	for _, id := range []string{"active", "long", "fast"} {
		if !slices.Contains(q.AccountModelsSeen[target.ref], id) {
			t.Fatal("search discarded offered IDs")
		}
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale scope saved")
	}
	if err := provider.SetAccountModels(p.ID, target.ref, []string{"offline", "long"}); err != nil {
		t.Fatal(err)
	}
	s, tt = openCredentialModels(t, target, false, detect)
	editorClick(t, tt, "切换范围 fast")
	applyModelSheet(t, s)
	if !slices.Equal(savedProviderOptions(t, p.ID).AccountModels[target.ref], []string{"offline", "long", "fast"}) {
		t.Fatal("offline model or saved order lost")
	}
	s, tt = openCredentialModels(t, target, false, detect)
	editorClick(t, tt, "使用范围 全部模型")
	applyModelSheet(t, s)
	q = savedProviderOptions(t, p.ID)
	if !q.AccountModelsAll[target.ref] || len(q.AccountModels[target.ref]) != 0 || len(q.AccountModelsSeen[target.ref]) != 0 {
		t.Fatal("manual all-models reset failed")
	}
}

func TestCredentialModelsProtection(t *testing.T) {
	p, target, detect, value := credentialModelsFixture(t)
	if err := provider.SetAgentAccount(p.ID, "codex", target.ref); err != nil {
		t.Fatal(err)
	}
	s, tt := openCredentialModels(t, target, false, detect)
	editorClick(t, tt, "使用范围 自选模型")
	if !tt.HasText("在用 · Codex") {
		t.Fatal("assigned agent did not protect active model")
	}
	editorClick(t, tt, "全选结果")
	editorClick(t, tt, "取消选中")
	if s.Problem() != "" {
		t.Fatal("bulk change removed protected pick", s.Problem())
	}
	*value = "magpie/" + p.ID + "/long"
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("changed in-use model not detected")
	}
	*value = "magpie/" + p.ID + "/active"
	applyModelSheet(t, s)
	if got := savedProviderOptions(t, p.ID).AccountModels[target.ref]; !slices.Equal(got, []string{"active"}) {
		t.Fatal("assigned model not preserved")
	}
	if err := provider.SetAccountModels(p.ID, target.ref, nil); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentAccount(p.ID, "codex", ""); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountModels(p.ID, provider.KeyID(p.Key), []string{"long"}); err != nil {
		t.Fatal(err)
	}
	s, tt = openCredentialModels(t, target, false, detect)
	editorClick(t, tt, "使用范围 自选模型")
	if !tt.HasText("在用 · Codex") || !strings.Contains(strings.Join(tt.Texts(), " "), "fast没有其它") || s.Problem() == "" {
		t.Fatal("last enabled key not protected or impact not acknowledged")
	}
	editorClick(t, tt, "确认范围变更")
	if s.Problem() != "" {
		t.Fatal(s.Problem())
	}
	editorClick(t, tt, "切换范围 fast")
	editorClick(t, tt, "切换范围 fast")
	if s.Problem() == "" {
		t.Fatal("acknowledgement survived changed picks")
	}
}

func TestCredentialModelsKnown(t *testing.T) {
	p, target, detect, _ := credentialModelsFixture(t)
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{
		{ID: "active", Keys: []string{provider.KeyID(p.Key)}}, {ID: "fast", Keys: []string{target.ref}}, {ID: "long", Keys: []string{provider.KeyID(p.Key)}},
		{ID: "gpt-image-1", Draws: true, OutputModalities: []string{"image"}, Keys: []string{provider.KeyID(p.Key)}},
		{ID: "sora-2", Films: true, OutputModalities: []string{"video"}, Keys: []string{provider.KeyID(p.Key)}},
	}); err != nil {
		t.Fatal(err)
	}
	s, tt := openCredentialModels(t, target, false, detect)
	editorClick(t, tt, "使用范围 自选模型")
	editorClick(t, tt, "选中可用")
	applyModelSheet(t, s)
	q := savedProviderOptions(t, p.ID)
	if !slices.Equal(q.AccountModels[target.ref], []string{"fast"}) {
		t.Fatalf("wrong detected picks %v", q.AccountModels[target.ref])
	}
	for _, id := range []string{"gpt-image-1", "sora-2"} {
		if !slices.Contains(q.AccountModelsSeen[target.ref], id) {
			t.Fatalf("media not in picker: %s in %v", id, q.AccountModelsSeen[target.ref])
		}
	}
}

func TestCredentialModelsChangedDuringDetection(t *testing.T) {
	p, target, detect, _ := credentialModelsFixture(t)
	calls := 0
	s, tt := openCredentialModels(t, target, false, func() ([]*agent.Agent, error) {
		calls++
		if calls == 2 {
			if err := provider.SetAccountModels(p.ID, target.ref, []string{"fast"}); err != nil {
				t.Fatal(err)
			}
		}
		return detect()
	})
	editorClick(t, tt, "使用范围 自选模型")
	editorClick(t, tt, "切换范围 long")
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("edit made during agent scan was overwritten", err)
	}
	if !slices.Equal(savedProviderOptions(t, p.ID).AccountModels[target.ref], []string{"fast"}) {
		t.Fatal("latest picks were lost")
	}
}

func TestCredentialModelsExtra(t *testing.T) {
	p, target, detect, value := credentialModelsFixture(t)
	if err := provider.SetAccountModels(p.ID, target.ref, []string{"long"}); err != nil {
		t.Fatal(err)
	}
	s, tt := openCredentialModels(t, target, true, detect)
	editorClick(t, tt, "添加额外模型")
	tt.Type("vendor/custom，extra-one,extra-one")
	tt.Frame()
	checkFormDirty(t, s, true)
	applyModelSheet(t, s)
	q := savedProviderOptions(t, p.ID)
	if !slices.Equal(q.AccountAdded[target.ref], []string{"vendor/custom", "extra-one"}) || !q.AccountServes(target.ref, "vendor/custom") || q.AccountServes(provider.KeyID(p.Key), "vendor/custom") || q.AccountServes(target.ref, "fast") {
		t.Fatal("extra must bypass this key's list without broadening another key")
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale add accepted")
	}
	*value = p.ID + "/vendor/custom"
	s, tt = openCredentialModels(t, target, true, detect)
	if !tt.HasText("在用 · Codex") {
		t.Fatal("in-use addition not protected")
	}
	editorClick(t, tt, "移除额外模型 extra-one")
	editorClick(t, tt, "添加额外模型")
	tt.Type("extra-one")
	tt.Frame()
	if s.Problem() == "" {
		t.Fatal("conflicting removal and addition accepted")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	editorClick(t, tt, "恢复额外模型 extra-one")
	checkFormDirty(t, s, false)
	editorClick(t, tt, "移除额外模型 extra-one")
	applyModelSheet(t, s)
	if got := savedProviderOptions(t, p.ID).AccountAdded[target.ref]; !slices.Equal(got, []string{"vendor/custom"}) {
		t.Fatal("removed wrong addition")
	}
	*value = ""
	s, tt = openCredentialModels(t, target, true, detect)
	editorClick(t, tt, "移除额外模型 vendor/custom")
	applyModelSheet(t, s)
	if len(savedProviderOptions(t, p.ID).AccountAdded[target.ref]) != 0 {
		t.Fatal("could not clear additions")
	}
	s, tt = openCredentialModels(t, target, true, detect)
	editorClick(t, tt, "添加额外模型")
	tt.Type("*")
	tt.Frame()
	if _, err := s.Apply(t.Context()); err == nil || s.Problem() == "" {
		t.Fatal("wildcard accepted")
	}
}

func TestCredentialModelsSubscription(t *testing.T) {
	p, info := subscriptionSettingsFixture(t)
	if err := provider.SetModels(p.ID, []string{"synthetic-chat"}); err != nil {
		t.Fatal(err)
	}
	a := info.accounts[1]
	target := keyTarget{info: info, account: &a, ref: strings.ToLower(a.User)}
	detect := func() ([]*agent.Agent, error) { return nil, nil }
	s, tt := openCredentialModels(t, target, true, detect)
	editorClick(t, tt, "添加额外模型")
	tt.Type("private-model")
	tt.Frame()
	applyModelSheet(t, s)
	q := savedProviderOptions(t, p.ID)
	if !slices.Equal(q.AccountAdded[target.ref], []string{"private-model"}) || len(q.AccountAdded) != 1 {
		t.Fatal("subscription extra not scoped")
	}
	s, tt = openCredentialModels(t, target, false, detect)
	editorClick(t, tt, "使用范围 自选模型")
	editorClick(t, tt, "全选结果")
	if s.Problem() != "" {
		t.Fatal(s.Problem())
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Apply(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled edit saved")
	}
	applyModelSheet(t, s)
	q = savedProviderOptions(t, p.ID)
	if len(q.AccountModels[target.ref]) == 0 || len(q.AccountModels) != 1 || !q.AccountServes(target.ref, "private-model") {
		t.Fatal("subscription scope lost")
	}
}
