package connections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderAssociationNormalization(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := &provider.Provider{ID: "router", Chat: "https://openrouter.ai/api/v1"}
	base := modelOverrides{sameAs: "original", upstream: "stale", name: "preserved", api: "responses"}
	after := base
	after.sameAs = "  example  "
	after.upstream = " DeepInfra/FP4 "
	got, err := cleanAssociation(p, "test", base, after)
	if err != nil || got.sameAs != "example" || got.upstream != "deepinfra/fp4" || got.name != base.name || got.api != base.api {
		t.Fatal(got, err)
	}
	if err := validateAssociation(p, "test", base, got); err != nil {
		t.Fatal(err)
	}
	after.sameAs, after.upstream = "test", "AUTO"
	if clean, err := cleanAssociation(p, "test", base, after); err != nil || clean.sameAs != "" || clean.upstream != "" {
		t.Fatal(clean, err)
	}
	for _, bad := range []modelOverrides{{sameAs: strings.Repeat("字", 81)}, {sameAs: "!!!"}, {upstream: "https://site.invalid"}, {upstream: "not here"}, {upstream: "a/b/c/d/e"}} {
		if err := validateAssociation(p, "id", base, bad); err == nil {
			t.Fatal("invalid association", bad)
		}
	}
	other := &provider.Provider{ID: "other", Chat: "http://127.0.0.1:1/v1"}
	if err := validateAssociation(other, "id", base, got); err == nil {
		t.Fatal("accepted an upstream for a non-OpenRouter provider")
	}
	if err := validateAssociation(other, "id", base, base); err != nil {
		t.Fatal("rejected unchanged stale upstream", err)
	}
	if err := validateAssociation(other, "id", base, modelOverrides{}); err != nil {
		t.Fatal("could not clear stale values", err)
	}
}

func TestProviderAssociationLocalCatalogAndEndpointPicker(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	path := catalog.CachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	b := []byte(`{"first":{"id":"first","name":"First","models":{"gpt-6":{"id":"gpt-6","name":"First"}}},"second":{"id":"second","name":"Second","models":{"gpt-6":{"id":"gpt-6","name":"Second","limit":{"context":128000},"cost":{"input":1,"output":4}}}}}`)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	rows, err := associationModels(t.Context())
	if err != nil || len(rows) != 1 || rows[0].Value != "gpt-6" || rows[0].Badge == "" || !strings.Contains(rows[0].Info, "$4") {
		t.Fatal("lost price or duplicate", rows, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := associationModels(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	rows = associationUpstreams([]provider.Upstream{{Slug: "DeepInfra/fp4", Name: "DeepInfra", Input: 1, Output: 4}, {Slug: "deepinfra/fp4"}, {Slug: "broken tag!"}}, "old")
	if len(rows) != 3 || !rows[0].Reset || rows[1].Value != "deepinfra/fp4" || rows[2].Value != "old" {
		t.Fatal("lost saved slug or duplicate choice", rows)
	}
	state := associationOptions{data: core.Dataset[[]widgets.ModelOption]{Data: &rows}}
	current := "old"
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Padding(10).Children(func() {
			state.field(c, &core.Runtime{}, "OpenRouter 上游", "由 OpenRouter 选择", "读取上游", &current, nil)
		})
	}, 510, 390)
	if err := tt.Click("读取上游"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("选择OpenRouter 上游 deepinfra/fp4"); err != nil || current != "deepinfra/fp4" {
		t.Fatal("picker failed", err, current, tt.Texts())
	}
}

func TestProviderAssociationOnlyEditsDraft(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"one", "two"}, nil)
	info := read()
	widgets.LoadDesign()
	host := &providerEditorHost{t: t}
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	e := modelEditFixture(&d, info)
	d.modelPanels = map[string]*providerModelPanel{info.ID: e.providerModelPanel}
	rows := preferenceRows(e.draft.view, settings.Ref(), "one")
	rows[0].value.name = "Custom alias"
	e.draft.stagePreferences(rows)
	e.editAssociation("one")
	s := host.sheet
	if s == nil {
		t.Fatal("missing association editor")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Padding(12).Children(func() { s.Body(c) })
	}, 512, 385)
	if tt.HasText("读取上游") {
		t.Fatal("non-OpenRouter upstream control")
	}
	// The field and its heading have the same accessible name.
	tt.Press(84, 75)
	tt.Release(84, 75)
	tt.Type("deepseek-v4.1-flash")
	tt.Frame()
	if !s.Dirty() {
		t.Fatal("edit not staged", tt.Texts())
	}
	if s.SubmitLocal == nil {
		t.Fatal("no submit")
	}
	s.SubmitLocal()
	change := e.draft.view.preferences["one"].after
	if change.sameAs != "deepseek-v4.1-flash" || change.name != "Custom alias" {
		t.Fatal("lost staged settings", s.Issue, change.sameAs, change.name)
	}
	if len(settings.Ref().ModelSameAs) != 0 {
		t.Fatal("saved association before draft was committed")
	}
	commitDraft(t, e.draft)
	got := settings.Ref()
	if got.ModelSameAs[info.ID+"/one"] != change.sameAs || got.ModelNames[info.ID+"/one"] != "Custom alias" || !slices.Equal(read().picks, info.picks) {
		t.Fatal("draft commit lost fields or changed model picks")
	}
}
