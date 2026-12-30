package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

const (
	skillUpdate  = "批量更新"
	skillEnable  = "批量启用"
	skillDisable = "批量禁用"
	skillTrash   = "批量移入回收站"
	skillGone    = "清理来源已移除项"
)

func managedSkillBatches(lib *ResourceLibrary, saved *library.Library, checks map[string]skillCheck) []skillBatch {
	batches := []skillBatch{
		{action: skillUpdate, note: "从 GitHub 或 Git 重新获取所选技能。遇到本地改动或新增扫描警告时暂停该项，可在「检查更新」中逐项处理。"},
		{action: skillEnable, note: "仅在本机启用所选技能，恢复原分配。"},
		{action: skillDisable, note: "仅在本机禁用所选技能，保留文件和分配。直接读取共享目录的 Agent 可能仍能使用。"},
		{action: skillTrash, note: "从整个资源库撤下所选技能，连同分组和项目分配逐项移入本机回收站，可分别恢复。"},
		{action: skillGone, note: "仅列出上次检查时来源已移除的技能。所选技能会从整个资源库撤下，逐项移入本机回收站。"},
	}
	dir := library.Dir()
	skills := make(map[string]*library.Skill, len(saved.Skills))
	for _, s := range saved.Skills {
		skills[s.Name] = s
	}
	for i := range batches {
		batch := &batches[i]
		for _, row := range lib.Categories["技能"] {
			s := skills[row.Name]
			if !canBatchSkill(s, batch.action, row.external) {
				continue
			}
			row.Note = ""
			if batch.action == skillUpdate {
				row.Note = s.Source.Kind
				if s.Commit != "" {
					row.Note += " · 本机版本 " + shortCommit(s.Commit)
				}
				if v, ok := checks[s.Name]; ok && v.dir == dir && v.version == skillVersion(s) {
					row.Note += " · 上次检查 " + v.status()
				}
			}
			batch.rows = append(batch.rows, row)
		}
	}
	return slices.DeleteFunc(batches, func(b skillBatch) bool { return len(b.rows) == 0 })
}

func canBatchSkill(s *library.Skill, action string, linked bool) bool {
	if s == nil {
		return false
	}
	switch action {
	case skillUpdate:
		return s.Bundle == "" && validSkillSource(s) && !linked
	case skillEnable:
		return s.OffHere
	case skillDisable:
		return !s.OffHere
	case skillTrash:
		return s.Bundle == ""
	case skillGone:
		return s.Bundle == "" && s.Gone != ""
	}
	return false
}

func (lib *ResourceLibrary) applyManagedSkills(ctx context.Context, action string, names []string) (string, error) {
	if len(names) == 0 {
		return "", errors.New("请至少选择一个技能")
	}
	saved, err := lib.skillCatalog(ctx)
	if err != nil {
		return "", err
	}
	index := make(map[string]*library.Skill, len(saved.Skills))
	for _, s := range saved.Skills {
		index[s.Name] = s
	}
	var targets []skillBatchTarget
	for _, name := range names {
		s := index[name]
		if !canBatchSkill(s, action, linkedSkill(name)) {
			return "", core.ErrChanged
		}
		if action != skillUpdate {
			targets = append(targets, snapshotBatchSkill(saved, s))
		}
		delete(index, name)
	}
	if action == skillUpdate {
		trashMu.Lock()
		defer trashMu.Unlock()
		if _, err := lib.current(); err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// UpdateSkillsCtx also installs newly found siblings. Only the
		// explicitly selected names belong to this preview.
		res, err := library.UpdateSomeSkills(names)
		return skillOperationResult(action, names, res, err)
	}
	return lib.changeSkillsInOrder(ctx, action, targets)
}

// The next write can see a newer revision after a successful step. Group
// membership and project assignments live outside the skill's own record.
type skillBatchTarget struct {
	name     string
	version  [32]byte
	groups   []string
	projects []projectUse
}

func snapshotBatchSkill(saved *library.Library, s *library.Skill) skillBatchTarget {
	target := skillBatchTarget{name: s.Name, version: skillVersion(s)}
	for _, group := range saved.SkillGroups {
		if slices.Contains(group.Skills, s.Name) {
			target.groups = append(target.groups, group.Name)
		}
	}
	for _, p := range saved.Projects {
		if use := projectAssignment(p, "技能", s.Name); use.assigned() {
			target.projects = append(target.projects, use)
		}
	}
	return target
}

// Each local toggle and each recoverable removal writes its own revision.
// Advance a private cursor only after a successful step. A later failure
// must refresh the shelf instead of offering to replay committed changes.
func (lib *ResourceLibrary) changeSkillsInOrder(ctx context.Context, action string, targets []skillBatchTarget) (string, error) {
	cursor := &ResourceLibrary{dir: lib.dir, revision: lib.revision}
	var done []string
	for _, target := range targets {
		err := cursor.changeOneSkill(ctx, action, target)
		var issue committedIssue
		if err == nil || errors.As(err, &issue) {
			done = append(done, target.name)
		}
		if err == nil && len(done) < len(targets) {
			var data []byte
			data, err = libraryBytes()
			cursor.revision = sha256.Sum256(data)
		}
		if err == nil {
			continue
		}
		if len(done) == 0 {
			return "", err
		}
		return fmt.Sprintf("%s已中止，已完成 %d / %d 项　%s\n处理「%s」时遇到问题　%s",
			action, len(done), len(targets), strings.Join(done, "、"), target.name, core.ErrorText(err)), nil
	}
	return fmt.Sprintf("%s完成，共 %d 项　%s", action, len(done), strings.Join(done, "、")), nil
}

func (lib *ResourceLibrary) changeOneSkill(ctx context.Context, action string, target skillBatchTarget) error {
	saved, err := lib.skillCatalog(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(saved.Skills, func(s *library.Skill) bool {
		return s.Name == target.name && reflect.DeepEqual(snapshotBatchSkill(saved, s), target)
	}) {
		return core.ErrChanged
	}
	if action == skillTrash || action == skillGone {
		// remove checks the revision again under trashMu and records the
		// skill's files, group and project assignments for restoration.
		return lib.remove("技能", Resource{Name: target.name})
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	if _, err := lib.current(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	res, err := library.SkillHere(target.name, action == skillEnable)
	if res != nil && err != nil {
		return committedIssue("已保存本机状态，同步记录写入失败，请检查「同步分配」")
	}
	return libraryResult(res, err)
}
