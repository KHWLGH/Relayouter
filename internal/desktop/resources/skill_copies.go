package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type skillCopyPlan struct {
	name, path, changed string
	agents              []string
	copies              []library.SameNameSkill
	version             [32]byte
	blocked             string
}

// A text diff omits identical files, binary contents and truncated lines.
// Bind the choice to every directory PickSkillCopy will settle, including
// agents that haven't been assigned this skill yet.
func copyFingerprint(ctx context.Context, paths []string) ([32]byte, error) {
	digest := sha256.New()
	for _, path := range paths {
		if err := hashSkillCopy(ctx, digest, path); err != nil {
			return [32]byte{}, err
		}
	}
	var version [32]byte
	copy(version[:], digest.Sum(nil))
	return version, ctx.Err()
}

func hashSkillCopy(ctx context.Context, digest hash.Hash, path string) error {
	id, err := entryID(path)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	target, err := entryID(real)
	if err != nil {
		return err
	}
	fmt.Fprintf(digest, "%q %v %q %v\n", path, id, real, target)
	return hashSkillContents(ctx, digest, real)
}

func hashSkillContents(ctx context.Context, digest hash.Hash, real string) error {
	root, err := os.OpenRoot(real)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(rel string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if library.SkipInSkill(e.Name()) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		fmt.Fprintf(digest, "%q %v\n", rel, e.Type())
		if e.IsDir() {
			return nil
		}
		if e.Type()&fs.ModeSymlink != 0 {
			link, err := root.Readlink(rel)
			fmt.Fprintf(digest, "%q\n", link)
			return err
		}
		if !e.Type().IsRegular() {
			return core.ErrChanged
		}
		file, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer file.Close()
		h := sha256.New()
		if _, err := io.Copy(h, file); err != nil {
			return err
		}
		digest.Write(h.Sum(nil))
		return nil
	})
}

func (p *skillCopyPlan) fingerprint(ctx context.Context) ([32]byte, error) {
	paths := []string{p.path}
	for _, f := range p.copies {
		paths = append(paths, f.Path)
	}
	version, err := copyFingerprint(ctx, paths)
	if ctx.Err() != nil {
		return version, ctx.Err()
	}
	if err != nil {
		return version, errors.New("无法核对所有副本的文件，请重新扫描")
	}
	return version, nil
}

func (lib *ResourceLibrary) skillCopies(ctx context.Context, name string) (*skillCopyPlan, error) {
	saved, err := lib.skillCatalog(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(saved.Skills, func(s *library.Skill) bool { return s.Name == name })
	if i < 0 {
		return nil, core.ErrChanged
	}
	s := saved.Skills[i]
	plan := &skillCopyPlan{name: name, path: library.SkillPath(name), agents: s.Agents}
	view, err := library.Read(nil)
	if err != nil {
		return nil, errors.New("读取同名副本失败，请检查技能目录后重新扫描")
	}
	if view.Dir != library.Dir() {
		return nil, core.ErrChanged
	}
	for _, f := range view.SameNameSkills {
		if f.Name != name {
			continue
		}
		if f.LibPath != "" && f.LibPath != plan.path || f.Path == "" || len(f.Agents) == 0 {
			return nil, core.ErrChanged
		}
		if f.LibChanged != "" {
			plan.changed = f.LibChanged
		}
		plan.copies = append(plan.copies, f)
	}
	switch {
	case len(plan.copies) == 0:
		plan.blocked = "未发现 Agent 自有的同名副本。"
	case s.Bundle != "":
		plan.blocked = "该技能由插件管理，可查看各副本差异。"
	case s.OffHere || s.Dangling:
		plan.blocked = "请先启用技能并修复失效链接，再合并副本。"
	case plainDir(plan.path, false) != nil:
		plan.blocked = "资源库目录缺失或链接到外部位置，可查看各副本差异。"
	default:
		plan.version, err = plan.fingerprint(ctx)
		if err != nil {
			return nil, err
		}
	}
	if _, err := lib.current(); err != nil {
		return nil, err
	}
	return plan, ctx.Err()
}

func copyTime(stamp string) string {
	if t, err := time.Parse(time.RFC3339, stamp); err == nil {
		return t.Local().Format("2006-01-02 15:04:05")
	}
	return "时间未知"
}

func (d *Library) openSkillCopies(lib *ResourceLibrary, name string) {
	d.Host.Prepare("同名技能副本", func(ctx context.Context) (*core.Sheet, error) {
		plan, err := lib.skillCopies(ctx, name)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: "同名副本  " + name, Back: true, Body: func(c *ui.Context) {
			if plan.blocked != "" {
				widgets.Paragraph(c, plan.blocked)
			}
			if len(plan.copies) == 0 {
				return
			}
			widgets.KeyValue(c, "资源库版", copyTime(plan.changed))
			widgets.Paragraph(c, plan.path)
			if len(plan.agents) > 0 {
				widgets.KeyValue(c, "当前分配", strings.Join(plan.agents, "、"))
			}
			if plan.blocked == "" {
				widgets.Button(c, "使用资源库版", false, func() { d.confirmSkillCopy(lib, plan, "") })
			}
			for i, f := range plan.copies {
				row := c.Key(i)
				agents := strings.Join(f.Agents, "、")
				widgets.Rule(row)
				note := "与资源库相同"
				if !f.Same {
					note = "有差异  " + copyTime(f.Changed)
					if f.Changed != "" && f.LibChanged > f.Changed {
						note = "资源库较新  " + copyTime(f.Changed)
					}
				}
				widgets.KeyValue(row, agents, note)
				widgets.Paragraph(row, f.Path)
				if f.Link != "" {
					widgets.KeyValue(row, "链接目标", f.Link)
				}
				if f.FrontmatterError != "" {
					widgets.Paragraph(row, "技能头信息有误")
				} else if f.Description != "" {
					widgets.Paragraph(row, bundleText(f.Description))
				}
				if f.Same {
					continue
				}
				widgets.Row(row, 40).Gap(8).Children(func() {
					widgets.Button(row, "查看差异", false, func() {
						d.Host.Prepare("查看差异", func(ctx context.Context) (*core.Sheet, error) {
							return plan.diffSheet(ctx, lib, f)
						})
					}).Label(i18n.T("查看差异") + " " + agents)
					if plan.blocked == "" {
						widgets.Button(row, "使用此版本", false, func() { d.confirmSkillCopy(lib, plan, f.Path) }).Label(i18n.T("使用副本") + " " + agents)
					}
				})
			}
		}}, nil
	})
}

func (p *skillCopyPlan) diffSheet(ctx context.Context, lib *ResourceLibrary, f library.SameNameSkill) (*core.Sheet, error) {
	if _, err := lib.current(); err != nil {
		return nil, err
	}
	diff, err := library.SkillCopyDiff(p.name, f.Path)
	if err != nil {
		return nil, errors.New("无法读取副本差异，请重新扫描")
	}
	if p.blocked == "" {
		version, err := p.fingerprint(ctx)
		if err != nil {
			return nil, err
		}
		if version != p.version {
			return nil, core.ErrChanged
		}
	}
	return skillDiffSheet(p.name, strings.Join(f.Agents, "、"), diff), ctx.Err()
}

func skillDiffSheet(name, agents string, diff []library.FileDiff) *core.Sheet {
	var files []string
	for _, f := range diff {
		var text strings.Builder
		fmt.Fprintln(&text, bundleText(f.Path))
		switch {
		case f.Binary:
			text.WriteString("二进制或大文件，内容不同\n")
		case skipExport(filepath.Base(f.Path)):
			text.WriteString("已隐藏文件内容\n")
		case len(f.Lines) == 0 && !f.Cut:
			text.WriteString("文件有差异，文本行相同\n")
		default:
			for _, line := range f.Lines {
				fmt.Fprintf(&text, "%s %s\n", line.Op, bundleText(line.Text))
			}
		}
		if f.Cut {
			text.WriteString("差异过长，仅显示部分内容\n")
		}
		files = append(files, strings.TrimSuffix(text.String(), "\n"))
	}
	return &core.Sheet{Title: "副本差异  " + name, Back: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "- 资源库版　+ "+agents+" 版")
		if len(files) == 0 {
			widgets.Empty(c, "文件内容相同")
		}
		for _, file := range files {
			widgets.Rule(c)
			widgets.Paragraph(c, file)
		}
	}}
}

func (d *Library) confirmSkillCopy(lib *ResourceLibrary, plan *skillCopyPlan, from string) {
	selected := "资源库版"
	var affected []string
	for _, f := range plan.copies {
		affected = append(affected, f.Agents...)
		if f.Path == from {
			selected = strings.Join(f.Agents, "、") + " 版"
		}
	}
	var report syncReport
	d.Host.PromptSheet(&core.Sheet{Title: "合并技能副本", Submit: "确认合并", Back: true, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "技能", plan.name)
		widgets.KeyValue(c, "保留版本", selected)
		if from != "" {
			widgets.Paragraph(c, from)
			widgets.Paragraph(c, "所选副本将完整替换资源库版。原资源库版会备份，以后更新时会按本地改动处理。")
		}
		widgets.KeyValue(c, "持有副本的 Agent", strings.Join(affected, "、"))
		widgets.Paragraph(c, "将备份可接管的同名副本，给对应 Agent 分配统一版本。共用目录的其他使用者也会受到影响。")
		widgets.KeyValue(c, "备份目录", library.BackupDir())
		widgets.Paragraph(c, syncScope("技能"))
	}, Apply: func(ctx context.Context) (string, error) {
		res, err := lib.mergeSkillCopies(ctx, plan, from)
		if res == nil {
			return "", err
		}
		report = newSyncReport(res)
		report.summary = "已合并 " + plan.name + "，保留" + selected + "。\n" + report.summary
		if err != nil {
			report.summary += "\n同步记录写入失败，请检查「同步分配」。"
		}
		return "", nil
	}, Success: func(string) {
		d.skillChecks = nil
		d.showSyncReport(report)
	}})
}

func (lib *ResourceLibrary) mergeSkillCopies(ctx context.Context, plan *skillCopyPlan, from string) (*library.Result, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if plan.blocked != "" || len(plan.copies) == 0 || from != "" && !slices.ContainsFunc(plan.copies, func(f library.SameNameSkill) bool {
		return f.Path == from && !f.Same
	}) {
		return nil, core.ErrChanged
	}
	fresh, err := lib.skillCopies(ctx, plan.name)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(plan, fresh) {
		return nil, core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	res, err := library.PickSkillCopy(plan.name, from)
	if res == nil {
		return nil, errors.New("合并中断，请检查资源库、Agent 目录和本机备份后重新扫描")
	}
	return res, err
}
