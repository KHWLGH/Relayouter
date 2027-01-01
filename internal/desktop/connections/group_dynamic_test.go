package connections

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func saveRoutePreview(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	dir := os.Getenv("RELAYOUTER_PREVIEWS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestDynamicGroupEditorPreviewAndSave(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	const id = "adaptive"
	g := provider.Group{ID: id, Name: "日常编程", Routing: provider.Dynamic, Classifier: "first/first-model", ClassifierMore: []string{"second/shared"}, Dynamic: &provider.DynamicConfig{Goal: provider.DynamicGoalSpeed}}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	initial := cat.Stored[id]
	if !slices.Equal(initial.Match, []string{"*"}) || len(initial.Members) > 0 || len(cat.Groups[id].Members) == 0 {
		t.Fatalf("automatic pool: %+v", initial)
	}
	for _, opt := range classifierChoices(id) {
		if opt.Value == g.Ref() {
			t.Fatal("classifier can select itself")
		}
	}
	host := &providerEditorHost{t: t}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: host}
	d.Providers.Data = cat
	s := d.groupSheet(cat, id, false)
	tt := groupEditorTester(s, 560, 1600)
	tt.Frame()
	if s.Dirty() || s.Problem() != "" {
		t.Fatalf("opening changed values: %q", s.Problem())
	}
	editorClick(t, tt, "动态路由目标 质量优先")
	editorClick(t, tt, "主对话最低档位 主力")
	editorClick(t, tt, "遇到重复错误或停滞时自动升档")
	editorClick(t, tt, "向分类模型发送首张缩略图")
	if !s.Dirty() || initial.Dynamic.Goal != provider.DynamicGoalSpeed || initial.Dynamic.Floor != "" {
		t.Fatal("editing mutated original")
	}
	editorClick(t, tt, "预览草稿路由")
	if host.sheet == nil || !host.sheet.Back || host.sheet.Apply != nil {
		t.Fatal("preview lifecycle")
	}
	p := groupEditorTester(host.sheet, 560, 900)
	p.Frame()
	if !p.HasText("未保存草稿") || !p.HasText("匹配范围") {
		t.Fatal(p.Texts())
	}
	editorClick(t, p, "用近期请求试算")
	if !host.sheet.Back || host.sheet.Apply != nil {
		t.Fatal("replay should be read-only")
	}
	if !reflect.DeepEqual(initial, storedRouteGroup(t, id)) {
		t.Fatal("preview changed disk")
	}
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := storedRouteGroup(t, id)
	if len(got.Members) > 0 || !slices.Equal(got.Match, initial.Match) || got.Dynamic.EffectiveGoal() != provider.DynamicGoalQuality || got.Dynamic.EffectiveFloor() != provider.DynamicTierWorkhorse || got.Dynamic.Escalates() || !got.Dynamic.Offloads() || !got.ClassifyImage || !slices.Equal(got.Classifiers(), g.Classifiers()) {
		t.Fatalf("bad save: %+v", got)
	}
	d.previewGroup(got, id, true)
	view := groupEditorTester(host.sheet, 560, 840)
	view.Frame()
	if !view.HasText("模型分层") {
		t.Fatal(view.Texts())
	}
	saveRoutePreview(t, "routing-preview", view)
	saveRoutePreview(t, "routing-editor", tt)
	route := provider.Rotate
	d.editGroupStrategy(id, &route)
	if !host.sheet.Dirty() || !reflect.DeepEqual(got, storedRouteGroup(t, id)) {
		t.Fatal("quick change was not staged")
	}
}

func TestDynamicValidationAndIntentOptions(t *testing.T) {
	groupRedactionFixture(t)
	id := "sample"
	e := newGroupEditor(provider.Group{ID: id, Routing: provider.Dynamic}, &ProviderCatalog{})
	if !strings.Contains(e.validate(), "分类模型") {
		t.Fatal("missing classifier accepted")
	}
	e.group.Classifier = provider.GroupPrefix + id
	if !strings.Contains(e.validate(), "自身") {
		t.Fatal("self allowed")
	}
	e.group.Classifier = "first/shared"
	e.group.Effort = provider.EffortAuto
	e.group.Routing = provider.Ordered
	e.setMembers([]string{"first/shared", "second/shared"})
	for _, bad := range []string{"-1", "1.1", "NaN", "Inf", "not a number"} {
		e.options.confidence = bad
		if e.validate() == "" {
			t.Fatalf("accepted %q", bad)
		}
	}
	e.options.confidence = "0"
	e.options.prompt = strings.Repeat("字", provider.MaxClassifyPrompt+1)
	if e.validate() == "" {
		t.Fatal("oversized prompt")
	}
	e.options.prompt = "按用户问题判断"
	draft, err := e.proposal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saveGroup(provider.Group{}, draft, false); err != nil {
		t.Fatal(err)
	}
	got := storedRouteGroup(t, id)
	if got.IntentSure == nil || *got.IntentSure != 0 || got.ClassifyPrompt != e.options.prompt || got.Effort != provider.EffortAuto {
		t.Fatal("options not persisted")
	}
}

func TestGroupBrowserAndPlanPrivacy(t *testing.T) {
	v := groupBrowser{page: 10}
	text := func(i int) string { return fmt.Sprintf("source/M%04d", i) }
	if matches := v.indexes(25, text); v.page != 2 || len(matches) != 25 {
		t.Fatal("page not clamped")
	}
	v.query = "m0019"
	if matches := v.indexes(25, text); v.page != 0 || !slices.Equal(matches, []int{19}) {
		t.Fatal(matches)
	}
	numbers := map[planSource]int{}
	first := gateway.Weighed{Provider: "p", Model: "m", Kind: "key", Who: "private key", ID: "private", User: "private"}
	second := first
	second.ID = "private2"
	g := provider.Group{}
	g.SetMemberEffortMap("p/m", map[string]string{"high": "xhigh"})
	plan := planLines([]gateway.PlanRow{{Weighed: first, Member: "p/m", Share: .5}, {Paused: true}, {Weighed: second, Member: "p/m#private"}}, false, g, numbers)
	out := planLines([]gateway.PlanRow{{Weighed: second, Paused: true}}, true, g, numbers)
	if !strings.Contains(plan[0].note, "high → xhigh") || !strings.Contains(plan[0].title, "密钥 1") || !strings.Contains(plan[2].title, "密钥 2") || out[0].title != plan[2].title {
		t.Fatal(plan, out)
	}
	if strings.Contains(fmt.Sprint(plan), "private") || !strings.Contains(plan[0].note, "50.0%") || plan[1].note != "被规则暂停" {
		t.Fatal(plan)
	}
	if slices.ContainsFunc(widgets.Routes, func(n widgets.NamedValue) bool { return n.Value == provider.Dynamic }) {
		t.Fatal("group-only strategy offered to providers")
	}
}

func TestGroupRuleReplay(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	g, err := provider.CheckGroup(provider.Group{ID: "replay", Members: []string{"first/shared", "second/shared"}, Rules: []provider.Rule{{Use: "second/shared", Tokens: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	g = provider.AsRead(g)
	r := gateway.Replay(g, provider.MembersOf(g), []gateway.Route{{Rule: &gateway.RuleHit{Tokens: 150}}, {Rule: &gateway.RuleHit{Tokens: 50}}})
	if r.Requests != 2 || r.Fallback != 1 || len(r.Members) != 1 || r.Members[0].Member != "second/shared" {
		t.Fatalf("replay: %+v", r)
	}
	tt := groupEditorTester(replaySheet(g.Ref(), r), 560, 720)
	tt.Frame()
	if !tt.HasText("second/shared") || !tt.HasText("按策略分配") {
		t.Fatal(tt.Texts())
	}
}

func TestGroupTemplatesCreateAndFollow(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	host := &providerEditorHost{t: t}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: host}
	d.OpenGroupTemplates()
	tt := groupEditorTester(host.sheet, 560, 820)
	tt.Frame()
	saveRoutePreview(t, "routing-templates", tt)
	var bottom float32
	for _, kind := range provider.TemplateKinds {
		r, ok := tt.Find("预览模板 " + routeTemplates[kind].title)
		if !ok || r.Y < bottom || r.H < 48 {
			t.Fatal("template missing or overlapped", kind, r)
		}
		bottom = r.Y + r.H
	}
	editorClick(t, tt, "预览模板 动态路由")
	s := host.sheet
	if !s.Back || s.Apply == nil {
		t.Fatal("no confirmation")
	}
	if gs, err := provider.StoredGroups(); err != nil || len(gs) != 0 {
		t.Fatal("templates changed the catalog before submit", err)
	}
	id, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.Apply(t.Context())
	if err != nil || next == id {
		t.Fatal("second template replaced the first", next, err)
	}
	g := storedRouteGroup(t, id)
	if g.Template != provider.TemplateDynamic || len(g.Members) != 0 || len(g.Match) != 1 {
		t.Fatalf("template not followed: %+v", g)
	}
	live := groupByID(provider.Groups(), id)
	seed := groupEditSeed(g, live)
	if len(live.Matched) == 0 || len(seed.Members) != 0 || len(seed.Matched) != 0 {
		t.Fatal("draft froze the automatic pool")
	}
	seed.Note = "保留自动更新"
	if _, err := saveGroup(g, seed, true); err != nil {
		t.Fatal(err)
	}
	if storedRouteGroup(t, id).Template != provider.TemplateDynamic {
		t.Fatal("note broke template")
	}
}
