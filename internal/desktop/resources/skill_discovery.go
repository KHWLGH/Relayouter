package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const (
	skillTakeOver    = "接管技能"
	skillImport      = "导入技能"
	skillLeave       = "留在原处"
	skillRemoveFound = "移除已有技能"
	skillHandOver    = "接管共享技能"
)

func (d *Library) skillScanScope(lib *ResourceLibrary, options []assignment) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "扫描范围", Submit: "保存扫描范围", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "勾选要跳过的 Agent。共享目录仍会扫描。清空选择可恢复扫描全部 Agent。")
		for i := range options {
			a := &options[i]
			widgets.Checked(c, a.agent.Name, &a.on).Label(i18n.T("跳过") + " " + a.agent.ID)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if _, err := lib.skillCatalog(ctx); err != nil {
			return "", err
		}
		if err := library.SetFoundSkip(chosenAgents(options)); err != nil {
			return "", errors.New("保存失败，请刷新并确认所选 Agent 仍可用")
		}
		return "已更新技能扫描范围", nil
	}, Success: d.Tell})
}

func (d *Library) discoverSkills(lib *ResourceLibrary) {
	d.discover(lib, "skill", nil)
}

type skillDiscovery struct {
	catalog          ResourceLibrary
	found, shared    []Resource
	versions         map[string][32]byte
	copies           []Resource
	conflicts        []skillConflict
	shareAll, direct bool
}

// The catalog alone cannot tell when an agent's own folder has changed.
// Keep a fingerprint instead of retaining agent paths or skill contents.
type skillLocation struct {
	source         [32]byte
	entry          [3]uint32
	size, modified int64
}

func locateSkill(path string, source any) skillLocation {
	id, err := entryID(path)
	if err != nil {
		return skillLocation{}
	}
	manifest := filepath.Join(path, "SKILL.md")
	fi, err := os.Stat(manifest)
	if err != nil || !fi.Mode().IsRegular() {
		return skillLocation{}
	}
	file, err := os.Open(manifest)
	if err != nil {
		return skillLocation{}
	}
	defer file.Close()
	digest := sha256.New()
	if err := json.NewEncoder(digest).Encode(source); err != nil {
		return skillLocation{}
	}
	if n, err := io.Copy(digest, file); err != nil || n != fi.Size() {
		return skillLocation{}
	}
	location := skillLocation{entry: id, size: fi.Size(), modified: fi.ModTime().UnixNano()}
	copy(location.source[:], digest.Sum(nil))
	return location
}

// Scripts and other files move with SKILL.md. Check the whole directory,
// including the link target, even when file sizes and dates are unchanged.
func discoverySkillVersion(ctx context.Context, path string, source any) [32]byte {
	location := locateSkill(path, source)
	if location == (skillLocation{}) {
		return [32]byte{}
	}
	digest := sha256.New()
	digest.Write(location.source[:])
	if err := hashSkillCopy(ctx, digest, path); err != nil {
		return [32]byte{}
	}
	return [32]byte(digest.Sum(nil))
}

// Bind the candidates to the catalog after Magpie's explicit discovery pass.
func scanExistingSkills(ctx context.Context, dir string) (*skillDiscovery, error) {
	view, err := library.Read(nil)
	if err != nil {
		return nil, errors.New("扫描失败，请检查本机技能目录和访问权限")
	}
	return skillsFromDiscovery(ctx, dir, view, newDiscovery(view, nil).items)
}

func skillsFromDiscovery(ctx context.Context, dir string, view *library.View, items []discoveryItem) (*skillDiscovery, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := libraryBytes()
	if err != nil {
		return nil, errors.New("无法核对扫描后的资源库，请重新扫描")
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return nil, err
	}
	if settings.Dir() != dir || view.Dir != library.Dir() || view.SharedSkills != saved.SharedSkills ||
		!slices.Equal(view.FoundSkip, saved.FoundSkip) || len(view.Skills) != len(saved.Skills) {
		return nil, core.ErrChanged
	}
	scan := &skillDiscovery{
		catalog:  ResourceLibrary{dir: dir, revision: sha256.Sum256(data)},
		versions: make(map[string][32]byte),
		shareAll: view.SharedSkills, direct: view.TakeOverDirect,
	}
	managed := make(map[string]bool)
	for _, s := range saved.Skills {
		managed[strings.ToLower(s.Name)] = true
	}
	for _, s := range view.Skills {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !managed[strings.ToLower(s.Name)] {
			return nil, core.ErrChanged
		}
		if s.Shared == "" || s.Bundle != "" || !simpleName(s.Name) {
			continue
		}
		note := "共享目录中的文件夹将移入资源库"
		if s.SharedElsewhere {
			note = "仅移除共享入口，保留外部文件夹"
		}
		if len(s.Always) > 0 {
			note += "  原共享用户 " + strings.Join(s.Always, "、")
		}
		scan.shared = append(scan.shared, Resource{Name: s.Name, Note: note, Agents: s.Agents, disabled: s.OffHere})
		scan.versions[s.Name] = discoverySkillVersion(ctx, s.Shared, []any{s.Shared, s.SharedElsewhere, s.Always, s.Agents})
	}
	byName := make(map[string]library.FoundSkill)
	for _, f := range view.FoundSkills {
		byName[f.Name] = f
	}
	for i, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if item.kind != "skill" {
			continue
		}
		items[i].version = foundSkillIdentity(item.skillDir)
		if item.skip != "" {
			continue
		}
		f := byName[item.name]
		if !simpleName(f.Name) || managed[strings.ToLower(f.Name)] || f.Library != "" {
			items[i].skip = "请核对技能名称或资源库归属"
			continue
		}
		version := discoverySkillVersion(ctx, f.Path, f)
		if version == ([32]byte{}) {
			items[i].skip = "无法复核技能文件，请检查目录权限"
			continue
		}
		scan.versions[f.Name] = version
		row := Resource{Name: f.Name, Note: item.source}
		if slices.Contains(view.NewFoundSkills, f.Name) {
			row.group = "新发现"
		} else if slices.Contains(saved.FoundLeft, f.Name) {
			row.group = "已留在原处"
		}
		items[i].source = strings.TrimPrefix(row.group+"  "+row.Note, "  ")
		if item.warning != "" {
			row.Note += "  " + item.warning
		}
		scan.found = append(scan.found, row)
	}
	// SameNameSkills groups agents sharing one directory. Include copies
	// outside current assignments and copies with identical contents too.
	for _, s := range view.SameNameSkills {
		if !simpleName(s.Name) {
			continue
		}
		if len(scan.copies) == 0 || scan.copies[len(scan.copies)-1].Name != s.Name {
			scan.copies = append(scan.copies, Resource{Name: s.Name})
		}
		row := &scan.copies[len(scan.copies)-1]
		row.Agents = append(row.Agents, s.Agents...)
		if !s.Same {
			row.Note = "有差异"
			for _, id := range s.Given {
				scan.conflicts = append(scan.conflicts, skillConflict{name: s.Name, agent: id})
			}
		}
	}
	return scan, ctx.Err()
}

func (scan *skillDiscovery) batch(action string) skillBatch {
	batch := skillBatch{action: action, rows: scan.found}
	switch action {
	case skillTakeOver:
		batch.note = i18n.T("沿用原 Agent 及相同副本的分配。普通目录移入资源库，外部链接沿用其目标。")
		if scan.shareAll {
			batch.note += "\n" + i18n.T("已开启全库共享，共享目录中的技能只导入，继续共享。")
		} else {
			batch.note += "\n" + i18n.T("共享目录的技能将移交资源库，原共享用户保留分配。")
		}
		if scan.direct {
			batch.note += "\n" + i18n.T("接管的技能将直接分配，绕过技能路由。")
		}
	case skillImport:
		batch.note = i18n.T("沿用原 Agent 及相同副本的分配。普通目录移入资源库，共享目录和外部文件夹通过链接导入。")
	case skillLeave:
		batch.note = i18n.T("保留原位置，以后发现时仍可手动接管，所选技能将不再标为新发现。")
	case skillRemoveFound:
		batch.note = i18n.T("从 Agent 和共享目录移除选中技能及相同副本。文件夹移至 Magpie 备份，链接仅移除入口。其他同名版本保留。")
	case skillHandOver:
		batch.rows = scan.shared
		batch.note = i18n.T("将共享目录中的技能交给资源库管理，保留原共享用户的分配。")
		if scan.shareAll {
			batch.note += "\n" + i18n.T("此操作还会关闭整个资源库的共享，撤下其他技能的自动共享链接。")
		}
	}
	return batch
}

func (d *Library) discoverySkillActions(c *ui.Context, scan *skillDiscovery, picked []discoveryItem) {
	if len(scan.found) > 0 {
		onlySkills := len(picked) > 0 && !slices.ContainsFunc(picked, func(item discoveryItem) bool { return item.kind != "skill" })
		widgets.Row(c, 40).Gap(6).Children(func() {
			for _, action := range []string{skillTakeOver, skillLeave, skillRemoveFound} {
				widgets.Button(c, action, false, func() {
					batch := scan.batch(action)
					names := make(map[string]bool, len(picked))
					for _, item := range picked {
						names[item.name] = true
					}
					var chosen []Resource
					for _, row := range batch.rows {
						if names[row.Name] {
							chosen = append(chosen, row)
						}
					}
					d.previewSkillBatch(&scan.catalog, batch, chosen, nil, scan.apply)
				}).Disabled(!onlySkills)
			}
		})
	}
	if len(scan.shared)+len(scan.copies) > 0 {
		widgets.Row(c, 40).Gap(6).Children(func() {
			if len(scan.shared) > 0 {
				widgets.Button(c, skillHandOver, false, func() {
					d.Host.PromptSheet(d.skillBatchSheet(&scan.catalog, scan.batch(skillHandOver), nil, scan.apply))
				})
			}
			if len(scan.copies) > 0 {
				widgets.Button(c, "同名技能副本", false, func() { d.showExistingSkills(scan) })
			}
		})
	}
}

func (d *Library) showExistingSkills(scan *skillDiscovery) {
	d.Host.PromptSheet(&core.Sheet{Title: "同名技能副本", Back: true, Body: func(c *ui.Context) {
		if len(scan.copies) > 0 {
			widgets.SectionLabel(c, "同名技能副本")
			for _, row := range scan.copies {
				note := widgets.Fallback(row.Note, "内容相同") + "  " + strings.Join(row.Agents, "、")
				widgets.LinkRow(c.Key(row.Name), row.Name, note, func() { d.openSkillCopies(&scan.catalog, row.Name) })
			}
		}
		if len(scan.conflicts) > 0 {
			widgets.SectionLabel(c, "逐个处理分配冲突")
			for _, item := range scan.conflicts {
				widgets.LinkRow(c, item.agent+"  "+item.name, "处理冲突", func() {
					d.openSkillConflict(&scan.catalog, item)
				})
			}
		}
	}})
}

func (scan *skillDiscovery) verify(ctx context.Context, action string, names []string) error {
	if _, err := scan.catalog.skillCatalog(ctx); err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("请至少选择一个技能")
	}
	rows := scan.found
	if action == skillHandOver {
		rows = scan.shared
	}
	if err := uniqueSkillNames(names); err != nil {
		return err
	}
	for _, name := range names {
		if !slices.ContainsFunc(rows, func(r Resource) bool { return r.Name == name }) {
			return core.ErrChanged
		}
	}
	// Magpie resolves names again when importing or moving them. Refuse
	// changed folders, copies or ownership even if library.json is identical.
	fresh, err := scanExistingSkills(ctx, scan.catalog.dir)
	if err != nil {
		return err
	}
	if fresh.catalog.revision != scan.catalog.revision {
		return core.ErrChanged
	}
	for _, name := range names {
		version := scan.versions[name]
		if version == ([32]byte{}) || fresh.versions[name] != version {
			return errors.New("技能来源或文件已变化，请重新扫描后选择")
		}
	}
	if _, err := scan.catalog.current(); err != nil {
		return err
	}
	return ctx.Err()
}

func (scan *skillDiscovery) apply(ctx context.Context, action string, names []string, _ ...library.NewSkill) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := scan.verify(ctx, action, names); err != nil {
		return "", err
	}
	var err error
	var res *library.Result
	switch action {
	case skillTakeOver:
		res, err = library.TakeOverSkills(names)
	case skillImport:
		res, err = importDiscovered("skill", names)
	case skillLeave:
		if err := library.LeaveFoundSkills(names); err != nil {
			return "", errors.New("记录失败，请检查资源库权限后重新扫描")
		}
		return "已留在原处　" + strings.Join(names, "、"), nil
	case skillRemoveFound:
		res, err = library.RemoveFoundSkillsHow(names, true)
	case skillHandOver:
		res, err = library.HandOverSkills(names)
	default:
		return "", core.ErrChanged
	}
	return skillOperationResult(action, names, res, err)
}
