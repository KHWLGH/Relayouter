package connections

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderMediaSaveRetainsOtherChoices(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"chat"}, []string{"extra-*"})
	p, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	p.HiddenDrawers = []string{"retired-image", "img-a"}
	p.HiddenVideomakers = []string{"clip"}
	p.HiddenAPIModels = []string{"retired", "rerank", "embedding"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{
		{ID: "chat"}, {ID: "img-a", Draws: true}, {ID: "img-b", Draws: true}, {ID: "clip", Films: true},
		{ID: "embedding", Serves: catalog.ServesEmbedding}, {ID: "rerank", Serves: catalog.ServesRerank},
		{ID: "listen", Serves: catalog.ServesTranscription}, {ID: "talk", Serves: catalog.ServesSpeech},
	}); err != nil {
		t.Fatal(err)
	}
	base := read()
	if base.media.count() != 7 || len(base.AllModels) != 1 {
		t.Fatalf("unexpected media or chat list: %+v %#v", base.media.groups, base.AllModels)
	}
	d := newProviderModelDraft(base)
	d.view.media.setVisible(mediaKey{mediaImages, "img-a"}, true)
	d.view.media.setVisible(mediaKey{mediaImages, "img-b"}, false)
	d.view.media.setVisible(mediaKey{mediaAPIs, "rerank"}, true)
	d.view.media.setVisible(mediaKey{mediaAPIs, "talk"}, false)
	if !d.dirty() || base.media.dirty() {
		t.Fatal("media edits must be local to the draft")
	}
	commitDraft(t, d)
	live, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(live.HiddenDrawers, []string{"retired-image", "img-b"}) ||
		!slices.Equal(live.HiddenVideomakers, p.HiddenVideomakers) ||
		!slices.Equal(live.HiddenAPIModels, []string{"retired", "embedding", "talk"}) ||
		!slices.Equal(live.Models, p.Models) || !slices.Equal(live.Match, p.Match) {
		t.Fatal("saving media changed unrelated picks or lost a hidden ID")
	}
	stale := newProviderModelDraft(base)
	stale.view.media.setVisible(mediaKey{mediaVideos, "clip"}, true)
	if err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale edit overwrote newer visibility", err)
	}
	next := newProviderModelDraft(read())
	next.setListing("only")
	next.view.media.setVisible(mediaKey{mediaVideos, "clip"}, true)
	commitDraft(t, next)
	got := read()
	if got.listing != "only" || len(got.media.base[mediaVideos]) != 0 || !slices.Equal(got.media.base[mediaAPIs], live.HiddenAPIModels) {
		t.Fatal("a combined listing and visibility change was not preserved")
	}
}

func TestProviderMediaKeepsUntouchedListingFlags(t *testing.T) {
	p := provider.Provider{Unlisted: true, HideGrouped: true}
	d := newProviderModelDraft(ProviderInfo{Mode: "listed", listing: "only"})
	d.view.media.setVisible(mediaKey{mediaImages, "image"}, false)
	if err := d.applyListing(&p); err != nil || !p.Unlisted || !p.HideGrouped || !slices.Equal(p.HiddenDrawers, []string{"image"}) {
		t.Fatal("editing media rewrote the client listing policy", err)
	}
	d.setListing("grouped")
	p.HiddenDrawers = nil
	if err := d.applyListing(&p); err != nil || p.Unlisted || !p.HideGrouped {
		t.Fatal("an explicit listing change was ignored", err)
	}
}

func TestProviderMediaAddPreview(t *testing.T) {
	testenv.IsolateAccounts(t)
	server, set := testDraftServer(t, "text-embedding-3-small", "gpt-image-1")
	p := provider.Provider{ID: "media-preview", Name: "Media", Chat: server.URL + "/v1", Key: "test-key", NoBalanceProbe: true}
	d, err := newProviderModelDraft(ProviderInfo{ID: p.ID}).preview(t.Context(), &p)
	if err != nil {
		t.Fatal(err)
	}
	if d.view.media.count() != 2 || len(d.view.AllModels) != 0 {
		t.Fatal("media-only preview treated media as chat models", d.view.media.groups, d.view.AllModels)
	}
	key := mediaKey{mediaAPIs, "text-embedding-3-small"}
	d.view.media.setVisible(key, false)
	set("text-embedding-3-small", "text-embedding-3-large")
	next, err := d.preview(t.Context(), &p)
	if err != nil {
		t.Fatal(err)
	}
	if next.view.media.visible(key) || len(next.view.media.groups[catalog.ServesEmbedding]) != 2 || len(next.view.media.groups[provider.KindImage]) > 0 {
		t.Fatal("a second preview discarded a pending edit or kept stale entries")
	}
	if _, ok := catalog.LiveAll(p.ID); ok {
		t.Fatal("preview published the catalog")
	}
	if err := next.applyNew(&p); err != nil || !p.APIModelHidden(key.id) {
		t.Fatal("media selections on the add form were ignored", err)
	}
	id, err := provider.Add(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.afterAdd(t.Context(), id, &p); err != nil {
		t.Fatal(err)
	}
	live, err := provider.Find(id)
	if err != nil || !live.APIModelHidden(key.id) || readProviderMedia(live, nil).count() != 2 {
		t.Fatal("media preview did not survive creation", err)
	}
}

func TestProviderMediaSheet(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	media := providerMedia{}.refreshed(&provider.Provider{}, []catalog.Model{
		{ID: "img-a", Draws: true}, {ID: "img-b", Draws: true}, {ID: "other", Draws: true}, {ID: "clip", Films: true},
	})
	edit := modelEditFixture(d, ProviderInfo{media: media})
	edit.form = &core.Sheet{Title: "添加供应商"}
	edit.creating = newProviderEditor(&provider.Provider{})
	edit.creating.adding, edit.creating.modelPanel = true, edit.providerModelPanel
	edit.editMedia()
	s := h.sheet
	tt := modelSheetTester(s)
	changeModelField(t, tt, "搜索模型", "img-")
	clickModelControl(t, tt, "全不选 图像生成")
	if !s.Dirty() || edit.pending() || s.Apply != nil {
		t.Fatal("an edit escaped the sheet before applying it")
	}
	clickModelControl(t, tt, "列出 img-b")
	s.SubmitLocal()
	if h.sheet != edit.form || !edit.pending() || edit.draft.revision != 1 {
		t.Fatal("did not return to the original form with a pending draft")
	}
	var p provider.Provider
	if err := edit.draft.apply(&p); err != nil || !slices.Equal(p.HiddenDrawers, []string{"img-a"}) {
		t.Fatal("filtered bulk edit affected the wrong IDs", p.HiddenDrawers, err)
	}
	edit.editMedia()
	s = h.sheet
	clickModelControl(t, modelSheetTester(s), "列出 img-a")
	if !s.Dirty() || edit.draft.view.media.visible(mediaKey{mediaImages, "img-a"}) {
		t.Fatal("second edit mutated the pending draft")
	}
	s.SubmitLocal()
	if edit.pending() {
		t.Fatal("restoring original visibility left a dirty draft")
	}
	edit.editMedia()
	s = h.sheet
	clickModelControl(t, modelSheetTester(s), "列出 img-a")
	edit.creating.modelPanel = nil
	s.SubmitLocal()
	if s.Issue == "" || edit.pending() || h.sheet != s {
		t.Fatal("a background reload let a detached sheet lose edits")
	}
}

func TestProviderMediaConflicts(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{HiddenDrawers: []string{"old"}, HiddenAPIModels: []string{"hidden"}}
	m := readProviderMedia(&p, nil)
	m.setVisible(mediaKey{mediaImages, "old"}, true)
	m.setVisible(mediaKey{mediaAPIs, "other"}, false)
	p.HiddenAPIModels = []string{"changed"}
	if err := m.apply(&p); !errors.Is(err, core.ErrChanged) || !p.DrawerHidden("old") || !p.APIModelHidden("changed") {
		t.Fatal("conflicting media change was partially applied", err)
	}
	m.setVisible(mediaKey{mediaAPIs, "other"}, true)
	if err := m.apply(&p); err != nil || p.DrawerHidden("old") || !p.APIModelHidden("changed") {
		t.Fatal("an untouched field was changed", err)
	}
}

func TestProviderMediaPreviewBuiltins(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{Chat: "https://api.deepseek.com/v1", HiddenAPIModels: []string{provider.DeepSeekSpeaker}}
	m := providerMedia{}.refreshed(&p, []catalog.Model{{ID: "chat"}})
	if len(m.groups[catalog.ServesSpeech]) == 0 || m.visible(mediaKey{mediaAPIs, provider.DeepSeekSpeaker}) {
		t.Fatal("a chat-only vendor list hid the provider's built-in speech models or lost their visibility")
	}
}

func TestProviderMediaLayout(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	long := "vendor/" + strings.Repeat("long-model-", 12) + "202612"
	media := providerMedia{}.refreshed(&provider.Provider{}, []catalog.Model{
		{ID: "gpt-image-1", Draws: true}, {ID: "gpt-image-2", Draws: true}, {ID: "flux-kontext", Draws: true},
		{ID: long, Draws: true}, {ID: "seedance-v1", Films: true}, {ID: "veo-3", Films: true},
		{ID: "text-embedding-3-small", Serves: catalog.ServesEmbedding}, {ID: "text-embedding-3-large", Serves: catalog.ServesEmbedding},
		{ID: "bge-reranker", Serves: catalog.ServesRerank}, {ID: "whisper-1", Serves: catalog.ServesTranscription},
		{ID: "tts-1", Serves: catalog.ServesSpeech},
	})
	media.setVisible(mediaKey{mediaImages, "gpt-image-2"}, false)
	edit := modelEditFixture(d, ProviderInfo{media: media})
	for _, size := range [][2]int{{560, 420}, {580, 720}} {
		w, hgt := size[0], size[1]
		dark := hgt == 420
		widgets.Theme(dark)
		edit.editMedia()
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().PaddingX(26).Background(widgets.Paper).Font(widgets.Tokens.Font.En).Children(func() {
				widgets.Row(c, 66).Children(func() { widgets.Label(c, h.sheet.Title, 22, widgets.Ink).FontWeight(700) })
				widgets.Rule(c)
				widgets.ScrollPage(c, "media-sheet", func() {
					ui.Box(c).Height(20)
					h.sheet.Body(c)
				})
				widgets.Rule(c)
				widgets.Row(c, 66).Justify(ui.End).Gap(10).Children(func() {
					widgets.Button(c, "取消", false, func() {})
					widgets.Button(c, h.sheet.Submit, true, h.sheet.SubmitLocal)
				})
			})
		}, w, hgt)
		tt.SetDark(dark)
		tt.Frame()
		for _, key := range []string{"搜索模型", "全选 图像生成", "全不选 图像生成", "列出 gpt-image-2", "列出 " + long} {
			rect, ok := tt.Find(key)
			if !ok || rect.W < 20 || rect.X < 25 || rect.X+rect.W > float32(w)-25 || rect.Y < 66 || rect.Y+rect.H > float32(hgt)-66 {
				t.Fatalf("clipped %s in %v: %v", key, size, rect)
			}
		}
		if dir := os.Getenv("RELAYOUTER_PREVIEWS"); dir != "" {
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("provider-media-%d.png", w)))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
