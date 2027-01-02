package connections

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderDraftNarrowBatchControls(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b", "c")
	p := read()
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	for _, lang := range []string{"zh", "en"} {
		i18n.Set(lang)
		for _, size := range [][2]int{{296, 280}, {312, 380}, {490, 420}, {620, 600}, {1000, 680}} {
			d := Manager{Host: &providerEditorHost{t: t}, Runtime: &core.Runtime{Ctx: t.Context()}}
			e := mountedModelEditor(&d, p)
			e.width = float32(size[0])
			e.draft.toggle([]string{"b"}, true)
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().Children(func() { e.view(c) })
			}, size[0], size[1])
			for _, label := range []string{"分类", "拉取模型", "模型批量操作", "模型 ID", "模型设置"} {
				r, ok := tt.Find(i18n.T(label))
				if !ok || r.W < 12 || r.X < 0 || r.X+r.W > e.width || r.Y+r.H > float32(size[1]) {
					t.Errorf("%s %dx%d %q out of bounds %+v", lang, size[0], size[1], label, r)
				}
			}
			for _, label := range []string{"添加模型", "模型范围", "模型筛选", "取消模型修改", "保存模型修改", "在客户端列表中"} {
				if _, ok := tt.Find(i18n.T(label)); ok {
					t.Errorf("unexpected control %s in %s", label, lang)
				}
			}
			clickModelControl(t, tt, i18n.T("模型 ID"))
			tt.Type("custom")
			tt.Frame()
			field, _ := tt.Find(i18n.T("模型 ID"))
			plus, ok := tt.Find(i18n.T("添加模型"))
			if !ok || plus.X < field.X+60 || plus.X+plus.W > field.X+field.W || plus.Y < field.Y || plus.Y+plus.H > field.Y+field.H {
				t.Errorf("%s %dx%d: add button %+v outside field %+v", lang, size[0], size[1], plus, field)
			}
		}
	}
}

func TestProviderInlineModelAdd(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	widgets.LoadDesign()
	e, h := queuedEditor(t, read())
	e.width = 296
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { e.view(c) })
	}, 296, 280)
	for _, id := range []string{"plus", "enter"} {
		clickModelControl(t, tt, "模型 ID")
		tt.Type(id)
		tt.Frame()
		if id == "plus" {
			clickModelControl(t, tt, "添加模型")
		} else {
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
		}
		h.drain()
		tt.Frame()
		if !read().Allowed[id] || e.input != "" || tt.HasText("添加模型") {
			t.Fatal("manual model was not added or input did not reset", id, tt.Texts())
		}
	}
}

func TestModelInputDoesNotFollowProvider(t *testing.T) {
	read, _ := seedDraftList(t, nil, nil, "a", "b")
	d := Manager{}
	p := d.modelPanel(read())
	p.input = "unsubmitted"
	if d.modelPanel(ProviderInfo{ID: "other", Mode: "listed"}).input != "" || d.modelPanel(read()).input != "" || read().Allowed["unsubmitted"] {
		t.Fatal("unsubmitted input leaked into another panel or the saved selection")
	}
}

func TestModifiedFilterUpdatesAfterEditing(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"first", "second"}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	editor := mountedModelEditor(&d, read())
	editor.editModelPreferences("")
	tt := modelSheetTester(h.sheet)
	tt.SetSize(920, 800)
	tt.Frame()
	changeModelField(t, tt, "模型别名 first", "Alpha")
	clickModelControl(t, tt, "已修改")
	changeModelField(t, tt, "模型别名 first", "")
	tt.Frame()
	if !tt.HasText("模型设置 first") || tt.HasText("模型设置 second") {
		t.Fatal("lost the active field during editing")
	}
	clickModelControl(t, tt, "搜索模型")
	tt.Frame()
	if h.sheet.Dirty() || tt.HasText("模型设置 first") || !tt.HasText("没有匹配的模型") {
		t.Fatal("restored row still in modified results")
	}
}

func TestLastModelReviewPreservesExistingConfiguration(t *testing.T) {
	read, _ := seedDraftList(t, []string{"a"}, nil, "a", "b")
	id := read().ID
	p := savedSelection(t, id)
	p.AutoInclude = []string{"new-*"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(&d, read())
	e.input = "pending"
	e.toggleModels([]string{"a"}, false)
	if h.sheet == nil || h.sheet.Title != "仅看用量" || !e.draft.view.Allowed["a"] || !read().Allowed["a"] || len(savedSelection(t, id).AutoInclude) == 0 {
		t.Fatal("last selection changed before confirmation")
	}
	applyModelSheet(t, h.sheet)
	if p := savedSelection(t, id); !p.NoModels || len(p.AutoInclude)+len(p.Models) > 0 || len(read().Models) > 0 {
		t.Fatal("usage-only would expose defaults or auto-add future models")
	}
}

func TestSelectionKeepsRulesAndWaitingModels(t *testing.T) {
	read, set := seedDraftList(t, []string{"a", "b"}, []string{"pat-*"}, "a", "b", "pat-x")
	set("a", "pat-x")
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(&d, read())
	e.fetch()
	if h.sheet.Opened != nil || !read().Allowed["b"] {
		t.Fatal("lost live model without review")
	}
	applyModelSheet(t, h.sheet)
	h.sheet = nil
	e = mountedModelEditor(&d, read())
	e.toggleModels([]string{"a", "pat-x"}, false)
	if p := read(); h.sheet != nil || p.Allowed["a"] || !p.away["b"] || !p.matched["pat-x"] || !p.Allowed["pat-x"] {
		t.Fatal("lost rules or waiting picks", p.picks, p.patterns, p.away)
	}
	set("a", "b", "pat-x")
	previewAndCommitModels(t, &d, read())
	if p := read(); !p.Allowed["b"] || p.Allowed["a"] || !p.Allowed["pat-x"] {
		t.Fatal("wrong picks after relisting", p.Models)
	}
}

func TestProviderDraftTypedIDSurvivesTransientListing(t *testing.T) {
	read, set := seedDraftList(t, []string{"a"}, nil, "a", "b")
	set("a", "b", "transient")
	d, err := newProviderModelDraft(read()).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.addInput("transient"); err != nil {
		t.Fatal(err)
	}
	set("a", "b")
	d, err = d.preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commitDraft(t, d)
	if p := read(); !p.Allowed["transient"] || !p.hand["transient"] || p.away["transient"] {
		t.Fatal(p.picks, p.away)
	}
}

func TestProviderDraftReviewedKeyLists(t *testing.T) {
	testenv.IsolateAccounts(t)
	var round, calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		id := "first"
		if r.Header.Get("Authorization") == "Bearer second-key" {
			id = "second"
			if round.Load() != 0 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		} else if round.Load() != 0 {
			id = "new-first"
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":[{"id":%q},{"id":"both"}]}`, id)
	}))
	defer server.Close()
	v := newProviderEditor(&provider.Provider{})
	v.adding, v.id, v.name, v.key = true, "two-keys", "Keys", "first-key, second-key"
	v.field("chat").text = server.URL + "/v1"
	p, err := v.proposedProvider(false)
	if err != nil {
		t.Fatal(err)
	}
	d, err := newProviderModelDraft(ProviderInfo{ID: v.id}).preview(t.Context(), &p)
	if err != nil {
		t.Fatal(err)
	}
	v.modelPanel = &providerModelPanel{draft: d}
	round.Store(1)
	id, note, err := v.addProvider(t.Context())
	if err != nil {
		t.Fatal(err, note)
	}
	read := func() ProviderInfo {
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return cat.Sources[id]
	}
	got := read()
	if !got.Allowed["first"] || !got.Allowed["second"] || got.Allowed["new-first"] {
		t.Fatal("add published an unreviewed list", note, got.Models)
	}
	for _, item := range []string{"first", "second"} {
		live, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		own := live.AccountModels[provider.KeyID(item+"-key")]
		if len(own) != 2 || !slices.Contains(own, "both") || !slices.Contains(own, item) {
			t.Fatal("missing partition", item, own)
		}
	}
	d, err = newProviderModelDraft(got).preview(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.partitions == nil || d.partitions.unread != 1 || d.partitions.keys != 2 || !d.view.Allowed["new-first"] || !d.view.Allowed["second"] || d.view.Allowed["first"] {
		t.Fatal("unread key was discarded", d.view.Models)
	}
	if read().Allowed["new-first"] {
		t.Fatal("preview mutated live catalog")
	}
	// A recovered key must not silently change the reviewed list during Save.
	round.Store(0)
	before := calls.Load()
	commitDraft(t, d)
	if calls.Load() != before {
		t.Fatal("save fetched the key lists again")
	}
	if got = read(); !got.Allowed["new-first"] || !got.Allowed["second"] || got.Allowed["first"] {
		t.Fatal(got.Models)
	}
}

func TestProviderDraftNewProviderConcurrentOverride(t *testing.T) {
	testenv.IsolateAccounts(t)
	server, _ := testDraftServer(t, "a", "b")
	p := provider.Provider{ID: "competing", Name: "Test", Chat: server.URL + "/v1", Key: "synthetic", NoBalanceProbe: true}
	d, err := newProviderModelDraft(ProviderInfo{ID: p.ID}).preview(t.Context(), &p)
	if err != nil {
		t.Fatal(err)
	}
	d.toggle([]string{"b"}, false)
	row := preferenceRows(d.view, &settings.Settings{}, "a")
	row[0].value.name = "draft"
	row[0].value.output = 4096
	d.stagePreferences(row)
	if err = d.applyNew(&p); err != nil {
		t.Fatal(err)
	}
	id, err := provider.Add(p)
	if err != nil {
		t.Fatal(err)
	}
	ref := id + "/a"
	if err = provider.SetModelName(ref, "external"); err != nil {
		t.Fatal(err)
	}
	if err = d.afterAdd(t.Context(), id, &p); !errors.Is(err, core.ErrChanged) {
		t.Fatal("concurrent edit not rejected", err)
	}
	_, _, published := catalog.Live(id)
	if cfg := settings.Ref(); cfg.ModelNames[ref] != "external" || cfg.ModelOutputs[ref] != 0 || published {
		t.Fatal("partial settings or catalog published")
	}
}
