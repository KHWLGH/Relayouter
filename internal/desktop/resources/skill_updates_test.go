package resources

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestSkillUpdateCenterScopesAndCleanup(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	for _, s := range catalog.Skills {
		s.Source = &library.Source{Kind: "git", Repo: "file:///private-fixture", Path: s.Name}
	}
	catalog.Skills[3].Gone = "2026-12-28"
	writeCatalog(t, catalog)
	d.skillChecks = []skillCheck{
		checkedSkill(catalog.Skills[0], library.SkillCheck{Name: "alpha", Status: "update", Commit: "12345678910"}),
		checkedSkill(catalog.Skills[1], library.SkillCheck{Name: "beta", Status: "current"}),
		checkedSkill(catalog.Skills[2], library.SkillCheck{Name: "gamma", Status: "update", Held: &library.HeldUpdate{Name: "gamma"}}),
	}
	lib := readCatalog(t)
	for _, manager := range []bool{false, true} {
		if manager {
			d.skillManagement(lib)
			groupTestClick(t, groupTestView(h.sheet), "技能更新")
		} else {
			d.CheckSkillUpdates()
		}
		center := h.sheet
		v := groupTestView(center)
		if !v.HasText("alpha") || v.HasText("beta") || !v.HasText("gamma") || !v.HasText(skillGone) || v.HasText("private-fixture") {
			t.Fatal("wrong default update scope", v.Texts())
		}
		groupTestClick(t, v, skillUpdate)
		picker := groupTestView(h.sheet)
		if !picker.HasText("alpha") || picker.HasText("beta") || picker.HasText("gamma") || picker.HasText("delta") {
			t.Fatal("default picker should contain only eligible updates", picker.Texts())
		}
		h.back(t)
		v = groupTestView(center)
		groupTestClick(t, v, "更新范围 全部可重取")
		if !v.HasText("beta") {
			t.Fatal("current skill hidden from retrievable sources", v.Texts())
		}
		groupTestClick(t, v, skillUpdate)
		picker = groupTestView(h.sheet)
		if !picker.HasText("alpha") || !picker.HasText("beta") || picker.HasText("gamma") || picker.HasText("delta") {
			t.Fatal("warning or gone entry offered for bulk update", picker.Texts())
		}
		h.back(t)
	}
	if _, err := lib.applyManagedSkills(t.Context(), skillUpdate, []string{"delta"}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("gone skill refetched", err)
	}
	groupTestClick(t, groupTestView(h.sheet), skillGone)
	v := groupTestView(h.sheet)
	if !v.HasText("delta") || v.HasText("alpha") {
		t.Fatal("unexpected cleanup candidates", v.Texts())
	}
	groupTestClick(t, v, "选择技能 delta")
	previewSkills(t, h)
	if !strings.Contains(strings.Join(groupTestView(h.sheet).Texts(), ""), "回收站") {
		t.Fatal("missing cleanup destination")
	}
	h.submit("确认" + skillGone)
	got := readCatalog(t)
	if !slices.ContainsFunc(got.Categories[trashKind], func(r Resource) bool { return r.Name == "delta" }) || len(got.Categories["技能"]) != 3 {
		t.Fatal("cleanup did not use recoverable removal")
	}
}

func TestSkillCheckUnconfirmedStatus(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	s := catalog.Skills[0]
	s.Source = &library.Source{Kind: "github", Repo: "example/alpha"}
	writeCatalog(t, catalog)
	d.skillChecks = []skillCheck{checkedSkill(s, library.SkillCheck{Name: s.Name, Status: "unknown", Error: "private credentials"})}
	d.CheckSkillUpdates()
	v := groupTestView(h.sheet)
	if !v.HasText("未能确认版本") || v.HasText("private credentials") {
		t.Fatal("failure hidden or leaked diagnostics", v.Texts())
	}
	groupTestClick(t, v, "更新范围 全部可重取")
	if !v.HasText("未能确认") || v.HasText("private credentials") {
		t.Fatal("missing status", v.Texts())
	}
}
