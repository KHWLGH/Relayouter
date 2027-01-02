package connections

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type providerEditorHost struct {
	Host
	t     *testing.T
	sheet *core.Sheet
	save  func(string) error
}

func (h *providerEditorHost) PromptSheet(s *core.Sheet) { h.sheet = s }

func (h *providerEditorHost) EditText(_, _, _ string, _ bool, save func(string) error) {
	h.save = save
}

func (h *providerEditorHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	s, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.sheet = s
}

func TestProviderEditorPrivateAddresses(t *testing.T) {
	testenv.IsolateAccounts(t)
	icon, err := provider.StoreIcon([]byte(`<svg viewBox="0 0 8 8"><circle cx="4" cy="4" r="2"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	const id = "test-relay"
	p := provider.Provider{
		ID: id, Name: "Demo", Icon: icon, IconFrom: "https://source.test/original",
		Chat: "https://user:private-pass@relay.test/v1?secret=yes", Responses: "http://127.0.0.1:1/v1",
		Anthropic: "vendor://private-route", Gemini: "https://example.test/synthetic-key-1111",
		Key: "synthetic-key-1111", Headers: map[string]string{"X-Custom": "keep"},
		Models: []string{"original-model"}, NoBalanceProbe: true,
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	load := func() *provider.Provider {
		t.Helper()
		live, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return live
	}
	before := load()
	if host := (ProviderInfo{ID: id, Host: before.Host()}).DisplayHost(); host != "relay.test" {
		t.Fatal("provider host included user information")
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editAddresses(id)
	widgets.LoadDesign()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
	}, 508, 720)
	for _, text := range []string{"private-pass", "secret=yes", "private-route", p.Key, p.IconFrom} {
		if tt.HasText(text) {
			t.Fatal("editor displayed a private value")
		}
	}
	if !tt.HasText("已保留专用地址") || !tt.HasText("更换图片") {
		t.Fatal("saved endpoint and icon were not editable")
	}
	v := newProviderEditor(before)
	if !v.fields[0].private || v.fields[0].text != "" || v.fields[1].private || !v.fields[2].private || !v.fields[3].private {
		t.Fatal("wrong per-field protection")
	}
	v.name = "Edited"
	v.fields[1].text = "http://192.168.1.2:1010/v1"
	v.fields[0].replace = true
	for _, bad := range []string{"file:///local", "https://relay.test/?key=private", "https://relay.test/" + p.Key} {
		v.fields[0].text = bad
		if err := v.save(); err == nil || strings.Contains(err.Error(), p.Key) {
			t.Fatal("unsafe replacement accepted or copied to the error")
		}
	}
	v.fields[0].replace = false
	if err := provider.SetRouting(id, provider.Rotate); err != nil {
		t.Fatal(err)
	}
	if err := v.save(); err != nil {
		t.Fatal(err)
	}
	live := load()
	if live.Name != v.name || live.Responses != v.fields[1].text || live.Chat != before.Chat || live.Anthropic != before.Anthropic ||
		live.Gemini != before.Gemini || live.Key != p.Key || live.Icon != icon || live.IconFrom != p.IconFrom ||
		live.Headers["X-Custom"] != "keep" || !slices.Equal(live.Models, p.Models) || live.Routing != provider.Rotate {
		t.Fatal("editing a single endpoint lost other provider settings")
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale editor overwrote more recent changes")
	}
	v = newProviderEditor(live)
	v.fields[0].replace, v.fields[0].text = true, "https://new.test/v1"
	v.icon.choose("deepseek-color")
	if err := v.save(); err != nil {
		t.Fatal(err)
	}
	if got := load(); got.Chat != v.fields[0].text || got.Icon != "deepseek-color" || got.IconFrom != "" {
		t.Fatal("the replacement address or icon was not saved")
	}
}

func TestProviderEditorSpecialProtocols(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{Preset: provider.VertexPreset, Name: "Vertex", Key: "synthetic-key", Vertex: &provider.Vertex{
		Project: "project-1", Location: "global", BaseURL: "https://relay.test", Impersonate: "demo@example.test",
	}}
	v := newProviderEditor(&p)
	v.project, v.fields[0].text = "project-2", "https://new.test"
	out := p
	if err := v.apply(&out); err != nil {
		t.Fatal(err)
	}
	if out.Vertex.Project != v.project || out.Vertex.BaseURL != v.fields[0].text || out.Vertex.Impersonate != p.Vertex.Impersonate ||
		p.Vertex.Project != "project-1" || p.Vertex.BaseURL != "https://relay.test" {
		t.Fatal("Vertex changes must preserve the original and its other fields")
	}
	remote := provider.Provider{
		ID: "remote-test", Preset: provider.RemoteMagpiePreset, Name: "Remote", Key: "synthetic-key",
		Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true,
	}
	if err := provider.Save(remote); err != nil {
		t.Fatal(err)
	}
	before, err := provider.Find(remote.ID)
	if err != nil {
		t.Fatal(err)
	}
	v = newProviderEditor(before)
	v.fields[0].text = "http://127.0.0.1:2"
	if err := v.save(); err != nil {
		t.Fatal(err)
	}
	after, err := provider.Find(remote.ID)
	if err != nil || after.Anthropic != v.fields[0].text || after.Chat != after.Anthropic+"/v1" || after.Responses != after.Chat || after.Decide != after.Chat {
		t.Fatal("Magpie did not derive the remote endpoints", err)
	}
}

func TestProviderEditorModelManagement(t *testing.T) {
	testenv.IsolateAccounts(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Method != "GET" {
			t.Errorf("unexpected local request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"id":"mini-12"},{"id":"large"},{"id":"extra"}]}`)
	}))
	defer server.Close()
	p := provider.Provider{
		ID: "test-models", Name: "Local", Chat: server.URL + "/v1", Responses: server.URL + "/v1",
		Key: "synthetic-1234", NoBalanceProbe: true, Models: []string{"manual"}, Match: []string{"re:^mini-[0-9]{1,3}$"},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	read := func() ProviderInfo {
		t.Helper()
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return cat.Sources[p.ID]
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	previewAndCommitModels(t, &d, read())
	info := read()
	if !info.Allowed["manual"] || !info.matched["mini-12"] || info.Allowed["large"] {
		t.Fatal("model list did not apply the saved pattern and manual pick")
	}
	edit := modelEditFixture(&d, info)
	edit.batchEdit()
	if h.sheet.Title != "匹配规则" || h.sheet.Dirty() {
		t.Fatal("opening the rule editor changed the saved selection")
	}
	applyModelSheet(t, h.sheet)
	edit.input = "large"
	if err := edit.addInput(); err != nil {
		t.Fatal(err)
	}
	stale := newProviderModelDraft(info)
	if err := stale.addInput("extra"); err != nil {
		t.Fatal(err)
	}
	if err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale model edit was accepted")
	}
	info = read()
	if !slices.Equal(info.patterns, p.Match) || !info.Allowed["large"] || !info.Allowed["mini-12"] {
		t.Fatal("adding a model erased the match rule")
	}
	draft := newProviderModelDraft(info)
	if err := draft.setRules([]string{"re:["}); err == nil || draft.dirty() {
		t.Fatal("invalid rule restored the default list")
	}
	draft.toggle([]string{"manual"}, false)
	if !slices.Equal(draft.view.picks, []string{"large"}) || !slices.Equal(draft.view.patterns, p.Match) {
		t.Fatal("removing a manual ID lost the rule")
	}
	draft = newProviderModelDraft(info)
	draft.toggle([]string{"mini-12"}, false)
	if !slices.Equal(draft.view.patterns, p.Match) || !slices.Equal(draft.view.picks, []string{"manual", "large"}) {
		t.Fatal("removing a match did not retain rules and other picks")
	}
	if err := draft.setRules(nil); err != nil {
		t.Fatal(err)
	}
	commitDraft(t, draft)
	if read().Allowed["mini-12"] {
		t.Fatal("removed model was re-enabled")
	}
	info = read()
	found := info.modelsIn("large", "")
	if len(found) != 1 || found[0].ID != "large" || !info.Allowed["large"] {
		t.Fatal("could not find the selected large model", found)
	}
	model := found[0]
	widgets.LoadDesign()
	mountedModelEditor(&d, info).editDraftLimit(model.ID, false)
	changeModelField(t, modelSheetTester(h.sheet), "上下文窗口 "+model.ID, "128k")
	applyModelSheet(t, h.sheet)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale context window update was accepted", err)
	}
	mountedModelEditor(&d, read()).editDraftLimit(model.ID, true)
	changeModelField(t, modelSheetTester(h.sheet), "最大输出 "+model.ID, "8k")
	applyModelSheet(t, h.sheet)
	info = read()
	if info.contexts[model.ID] != 128000 || info.outputs[p.ID+"/"+model.ID] != 8000 {
		t.Fatal("model limits did not survive a catalog reload")
	}
	edit = mountedModelEditor(&d, info)
	edit.editModelPreferences(model.ID)
	widgets.LoadDesign()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
	}, 508, 520)
	for _, label := range []string{"请求协议 " + model.ID, "选择请求协议 responses"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	if settings.Ref().ModelAPIs[p.ID+"/"+model.ID] != "" {
		t.Fatal("the protocol changed before saving model settings")
	}
	applyModelSheet(t, h.sheet)
	edit = mountedModelEditor(&d, read())
	edit.editModelPreferences(model.ID)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "模型别名 "+model.ID)
	tt.Type("展示名称")
	applyModelSheet(t, h.sheet)
	if settings.Ref().ModelAPIs[p.ID+"/"+model.ID] != string(provider.Responses) {
		t.Fatal("the chosen model protocol was not saved")
	}
	info = read()
	aliases := info.modelsIn("展示名称", "")
	if len(aliases) != 1 || aliases[0].ID != "large" || !info.Allowed["large"] {
		t.Fatal("could not find the selected model by its alias")
	}
	row := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		showTestChip(c, &d, info, aliases[0], 360)
	}, 360, 48)
	if btn, ok := row.Access("提供 large"); !row.HasText("展示名称") || !ok || !strings.Contains(btn.Description, "large") {
		t.Fatal("the alias hid the upstream model ID")
	}
}

func TestProviderEditorModelPreviewBeforeAdd(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer synthetic-test" {
			t.Error("unexpected preview target or key")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"gpt-sample"},{"id":"gpt-other"}]}`)
	}))
	defer server.Close()
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.id, v.key = true, "draft-source", "synthetic-test"
	v.field("chat").text = server.URL + "/v1"
	host := &providerEditorHost{t: t}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: host}
	form := &core.Sheet{Title: "添加供应商", Width: 580}
	form.Body = func(c *ui.Context) { d.newProviderModels(c, form, v) }
	tt := modelSheetTester(form)
	clickModelControl(t, tt, "拉取模型")
	if host.sheet == nil || host.sheet.Opened == nil {
		t.Fatal("fetch did not return to the draft", form.Issue)
	}
	host.sheet.Opened()
	if host.sheet != form || !v.modelPanel.pending() {
		t.Fatal("preview lost parent draft")
	}
	if _, err := provider.Find(v.id); err == nil {
		t.Fatal("preview registered a real provider")
	}
	tt.Frame()
	probe := v.detectDraft()
	if len(probe.probeIDs) != 2 || !v.matchesDetect(probe) {
		t.Fatal("detector missed fetched selection")
	}
	clickModelControl(t, tt, "提供 gpt-other")
	if v.matchesDetect(probe) || !slices.Equal(v.detectDraft().probeIDs, []string{"gpt-sample"}) {
		t.Fatal("detection kept an outdated model")
	}
	clickModelControl(t, tt, "模型批量操作")
	clickModelControl(t, tt, "匹配规则")
	if host.sheet.Dirty() {
		t.Fatal("untouched draft is dirty")
	}
	host.sheet.SubmitLocal()
	if host.sheet != form || !slices.Equal(v.modelPanel.draft.selection.Picks, []string{"gpt-sample"}) {
		t.Fatal("batch reopen lost picks")
	}
	v.name = "Demo"
	v.key = "new-key"
	if _, _, err := v.addProvider(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("saved a preview from a different key", err)
	}
	v.key = "synthetic-test"
	id, notice, err := v.addProvider(t.Context())
	if err != nil || strings.Contains(notice, "未完全同步") {
		t.Fatal("add failed", err, notice)
	}
	got := savedProviderOptions(t, id)
	if !slices.Equal(got.Models, []string{"gpt-sample"}) || len(got.Available()) != 2 {
		t.Fatal("saved selection or fetched list lost", got.Models, got.Available())
	}
}
