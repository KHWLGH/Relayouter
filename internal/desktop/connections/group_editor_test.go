package connections

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestGroupFormChangesAreStaged(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	const a, b = "first/first-model", "second/second-model"
	g := provider.Group{ID: "draft", Routing: provider.Weighted, Members: []string{a, b}, Pick: b, FirstToken: 15, Patience: 24, WaitFull: true}
	g.SetMemberWeight(b, 2.5)
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	initial := cat.Stored[g.ID]
	host := &providerEditorHost{t: t}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: host}
	s := d.groupSheet(cat, g.ID, false)
	tt := groupEditorTester(s, 560, 950)
	if s.Dirty() || s.Problem() != "" {
		t.Fatal("opening altered draft", s.Problem())
	}
	changeCredentialField(t, tt, "权重 "+a, "-5")
	if s.Problem() == "" {
		t.Fatal("negative weight not rejected")
	}
	changeCredentialField(t, tt, "权重 "+a, "1.5")
	editorClick(t, tt, "上移成员 "+b)
	editorClick(t, tt, "只列出路由组，隐藏成员模型")
	editorClick(t, tt, "编辑条件规则 0 条")
	editorClick(t, tt, "添加规则")
	rule := host.sheet
	if rule == nil || !rule.Back || !rule.Resume || !rule.Transient || rule.Problem() == "" {
		t.Fatal("invalid child lifecycle")
	}
	rt := groupEditorTester(rule, 560, 1100)
	changeCredentialField(t, rt, "Token 至少", "200k")
	editorClick(t, rt, "限定时段")
	editorClick(t, rt, "星期一")
	editorClick(t, rt, "添加条件")
	changeCredentialField(t, rt, "条件值 1", "查找")
	if rule.Problem() != "" || !rule.Dirty() {
		t.Fatalf("bad rule draft: %s", rule.Problem())
	}
	res, err := rule.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rule.Success(res)
	tt.Frame()
	if !s.Dirty() || s.Problem() != "" || !tt.HasText("200000") {
		t.Fatalf("missing staged rule %q %v", s.Problem(), tt.Texts())
	}
	if !reflect.DeepEqual(initial, storedRouteGroup(t, g.ID)) || initial.Members[0] != a || initial.MemberWeight(a) != 1 {
		t.Fatal("staging mutated the catalog or saved group")
	}
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved := storedRouteGroup(t, g.ID)
	if !slices.Equal(saved.Members, []string{b, a}) || saved.MemberWeight(a) != 1.5 || saved.MemberWeight(b) != 2.5 || saved.Pick != b || saved.FirstToken != 15 || saved.Patience != 24 || !saved.WaitFull || !saved.Unlists {
		t.Fatal("ordering, weights or advanced options changed", saved)
	}
	if len(saved.Rules) != 1 || saved.Rules[0].Use != b || saved.Rules[0].Tokens != 200000 || !slices.Equal(saved.Rules[0].Time.Days, []string{"mon"}) || saved.Rules[0].Where[0].Value != "查找" {
		t.Fatal("bad saved rule", saved.Rules)
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale save succeeded", err)
	}
}

func TestGroupAdvancedControls(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	s := d.groupSheet(cat, "", false)
	tt := groupEditorTester(s, 560, 1500)
	changeCredentialField(t, tt, "名称", "模式")
	changeCredentialField(t, tt, "路由组 ID", "pool")
	editorClick(t, tt, "高级设置")
	changeCredentialField(t, tt, "匹配模式", "first/*")
	changeCredentialField(t, tt, "排除模型或模式", "first/shared")
	editorClick(t, tt, "首个词元超时 不限时")
	editorClick(t, tt, "成员繁忙等待 自定义")
	changeCredentialField(t, tt, "成员繁忙等待秒数", "241")
	if !strings.Contains(s.Problem(), "240") {
		t.Fatal(s.Problem())
	}
	changeCredentialField(t, tt, "成员繁忙等待秒数", "22")
	editorClick(t, tt, "达到并发或频率上限时优先排队")
	editorClick(t, tt, "触发限流后 保留位置")
	if s.Problem() != "" {
		t.Fatal(s.Problem())
	}
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved := storedRouteGroup(t, "pool")
	if saved.FirstToken != provider.FirstTokenWait || saved.Patience != 22 || !saved.WaitFull || !saved.NoSink || !slices.Equal(saved.Match, []string{"first/*"}) || !slices.Equal(saved.Exclude, []string{"first/shared"}) || len(saved.Members) != 0 {
		t.Fatal(saved)
	}
}

func TestGroupReselectPrimaryKeepsBackupOrder(t *testing.T) {
	widgets.LoadDesign()
	const a, b = "first/shared", "second/shared"
	g := provider.Group{ID: "pool", Members: []string{a, b}, Classifier: a, ClassifierMore: []string{b}, Rules: []provider.Rule{{Use: a, Images: true, More: []string{b}}}}
	e := newGroupEditor(g, &ProviderCatalog{})
	for _, id := range []string{b, "", a} {
		e.group.Classifier = id
		snapshot, err := e.proposal()
		if err != nil {
			t.Fatal(err)
		}
		if id == a && !slices.Equal(snapshot.ClassifierMore, []string{b}) || id != a && len(snapshot.ClassifierMore) > 0 {
			t.Fatal(snapshot.Classifiers())
		}
	}
	s := ruleSheet(g, g.Members, 0, func(rules []provider.Rule) { e.group.Rules = rules })
	tt := groupEditorTester(s, 560, 950)
	for _, id := range []string{b, a} {
		editorClick(t, tt, "使用成员")
		editorClick(t, tt, "选择使用成员 "+id)
	}
	if s.Dirty() {
		t.Fatal("reselecting primary changed backups")
	}
	result, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Success(result)
	if !reflect.DeepEqual(e.group, g) {
		t.Fatal("reselecting a primary discarded its fallback", e.group)
	}
}

func TestGroupRemovedFallback(t *testing.T) {
	widgets.LoadDesign()
	const a, b = "first/shared", "second/shared"
	g := provider.Group{ID: "pool", Members: []string{a, b}, Rules: []provider.Rule{{Use: a, Images: true, More: []string{b}}}}
	e := newGroupEditor(g, &ProviderCatalog{})
	e.setMembers([]string{a})
	if !strings.Contains(e.validate(), "第 1 条规则") {
		t.Fatal("missing reference not reported")
	}
	child := ruleSheet(e.group, e.targets(), 0, func(rules []provider.Rule) { e.group.Rules = rules })
	tt := groupEditorTester(child, 560, 1160)
	editorClick(t, tt, "移除后备成员 "+b)
	result, err := child.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	child.Success(result)
	got, err := e.proposal()
	if err != nil || len(got.Rules[0].More) != 0 || len(g.Rules[0].More) != 1 {
		t.Fatal("removed fallback could not be repaired", err)
	}
}

func TestRouteRuleRoundTrip(t *testing.T) {
	r := provider.Rule{Use: "first/shared", Pause: true, After: &provider.PauseAfter{Tokens: 1000000, CacheReads: true},
		Time:    &provider.TimeWindow{From: "22:00", To: "06:00", Days: []string{"mon", "sun"}, Zone: "Asia/Shanghai"},
		Folders: []string{"C:/code,notes"}, Where: []provider.Cond{{Field: "agent", Op: "not", Value: "codex"}}}
	draft := draftRule(r)
	value, err := draft.value()
	if err != nil || !reflect.DeepEqual(r, value) {
		t.Fatal(value, err)
	}
	data, err := json.Marshal([]provider.Rule{r})
	if err != nil {
		t.Fatal(err)
	}
	out, err := parseRuleJSON(string(data))
	if err != nil || len(out) != 1 || !reflect.DeepEqual(out[0], r) {
		t.Fatal(string(data), out, err)
	}
	for _, text := range []string{"", "null", "[] []", "[null]", strings.Replace(string(data), "cacheReads", "caughtReads", 1),
		strings.Replace(string(data), "use", "using", 1)} {
		if _, err := parseRuleJSON(text); err == nil {
			t.Fatal("invalid json accepted", text)
		}
	}
	draft.after = "1.5m"
	value, err = draft.value()
	if err != nil || value.After.Tokens != 1500000 || r.After.Tokens != 1000000 {
		t.Fatal("bad pause amount", err)
	}
	draft.window.From = "25:00"
	if _, err := draft.value(); err == nil {
		t.Fatal("invalid time")
	}
}

func TestGroupMemberPickerOmitsCycles(t *testing.T) {
	cat := &ProviderCatalog{Groups: map[string]provider.Group{}}
	for _, id := range []string{"first", "parent", "ancestor", "extra", "other"} {
		g := provider.Group{ID: id}
		if id == "parent" {
			g.Members = []string{provider.GroupPrefix + "first"}
		}
		if id == "ancestor" {
			g.Members = []string{provider.GroupPrefix + "parent"}
		}
		cat.Groups[id] = g
		cat.GroupItems = append(cat.GroupItems, widgets.Item{ID: id})
	}
	got := memberRows(cat, "first", []string{provider.GroupPrefix + "extra"})
	if len(got) != 1 || got[0].Value != provider.GroupPrefix+"other" {
		t.Fatal("existing or cyclic option", got)
	}
}
