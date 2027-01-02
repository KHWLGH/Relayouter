package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderModelFiltersAndBatch(t *testing.T) {
	p := ProviderInfo{
		ID: "example", Mode: "selected", picks: []string{"manual", "hidden"}, patterns: []string{"auto-*"},
		Allowed: map[string]bool{"manual": true, "auto-a": true, "auto-b": true, "fixed": true},
		matched: map[string]bool{"auto-a": true, "auto-b": true},
		noAPI:   map[string]bool{"hidden": true}, accountAdded: map[string]bool{"fixed": true},
		fresh: map[string]bool{"more": true, "manual": true},
		free:  map[string]bool{"auto-a": true, "hidden": true, "more": true},
		modelState: &modelState{
			latest:       map[string]bool{"more": true, "fixed": true},
			reasoning:    map[string]bool{"manual": true, "fixed": true},
			presentation: map[string]modelPresentation{"manual": {images: true}, "fixed": {images: true}},
			images:       map[string]bool{"example/fixed": false, "example/more": true},
		},
	}
	for _, id := range []string{"manual", "auto-a", "auto-b", "fixed", "hidden", "more"} {
		m := widgets.Item{ID: id, Name: id}
		p.AllModels = append(p.AllModels, m)
		if p.Allowed[id] {
			p.Models = append(p.Models, m)
		}
	}
	for _, test := range []struct{ filter, query, want string }{
		{"", "example/auto-b", "auto-b"}, {"free", "AUTO", "auto-a"}, {"free", "", "auto-a,hidden,more"},
		{"latest", "", "fixed,more"}, {"fresh,free,latest", "", "more"}, {"images", "", "manual,more"},
		{"reasoning,images", "", "manual"}, {"reasoning,free", "", ""},
	} {
		shown := p.modelsIn(test.query, test.filter)
		if got := strings.Join(modelIDs(shown), ","); got != test.want {
			t.Errorf("%s/%s got %s, want %s", test.filter, test.query, got, test.want)
		}
	}
	v := modelList{filter: "free"}
	rows := v.rows(p, "m")
	if len(rows) != 1 || &rows[0] != &v.rows(p, "m")[0] {
		t.Fatal("repeated frames rebuilt the filtered rows")
	}
	next := p
	next.AllModels = slices.Clone(p.AllModels)
	next.AllModels[5].Name = "new name"
	if v.rows(next, "m")[0].Name != "new name" {
		t.Fatal("a catalog reload kept old rows")
	}
	batch := p.modelBatch(p.AllModels)
	if !slices.Equal(batch.enable, []string{"more"}) || !slices.Equal(batch.disable, []string{"manual"}) ||
		!slices.Equal(batch.test, []string{"manual", "auto-a", "auto-b", "fixed"}) {
		t.Fatalf("wrong targets: %+v", batch)
	}
	for _, id := range []string{"auto-a", "auto-b", "fixed", "hidden"} {
		if !p.fixedModel(id) {
			t.Errorf("model %q was editable despite its rule, key or missing API", id)
		}
	}
	usageOnly := ProviderInfo{Mode: "none", accountAdded: p.accountAdded}
	if got := usageOnly.modelBatch([]widgets.Item{{ID: "fixed"}, {ID: "more"}}); !slices.Equal(got.enable, []string{"more"}) {
		t.Fatalf("batch count included a model managed by its key: %+v", got)
	}
	p.modelState = nil // use synthetic picks for the editing assertions
	enabled := newProviderModelDraft(p)
	enabled.toggle(batch.enable, true)
	ids, rules := enabled.view.picks, enabled.view.patterns
	if !slices.Equal(ids, []string{"manual", "hidden", "more"}) || !slices.Equal(rules, p.patterns) {
		t.Fatal("enabling lost explicit IDs or rules", ids, rules)
	}
	disabled := newProviderModelDraft(p)
	disabled.toggle([]string{"auto-a", "manual", "fixed"}, false)
	ids, rules = disabled.view.picks, disabled.view.patterns
	if !slices.Equal(ids, []string{"hidden"}) || !slices.Equal(rules, p.patterns) {
		t.Fatal("disabling a rule match lost hidden picks or rules", ids, rules)
	}
}

func modelFixture(t *testing.T, endpoint string, picks, patterns []string) func() ProviderInfo {
	t.Helper()
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "synthetic-models", Name: "合成供应商", Chat: endpoint + "/v1",
		Key: "synthetic-provider-1234", NoBalanceProbe: true, Models: picks, Match: patterns}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	return func() ProviderInfo {
		t.Helper()
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return cat.Sources[p.ID]
	}
}

func applyModelSheet(t *testing.T, s *core.Sheet) string {
	t.Helper()
	got, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if s.Success != nil {
		s.Success(got)
	}
	return got
}

func modelEditFixture(d *Manager, p ProviderInfo) modelEditor {
	return modelEditor{Manager: d, info: p, providerModelPanel: &providerModelPanel{draft: newProviderModelDraft(p)}, search: &d.modelQuery}
}

func previewAndCommitModels(t *testing.T, d *Manager, p ProviderInfo) {
	t.Helper()
	edit := modelEditFixture(d, p)
	edit.fetch()
	s := d.Host.(*providerEditorHost).sheet
	if s.Opened == nil {
		t.Fatal("ordinary fetch required an extra confirmation")
	}
	s.Opened()
}

func TestProviderModelInputPreservesQualifiedIDs(t *testing.T) {
	const prefix = "synthetic-models/"
	read, _ := seedDraftList(t, []string{"anchor", prefix + "manual"}, nil,
		"anchor", "manual", "short", "both", prefix+"both")
	e, h := queuedEditor(t, read())
	// Exact catalog and manual IDs win. Strip at most one gateway prefix
	// and only when the remainder is a known model or an earlier input.
	e.input = prefix + "manual，" + prefix + prefix + "manual, " + prefix + "both\n" +
		prefix + "short, short, typed, " + prefix + "typed, " + prefix + "unknown"
	if err := e.addInput(); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if got := read().picks; !slices.Equal(got, []string{"anchor", prefix + "manual", prefix + "both", "short", "typed", prefix + "unknown"}) {
		t.Fatal("gateway prefix changed a real ID or duplicated a selection", got)
	}
}

func TestProviderModelBatchCommit(t *testing.T) {
	var refreshed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Method != http.MethodGet {
			t.Errorf("unexpected list request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		items := []map[string]string{{"id": "auto-a"}, {"id": "auto-b"}, {"id": "extra"}}
		if refreshed.Load() {
			items = append(items, map[string]string{"id": "new-arrival"})
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": items})
	}))
	defer server.Close()
	read := modelFixture(t, server.URL, []string{"manual"}, []string{"auto-*"})
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	previewAndCommitModels(t, &d, read())
	edit := modelEditFixture(&d, read())
	edit.input = "x，y, x\nmanual"
	if err := edit.addInput(); err != nil {
		t.Fatal(err)
	}
	if !read().Allowed["x"] || h.sheet != nil {
		t.Fatal("adding IDs did not save directly")
	}
	p := read()
	if !slices.Equal(p.picks, []string{"manual", "x", "y"}) || !p.Allowed["auto-a"] || d.modelQuery != "" {
		t.Fatal("multi-ID addition lost selection or search", p.picks, p.patterns)
	}
	edit = modelEditFixture(&d, p)
	edit.input = p.ID + "/manual"
	if err := edit.addInput(); err == nil || !slices.Equal(read().picks, p.picks) {
		t.Fatal("duplicate gateway ID accepted")
	}
	batch := func(p ProviderInfo, query, label string) (modelEditor, *queuedModelHost) {
		t.Helper()
		e, q := queuedEditor(t, p)
		*e.search = query
		tt := modelEditorTester(e)
		clickModelControl(t, tt, "模型批量操作")
		clickModelControl(t, tt, label)
		if q.sheet != nil || q.finish == nil {
			t.Fatal("batch action did not queue an autosave", label)
		}
		return e, q
	}
	e, q := batch(p, "", "启用全部 (1)")
	ctx, cancel := context.WithCancel(t.Context())
	e.Ctx = ctx
	cancel()
	if err := q.finish(); !errors.Is(err, context.Canceled) || !e.HasUnsavedModels() || read().Allowed["extra"] {
		t.Fatal("cancelled batch wrote a selection", err)
	}
	e, q = batch(p, "", "启用全部 (1)")
	refreshed.Store(true)
	previewAndCommitModels(t, &d, p)
	if err := q.finish(); !errors.Is(err, core.ErrChanged) || !e.HasUnsavedModels() || read().Allowed["extra"] {
		t.Fatal("a changed vendor list did not invalidate the queued batch", err)
	}
	p = read()
	if !slices.Equal(modelIDs(p.modelsIn("近 7 天新增", "")), []string{"new-arrival"}) ||
		!slices.Equal(modelIDs(p.modelsIn("", "fresh")), []string{"new-arrival"}) {
		t.Fatal("refresh did not mark the new vendor model", p.AllModels)
	}
	_, q = batch(p, "", "启用全部 (2)")
	q.drain()
	p = read()
	if !p.Allowed["extra"] || !p.Allowed["new-arrival"] || !slices.Equal(p.patterns, []string{"auto-*"}) {
		t.Fatal("batch enable did not preserve automatic matching")
	}
	_, q = batch(p, p.ID+"/x", "停用筛选结果 (1)")
	q.drain()
	p = read()
	if !p.Allowed["auto-a"] || p.Allowed["x"] || !p.Allowed["auto-b"] || !p.Allowed["y"] ||
		!p.Allowed["extra"] || !p.Allowed["new-arrival"] || !slices.Equal(p.patterns, []string{"auto-*"}) {
		t.Fatal("batch exclusion removed a matching rule", p.picks, p.patterns)
	}
	edit = modelEditFixture(&d, p)
	edit.draft.toggle(p.picks, false)
	if err := edit.draft.setRules(nil); err != nil {
		t.Fatal(err)
	}
	if err := edit.draft.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Mode != "none" || len(got.Models) != 0 {
		t.Fatal("removing the last selection exposed the vendor list")
	}
	// A rename can itself move a model out of a rule. It must be
	// recoverable from the unselected row without first enabling it.
	if _, _, err := provider.SetModelID(p.ID+"/extra", "renamed"); err != nil {
		t.Fatal(err)
	}
	p = read()
	widgets.LoadDesign()
	d.modelMapping(p, p.modelsIn("renamed", "")[0])
	tt := modelSheetTester(h.sheet)
	clickModelControl(t, tt, "输入本地模型 ID")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	applyModelSheet(t, h.sheet)
	if got := read(); got.Mode != "none" || len(got.modelsIn("extra", "")) != 1 {
		t.Fatal("restoring the mapping changed model availability")
	}
}

func modelSheetTester(s *core.Sheet) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).Children(func() {
			if s.FullBody != nil {
				s.FullBody(c)
			} else {
				widgets.ScrollPage(c, "模型表单", func() { s.Body(c) })
			}
		})
	}, 458, 420)
}

func clickModelControl(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(label, err, tt.Texts())
	}
	tt.Frame()
}

func TestModelPurposeAndCodexImages(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"opaque-v1"}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	m := p.Models[0]
	ref := p.ID + "/" + m.ID
	for _, option := range append(slices.Clone(outputKinds[1:]), outputKinds[0]) {
		e := mountedModelEditor(&d, read())
		e.editModelKind(m.ID)
		clickModelControl(t, modelSheetTester(h.sheet), "用途 "+option.Name)
		if settings.Ref().ModelKinds[ref] == option.Value {
			t.Fatal("a purpose change was saved before the provider")
		}
		applyModelSheet(t, h.sheet)
		if got := settings.Ref().ModelKinds[ref]; got != option.Value {
			t.Fatalf("kind %q, want %q", got, option.Value)
		}
		if err := e.draft.save(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatal("stale change", err)
		}
		if option.Value == provider.KindImage {
			row := codexImageSetting()
			if err := row.write(ref); err != nil {
				t.Fatal(err, row.options)
			}
			if err := row.write(""); !errors.Is(err, core.ErrChanged) {
				t.Fatal("stale image setting", err)
			}
			if got := codexImageSetting().value; got != ref || settings.Ref().ImageGen != "" {
				t.Fatal("independent tool target", got)
			}
		}
	}
	if err := codexImageSetting().write(ref); !errors.Is(err, core.ErrChanged) {
		t.Fatal("removed model offered", err)
	}
	for _, v := range []string{settings.CodexImagesSession, ""} {
		if err := codexImageSetting().write(v); err != nil || settings.Ref().CodexImages != v {
			t.Fatal("codex image reset", err)
		}
	}
}

func TestProviderModelSettings(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"before", "other"}, nil)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := read()
	d.modelMapping(p, p.Models[0])
	tt := modelSheetTester(h.sheet)
	clickModelControl(t, tt, "输入本地模型 ID")
	tt.Type("other")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("mapping displaced a second model", p.picks, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("after")
	if got := applyModelSheet(t, h.sheet); got != "after" || d.modelQuery != "after" {
		t.Fatal("did not follow the mapped model", got)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale ID mapping was accepted", err)
	}
	p = read()
	mapped := p.modelsIn("before", "")
	if len(mapped) != 1 || mapped[0].ID != "after" || !p.Allowed["after"] || settings.Ref().ModelIDs[p.ID+"/after"] != "before" {
		t.Fatal("original model ID was not searchable after mapping", p.AllModels)
	}
	edit := modelEditFixture(&d, p)
	edit.input = "before"
	if err := edit.addInput(); err == nil {
		t.Fatal("the original ID was added a second time beside its mapping")
	}
	d.modelMapping(p, mapped[0])
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "输入本地模型 ID")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	applyModelSheet(t, h.sheet)
	p = read()
	m := p.Models[0]
	if m.ID != "before" || p.Allowed["after"] {
		t.Fatal("clearing the mapping did not restore the original ID")
	}
	e := mountedModelEditor(&d, p)
	e.editModelPreferences(m.ID)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "图片输入 "+m.ID)
	clickModelControl(t, tt, "选择图片输入 on")
	applyModelSheet(t, h.sheet)
	if enabled, ok := provider.ImageOverride(p.ID, m.ID); !ok || !enabled {
		t.Fatal("image override missing")
	}
	if err := e.draft.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale image edit was accepted", err)
	}
	e = mountedModelEditor(&d, read())
	e.editModelPreferences(m.ID)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "图片输入 "+m.ID)
	clickModelControl(t, tt, "选择图片输入 ")
	applyModelSheet(t, h.sheet)
	if _, ok := provider.ImageOverride(p.ID, m.ID); ok {
		t.Fatal("image override survived reset")
	}
	mountedModelEditor(&d, read()).editDraftEffort(m.ID, false)
	tt = modelSheetTester(h.sheet)
	clickModelControl(t, tt, "推理等级 自选")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("empty custom levels were accepted")
	}
	clickModelControl(t, tt, "推理等级 low")
	applyModelSheet(t, h.sheet)
	ref := p.ID + "/" + m.ID
	if !slices.Equal(settings.Ref().ModelEfforts[ref], []string{"low"}) {
		t.Fatal("chosen reasoning levels missing")
	}
	for _, mode := range []string{"禁用", "自动"} {
		mountedModelEditor(&d, read()).editDraftEffort(m.ID, false)
		clickModelControl(t, modelSheetTester(h.sheet), "推理等级 "+mode)
		applyModelSheet(t, h.sheet)
		if provider.Reasonless(p.ID, m.ID) != (mode == "禁用") || len(settings.Ref().ModelEfforts[ref]) != 0 {
			t.Fatal("reasoning setting was not reset", mode)
		}
	}
}

func TestProviderModelChecks(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var req struct{ Model string }
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Errorf("unexpected test request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Model {
		case "ok":
			fmt.Fprint(w, `{"model":"ok","choices":[{"message":{"role":"assistant","content":"yes"},"finish_reason":"stop"}]}`)
		case "bad":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"message":"private-echo"}}`)
		default:
			t.Errorf("tested excluded model %s", req.Model)
		}
	}))
	defer server.Close()
	read := modelFixture(t, server.URL, []string{"ok", "bad", "disabled", "untested"}, nil)
	if err := provider.SetDisabledModels([]string{"synthetic-models/disabled"}); err != nil {
		t.Fatal(err)
	}
	p := read()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	widgets.LoadDesign()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.checkModelsOn(ctx, []string{"ok"}, ""); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled a batch before sending", err)
	}
	d.testProviderModels(p, []string{"ok", "bad", "disabled"})
	if requests.Load() != 0 || h.sheet.SubmitLocal == nil {
		t.Fatal("test started before confirmation")
	}
	h.sheet.SubmitLocal()
	tt := modelSheetTester(h.sheet)
	if !tt.HasText("可用 1   失败 1   跳过 1") || strings.Contains(strings.Join(tt.Texts(), " "), "private-echo") {
		t.Fatal("wrong results or a raw provider error", tt.Texts())
	}
	clickModelControl(t, tt, "仅看失败模型")
	if tt.HasText("ok") || tt.HasText("disabled") || !tt.HasText("bad") {
		t.Fatal("result filter did not narrow the list")
	}
	clickModelControl(t, tt, "停用失败模型 (1)")
	if !read().Allowed["bad"] || h.sheet.Submit != "停用" {
		t.Fatal("a failed request disabled a model without review")
	}
	applyModelSheet(t, h.sheet)
	if got := read(); got.Allowed["bad"] || !got.Allowed["ok"] || !got.Allowed["untested"] || !got.Allowed["disabled"] {
		t.Fatal("disabling the failed model affected other picks", got.picks)
	}
	before := requests.Load()
	if _, err := p.checkModelsOn(t.Context(), []string{"bad"}, ""); !errors.Is(err, core.ErrChanged) || requests.Load() != before {
		t.Fatal("a stale batch sent a test request", err)
	}
	p = read()
	results := d.modelResults(p, []modelCheck{{id: "ok", failed: true}}, nil)
	other := d.modelPanel(ProviderInfo{ID: "other"})
	clickModelControl(t, modelSheetTester(results), "停用失败模型 (1)")
	if d.activeModels != other || len(other.tests) != 0 {
		t.Fatal("late test results leaked into another provider")
	}
	live, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Chat = server.URL + "/changed"
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || !read().Allowed["ok"] {
		t.Fatal("a stale confirmation changed a replacement endpoint", err)
	}
}

func showTestChip(c *ui.Context, d *Manager, p ProviderInfo, m widgets.Item, width float32) {
	modelEditFixture(d, p).chip(c, chipModel{item: m, label: m.Name, width: width})
}

func TestProviderModelNarrowRow(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	m := widgets.Item{ID: "vendor/" + strings.Repeat("long-model-", 14) + "202612", Note: "128k 上下文"}
	m.Name = m.ID
	p := ProviderInfo{ID: "local", Ready: true, Mode: "selected", AllModels: []widgets.Item{m}, Allowed: map[string]bool{m.ID: true}}
	edit := modelEditFixture(&d, p)
	edit.width = 296
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { edit.renderChips(c, edit.draft.view.AllModels) })
	}, 296, 280)
	row, ok := tt.AccessByRole(ui.RoleButton, "提供 "+m.ID)
	if !ok || row.Bounds.W > 296 || row.Bounds.H > 40 || !strings.Contains(row.Description, m.ID) {
		t.Fatal("long ID missing or clipped", row)
	}
	clickModelControl(t, tt, "模型操作 "+m.ID)
	if !tt.HasText("查看模型请求") {
		t.Fatal("missing request action in the narrow menu")
	}
}

func TestProviderModelLayout(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	defer widgets.Theme(false)
	p := ProviderInfo{ID: "local", Name: "合成供应商", Host: "localhost", Mode: "selected", Ready: true, Allowed: map[string]bool{}}
	for i := range 1000 {
		id := fmt.Sprintf("model-%04d", i)
		m := widgets.Item{ID: id, Name: id, Note: "128k 上下文，8k 输出"}
		p.AllModels = append(p.AllModels, m)
		if i%2 == 0 {
			p.Models = append(p.Models, m)
			p.picks = append(p.picks, id)
			p.Allowed[id] = true
		}
	}
	for _, size := range [][2]int{{490, 420}, {560, 420}, {660, 600}, {1280, 760}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/dark=%t", size[0], size[1], dark), func(t *testing.T) {
				widgets.Theme(dark)
				h := &credentialHost{}
				d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), Section: "03-Providers"}, ProviderTab: "可用模型"}
				d.Providers.Data = &ProviderCatalog{Items: []widgets.Item{{ID: p.ID, Name: p.Name}}, Sources: map[string]ProviderInfo{p.ID: p}}
				d.ProviderMenu.Selected = p.ID
				d.modelQuery = "model-00"
				padding := float32(12)
				if size[0] > 1000 {
					padding = 92
				}
				d.ContentWidth = float32(size[0]) - 2*padding
				tt := ui.NewTester(func(c *ui.Context) {
					c.SetTheme(widgets.WindowTheme)
					ui.Column(c).Fill().PaddingX(padding).PaddingTop(116).Children(func() {
						d.ProviderView(c, d.Providers.Data)
					})
				}, size[0], size[1])
				if dark {
					tt.SetScale(2)
				}
				for _, row := range [][]string{
					{"模型查找", "拉取模型", "模型批量操作"},
					{"清除模型搜索", "分类"},
					{"提供 model-0000"}, {"模型 ID", "模型设置"},
				} {
					var right float32
					for _, label := range row {
						r, ok := tt.Find(label)
						if !ok || r.W < 12 || r.X < right || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) {
							t.Fatalf("control outside the row: %s %+v, previous edge %f", label, r, right)
						}
						right = r.X + r.W
					}
				}
				field, _ := tt.Find("模型查找")
				first, _ := tt.Find("提供 model-0000")
				if first.Y-field.Y-field.H >= 28 {
					t.Fatal("a text search should not reserve a separate status row", field, first)
				}
				checkModelMatches(t, tt, 100)
				filter, _ := tt.Find("分类")
				tt.Move(filter.X+filter.W/2, filter.Y+filter.H/2)
				tt.Advance(widgets.TipDelay + time.Millisecond)
				if !tt.HasText("分类 · 匹配 100 个") {
					t.Fatal("missing search result count on hover", tt.Texts())
				}
				for _, label := range []string{"清除模型搜索", "分类"} {
					r, _ := tt.Find(label)
					if r.X < field.X+60 || r.X+r.W > field.X+field.W || r.Y < field.Y || r.Y+r.H > field.Y+field.H {
						t.Fatalf("control %s outside search field or covering its text: %+v in %+v", label, r, field)
					}
				}
				clickModelControl(t, tt, "模型批量操作")
				if !tt.HasText("启用筛选结果 (50)") || !tt.HasText("停用筛选结果 (50)") {
					t.Fatal("batch menu does not match the model search", tt.Texts())
				}
				tt.Key(0, ui.KeyEscape)
				clickModelControl(t, tt, "分类")
				clickModelControl(t, tt, "近 7 天新增")
				if _, found := tt.Find("提供 model-0000"); found || !tt.HasText("没有匹配的模型") {
					t.Fatal("category did not apply")
				}
				d.focusModels = true
				tt.Frame()
				if _, found := tt.Find("提供 model-0000"); found || !tt.Focused("模型查找") {
					t.Fatal("focusing search should leave the active category in place")
				}
				clickModelControl(t, tt, "清除筛选")
				if _, found := tt.Find("提供 model-0000"); !found || d.modelQuery != "model-00" {
					t.Fatal("clearing categories should retain the search")
				}
				clickModelControl(t, tt, "模型操作 model-0000")
				if !tt.HasText("模型 ID 映射") {
					t.Fatal("missing model mapping action")
				}
				if _, ok := tt.Find("图片输入"); !ok {
					t.Fatal("missing image input shortcut")
				}
				clickModelControl(t, tt, "协议与能力")
				for _, name := range []string{"推理等级", "最大输出"} {
					r, ok := tt.Find(name)
					if !ok || r.X < 0 || r.X+r.W > float32(size[0]) || r.Y < 0 || r.Y+r.H > float32(size[1]) {
						t.Fatal("unreachable capability", name, r)
					}
				}
			})
		}
	}
}

func TestProviderModelWorkingOnly(t *testing.T) {
	widgets.LoadDesign()
	picks := []string{"bad", "good", "skipped", "queued", "key", "unknown"}
	read, _ := seedDraftList(t, picks, []string{"rule-*"}, append(slices.Clone(picks), "rule-1", "off")...)
	live, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	live.AccountAdded = map[string][]string{provider.KeyID(live.Key): {"account"}}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	p := read()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 820}}
	panel := d.modelPanel(p)
	panel.recordTests([]modelCheck{{id: "good", failed: true}, {id: "key", key: widgets.NamedValue{Value: "one"}, failed: true}})
	results := modelSheetTester(d.modelResults(p, []modelCheck{
		{id: "bad", failed: true}, {id: "good"}, {id: "skipped", skipped: true, failed: true},
		{id: "queued", queued: true}, {id: "rule-1", failed: true}, {id: "account", failed: true}, {id: "off", failed: true},
	}, nil))
	if panel.tests["good"].failed || panel.tests["key"].failed || panel.tests["skipped"].failed || !panel.tests["bad"].failed {
		t.Fatal("unexpected per-model test results", panel.tests)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.providerModels(c, p) })
	}, 600, 480)
	clickModelControl(t, tt, "模型批量操作")
	if !tt.HasText("清除测试结果") || tt.HasText("只选可用") || tt.HasText("停用失败模型") {
		t.Error("failed models must only be disabled from the results sheet", tt.Texts())
	}
	run, ok := tt.Find("测试已选模型 (8)")
	clear, _ := tt.Find("清除测试结果")
	rules, _ := tt.Find("匹配规则")
	disable, found := tt.Find("停用全部 (6)")
	step := clear.Y - run.Y
	if !ok || !found || step <= 0 || run.Y-disable.Y <= step || rules.Y-clear.Y <= step {
		t.Error("testing and clearing results should be grouped between selection and rules", tt.Texts())
	}
	listing, ok := tt.Find("在客户端列表中")
	forget, _ := tt.Find("忘记已拉取列表")
	if !ok || forget.Y-listing.Y <= step {
		t.Error("forgetting the cache should be separate from listing settings", tt.Texts())
	}
	clickModelControl(t, results, "停用失败模型 (1)")
	if h.sheet == nil || h.sheet.Title != "停用 1 个模型" || h.sheet.Submit != "停用" || !modelSheetTester(h.sheet).HasText("bad") || !read().Allowed["bad"] {
		t.Fatal("a failed model must be reviewed before disabling")
	}
	applyModelSheet(t, h.sheet)
	if got := read(); !slices.Equal(got.picks, picks[1:]) || !got.Allowed["account"] || !got.Allowed["rule-1"] || got.Allowed["off"] {
		t.Fatal("disabling failed models altered unrelated picks", got.picks, got.Allowed)
	}
}

func TestProviderModelStopRequiresExplicitChoice(t *testing.T) {
	server, _ := testDraftServer(t, "first", "second")
	read := modelFixture(t, server.URL, nil, nil)
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	previewAndCommitModels(t, &d, read())
	p := read()
	edit := modelEditFixture(&d, p)
	edit.draft.mode("selected")
	if err := edit.draft.save(t.Context()); err == nil || len(read().Models) != 2 {
		t.Fatal("empty selection stopped a provider", err)
	}
	edit.draft.mode("listed")
	h.sheet = nil
	edit.toggleModels(modelIDs(p.Models), false)
	if h.sheet == nil || h.sheet.Title != "仅看用量" || len(read().Models) != 2 {
		t.Fatal("cleared models before review")
	}
	if _, err := h.sheet.Apply(t.Context()); err != nil || read().Mode != "none" {
		t.Fatal("explicit stop did not take effect", err)
	}
}
