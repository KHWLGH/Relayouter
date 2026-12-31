package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func skillManagerFixture(t *testing.T) (*Library, *resourceDialog, *library.Library) {
	t.Helper()
	t.Setenv("MAGPIE_TEST_SANDBOX", t.TempDir())
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	catalog := skillGroupFixture(t)
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{Section: "Library", ContentWidth: 536}, Host: h}
	d.Shelf.Data = groupTestCatalog(t)
	return d, h, catalog
}

func TestSkillManagementAutoUpdate(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	d.OpenResourceKind("技能")
	page := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).PaddingTop(117).Children(func() { d.LibraryView(c, d.Shelf.Data) })
	}, 560, 420)
	groupTestClick(t, page, "技能选项")
	groupTestClick(t, page, "技能管理")
	if h.sheet == nil || h.sheet.Title != "技能管理" {
		t.Fatal("missing skill management panel")
	}
	manager := groupTestView(h.sheet)
	for _, duplicate := range []string{groupAssign, groupWithdraw, skillTrash, skillEnable, skillDisable, skillUpdate} {
		if manager.HasText(duplicate) {
			t.Fatal("duplicate whole-library operation", duplicate)
		}
	}
	groupTestClick(t, manager, "自动更新")
	stale := h.sheet
	catalog.Skills[0].Note = "concurrent edit"
	writeCatalog(t, catalog)
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale switch accepted", err)
	}
	// No remote sources, so enabling the real switch makes no network calls.
	for _, enable := range []bool{true, false} {
		d.skillManagement(readCatalog(t))
		groupTestClick(t, groupTestView(h.sheet), "自动更新")
		d.skillChecks = []skillCheck{{}}
		if enable {
			h.submit("开启自动更新")
		} else {
			h.submit("关闭自动更新")
		}
		saved, err := storedLibrary()
		if err != nil || saved.AutoUpdateSkills != enable || d.skillChecks != nil || h.sheet.Title != "技能操作结果" {
			t.Fatal("incorrect switch, report or cached checks", err)
		}
	}
}

func previewSkills(t *testing.T, h *resourceDialog) {
	t.Helper()
	if h.sheet.Submit != "预览操作" || h.sheet.SubmitLocal == nil {
		t.Fatal("missing preview", h.sheet.Title)
	}
	h.sheet.SubmitLocal()
	if !h.sheet.Back || h.sheet.Title != "操作预览" {
		t.Fatal("missing confirmation", h.sheet.Title, h.sheet.Issue)
	}
}

func openManagedSkillBatch(t *testing.T, d *Library, lib *ResourceLibrary, action string) {
	t.Helper()
	saved, err := lib.skillCatalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, batch := range managedSkillBatches(lib, saved, nil) {
		if batch.action == action {
			d.Host.PromptSheet(d.skillBatchSheet(lib, batch, nil, lib.applyManagedSkills))
			return
		}
	}
	t.Fatal("missing batch", action)
}

func TestSkillManagementBatchPreview(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	d.ResourceQuery = "only a page filter"
	openManagedSkillBatch(t, d, d.Shelf.Data, skillDisable)
	if !h.sheet.Transient {
		t.Fatal("selection must not refresh the shelf")
	}
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("accepted empty selection")
	}
	v := groupTestView(h.sheet)
	if v.HasText("beta") {
		t.Fatal("already disabled skill offered for disabling")
	}
	groupTestClick(t, v, "选择技能 alpha")
	groupTestClick(t, v, "筛选技能")
	v.Type("Other")
	groupTestClick(t, v, "全选匹配")
	previewSkills(t, h)
	preview := strings.Join(groupTestView(h.sheet).Texts(), " ")
	for _, part := range []string{"alpha", "gamma", "Docs", "offline", "test-a", "2 个技能"} {
		if !strings.Contains(preview, part) || h.sheet.Transient {
			t.Fatal("incomplete preview", preview)
		}
	}
	if _, err := d.Shelf.Data.current(); err != nil {
		t.Fatal("preview mutated the library", err)
	}
	h.back(t)
	if !groupTestView(h.sheet).HasText("已选 2") {
		t.Fatal("lost selection")
	}
	previewSkills(t, h)
	catalog.Skills[3].Note = "concurrent edit"
	writeCatalog(t, catalog)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale preview accepted", err)
	}
	openManagedSkillBatch(t, d, readCatalog(t), skillDisable)
	v = groupTestView(h.sheet)
	groupTestClick(t, v, "选择技能 alpha")
	groupTestClick(t, v, "选择技能 gamma")
	// The first write normalizes the later, unassigned skill's null
	// Agents to []. That representation change should not stop the batch.
	groupTestClick(t, v, "选择技能 delta")
	previewSkills(t, h)
	h.submit("确认批量禁用")
	for _, row := range readCatalog(t).Categories["技能"] {
		if !row.disabled {
			t.Fatal("incorrect local state", row.Name, row.disabled, groupTestView(h.sheet).Texts())
		}
	}
	if _, err := readCatalog(t).applyManagedSkills(t.Context(), skillEnable, []string{"alpha", "gamma", "delta"}); err != nil {
		t.Fatal(err)
	}
	for _, row := range readCatalog(t).Categories["技能"] {
		if row.disabled != (row.Name == "beta") || row.Name == "alpha" && !slices.Contains(row.Agents, "offline") {
			t.Fatal("changed unselected skill or assignment", row)
		}
	}
}

func TestSkillManagementTrashAndPartialFailure(t *testing.T) {
	d, h, _ := skillManagerFixture(t)
	openManagedSkillBatch(t, d, d.Shelf.Data, skillTrash)
	v := groupTestView(h.sheet)
	groupTestClick(t, v, "选择技能 alpha")
	groupTestClick(t, v, "选择技能 beta")
	previewSkills(t, h)
	h.submit("确认" + skillTrash)
	lib := readCatalog(t)
	if len(lib.Categories[trashKind]) != 2 || len(lib.Categories["技能"]) != 2 {
		t.Fatal("expected individually recoverable skills", groupTestView(h.sheet).Texts())
	}
	for _, r := range lib.Categories[trashKind] {
		if err := readCatalog(t).restore(r, true); err != nil {
			t.Fatal(err)
		}
	}
	lib = readCatalog(t)
	if len(lib.Categories["技能"]) != 4 || lib.Categories["技能"][0].group != "Docs" {
		t.Fatal("failed to restore group membership")
	}
	// A regular file occupying the next directory prevents only that removal.
	path := library.SkillPath("gamma")
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	message, err := lib.applyManagedSkills(t.Context(), skillTrash, []string{"alpha", "gamma", "delta"})
	if err != nil || !strings.Contains(message, "1 / 3") || !strings.Contains(message, "gamma") {
		t.Fatal("missing partial failure report", message, err)
	}
	if got := readCatalog(t); len(got.Categories[trashKind]) != 1 || len(got.Categories["技能"]) != 3 {
		t.Fatal("continued after failure")
	}
}

func TestSkillManagementScopeBetweenWrites(t *testing.T) {
	_, _, catalog := skillManagerFixture(t)
	target := snapshotBatchSkill(catalog, catalog.Skills[0])
	// Simulate reading back a new revision which also contains an edit
	// to the next skill's assignments outside its own record.
	catalog.SkillGroups[0].Name = "Renamed"
	writeCatalog(t, catalog)
	if err := readCatalog(t).changeOneSkill(t.Context(), skillTrash, target); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a different group", err)
	}
	catalog.SkillGroups[0].Name = "Docs"
	catalog.Projects = []*library.Project{{Dir: t.TempDir(), SkillsOff: map[string][]string{"alpha": {"test-a"}}}}
	writeCatalog(t, catalog)
	if err := readCatalog(t).changeOneSkill(t.Context(), skillTrash, target); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a new project assignment", err)
	}
}

func TestSkillManagementValidationAndReport(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	lib := d.Shelf.Data
	for _, names := range [][]string{nil, {"alpha", "alpha"}, {"alpha", "missing"}, {"../outside"}, {"beta"}} {
		if _, err := lib.applyManagedSkills(t.Context(), skillDisable, names); err == nil {
			t.Fatal("invalid selection", names)
		}
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := lib.applyManagedSkills(cancelled, skillTrash, []string{"alpha"}); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	if _, err := lib.current(); err != nil {
		t.Fatal("validation wrote catalog", err)
	}
	const private = "private-fixture"
	for _, s := range catalog.Skills {
		s.Source = &library.Source{Kind: "git", Repo: private}
	}
	catalog.Skills[1].Bundle = "plugin"
	catalog.Skills[2].Source.Path = "../outside"
	catalog.Skills[3].Source = nil
	catalog.Skills[3].Gone = "yesterday"
	writeCatalog(t, catalog)
	lib = readCatalog(t)
	d.skillChecks = []skillCheck{
		checkedSkill(catalog.Skills[0], library.SkillCheck{Name: "alpha", Status: "update"}),
	}
	d.skillManagement(lib)
	if !groupTestView(h.sheet).HasText(skillGone) {
		t.Fatal("missing special cleanup in skill management")
	}
	groupTestClick(t, groupTestView(h.sheet), "技能更新")
	groupTestClick(t, groupTestView(h.sheet), skillUpdate)
	v := groupTestView(h.sheet)
	if !v.HasText("alpha") || v.HasText("beta") || v.HasText("gamma") || v.HasText("delta") {
		t.Fatal("unsafe update candidates", v.Texts())
	}
	groupTestClick(t, v, "全选匹配")
	previewSkills(t, h)
	preview := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(preview, "上次检查 有更新") || strings.Contains(preview, private) {
		t.Fatal("missing previous check or exposed source", preview)
	}
	if _, err := lib.applyManagedSkills(t.Context(), skillGone, []string{"alpha"}); err == nil {
		t.Fatal("allowed removing a present skill as gone")
	}
	catalog.Skills[0].Commit = "1234567890abcdef"
	writeCatalog(t, catalog)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale update", err)
	}
	d.skillManagement(readCatalog(t))
	groupTestClick(t, groupTestView(h.sheet), "技能更新")
	groupTestClick(t, groupTestView(h.sheet), "更新范围 全部可重取")
	groupTestClick(t, groupTestView(h.sheet), skillUpdate)
	if strings.Contains(strings.Join(groupTestView(h.sheet).Texts(), " "), "上次检查") {
		t.Fatal("displayed check from a different installed version")
	}
	problems := []library.Problem{{What: "skill:fixture", Error: private}}
	message, err := skillOperationResult(skillUpdate, []string{"fixture"}, &library.Result{
		Updated: []string{"ok"}, Gone: []string{"removed"}, Warned: []library.HeldUpdate{{Name: "review", Seen: private}},
		Unupdated: problems, Unimported: problems, Unmoved: problems, Unremoved: problems, Skipped: problems, Problems: problems,
	}, errors.New(private))
	if err != nil || strings.Contains(message, private) {
		t.Fatal("unsafe or replayable partial result", message, err)
	}
	for _, part := range []string{"ok", "removed", "review", "更新失败", "导入失败", "移交失败", "移除失败", "已跳过", "同步问题", "同步记录写入失败"} {
		if !strings.Contains(message, part) {
			t.Fatal("missing result", part, message)
		}
	}
	if _, err := skillOperationResult(skillUpdate, nil, nil, errors.New(private)); err == nil || strings.Contains(err.Error(), private) {
		t.Fatal("unsafe failure", err)
	}
}

func TestSkillManagementDiscovery(t *testing.T) {
	d, h, _ := skillManagerFixture(t)
	root, err := os.UserHomeDir()
	if err != nil || root != appdir.CodexHome() || root != appdir.ClaudeDir() {
		t.Fatal("expected isolated home", err)
	}
	shared := filepath.Join(root, ".agents", "skills")
	add := func(path, content string) {
		t.Helper()
		if err := edit.WritePrivate(filepath.Join(path, "SKILL.md"), []byte("---\nname: "+filepath.Base(path)+"\ndescription: Fixture\n---\n"+content)); err != nil {
			t.Fatal(err)
		}
	}
	add(library.SkillPath("manual"), "manual")
	add(filepath.Join(shared, "found"), "shared")
	add(filepath.Join(shared, "later"), "later")
	scan := func() {
		t.Helper()
		d.skillManagement(readCatalog(t))
		groupTestClick(t, groupTestView(h.sheet), "发现本机资源")
		h.submit("开始扫描")
	}
	d.skillManagement(d.Shelf.Data)
	groupTestClick(t, groupTestView(h.sheet), "发现本机资源")
	if _, err := d.Shelf.Data.current(); err != nil {
		t.Fatal("opening management triggered discovery", err)
	}
	h.submit("开始扫描")
	if _, err := d.Shelf.Data.current(); !errors.Is(err, core.ErrChanged) {
		t.Fatal("manual folder was not adopted by explicit scan", err)
	}
	v := groupTestView(h.sheet)
	if !v.HasText("found") || v.HasText("manual") {
		t.Fatal("wrong scan results", v.Texts())
	}
	groupTestClick(t, v, "选择 技能  found 新发现  共享目录")
	groupTestClick(t, v, skillTakeOver)
	text := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "共享目录") || strings.Contains(text, root) {
		t.Fatal("missing source or exposed path", text)
	}
	file := filepath.Join(shared, "found", "SKILL.md")
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	// A different body can have the same size, metadata and timestamp.
	add(filepath.Join(shared, "found"), "edited")
	if err := os.Chtimes(file, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted changed source")
	}
	scan()
	v = groupTestView(h.sheet)
	groupTestClick(t, v, "选择 技能  later 新发现  共享目录")
	groupTestClick(t, v, skillLeave)
	h.submit("确认" + skillLeave)
	saved, err := storedLibrary()
	if err != nil || !slices.Contains(saved.FoundLeft, "later") {
		t.Fatal("lost leave decision", err)
	}
	scan()
	v = groupTestView(h.sheet)
	if !v.HasText("已留在原处") || !v.HasText("新发现") {
		t.Fatal("missing prior decision", v.Texts())
	}
	groupTestClick(t, v, "选择 技能  found 新发现  共享目录")
	groupTestClick(t, v, skillTakeOver)
	h.submit("确认" + skillTakeOver)
	if _, err := os.Lstat(filepath.Join(shared, "found")); !os.IsNotExist(err) {
		t.Fatal("shared source still present", err)
	}
	if data, err := os.ReadFile(filepath.Join(library.SkillPath("found"), "SKILL.md")); err != nil || !strings.Contains(string(data), "edited") {
		t.Fatal("missing skill after takeover", err)
	}
	scan()
	groupTestClick(t, groupTestView(h.sheet), "选择 技能  later 已留在原处  共享目录")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	if !linkedSkill("later") {
		t.Fatal("regular import should keep the shared folder")
	}
	scan()
	groupTestClick(t, groupTestView(h.sheet), skillHandOver)
	groupTestClick(t, groupTestView(h.sheet), "选择技能 later")
	previewSkills(t, h)
	h.submit("确认" + skillHandOver)
	if linkedSkill("later") {
		t.Fatal("handover left shared link")
	}
	if _, err := os.Stat(filepath.Join(library.SkillPath("later"), "SKILL.md")); err != nil {
		t.Fatal("missing handed over skill", err)
	}
}

func TestSkillManagementOfflineUpdate(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	// A local, empty directory in a sandbox without git exercises Magpie's
	// per-item failure result without contacting a remote repository.
	source := t.TempDir()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(source, "gitconfig"))
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	catalog.Skills[0].Source = &library.Source{Kind: "git", Repo: "file:///" + filepath.ToSlash(source)}
	writeCatalog(t, catalog)
	d.skillManagement(readCatalog(t))
	groupTestClick(t, groupTestView(h.sheet), "技能更新")
	groupTestClick(t, groupTestView(h.sheet), "更新范围 全部可重取")
	groupTestClick(t, groupTestView(h.sheet), skillUpdate)
	groupTestClick(t, groupTestView(h.sheet), "选择技能 alpha")
	previewSkills(t, h)
	h.submit("确认" + skillUpdate)
	message := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(message, "更新失败") || !strings.Contains(message, "alpha") || strings.Contains(message, filepath.Base(source)) {
		t.Fatal("missing or unsafe update failure", message)
	}
	if data, err := os.ReadFile(filepath.Join(library.SkillPath("alpha"), "SKILL.md")); err != nil || string(data) != "# alpha\n" {
		t.Fatal("failed update lost the local version", err)
	}
}

func TestSkillManagementScanScopeAndBackup(t *testing.T) {
	d, h, catalog := skillManagerFixture(t)
	catalog.FoundSkip = []string{"unavailable"}
	writeCatalog(t, catalog)
	d.skillManagement(readCatalog(t))
	groupTestClick(t, groupTestView(h.sheet), "扫描范围")
	groupTestClick(t, groupTestView(h.sheet), "跳过 unavailable")
	h.submit("保存扫描范围")
	saved, err := storedLibrary()
	if err != nil || len(saved.FoundSkip) != 0 {
		t.Fatal("could not restore default scan scope", err)
	}
	file := filepath.Join(appdir.CodexHome(), ".agents", "skills", "found-backup", "SKILL.md")
	if err := edit.WritePrivate(file, []byte("# Backup fixture")); err != nil {
		t.Fatal(err)
	}
	open := func() {
		t.Helper()
		d.skillManagement(readCatalog(t))
		groupTestClick(t, groupTestView(h.sheet), "发现本机资源")
		h.submit("开始扫描")
		v := groupTestView(h.sheet)
		groupTestClick(t, v, "选择 技能  found-backup 新发现  共享目录")
		groupTestClick(t, v, skillRemoveFound)
	}
	open()
	saved.Skills[0].Note = "concurrent edit"
	writeCatalog(t, saved)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale removal accepted", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("stale request removed original", err)
	}
	open()
	h.submit("确认" + skillRemoveFound)
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("original still present", err)
	}
	backups, err := filepath.Glob(filepath.Join(library.BackupDir(), "*", "*", "skills", "found-backup", "SKILL.md"))
	if err != nil || !slices.ContainsFunc(backups, func(path string) bool {
		b, err := os.ReadFile(path)
		return err == nil && string(b) == "# Backup fixture"
	}) {
		t.Fatal("missing skill backup", backups, err)
	}
}
