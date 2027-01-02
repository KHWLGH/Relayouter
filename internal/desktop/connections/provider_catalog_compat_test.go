package connections

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Read a directory written by Magpie, including models outside the provider's
// offer. Looking at it must not turn inferred selections into explicit picks.
func TestProviderCatalogMagpieCompatibility(t *testing.T) {
	models := []catalog.Model{{ID: "series-1", Images: true}, {ID: "series-2", Free: true}}
	for i := 1; i <= 50; i++ {
		models = append(models, catalog.Model{ID: fmt.Sprintf("fixture-%db", i)})
	}
	for _, tc := range []struct {
		name   string
		config provider.Provider
		served int
	}{
		{"default", provider.Provider{}, 24},
		{"latest", provider.Provider{BestInFamily: true}, 48},
		{"free", provider.Provider{FreeOnly: true}, 1},
		{"rules", provider.Provider{Match: []string{"series-*"}, AutoInclude: []string{"fixture-*"}}, 2},
		{"empty match", provider.Provider{Match: []string{"absent-*"}}, 0},
		{"extra key model", provider.Provider{Models: []string{"series-1"}, AccountAdded: map[string][]string{provider.KeyID("synthetic-key"): {"key-only"}}}, 2},
		{"usage only", provider.Provider{NoModels: true}, 0},
		{"new since select all", provider.Provider{Models: []string{"series-1", "series-2"}}, len(models)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testenv.IsolateAccounts(t)
			p := tc.config
			p.ID, p.Name, p.Key, p.Chat = "sample", "Sample", "synthetic-key", "http://127.0.0.1:1/v1"
			p.RefreshEvery = "off"
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			if slices.Equal(p.Models, []string{"series-1", "series-2"}) {
				if err := catalog.SaveLive(p.ID, p.Chat, models[:2]); err != nil {
					t.Fatal(err)
				}
				if err := provider.SavePicks(p); err != nil {
					t.Fatal(err)
				}
			}
			if err := catalog.SaveLive(p.ID, p.Chat, models); err != nil {
				t.Fatal(err)
			}
			if err := settings.Edit(func(s *settings.Settings) error {
				s.ModelNames = map[string]string{p.ID + "/fixture-50b": "Custom label"}
				s.ModelImages = map[string]bool{p.ID + "/series-1": false, p.ID + "/series-2": true}
				s.ModelEffortOverrides = map[string][]string{p.ID + "/series-2": {"low", "high"}}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			live, err := provider.Find(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := live.Listing()
			if len(want.Exposed) != tc.served {
				t.Fatalf("Magpie exposes %d, want %d", len(want.Exposed), tc.served)
			}
			for _, path := range []string{provider.Path(), settings.Path(), catalog.LivePath(p.ID)} {
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
						t.Errorf("browsing changed %s (%v)", path, err)
					}
				}()
			}
			cat, err := ReadProviders(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			info := cat.Sources[p.ID]
			for _, query := range []string{"Custom label", "sample/fixture-50b"} {
				if got := modelIDs(info.modelsIn(query, "")); !slices.Equal(got, []string{"fixture-50b"}) {
					t.Errorf("query %q returned %v", query, got)
				}
			}
			// The category searches the full directory, even when Magpie caps
			// the automatic selection at 48 or the provider exposes no models.
			if got := modelIDs(info.modelsIn("", "latest")); len(got) != len(live.BestOf(want.Available)) || !slices.Contains(got, "fixture-50b") {
				t.Errorf("latest category incomplete: %v", got)
			}
			for _, filter := range []string{"free", "images", "latest,free,images,reasoning"} {
				if got := modelIDs(info.modelsIn("series", filter)); !slices.Equal(got, []string{"series-2"}) {
					t.Errorf("category %q returned %v", filter, got)
				}
			}
			if got := info.modelsIn("", ""); !slices.EqualFunc(got, want.Available, func(m widgets.Item, w catalog.Model) bool { return m.ID == w.ID }) {
				t.Error("search changed the directory or vendor order")
			}
			if !slices.EqualFunc(info.Models, want.Exposed, func(m widgets.Item, w catalog.Model) bool { return m.ID == w.ID && info.Allowed[m.ID] }) {
				t.Error("provider selection differs from Magpie")
			}
		})
	}
}

type catalogClickHost struct {
	*providerEditorHost
	finish func()
}

func (h *catalogClickHost) WriteProviderModels(apply func() error, done func(bool)) {
	if h.finish != nil {
		h.t.Fatal("overlapping model writes")
	}
	h.finish = func() {
		h.finish = nil
		h.providerEditorHost.WriteProviderModels(apply, done)
	}
}

func checkModelMatches(t *testing.T, tt *ui.Tester, n int) {
	t.Helper()
	want := fmt.Sprintf("匹配 %d 个", n)
	filter, ok := tt.Access("分类")
	if !ok || filter.Description != "分类 · "+want || tt.HasText(want) {
		t.Fatalf("expected %q only in the filter tip, got %q and %v", want, filter.Description, tt.Texts())
	}
}

func TestProviderCatalogRecentBatches(t *testing.T) {
	const endpoint = "http://127.0.0.1:1"
	read := modelFixture(t, endpoint, []string{"alpha"}, nil)
	id := read().ID
	synctest.Test(t, func(t *testing.T) {
		models := []catalog.Model{{ID: "alpha"}, {ID: "beta"}, {ID: "gamma"}}
		save := func(n int) {
			t.Helper()
			if err := catalog.SaveLive(id, endpoint+"/v1", models[:n]); err != nil {
				t.Fatal(err)
			}
		}
		check := func(total int, want ...string) {
			t.Helper()
			info := read()
			if got := modelIDs(info.modelsIn("", "fresh")); len(info.AllModels) != total || !slices.Equal(got, want) {
				t.Fatalf("catalog has %d models, recent %v, want %d and %v", len(info.AllModels), got, total, want)
			}
		}
		// Magpie treats identical first-seen timestamps as a single batch.
		save(1)
		save(2)
		check(2)
		time.Sleep(time.Second)
		save(3)
		check(3, "gamma")
		time.Sleep(provider.RecentFor - time.Second)
		check(3, "gamma")
		time.Sleep(time.Second)
		check(3)
	})
}

func TestProviderCatalogConsecutiveClicks(t *testing.T) {
	widgets.LoadDesign()
	const endpoint = "http://127.0.0.1:1"
	read := modelFixture(t, endpoint, []string{"alpha"}, nil)
	id := read().ID
	models := []catalog.Model{{ID: "alpha"}, {ID: "beta"}, {ID: "gamma"}, {ID: "delta"}}
	// Seed the original batch at synctest's epoch. The second batch and
	// all provider edits use the real clock, regardless of its resolution.
	synctest.Test(t, func(t *testing.T) {
		if err := catalog.SaveLive(id, endpoint+"/v1", models[:1]); err != nil {
			t.Fatal(err)
		}
	})
	if err := catalog.SaveLive(id, endpoint+"/v1", models); err != nil {
		t.Fatal(err)
	}
	h := &catalogClickHost{providerEditorHost: &providerEditorHost{t: t}}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 820}}
	d.Providers.Data = &ProviderCatalog{Sources: map[string]ProviderInfo{id: read()}}
	tt := ui.NewTester(func(c *ui.Context) {
		d.Saving = h.finish != nil
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.providerModels(c, d.Providers.Data.Sources[id]) })
	}, 620, 440)
	clickModelControl(t, tt, "分类")
	clickModelControl(t, tt, "近 7 天新增")
	clickModelControl(t, tt, "分类")
	clickModelControl(t, tt, "免费模型")
	checkModelMatches(t, tt, 0)
	clickModelControl(t, tt, "分类")
	clickModelControl(t, tt, "免费模型")
	checkModelMatches(t, tt, 3)
	if tt.HasText("提供 alpha") || h.finish != nil {
		t.Fatal("browsing should only filter", tt.Texts())
	}
	position := func() [2]float32 {
		r, ok := tt.Find("提供 delta")
		if !ok {
			t.Fatal("unrelated result vanished", tt.Texts())
		}
		return [2]float32{r.X, r.Y}
	}
	before := position()
	for _, name := range []string{"beta", "gamma"} {
		clickModelControl(t, tt, "提供 "+name)
		if h.finish == nil || !d.activeModels.draft.view.Allowed[name] || position() != before {
			t.Fatal("optimistic selection moved or blocked the next click", name, tt.Texts())
		}
	}
	h.finish()
	tt.Frame()
	checkModelMatches(t, tt, 3)
	if position() != before {
		t.Fatal("saving removed matches or moved the next target", tt.Texts())
	}
	if got := read().picks; h.finish != nil || !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
		t.Fatal("unexpected persisted selection", got)
	}
	d.resetProviderDetail(id)
	tt.Frame()
	if pinned := d.activeModels.chips.pinned; len(pinned) != 3 || pinned["delta"] {
		t.Fatal("reopening did not repin the new selection", pinned)
	}
}

func TestProviderCatalogMediaEntry(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	for _, creating := range []bool{false, true} {
		for _, chat := range []bool{false, true} {
			p := ProviderInfo{Mode: "none"}
			p.media = providerMedia{}.refreshed(&provider.Provider{}, []catalog.Model{{ID: "image", Draws: true}})
			if chat {
				p.AllModels = []widgets.Item{{ID: "text"}}
			}
			h := &providerEditorHost{t: t}
			d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
			e := mountedModelEditor(&d, p)
			e.width = 296
			if creating {
				e.creating = newProviderEditor(&provider.Provider{})
				e.creating.modelPanel = e.providerModelPanel
				e.form = &core.Sheet{Title: "添加供应商"}
			}
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().Children(func() { e.view(c) })
			}, 296, 280)
			if !tt.HasText("模型范围 · 仅看用量") {
				t.Fatal("missing current mode", tt.Texts())
			}
			const label = "非聊天模型 (1)"
			if _, footer := tt.Find("非聊天模型"); footer || tt.HasText(label) == chat {
				t.Fatalf("chat=%t, creating=%t: only media-only providers need a direct button, got %v", chat, creating, tt.Texts())
			}
			if chat {
				clickModelControl(t, tt, "模型批量操作")
			}
			clickModelControl(t, tt, label)
			if h.sheet == nil || h.sheet.Title != "非聊天模型" {
				t.Fatal("media controls failed to open")
			}
		}
	}
}
