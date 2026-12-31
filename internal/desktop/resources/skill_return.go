package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) regroupSkills(lib *ResourceLibrary) {
	d.Host.PromptSheet(&core.Sheet{Title: "重新识别技能来源", Submit: "重新识别", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "将访问整个资源库中可识别的 Git 和 GitHub 仓库，给内容匹配的技能补充来源信息。")
	}, Apply: func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		n, err := library.RegroupSkills()
		if err != nil {
			return "", errors.New("无法读取技能来源，请检查仓库地址与网络")
		}
		return fmt.Sprintf("已补充 %d 个技能的来源信息", n), nil
	}, Success: func(msg string) { d.skillChecks = nil; d.Tell(msg) }})
}

type skillReturn struct {
	name         string
	destinations []string
	files        [32]byte
}

// RemoveSkillsHow also handles ordinary removals. Only use it if Magpie
// can put the original entry back and the destination is still available.
func (lib *ResourceLibrary) returnPlan(ctx context.Context, name string) (skillReturn, error) {
	plan := skillReturn{name: name}
	saved, err := lib.skillCatalog(ctx)
	if err != nil {
		return plan, err
	}
	i := slices.IndexFunc(saved.Skills, func(s *library.Skill) bool { return s.Name == name })
	if i < 0 {
		return plan, core.ErrChanged
	}
	s := saved.Skills[i]
	if s.Bundle != "" || s.Home == nil || s.Dangling || s.Home.Dir == "" && (len(s.Home.Entries) == 0 || !linkedSkill(name)) {
		return plan, errors.New("此技能缺少可恢复的原始目录")
	}
	path := library.SkillPath(name)
	source, err := os.Stat(path)
	if err != nil || !source.IsDir() {
		return plan, errors.New("技能源文件不可用")
	}
	if s.Home.Dir != "" {
		if linkedSkill(name) {
			return plan, errors.New("托管目录已替换为链接，请核对原始位置")
		}
		plan.destinations = append(plan.destinations, s.Home.Dir)
	}
	for _, entry := range s.Home.Entries {
		if entry.Path != "" && !slices.Contains(plan.destinations, entry.Path) && (entry.Copy || entry.Link != "") {
			plan.destinations = append(plan.destinations, entry.Path)
		}
	}
	paths := []string{path}
	for _, target := range plan.destinations {
		if !filepath.IsAbs(target) || strings.EqualFold(filepath.Clean(target), filepath.Clean(path)) {
			return plan, core.ErrChanged
		}
		info, err := os.Lstat(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return plan, err
		}
		if isLink(info) {
			dst, err := os.Stat(target)
			if err == nil && os.SameFile(source, dst) {
				paths = append(paths, target)
				continue
			}
		} else if info.IsDir() {
			mark, err := os.ReadFile(filepath.Join(target, ".magpie-library"))
			if err == nil && strings.HasPrefix(string(mark), "copied from "+path+" by magpie,") {
				if diff, err := library.SkillCopyDiff(name, target); err == nil && len(diff) == 0 {
					paths = append(paths, target)
					continue
				}
			}
		}
		return plan, fmt.Errorf("原位置已有其他内容，请先处理。%s", target)
	}
	if len(plan.destinations) == 0 {
		dir, err := filepath.EvalSymlinks(path)
		if err != nil {
			return plan, err
		}
		plan.destinations = append(plan.destinations, dir)
	}
	plan.files, err = copyFingerprint(ctx, paths)
	return plan, err
}

func (d *Library) returnSkill(lib *ResourceLibrary, row Resource) {
	d.Host.Prepare("解除托管", func(ctx context.Context) (*core.Sheet, error) {
		plan, err := lib.returnPlan(ctx, row.Name)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: "解除托管", Submit: "归还原位置", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "将「"+row.Name+"」交还原 Agent 管理，并撤下资源库分配。此操作直接还原文件，不进入回收站。")
			widgets.SectionLabel(c, "原位置")
			widgets.Paragraph(c, strings.Join(plan.destinations, "\n"))
			widgets.Paragraph(c, impact(row))
		}, Apply: func(ctx context.Context) (string, error) {
			trashMu.Lock()
			defer trashMu.Unlock()
			fresh, err := lib.returnPlan(ctx, row.Name)
			if err != nil {
				return "", err
			}
			if !reflect.DeepEqual(plan, fresh) {
				return "", core.ErrChanged
			}
			res, err := library.RemoveSkillsHow([]string{row.Name}, true)
			if err != nil && res == nil {
				return "", err
			}
			for _, path := range plan.destinations {
				if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
					return "托管已解除，部分位置未能恢复，请检查原目录和备份 " + library.BackupDir(), nil
				}
			}
			if err != nil {
				return "已归还技能，部分同步失败，请检查同步分配", nil
			}
			return changeResult("已将技能归还原位置", libraryResult(res, nil))
		}, Success: func(msg string) { d.skillChecks = nil; d.Tell(msg) }}, nil
	})
}
