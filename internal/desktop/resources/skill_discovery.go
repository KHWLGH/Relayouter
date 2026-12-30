package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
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
			widgets.Checked(c, a.agent.Name, &a.on).Label("跳过 " + a.agent.ID)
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
	var scan *skillDiscovery
	d.Host.PromptSheet(&core.Sheet{Title: "发现已有技能", Back: true, Submit: "开始扫描", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "扫描本机 Agent 和共享目录中的技能，列出来源、相同副本和同名冲突。接管前可选择和预览。")
		widgets.Paragraph(c, "扫描时 Magpie 会收录手动放入资源库的技能目录，修复已移动的链接并清理已被外部工具移除的记录，可能触发同步。")
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if _, err := lib.skillCatalog(ctx); err != nil {
			return "", err
		}
		var err error
		scan, err = scanExistingSkills(ctx, lib.dir)
		return "", err
	}, Success: func(string) {
		d.skillChecks = nil
		d.showExistingSkills(scan)
	}})
}

type skillDiscovery struct {
	catalog          ResourceLibrary
	found, shared    []Resource
	versions         map[string]skillLocation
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

// Read can adopt folders. Bind the candidates to the resulting catalog,
// never the revision that preceded the explicit scan.
func scanExistingSkills(ctx context.Context, dir string) (*skillDiscovery, error) {
	view, err := library.Read(nil)
	if err != nil {
		return nil, errors.New("扫描失败，请检查本机技能目录和访问权限")
	}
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
		versions: make(map[string]skillLocation),
		shareAll: view.SharedSkills, direct: view.TakeOverDirect,
	}
	managed := make(map[string]bool)
	for _, s := range saved.Skills {
		managed[strings.ToLower(s.Name)] = true
	}
	for _, s := range view.Skills {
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
			note += " · 原共享用户 " + strings.Join(s.Always, "、")
		}
		scan.shared = append(scan.shared, Resource{Name: s.Name, Note: note, Agents: s.Agents, disabled: s.OffHere})
		scan.versions[s.Name] = locateSkill(s.Shared, []any{s.Shared, s.SharedElsewhere, s.Always, s.Agents})
	}
	// Reuse the same source/copy/conflict labels as the general discovery
	// dialog, without carrying any server credentials into the selection.
	items := newDiscovery(&library.View{Agents: view.Agents, Skills: view.Skills, FoundSkills: view.FoundSkills}, nil)
	byName := make(map[string]library.FoundSkill)
	for _, f := range view.FoundSkills {
		byName[f.Name] = f
	}
	for _, item := range items.items {
		f := byName[item.name]
		if !simpleName(f.Name) || managed[strings.ToLower(f.Name)] || f.Library != "" {
			continue
		}
		row := Resource{Name: f.Name, Note: item.source}
		if slices.Contains(view.NewFoundSkills, f.Name) {
			row.group = "新发现"
		} else if slices.Contains(saved.FoundLeft, f.Name) {
			row.group = "已留在原处"
		}
		if f.Link != "" {
			row.Note += " · 链接目录"
		}
		if item.warning != "" {
			row.Note += " · " + item.warning
		}
		if f.FrontmatterError != "" {
			row.Note += " · 技能头信息有误"
		}
		scan.found = append(scan.found, row)
		scan.versions[f.Name] = locateSkill(f.Path, f)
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

func (d *Library) showExistingSkills(scan *skillDiscovery) {
	takeover := "沿用原 Agent 及相同副本的分配。普通目录移入资源库，外部链接沿用其目标。"
	if scan.shareAll {
		takeover += "已开启全库共享，共享目录中的技能只导入，继续共享。"
	} else {
		takeover += "共享目录的技能将移交资源库，原共享用户保留分配。"
	}
	if scan.direct {
		takeover += "接管的技能将直接分配，绕过技能路由。"
	}
	handover := "将共享目录中的技能交给资源库管理，保留原共享用户的分配。"
	if scan.shareAll {
		handover += "此操作还会关闭整个资源库的共享，撤下其他技能的自动共享链接。"
	}
	batches := []skillBatch{
		{skillTakeOver, takeover, scan.found},
		{skillImport, "沿用原 Agent 及相同副本的分配。普通目录移入资源库，共享目录和外部文件夹通过链接导入。", scan.found},
		{skillLeave, "保留原位置，以后扫描时仍可手动接管，所选技能将不再标为新发现。", scan.found},
		{skillRemoveFound, "从 Agent 和共享目录移除选中技能及相同副本。文件夹移至 Magpie 备份，链接仅移除入口。其他同名版本保留。", scan.found},
		{skillHandOver, handover, scan.shared},
	}
	rows := slices.Concat(scan.found, scan.shared)
	d.Host.PromptSheet(&core.Sheet{Title: "已有技能", Body: func(c *ui.Context) {
		if len(scan.found)+len(scan.shared)+len(scan.copies) == 0 {
			widgets.Empty(c, "未发现可接管的技能")
			return
		}
		for _, batch := range batches {
			if len(batch.rows) == 0 {
				continue
			}
			widgets.LinkRow(c, batch.action, fmt.Sprintf("%d 个可选技能", len(batch.rows)), func() {
				d.Host.PromptSheet(d.skillBatchSheet(&scan.catalog, batch, nil, scan.apply))
			})
		}
		if len(scan.copies) > 0 {
			widgets.SectionLabel(c, "同名技能副本")
			for _, row := range scan.copies {
				note := widgets.Fallback(row.Note, "内容相同") + " · " + strings.Join(row.Agents, "、")
				widgets.LinkRow(c.Key(row.Name), row.Name, note, func() { d.openSkillCopies(&scan.catalog, row.Name) })
			}
		}
		if len(scan.conflicts) > 0 {
			widgets.SectionLabel(c, "逐个处理分配冲突")
			for _, item := range scan.conflicts {
				widgets.LinkRow(c, item.agent+" · "+item.name, "处理冲突", func() {
					d.openSkillConflict(&scan.catalog, item)
				})
			}
		}
		for _, row := range rows {
			widgets.KeyValue(c, row.Name, strings.TrimPrefix(row.group+" · "+row.Note, " · "))
		}
	}})
}

func (scan *skillDiscovery) apply(ctx context.Context, action string, names []string, _ ...library.NewSkill) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if _, err := scan.catalog.skillCatalog(ctx); err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("请至少选择一个技能")
	}
	rows := scan.found
	if action == skillHandOver {
		rows = scan.shared
	}
	if err := uniqueSkillNames(names); err != nil {
		return "", err
	}
	for _, name := range names {
		if !slices.ContainsFunc(rows, func(r Resource) bool { return r.Name == name }) {
			return "", core.ErrChanged
		}
	}
	// Magpie resolves names again when importing or moving them. Refuse
	// changed folders, copies or ownership even if library.json is identical.
	fresh, err := scanExistingSkills(ctx, scan.catalog.dir)
	if err != nil {
		return "", err
	}
	if fresh.catalog.revision != scan.catalog.revision {
		return "", core.ErrChanged
	}
	for _, name := range names {
		version := scan.versions[name]
		if version == (skillLocation{}) || fresh.versions[name] != version {
			return "", errors.New("技能来源或文件已变化，请重新扫描后选择")
		}
	}
	if _, err := scan.catalog.current(); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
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
