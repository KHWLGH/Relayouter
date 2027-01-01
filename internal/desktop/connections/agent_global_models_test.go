package connections

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func globalAgentFixture(t *testing.T) (detectAgents, *string) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "synthetic-token",
		Models: []string{"active", "fast", "fast-2", "quiet"}, NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "routing", Members: []string{"relay/fast", "relay/fast-2"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetHiddenModels("codex", []string{"relay/fast"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentsOff([]string{"relay/quiet", "relay/offline"}, true); err != nil {
		t.Fatal(err)
	}
	model := "magpie/relay/active"
	detect := func() ([]*agent.Agent, error) {
		return []*agent.Agent{{ID: "codex", Name: "Codex", Fields: []agent.Field{
			{Key: "model", Get: func() string { return model }},
			{Key: "token", Get: func() string { return "sensitive-test-token" }},
		}}}, nil
	}
	return detect, &model
}

func TestGlobalAgentModelProtection(t *testing.T) {
	a := &agent.Agent{ID: "codex@wsl:Ubuntu", Name: "Codex"}
	for _, tt := range []struct {
		value, owner string
		locked       bool
	}{
		{"relay/vendor/gpt", "", true},
		{"provider/magpie/relay/vendor/gpt", "", true},
		{"vendor/gpt", "codex", true},
		{"vendor/gpt", "claude", false},
		{"vendor/gpt", "", false},
		{"unrelated-relay/vendor/gpt", "", false},
		{"relay/vendor/gpt-2", "", false},
		{"", "codex", false},
	} {
		m := globalAgentModel{Item: widgets.Item{ID: "relay/vendor/gpt"}}
		m.protect(a, map[string]string{"secondary": tt.value}, tt.owner, "vendor/gpt")
		if (m.usedBy != "") != tt.locked {
			t.Fatalf("value %q, owner %q, protected by %q", tt.value, tt.owner, m.usedBy)
		}
	}
}

func TestGlobalAgentModels(t *testing.T) {
	detect, _ := globalAgentFixture(t)
	open := func() (*globalAgentModels, *core.Sheet, *ui.Tester) {
		t.Helper()
		l, err := readGlobalAgentModels(t.Context(), detect)
		if err != nil {
			t.Fatal(err)
		}
		s := l.sheet(detect)
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { s.Body(c) })
		}, 312, 610)
		return l, s, tt
	}
	l, s, tt := open()
	if len(l.models) != 4 || l.hidden != 1 || s.Problem() == "" || !tt.HasText("在用 · Codex") || strings.Contains(strings.Join(tt.Texts(), " "), "sensitive-test-token") {
		t.Fatal("unexpected catalog, missing in-use label or leaked agent value")
	}
	for _, name := range []string{"全局操作 恢复显示", "清空", "搜索全局模型", "切换全局模型 relay/fast"} {
		bounds, ok := tt.Find(name)
		if !ok || bounds.X < 0 || bounds.X+bounds.W > 312 {
			t.Fatalf("%s outside narrow sheet: %v", name, bounds)
		}
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("codex")
	tt.Frame()
	if l.available != 0 || len(l.filtered) != 1 {
		t.Fatal("did not isolate protected model by agent name")
	}
	editorClick(t, tt, "清除全局模型搜索")
	editorClick(t, tt, "全选结果")
	if !maps.Equal(l.selected, map[string]bool{"relay/fast": true, "relay/fast-2": true}) {
		t.Fatal("bulk selection included group, globally hidden or in-use model")
	}
	checkFormDirty(t, s, true)
	editorClick(t, tt, "清空")
	checkFormDirty(t, s, false)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("fast")
	tt.Frame()
	if len(l.filtered) != 2 {
		t.Fatal("global search did not filter models")
	}
	editorClick(t, tt, "全选结果")
	editorClick(t, tt, "清除全局模型搜索")
	editorClick(t, tt, "切换全局模型 relay/fast-2")
	if s.Problem() != "" || s.Submit != "隐藏所选" || provider.AgentsOff()["relay/fast"] {
		t.Fatal("wrong submit state or saved before confirmation")
	}
	applyModelSheet(t, s)
	if !maps.Equal(provider.AgentsOff(), map[string]bool{"relay/fast": true, "relay/quiet": true, "relay/offline": true}) {
		t.Fatal("changed unrelated global hides")
	}
	for _, id := range []string{"codex", "claude"} {
		if !provider.ModelOff(id)("relay/fast") || provider.ModelOff(id)("relay/fast-2") {
			t.Fatal("global hide did not reach agent")
		}
	}
	if !slices.ContainsFunc(provider.Served(), func(e provider.Entry) bool { return e.ID == "relay/fast" }) ||
		!slices.ContainsFunc(provider.Served(), func(e provider.Entry) bool { return e.Group == "routing" }) {
		t.Fatal("global hide removed a served model or group")
	}
	l, s, tt = open()
	editorClick(t, tt, "全局操作 恢复显示")
	editorClick(t, tt, "切换全局模型 relay/fast")
	if !l.restore || s.Submit != "恢复所选" || s.Problem() != "" {
		t.Fatal("restore did not update sheet action")
	}
	applyModelSheet(t, s)
	if !provider.ModelOff("codex")("relay/fast") || provider.ModelOff("claude")("relay/fast") ||
		!provider.AgentsOff()["relay/offline"] || !provider.AgentsOff()["relay/quiet"] {
		t.Fatal("restoration dropped per-agent or offline choices")
	}
}

func TestGlobalAgentModelsRecheck(t *testing.T) {
	detect, value := globalAgentFixture(t)
	l, err := readGlobalAgentModels(t.Context(), detect)
	if err != nil {
		t.Fatal(err)
	}
	l.selected["relay/fast"] = true
	l.selected["relay/fast-2"] = true
	*value = "relay/fast"
	if _, err := l.save(t.Context(), detect); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale in-use selection accepted")
	}
	*value = "magpie/relay/active"
	if _, err := l.save(t.Context(), func() ([]*agent.Agent, error) { return nil, errors.New("unknown") }); err == nil {
		t.Fatal("unverified agents accepted")
	}
	l.selected["group/routing"] = true
	if _, err := l.save(t.Context(), detect); !errors.Is(err, core.ErrChanged) {
		t.Fatal("group accepted")
	}
	delete(l.selected, "group/routing")
	l.selected["relay/active"] = true
	if _, err := l.save(t.Context(), detect); !errors.Is(err, core.ErrChanged) {
		t.Fatal("model in use accepted")
	}
	delete(l.selected, "relay/active")
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.save(cancelled, detect); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled save accepted")
	}
	if provider.AgentsOff()["relay/fast"] || provider.AgentsOff()["relay/fast-2"] {
		t.Fatal("partial global update")
	}
	if err := provider.SetAgentsOff([]string{"relay/fast"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := l.save(t.Context(), detect); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale concurrent change accepted")
	}
}
