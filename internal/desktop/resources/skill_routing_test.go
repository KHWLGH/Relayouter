package resources

import (
	"testing"

	"github.com/yetone/magpie/internal/library"
)

func TestSkillRouting(t *testing.T) {
	d, h, _ := skillManagerFixture(t)
	d.skillManagement(d.Shelf.Data)
	groupTestClick(t, editorView(h.sheet), "同步与路由")
	groupTestClick(t, editorView(h.sheet), "使用统一技能入口")
	h.submit("应用")
	d.skillSettings(readCatalog(t), "alpha")
	groupTestClick(t, editorView(h.sheet), "始终使用独立入口")
	h.submit("应用")
	d.skillSettings(readCatalog(t), "alpha")
	groupTestClick(t, editorView(h.sheet), "个人备注")
	enterEditorText(t, editorView(h.sheet), "备注", "review")
	h.submit("应用")
	saved, err := storedLibrary()
	if err != nil || !saved.SkillRouter || saved.Skills[0].Router != library.SkillDirect || saved.Skills[0].Note != "review" || saved.Skills[1].Router != "" {
		t.Fatal("skill-specific changes lost or written globally", err)
	}
}
