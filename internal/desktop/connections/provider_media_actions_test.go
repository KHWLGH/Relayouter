package connections

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderMediaPurposeDraft(t *testing.T) {
	server, set := testDraftServer(t, "gpt-image-1", "chat")
	read := modelFixture(t, server.URL, []string{"chat"}, nil)
	first, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, first)
	widgets.LoadDesign()
	host := &providerEditorHost{t: t}
	d := &Manager{Host: host, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	const id = "gpt-image-1"
	ref := e.info.ID + "/" + id
	e.editMedia()
	s := host.sheet
	tt := modelSheetTester(s)
	clickModelControl(t, tt, "模型操作 "+id)
	clickModelControl(t, tt, "模型用途")
	clickModelControl(t, modelSheetTester(host.sheet), "用途 视频生成")
	host.sheet.SubmitLocal()
	if host.sheet != s || !s.Dirty() || e.pending() || settings.Ref().ModelKinds[ref] != "" {
		t.Fatal("a media edit saved or left its parent before applying")
	}
	// A preview on the add form may still lose an ID between pulls.
	pending := e.draft.clone()
	pending.view.media.setKind(id, provider.KindVideo)
	copy := pending.clone()
	copy.view.media.setKind(id, "")
	if copy.dirty() || !copy.view.media.has(provider.KindImage, id) || pending.view.media.currentKind(id) != provider.KindVideo {
		t.Fatal("undo mutated the original or lost the original classification")
	}
	again, err := pending.preview(t.Context(), nil)
	if err != nil || !again.view.media.has(provider.KindVideo, id) {
		t.Fatal("refresh dropped a purpose edit", err)
	}
	set("chat")
	missing, err := again.preview(t.Context(), nil)
	if err != nil || missing.save(t.Context()) == nil || !read().media.has(provider.KindImage, id) {
		t.Fatal("accepted a purpose edit for an ID missing from a second preview", err)
	}
	staged := mountedModelEditor(d, read())
	staged.draft = missing
	staged.creating = newProviderEditor(&provider.Provider{})
	staged.creating.adding, staged.creating.modelPanel = true, staged.providerModelPanel
	staged.form = &core.Sheet{}
	staged.draft.setListing("only")
	staged.editMedia()
	tt = modelSheetTester(host.sheet)
	clickModelControl(t, tt, "模型操作 "+id)
	clickModelControl(t, tt, "撤销用途修改")
	host.sheet.SubmitLocal()
	if staged.draft.view.media.hasKindEdits() || staged.draft.view.listing != "only" || staged.draft.fetched == nil {
		t.Fatal("undoing a delisted purpose change discarded other draft fields")
	}
	set("chat", id)
	applyModelSheet(t, s)
	got := read()
	if settings.Ref().ModelKinds[ref] != provider.KindVideo || !got.media.has(provider.KindVideo, id) || !got.Allowed["chat"] {
		t.Fatal("media purpose lost after saving")
	}
	restore := newProviderModelDraft(got)
	restore.view.media.setKind(id, "")
	if !restore.view.media.has(provider.KindImage, id) || restore.view.media.has(provider.KindVideo, id) {
		t.Fatal("Auto did not restore the vendor's original purpose")
	}
	commitDraft(t, restore)
	if settings.Ref().ModelKinds[ref] != "" || !read().media.has(provider.KindImage, id) {
		t.Fatal("Auto did not clear just the custom purpose")
	}
}

func TestProviderMediaAddPurposeAndDecisions(t *testing.T) {
	testenv.IsolateAccounts(t)
	server, _ := testDraftServer(t, "gpt-image-1", "chat")
	p := provider.Provider{ID: "media-new", Name: "Media", Chat: server.URL + "/v1", Decisions: server.URL + "/v1", Key: "fake-key", NoBalanceProbe: true}
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	widgets.LoadDesign()
	e := modelEditFixture(d, ProviderInfo{ID: p.ID})
	e.creating, e.form = newProviderEditor(&p), &core.Sheet{Title: "添加供应商"}
	e.creating.modelPanel = e.providerModelPanel
	if e.mediaCount() != 1 || !e.canEditKind() {
		t.Fatal("a new provider was missing Decisions or purpose editing")
	}
	e.editMedia()
	s := h.sheet
	tt := modelSheetTester(s)
	changeModelField(t, tt, "决策模型 ID", "not-added, luna-*")
	clickModelControl(t, tt, "添加决策模型")
	if _, added := tt.Find("列出 not-added"); s.Issue == "" || added {
		t.Fatal("invalid input added a partial list of decision models")
	}
	changeModelField(t, tt, "决策模型 ID", "luna-plus, luna-extra，luna-extra")
	if s.Problem() == "" {
		t.Fatal("unsubmitted IDs could be lost")
	}
	clickModelControl(t, tt, "添加决策模型")
	if s.Problem() != "" || !s.Dirty() || e.pending() {
		t.Fatal("decision IDs skipped the draft")
	}
	s.SubmitLocal()
	next, err := e.draft.preview(t.Context(), &p)
	if err != nil || !next.view.media.has(gateway.KindDecision, "luna-extra") {
		t.Fatal("fetch lost a manually added decision model", err)
	}
	next.view.media.setKind("gpt-image-1", provider.KindVideo)
	if err := next.applyNew(&p); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.DecisionIDs, []string{"luna-plus", "luna-extra"}) || len(p.Models) != 0 || settings.Ref().ModelKinds[p.ID+"/gpt-image-1"] != "" {
		t.Fatal("decisions leaked into the chat list or settings")
	}
	id, err := provider.Add(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.afterAdd(t.Context(), id, &p); err != nil {
		t.Fatal(err)
	}
	live, err := provider.Find(id)
	if err != nil || !slices.Equal(live.DecisionIDs, p.DecisionIDs) || settings.Ref().ModelKinds[id+"/gpt-image-1"] != provider.KindVideo {
		t.Fatal("adding a provider lost its decision IDs or purposes", err)
	}
}

func TestProviderMediaDecisionAppend(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"chat"}, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.Decisions = p.Chat
	p.DecisionIDs = []string{"old"}
	p.HiddenAPIModels = []string{"old", "hidden-tts"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	d := newProviderModelDraft(read())
	d.view.media.appendDecisions([]string{provider.OpenAIDecision, "old", "new", "new"})
	replaced := *p
	replaced.DecisionIDs = []string{"other"}
	if err := d.view.media.apply(&replaced); !errors.Is(err, core.ErrChanged) || !slices.Equal(replaced.HiddenAPIModels, p.HiddenAPIModels) {
		t.Fatal("an earlier decision list overwrote a newer one")
	}
	commitDraft(t, d)
	got, err := provider.Find(p.ID)
	if err != nil || !slices.Equal(got.DecisionIDs, []string{"old", "new"}) || !slices.Equal(got.HiddenAPIModels, []string{"hidden-tts"}) || !slices.Equal(got.Models, p.Models) {
		t.Fatal("appending IDs did not preserve hidden entries or recover the selected model", err)
	}
}

func TestProviderMediaSingleTest(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		count.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/images/generations":
			fmt.Fprint(w, `{"data":[{"url":"https://example.invalid/synthetic.png"}]}`)
		case "/v1/embeddings":
			fmt.Fprint(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.8]}]}`)
		case "/v1/rerank":
			fmt.Fprint(w, `{"results":[{"index":0,"relevance_score":0.9}]}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	read := modelFixture(t, server.URL, nil, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{
		{ID: "gpt-image-1", Draws: true}, {ID: "opaque-a", Serves: catalog.ServesEmbedding}, {ID: "opaque-b", Serves: catalog.ServesRerank},
	}); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	e.editMedia()
	s := h.sheet
	tt := modelSheetTester(s)
	clickModelControl(t, tt, "列出 gpt-image-1")
	clickModelControl(t, tt, "模型操作 gpt-image-1")
	clickModelControl(t, tt, "测试此模型")
	if count.Load() != 0 || h.sheet == s || !h.sheet.Back || h.sheet.Submit != "发送测试" {
		t.Fatal("image test did not ask for confirmation")
	}
	h.sheet.SubmitLocal()
	if count.Load() != 1 || !modelSheetTester(h.sheet).HasText("gpt-image-1") {
		t.Fatal("missing result of image test")
	}
	h.sheet.SubmitLocal()
	if h.sheet != s || !s.Dirty() || e.pending() {
		t.Fatal("testing discarded or prematurely applied edits")
	}
	for id, kind := range map[string]string{"opaque-a": catalog.ServesEmbedding, "opaque-b": catalog.ServesRerank} {
		r, err := checkMediaModel(t.Context(), p, kind, id)
		if err != nil || r.failed || r.skipped {
			t.Fatal("failed non-chat test", id, err, r.summary)
		}
	}
	for _, kind := range []string{provider.KindVideo, provider.KindSpeech, catalog.ServesEmbedding, gateway.KindDecision} {
		if _, err := checkMediaModel(t.Context(), p, kind, "not-saved"); err == nil {
			t.Fatal("unsupported unsaved model was tested as chat", kind)
		}
	}
	v := mediaSheet{providerMedia: e.draft.view.media.clone(), editor: e, sheet: s}
	v.setKind("unrecognized", provider.KindImage)
	v.test(mediaKey{mediaImages, "unrecognized"}, provider.KindImage)
	if s.Issue == "" {
		t.Fatal("an unrecognized image draft did not prompt for a save")
	}
	if _, err := checkMediaModel(t.Context(), p, provider.KindImage, "unrecognized"); err == nil {
		t.Fatal("an opaque image model could trigger a paid chat request")
	}
	if count.Load() != 3 {
		t.Fatal("unexpected number of test requests", count.Load())
	}
}

func TestProviderMediaGroupMenu(t *testing.T) {
	const id = "gpt-image-1"
	read := modelFixture(t, "http://127.0.0.1:1", nil, nil)
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: id, Draws: true}}); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Providers.Data, err = ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	e := mountedModelEditor(d, read())
	e.editMedia()
	tt := modelSheetTester(h.sheet)
	clickModelControl(t, tt, "模型操作 "+id)
	clickModelControl(t, tt, "添加到路由组")
	clickModelControl(t, tt, "新建路由组")
	if h.sheet.Title != "新建路由组" || !h.sheet.Dirty() || e.pending() {
		t.Fatal("media routing group was not opened as its own draft", h.sheet.Title)
	}
}
