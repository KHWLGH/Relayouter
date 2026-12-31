package resources

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type skillConflict struct{ name, agent string }

type syncReport struct {
	summary, details string
	conflicts        []skillConflict
	catalog          *ResourceLibrary
}

func newSyncReport(res *library.Result) syncReport {
	failed := len(library.Failed(res.Problems))
	report := syncReport{summary: fmt.Sprintf("已更新 %d 个 Agent，%d 项写入受阻，%d 项不受支持。", len(res.Changed), failed, len(res.Problems)-failed)}
	var lines []string
	if len(res.Changed) > 0 {
		lines = append(lines, strings.Join(res.Changed, "、"))
	}
	for _, p := range res.Problems {
		reason := "写入失败"
		switch {
		case p.Own:
			reason = "已有本地资源"
			if name, ok := strings.CutPrefix(p.What, "skill:"); ok && simpleName(name) && p.Agent != "" && !p.Unfit {
				item := skillConflict{name, p.Agent}
				if !slices.Contains(report.conflicts, item) {
					report.conflicts = append(report.conflicts, item)
				}
				continue
			}
		case p.Unfit:
			reason = "此 Agent 不支持"
		}
		lines = append(lines, strings.Join([]string{p.Agent, p.What, reason}, "  "))
	}
	if res.Backup != "" {
		lines = append(lines, "本次备份　"+res.Backup)
	}
	if len(report.conflicts) > 0 {
		// Sync saves its own ledger. Confirm against that revision, not the
		// one from before the operation or a subsequent refresh.
		if data, err := libraryBytes(); err == nil {
			report.catalog = &ResourceLibrary{dir: settings.Dir(), revision: sha256.Sum256(data)}
		}
	}
	report.details = strings.Join(lines, "\n")
	return report
}

func (d *Library) showSyncReport(report syncReport) {
	d.Host.PromptSheet(&core.Sheet{Title: "同步结果", Body: func(c *ui.Context) {
		widgets.Paragraph(c, report.summary)
		if len(report.conflicts) > 0 {
			widgets.SectionLabel(c, "同名技能冲突")
			if len(report.conflicts) > 1 && report.catalog != nil {
				widgets.LinkRow(c, "批量处理冲突", "选择 Agent 与技能，核对文件差异", func() { d.batchConflicts(report) })
			}
			for _, item := range report.conflicts {
				if report.catalog == nil {
					widgets.KeyValue(c, item.name, item.agent+"，请重新同步")
					continue
				}
				widgets.LinkRow(c, item.agent+"  "+item.name, "处理冲突", func() {
					d.openSkillConflict(report.catalog, item)
				})
			}
		}
		if report.details != "" {
			widgets.Paragraph(c, report.details)
		}
	}})
}

func (d *Library) openSkillConflict(lib *ResourceLibrary, item skillConflict) {
	d.Host.Prepare("处理技能冲突", func(ctx context.Context) (*core.Sheet, error) {
		plan, err := lib.skillConflictPlan(ctx, item)
		if err != nil {
			return nil, err
		}
		return d.skillConflictSheet(lib, plan), ctx.Err()
	})
}

type skillResolution struct {
	skillConflict
	shared  []string
	path    string
	version [32]byte
	diff    []library.FileDiff
}

func (lib *ResourceLibrary) skillConflictPlan(ctx context.Context, item skillConflict) (skillResolution, error) {
	plan := skillResolution{skillConflict: item}
	data, err := lib.current()
	if err != nil {
		return plan, err
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return plan, err
	}
	if !simpleName(item.name) || !slices.ContainsFunc(saved.Skills, func(s *library.Skill) bool {
		return s.Name == item.name && !s.OffHere && slices.Contains(s.Agents, item.agent)
	}) {
		return plan, core.ErrChanged
	}
	for _, t := range library.Targets() {
		if t.Agent == nil || t.Agent.ID != item.agent || t.Gone || t.Unreached != nil || t.Skills == "" {
			continue
		}
		plan.shared = t.SameSkills
		// Indexed and shared skills may live at another path. Offer takeover
		// only for an actual copy Magpie recognizes and can compare.
		path := filepath.Join(t.Skills, item.name)
		if len(t.Desktop) == 0 && t.OMB == "" && plainDir(path, false) == nil && plainDir(library.SkillPath(item.name), false) == nil {
			if diff, err := library.SkillCopyDiff(item.name, path); err == nil && len(diff) > 0 {
				if version, err := copyFingerprint(ctx, []string{library.SkillPath(item.name), path}); err == nil {
					plan.path, plan.version, plan.diff = path, version, diff
				}
			}
		}
		return plan, nil
	}
	return plan, core.ErrChanged
}

func (lib *ResourceLibrary) resolveSkill(ctx context.Context, plan skillResolution, useLibrary bool) (*library.Result, error) {
	return lib.resolveConflicts(ctx, []skillResolution{plan}, useLibrary)
}

func (lib *ResourceLibrary) resolveConflicts(ctx context.Context, plans []skillResolution, useLibrary bool) (*library.Result, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	own := map[string][]string{}
	for _, plan := range plans {
		fresh, err := lib.skillConflictPlan(ctx, plan.skillConflict)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(fresh, plan) || useLibrary && plan.path == "" {
			return nil, core.ErrChanged
		}
		own[plan.agent] = append(own[plan.agent], plan.name)
	}
	if len(own) == 1 {
		for agent, names := range own {
			if useLibrary {
				return library.UseLibrarySkills(names, agent)
			}
			return library.KeepAgentSkills(names, agent)
		}
	}
	return library.SettleOwnSkills(own, useLibrary)
}

func (d *Library) batchConflicts(report syncReport) {
	d.Host.Prepare("批量处理冲突", func(ctx context.Context) (*core.Sheet, error) {
		var plans []skillResolution
		var rows []Resource
		for _, item := range report.conflicts {
			if slices.ContainsFunc(plans, func(p skillResolution) bool {
				return p.name == item.name && (p.agent == item.agent || slices.Contains(p.shared, item.agent))
			}) {
				continue
			}
			p, err := report.catalog.skillConflictPlan(ctx, item)
			if err != nil {
				return nil, err
			}
			plans = append(plans, p)
			note := "仅可保留 Agent 版"
			if p.path != "" {
				note = fmt.Sprintf("%d 个文件有差异", len(p.diff))
			}
			if len(p.shared) > 0 {
				note += " 共用目录 " + strings.Join(p.shared, "、")
			}
			rows = append(rows, Resource{Name: item.agent + "  " + item.name, Note: note})
		}
		choice, query := "own", ""
		selected := make([]bool, len(rows))
		form := &core.Sheet{Back: true, Title: "批量处理冲突", Submit: "核对冲突", Transient: true}
		form.Body = func(c *ui.Context) {
			widgets.ChoiceBar(c, "冲突处理", choice, []widgets.NamedValue{{Value: "own", Name: "保留 Agent 版"}, {Value: "library", Name: "使用资源库版"}}, false, func(id string) { choice = id })
			resourcePicker(c, "冲突", rows, selected, &query, true)
		}
		form.SubmitLocal = func() {
			useLibrary := choice == "library"
			var chosen []skillResolution
			for i, p := range plans {
				if !selected[i] {
					continue
				}
				if useLibrary && p.path == "" {
					form.Issue = rows[i].Name + " 无法安全替换，请取消选择或保留 Agent 版"
					return
				}
				chosen = append(chosen, p)
			}
			if len(chosen) == 0 {
				form.Issue = "请先选择冲突项"
				return
			}
			form.Issue = ""
			var next syncReport
			d.Host.PromptSheet(&core.Sheet{Title: "核对冲突", Back: true, Submit: "确认处理", Body: func(c *ui.Context) {
				if useLibrary {
					widgets.Paragraph(c, "先备份 Agent 同名目录，再写入资源库版。共用目录的 Agent 也将使用新版本。")
				} else {
					widgets.Paragraph(c, "保留各 Agent 原文件，撤下对应的资源库分配，包括共用同一目录的 Agent。")
				}
				for _, p := range chosen {
					title := strings.Join(append([]string{p.agent}, p.shared...), "、") + "  " + p.name
					if p.path == "" {
						widgets.KeyValue(c, p.name, p.agent)
						continue
					}
					widgets.LinkRow(c, title, fmt.Sprintf("查看差异  %d 个文件", len(p.diff)), func() { d.Host.PromptSheet(skillDiffSheet(p.name, p.agent, p.diff)) })
				}
			}, Apply: func(ctx context.Context) (string, error) {
				res, err := report.catalog.resolveConflicts(ctx, chosen, useLibrary)
				if err != nil {
					return "", err
				}
				next = newSyncReport(res)
				return "", nil
			}, Success: func(string) { d.skillChecks = nil; d.showSyncReport(next) }})
		}
		return form, nil
	})
}

func (d *Library) skillConflictSheet(lib *ResourceLibrary, plan skillResolution) *core.Sheet {
	choice := "own"
	var next syncReport
	return &core.Sheet{Title: "处理技能冲突", Back: true, Submit: "确认处理", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "技能", plan.name)
		widgets.KeyValue(c, "Agent", plan.agent)
		if len(plan.shared) > 0 {
			widgets.KeyValue(c, "共用目录", strings.Join(plan.shared, "、"))
		}
		if plan.path != "" {
			widgets.ChoiceBar(c, "冲突处理", choice, []widgets.NamedValue{
				{Value: "own", Name: "保留 Agent 版"}, {Value: "library", Name: "使用资源库版"},
			}, false, func(value string) { choice = value })
		}
		if choice == "library" {
			widgets.Paragraph(c, "Magpie 会把 Agent 的同名技能移到备份，再写入资源库版。共享目录的其他使用者也会受到影响。")
		} else {
			widgets.Paragraph(c, "保留 Agent 的同名技能，并取消资源库对该 Agent 及共用此目录的 Agent 的分配。")
		}
		widgets.LinkRow(c, "比较全部副本", "查看各 Agent 版本，选择合并", func() { d.openSkillCopies(lib, plan.name) })
		if plan.path != "" {
			widgets.KeyValue(c, "本地目录", plan.path)
			widgets.LinkRow(c, "查看差异", fmt.Sprintf("%d 个文件", len(plan.diff)), func() {
				d.Host.Prepare("查看差异", func(ctx context.Context) (*core.Sheet, error) {
					return skillDiffSheet(plan.name, plan.agent, plan.diff), ctx.Err()
				})
			})
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		res, err := lib.resolveSkill(ctx, plan, choice == "library")
		if err != nil {
			return "", err
		}
		next = newSyncReport(res)
		return "", nil
	}, Success: func(string) {
		d.skillChecks = nil
		d.showSyncReport(next)
	}}
}
