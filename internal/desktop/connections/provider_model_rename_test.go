package connections

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func renameSheet(t *testing.T, p ProviderInfo, id, input string) (*Manager, *core.Sheet) {
	t.Helper()
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.modelMapping(p, widgets.Item{ID: id})
	changeModelField(t, modelSheetTester(h.sheet), "输入本地模型 ID", input)
	return d, h.sheet
}

func TestModelIDMoveKeepsParkedAndHidden(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	live, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Contexts = map[string]int{"old": 5000}
	live.HiddenAPIModels = []string{"tts", "old"}
	live.HiddenDrawers = []string{"old", "hidden"}
	live.HiddenVideomakers = []string{"old"}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	all := []catalog.Model{{ID: "old"}, {ID: "other"}}
	if err := catalog.SaveLive(live.ID, live.Chat, all); err != nil {
		t.Fatal(err)
	}
	ref := live.ID + "/old"
	if err := settings.Edit(func(s *settings.Settings) error {
		cost := 0.25
		s.ModelProxies = map[string]string{ref: "direct"}
		s.ModelPrices = map[string]settings.ModelPrice{ref: {Input: &cost}}
		s.ModelHeaders = map[string]map[string]string{ref: {"X-Test": "source"}}
		s.ModelKinds = map[string]string{ref: provider.KindImage}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	start := newProviderModelDraft(read())
	start.mode("listed")
	start.selection.Previous = &modelMemory{Picks: []string{"old"}, Rules: []string{"re:^old$"}, Hand: []string{"old"}}
	commitDraft(t, start)
	for path, data := range map[string]string{
		offlineModelsFile():            `{"codex":{"hidden":["magpie/synthetic-models/old","else/old"],"picked":["synthetic-models/old"]}}`,
		widgets.ModelPreferencesPath(): `{"favorites":{"synthetic-models/old":true},"recent":["else/old","synthetic-models/old"],"extra":42}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct{ from, input, want string }{{"old", "local/new", "local/new"}, {"local/new", "", "old"}} {
		_, sheet := renameSheet(t, read(), test.from, test.input)
		if applyModelSheet(t, sheet) != test.want {
			t.Fatal("unexpected result after mapping")
		}
		p, err := provider.Find(live.ID)
		if err != nil {
			t.Fatal(err)
		}
		if p.Contexts[test.want] != 5000 || !slices.Equal(p.HiddenDrawers, []string{test.want, "hidden"}) ||
			!slices.Equal(p.HiddenAPIModels, []string{"tts", test.want}) || !slices.Equal(p.HiddenVideomakers, []string{test.want}) {
			t.Fatal("lost original visibility, order or context", p.Contexts, p.HiddenDrawers, p.HiddenAPIModels, p.HiddenVideomakers)
		}
		key := live.ID + "/" + test.want
		prefs := settings.Ref()
		if prefs.ModelHeaders[key]["X-Test"] != "source" || prefs.ModelProxies[key] != "direct" || prefs.ModelPrices[key].Input == nil || *prefs.ModelPrices[key].Input != 0.25 {
			t.Fatal("lost per-model settings")
		}
		view := read()
		d := newProviderModelDraft(view)
		d.mode("selected")
		if !slices.Equal(d.selection.Picks, []string{test.want}) {
			t.Fatal("lost parked selection", d.selection.Picks)
		}
		if prev := view.modelState.memory.Previous; prev == nil || !slices.Equal(prev.Picks, []string{test.want}) || !slices.Equal(prev.Hand, prev.Picks) || !slices.Equal(prev.Rules, []string{"re:^old$"}) {
			t.Fatal("lost previous selection or rewrote a pattern", prev)
		}
		if media := view.media.refreshed(p, all); !media.has(provider.KindImage, test.want) || media.visible(mediaKey{mediaImages, test.want}) {
			t.Fatal("refetch lost a hidden purpose", media.groups, media.hidden)
		}
		var offline map[string]offlineModels
		raw, err := os.ReadFile(offlineModelsFile())
		if err != nil || json.Unmarshal(raw, &offline) != nil || !slices.Equal(offline["codex"].Hidden, []string{"magpie/" + key, "else/old"}) || !slices.Equal(offline["codex"].Picked, []string{key}) {
			t.Fatal("offline records", string(raw), err)
		}
		var history struct {
			Favorites map[string]bool
			Recent    []string
			Extra     int
		}
		raw, err = os.ReadFile(widgets.ModelPreferencesPath())
		if err != nil || json.Unmarshal(raw, &history) != nil || !history.Favorites[key] || len(history.Favorites) != 1 || !slices.Equal(history.Recent, []string{"else/old", key}) || history.Extra != 42 {
			t.Fatal("picker records", string(raw), err)
		}
	}
	back := newProviderModelDraft(read())
	back.mode("selected")
	commitDraft(t, back)
}

func TestModelIDMoveRefusesResidualSettings(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	live, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Contexts = map[string]int{"old": 5000, "leftover": 10000}
	live.MaxImages = map[string]int{"limit": 9}
	live.HiddenDrawers = []string{"hidden"}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		cost := 0.0
		s.ModelProxies = map[string]string{live.ID + "/proxy": "direct"}
		s.ModelPrices = map[string]settings.ModelPrice{live.ID + "/price": {Input: &cost}}
		s.ModelHeaders = map[string]map[string]string{live.ID + "/headers": {"X-Test": "destination"}}
		s.ModelImages = map[string]bool{live.ID + "/image": false}
		s.AgentContexts = map[string]map[string]int{"codex": {live.ID + "/context": 4096}}
		s.DisabledModels = []string{live.ID + "/disabled"}
		s.HiddenModels = map[string][]string{"codex": {live.ID + "/hidden-agent"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(offlineModelsFile(), []byte(`{"codex":{"hidden":["magpie/synthetic-models/offline"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{"headers", "image", "leftover", "limit", "hidden", "offline", "hidden-agent", "context", "disabled", "price", "proxy"} {
		_, s := renameSheet(t, read(), "old", dst)
		if _, err := s.Apply(t.Context()); err == nil {
			t.Fatal("accepted destination with saved preferences", dst)
		}
	}
	got, err := provider.Find(live.ID)
	if err != nil || got.Contexts["old"] != 5000 || got.Contexts["leftover"] != 10000 || len(got.ModelIDs()) != 0 {
		t.Fatal("a refused mapping changed the provider", err)
	}
}

func TestModelIDMovePostSaveFailure(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	before := provider.ModelMoved
	t.Cleanup(func() { provider.ModelMoved = before })
	provider.ModelMoved = func(string, string) error { return errors.New("synthetic hook error") }
	widgets.RememberModel(read().ID + "/old")
	d, s := renameSheet(t, read(), "old", "new")
	if got := applyModelSheet(t, s); got != "new" || d.NoticeIcon != "alert" || !read().Allowed["new"] {
		t.Fatal("did not report a committed rename with a failed hook")
	}
	raw, err := os.ReadFile(widgets.ModelPreferencesPath())
	if err != nil || !bytes.Contains(raw, []byte(read().ID+"/new")) {
		t.Fatal("rolled back a committed rename", err)
	}
}

func TestModelIDMoveRollback(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	path := widgets.ModelPreferencesPath()
	raw := []byte(`{"recent":["synthetic-models/old"]}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	committed, err := withModelReferences([]modelRefFile{{path, raw, []byte("{}")}}, func() (bool, error) { return false, core.ErrChanged })
	if committed || !errors.Is(err, core.ErrChanged) {
		t.Fatal("unexpected rollback result", err)
	}
	_, s := renameSheet(t, read(), "old", "bad*id")
	if _, err := s.Apply(t.Context()); err == nil {
		t.Fatal("invalid model ID accepted")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("failed mapping changed picker data", err)
	}
	if err := os.WriteFile(offlineModelsFile(), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	_, s = renameSheet(t, read(), "old", "new")
	if _, err := s.Apply(t.Context()); err == nil || !read().Allowed["old"] {
		t.Fatal("invalid offline records were ignored")
	}
}
