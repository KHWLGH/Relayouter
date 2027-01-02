package connections

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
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

func TestModelIDMoveRemembersAgentAlias(t *testing.T) {
	read := isolatedAgentCatalog(t)
	rename := func(from, to string) *core.Sheet {
		t.Helper()
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_, s := renameSheet(t, cat.Sources["localtest"], from, to)
		return s
	}
	pick := func(ref string) {
		t.Helper()
		a := read().Agents["claude"]
		for _, option := range a.Options["model"] {
			if option.Ref == ref {
				if err := a.SaveChoice(a.Primary(), option.Value); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatal("missing option", ref)
	}
	applyModelSheet(t, rename("demo", "temporary"))
	pick("localtest/temporary")
	stale := rename("temporary", "final")
	pick("localtest/other")
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("changed clients must be reviewed", err)
	}
	pick("localtest/temporary")
	for _, step := range []struct{ from, input, want string }{{"temporary", "final", "final"}, {"final", "", "demo"}} {
		s := rename(step.from, step.input)
		if got := applyModelSheet(t, s); got != step.want {
			t.Fatal(got)
		}
		a := read().Agents["claude"]
		ref := a.Primary().Note
		p, model, ok := provider.Resolve(ref)
		if ref != "localtest/"+step.want || !ok || provider.UpstreamName(p, model) != "demo" {
			t.Fatal("stale agent alias", ref)
		}
	}
}

func TestModelIDMoveRejectsHistoricalRefs(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	p := read()
	source, target := p.ID+"/old", p.ID+"/taken"
	if err := provider.RestoreGroups([]provider.Group{{
		ID: "pool", Members: []string{source, target}, Off: []string{target},
		Weights: map[string]int{p.ID + "/weighted": 3}, Rules: []provider.Rule{{Use: p.ID + "/rule"}},
	}}); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"favorites":{"synthetic-models/favorite":true},"recent":["magpie/synthetic-models/recent","synthetic-models/old"]}`)
	if err := os.WriteFile(widgets.ModelPreferencesPath(), data, 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(provider.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{"taken", "weighted", "rule", "favorite", "recent"} {
		_, s := renameSheet(t, read(), "old", next)
		if _, err := s.Apply(t.Context()); !errors.Is(err, errModelDestination) {
			t.Fatal("did not refuse occupied ID", next, err)
		}
	}
	for path, want := range map[string][]byte{provider.Path(): raw, widgets.ModelPreferencesPath(): data} {
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, want) {
			t.Fatal("collision changed stored references", err)
		}
	}
}

func TestModelIDMoveLegacyListsAndAliases(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	p := read()
	source, target := p.ID+"/old", p.ID+"/new"
	if err := settings.Edit(func(s *settings.Settings) error {
		s.HiddenModels = map[string][]string{"codex": {"magpie/" + source}}
		s.OrderedModels = map[string][]string{"codex": {"else/a", "magpie/" + source}}
		s.Fallback = []string{"else/b", source}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("add-key", access.Change{Name: "Temporary key"}); err != nil {
		t.Fatal(err)
	}
	keys, err := access.List()
	if err != nil || len(keys) != 1 {
		t.Fatal("expected a test key", err)
	}
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{source}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("aliases-key", access.Change{Key: keys[0].ID, Aliases: map[string]string{"chosen": source}}); err != nil {
		t.Fatal(err)
	}
	_, sheet := renameSheet(t, read(), "old", "new")
	applyModelSheet(t, sheet)
	cfg := settings.Ref()
	if !slices.Equal(cfg.HiddenModels["codex"], []string{"magpie/" + target}) ||
		!slices.Equal(cfg.OrderedModels["codex"], []string{"else/a", "magpie/" + target}) ||
		!slices.Equal(cfg.Fallback, []string{"else/b", target}) {
		t.Fatal("legacy references did not move", cfg.HiddenModels, cfg.OrderedModels, cfg.Fallback)
	}
	keys, err = access.List()
	if err != nil || len(keys) != 1 || keys[0].Aliases["chosen"] != target || !slices.Equal(keys[0].Models, []string{target}) {
		t.Fatal("key grant and alias did not move together", err)
	}
}

func TestModelIDMovePinnedRoute(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	id := read().ID
	from, to := id+"/old:high#k1", id+"/new:high#k1"
	if err := provider.RestoreGroups([]provider.Group{{
		ID: "pinned", Members: []string{from, "else/old"}, Fast: []string{from},
		Off: []string{from}, Rules: []provider.Rule{{Use: from}}, Weights: map[string]int{from: 7},
	}}); err != nil {
		t.Fatal(err)
	}
	_, sheet := renameSheet(t, read(), "old", "new")
	applyModelSheet(t, sheet)
	groups, err := provider.StoredGroups()
	if err != nil || len(groups) != 1 {
		t.Fatal("expected a routing group", err)
	}
	g := groups[0]
	if !slices.Equal(g.Members, []string{to, "else/old"}) || !slices.Equal(g.Off, []string{to}) ||
		!slices.Equal(g.Fast, []string{to}) || g.Weights[to] != 7 || len(g.Rules) != 1 || g.Rules[0].Use != to {
		t.Fatal("lost account or effort on routing group member", g.Members, g.Off, g.Fast, g.Weights)
	}
}

func TestModelIDMoveRestoreFromReset(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	if err := provider.SetModelName(read().ID+"/old", "My name"); err != nil {
		t.Fatal(err)
	}
	_, sheet := renameSheet(t, read(), "old", "alias")
	applyModelSheet(t, sheet)
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	e := mountedModelEditor(d, read())
	e.editModelPreferences("alias")
	parent := h.sheet
	tt := modelSheetTester(parent)
	tt.SetSize(720, 1120)
	tt.Frame()
	changeModelField(t, tt, "模型别名 alias", "pending")
	clickModelControl(t, tt, "重置单模型设置")
	if !modelSheetTester(h.sheet).HasText("请先保存或取消模型修改，再单独恢复原始 ID。") {
		t.Fatal("missing pending edit warning")
	}
	h.PromptSheet(parent)
	clickModelControl(t, tt, "撤销模型设置 alias")
	clickModelControl(t, tt, "重置单模型设置")
	clickModelControl(t, modelSheetTester(h.sheet), "单独恢复原始 ID")
	if h.sheet.Title != "模型 ID 映射" || !h.sheet.Dirty() {
		t.Fatal("expected an independent confirmation")
	}
	applyModelSheet(t, h.sheet)
	if !read().Allowed["old"] || settings.Ref().ModelNames[e.info.ID+"/old"] != "My name" {
		t.Fatal("restoring ID unexpectedly reset the other settings")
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

func TestModelIDMoveConcurrentProfileEdit(t *testing.T) {
	_ = modelFixture(t, "http://127.0.0.1:1", []string{"old"}, nil)
	path := widgets.ModelPreferencesPath()
	before := []byte(`{"recent":["provider/old"]}`)
	after := []byte(`{"recent":["provider/new"]}`)
	external := []byte(`{"recent":["another/model"]}`)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	files := []modelRefFile{{path, before, after}}
	_, err := withModelReferences(files, func() (bool, error) {
		if err := os.WriteFile(path, external, 0600); err != nil {
			t.Fatal(err)
		}
		return false, errors.New("other file failed to save")
	})
	if !errors.Is(err, core.ErrChanged) {
		t.Fatal("unreported intervening edit", err)
	}
	if _, err = withModelReferences(files, func() (bool, error) {
		t.Fatal("stale move reached provider save")
		return true, nil
	}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale references not rejected", err)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, external) {
		t.Fatal("overwrote concurrent edit", err)
	}
}
