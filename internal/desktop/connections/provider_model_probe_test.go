package connections

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestModelProbeClientAndAPI(t *testing.T) {
	const id = "manual-chat"
	calls := make(chan string, 12)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"model":"manual-chat","choices":[{"message":{"role":"assistant","content":"yes"},"finish_reason":"stop"}],"content":[{"type":"text","text":"yes"}],"output_text":"yes"}`)
	}))
	t.Cleanup(server.Close)
	read := modelFixture(t, server.URL, []string{id}, nil)
	live, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Responses = live.Chat
	live.Anthropic = server.URL
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	start := read()
	if why, ok := start.modelState.tests.clients[provider.ClientClaudeCode]; !ok || why == "" {
		t.Fatal("an unseen Claude Code client was available")
	}
	provider.SawClient(provider.ClientClaudeCode, http.Header{"User-Agent": {"synthetic-claude-code"}}, nil)
	filememo.Look(filepath.Join(filepath.Dir(provider.Path()), "client-shapes.json"))
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	if why, ok := e.info.modelState.tests.clients[provider.ClientClaudeCode]; !ok || why != "" {
		t.Fatal("missing Claude Code", why)
	}
	for _, test := range []struct{ option, suffix string }{{"模拟 Codex 测试", "/responses"}, {"模拟 Claude Code 测试", "/messages"}, {"测试此模型", "/messages"}} {
		if test.option == "测试此模型" {
			// Only Add Provider can still have an unpublished protocol edit.
			e.creating = newProviderEditor(live)
			e.creating.adding, e.creating.modelPanel = true, e.providerModelPanel
			e.form = &core.Sheet{}
			e.draft.view.preferences = map[string]preferenceChange{id: {after: modelOverrides{api: string(provider.Anthropic)}}}
		}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { e.chip(c, chipModel{item: e.info.Models[0], label: id, width: 320}) })
		}, 540, 650)
		clickModelControl(t, tt, "模型操作 "+id)
		clickModelControl(t, tt, test.option)
		if len(calls) != 0 || h.sheet == nil || h.sheet.Submit != "发送测试" {
			t.Fatal("test sent without confirmation", test.option)
		}
		h.sheet.SubmitLocal()
		if len(calls) != 1 {
			t.Fatal(test.option, "requests", len(calls))
		}
		if path := <-calls; !strings.HasSuffix(path, test.suffix) {
			t.Fatalf("%s used %s", test.option, path)
		}
		if settings.Ref().ModelAPIs[live.ID+"/"+id] != "" {
			t.Fatal("draft test saved an API override")
		}
	}
}

func TestModelProbeRejectsMediaInChat(t *testing.T) {
	const id = "opaque"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("sent chat test to media endpoint %s", r.URL.Path)
		w.WriteHeader(403)
	}))
	t.Cleanup(server.Close)
	read := modelFixture(t, server.URL, []string{id}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	e.draft.view.media.setKind(id, provider.KindImage)
	e.testDraftAs(id, "")
	h.sheet.SubmitLocal()
	if !modelSheetTester(h.sheet).HasText("已跳过非聊天模型，请在「非聊天模型」中查看可用的测试") {
		t.Fatal("missing hint")
	}
	commitDraft(t, e.draft)
	checks, err := read().checkModelsOn(t.Context(), []string{id}, "")
	if err != nil || len(checks) != 1 || !checks[0].skipped || checks[0].failed {
		t.Fatal("saved media model received chat test", checks, err)
	}
	for _, hand := range []string{"gpt-image-1", "text-embedding-3-small", "sora-2"} {
		if !e.draft.view.media.skipChatTest(hand) {
			t.Fatal("a hand-entered media model could be tested as chat", hand)
		}
	}
}

func TestModelProbeServedConsent(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"chat"}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	const user = "private@example.invalid"
	calls := 0
	s := e.servedSheet("chat", servedTargets{users: []string{user}, levels: []string{"low", "high"}}, false,
		func(ctx context.Context, level string, users []string) (gateway.ServedCheckResult, error) {
			calls++
			if !slices.Equal(users, []string{user}) || level != "high" {
				t.Fatal("selection", level, users)
			}
			return gateway.ServedCheckResult{Accounts: []gateway.ServedProbe{
				{OK: true, Account: user, Served: "alternate", Moved: true, Millis: 123},
				{Account: user, Error: "private provider echo"},
			}}, nil
		})
	tt := modelSheetTester(s)
	clickModelControl(t, tt, "推理等级")
	clickModelControl(t, tt, "选择推理等级 high")
	if calls != 0 || tt.HasText(user) {
		t.Fatal("check ran before consent or showed a private account")
	}
	s.SubmitLocal()
	texts := strings.Join(modelSheetTester(h.sheet).Texts(), " ")
	if calls != 1 || !strings.Contains(texts, "alternate") || strings.Contains(texts, "private") {
		t.Fatal("unsafe or incomplete result", texts)
	}
	h.sheet.SubmitLocal()
	if h.sheet != s || calls != 1 {
		t.Fatal("return retriggered paid requests")
	}
}
