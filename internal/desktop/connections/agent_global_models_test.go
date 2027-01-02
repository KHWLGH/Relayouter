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
		{"provider/magpie/relay/vendor/gpt[1m]", "", true},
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
	h := &agentPageHost{}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 312}, Host: h}
	open := func() (*globalAgentModels, *ui.Tester) {
		t.Helper()
		l, err := readGlobalAgentModels(t.Context(), detect)
		if err != nil {
			t.Fatal(err)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { gatewayModelView{l, d, detect, false}.view(c) })
		}, 312, 610)
		return l, tt
	}
	l, tt := open()
	if len(l.models) != 5 || l.hidden != 1 || !tt.HasText("Codex 在用") || strings.Contains(strings.Join(tt.Texts(), " "), "sensitive-test-token") {
		t.Fatal("unexpected catalog, missing in-use label or leaked agent value", tt.Texts())
	}
	for _, name := range []string{"查看路由组 group/routing", "模型批量操作", "搜索全局模型", "切换全局模型 relay/fast"} {
		bounds, ok := tt.Find(name)
		if !ok || bounds.X < 0 || bounds.X+bounds.W > 312 {
			t.Fatalf("%s outside narrow view: %v", name, bounds)
		}
	}
	if _, ok := tt.Find("切换全局模型 group/routing"); ok {
		t.Fatal("groups must not have a visibility switch")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("codex")
	tt.Frame()
	if len(l.filtered) != 1 || len(l.batch(l.filtered, false, false).selected) != 0 {
		t.Fatal("did not isolate protected model by agent name")
	}
	editorClick(t, tt, "清除全局模型搜索")
	if !maps.Equal(l.batch(l.filtered, false, false).selected, map[string]bool{"relay/fast": true, "relay/fast-2": true}) {
		t.Fatal("bulk selection included group, globally hidden or in-use model")
	}
	if !maps.Equal(l.batch(l.filtered, false, true).selected, map[string]bool{"relay/fast": true, "relay/fast-2": true}) {
		t.Fatal("routing members missing")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("fast")
	tt.Frame()
	if len(l.filtered) != 3 || !slices.ContainsFunc(l.filtered, func(i int) bool { return l.models[i].ID == "group/routing" }) {
		t.Fatal("global search must find both matching models and the group that routes to them")
	}
	editorClick(t, tt, "切换全局模型 relay/fast")
	if h.err != nil || !maps.Equal(provider.AgentsOff(), map[string]bool{"relay/fast": true, "relay/quiet": true, "relay/offline": true}) {
		t.Fatal("changed unrelated global hides", h.err, provider.AgentsOff())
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
	l, tt = open()
	l.mode = "hidden"
	l.filter()
	tt.Frame()
	if len(l.filtered) != 2 {
		t.Fatal("expected two hidden rows")
	}
	editorClick(t, tt, "切换全局模型 relay/fast")
	if h.err != nil || !provider.ModelOff("codex")("relay/fast") || provider.ModelOff("claude")("relay/fast") ||
		!provider.AgentsOff()["relay/offline"] || !provider.AgentsOff()["relay/quiet"] {
		t.Fatal("restoration dropped per-agent or offline choices", h.err)
	}
	_, tt = open()
	editorClick(t, tt, "模型批量操作")
	editorClick(t, tt, "隐藏匹配的路由组成员")
	if h.err != nil || !maps.Equal(provider.AgentsOff(), map[string]bool{"relay/fast": true, "relay/fast-2": true, "relay/quiet": true, "relay/offline": true}) {
		t.Fatal("group members not hidden in one batch", h.err, provider.AgentsOff())
	}
}

func TestGlobalAgentModelsRecheck(t *testing.T) {
	detect, value := globalAgentFixture(t)
	l, err := readGlobalAgentModels(t.Context(), detect)
	if err != nil {
		t.Fatal(err)
	}
	l.selected = map[string]bool{"relay/fast": true}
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

func TestGlobalAgentModelCapabilities(t *testing.T) {
	e := provider.Entry{Context: 120000, Output: 32000, Images: true, Efforts: []string{"low", "high"}, Inputs: []string{"text", "video", "audio"}}
	m := globalAgentModel{}
	m.describe(e)
	for _, text := range []string{"120K", "32K", "low / high", "图片", "视频", "音频"} {
		if !strings.Contains(m.details(), text) {
			t.Fatalf("missing %s in %q", text, m.details())
		}
	}
	e.Reasonless = true
	off := globalAgentModel{}
	off.describe(e)
	if off.efforts != "" || strings.Contains(off.details(), "high") {
		t.Fatal("reasonless model advertises reasoning")
	}
}

func TestGlobalAgentModelFoldAndFind(t *testing.T) {
	detect, _ := globalAgentFixture(t)
	l, err := readGlobalAgentModels(t.Context(), detect)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.sections) != 2 || len(l.display) != 7 {
		t.Fatalf("wrong section layout: %+v", l.sections)
	}
	l.folded["relay"] = true
	l.rebuild()
	if len(l.display) != 3 || len(l.filtered) != 5 {
		t.Fatal("fold changed filtered IDs or kept painting hidden rows")
	}
	l.query = "Relay fast-2"
	l.filter()
	if len(l.display) != 4 || len(l.filtered) != 2 {
		t.Fatal("did not reveal model and group during search", l.display, l.filtered)
	}
	if got := l.batch(l.filtered, false, false).selected; !maps.Equal(got, map[string]bool{"relay/fast-2": true}) {
		t.Fatal("a member search changed other members of its group", got)
	}
	l.query, l.exact = "relay/fast", true
	l.filter()
	if len(l.filtered) != 1 || l.models[l.filtered[0]].ID != "relay/fast" {
		t.Fatal("jump to an exact ID matched a sibling or group")
	}
	l.query, l.exact = "", false
	l.filter()
	if len(l.display) != 3 {
		t.Fatal("clearing search lost collapsed sections")
	}
}
