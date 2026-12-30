package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (lib *ResourceLibrary) skillCatalog(ctx context.Context) (*library.Library, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if lib == nil {
		return nil, core.ErrChanged
	}
	data, err := lib.current()
	if err != nil {
		return nil, err
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(saved.Skills))
	for i, s := range saved.Skills {
		names[i] = s.Name
	}
	if err := uniqueSkillNames(names); err != nil {
		return nil, err
	}
	return saved, ctx.Err()
}

func uniqueSkillNames(names []string) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		key := strings.ToLower(name)
		if !simpleName(name) || seen[key] {
			return errors.New("技能名称无效或重复，请核对名称和大小写")
		}
		seen[key] = true
	}
	return nil
}

func (d *Library) skillManagement(lib *ResourceLibrary) {
	checks := make(map[string]skillCheck, len(d.skillChecks))
	for _, v := range d.skillChecks {
		checks[v.check.Name] = v
	}
	d.Host.Prepare("技能管理", func(ctx context.Context) (*core.Sheet, error) {
		saved, err := lib.skillCatalog(ctx)
		if err != nil {
			return nil, err
		}
		auto := saved.AutoUpdateSkills
		var remote []string
		for _, s := range saved.Skills {
			if remoteSkill(s) {
				remote = append(remote, s.Name)
			}
		}
		batches := managedSkillBatches(lib, saved, checks)
		skip := assignments(lib.agentsFor("技能"), saved.FoundSkip)
		skipped := len(saved.FoundSkip)
		return &core.Sheet{Title: "技能管理", Body: func(c *ui.Context) {
			widgets.LinkRow(c, "自动更新", fmt.Sprintf("%s · %d 个 GitHub / Git 技能", widgets.EnabledText(auto), len(remote)), func() {
				d.autoUpdateSkills(lib, auto, remote)
			})
			widgets.LinkRow(c, "同步与路由", "分配方式、同名冲突与技能入口", func() { d.skillRouting(lib, saved) })
			widgets.LinkRow(c, "发现已有技能", "扫描本机 Agent 与共享目录", func() { d.discoverSkills(lib) })
			if len(saved.Skills) > 0 {
				widgets.LinkRow(c, "扫描所有技能", "查看本机扫描结果", func() { d.scanResources(lib, "技能") })
			}
			if len(skip) > 0 {
				widgets.LinkRow(c, "扫描范围", fmt.Sprintf("已跳过 %d 个 Agent", skipped), func() { d.skillScanScope(lib, skip) })
			}
			if len(lib.Categories["技能"]) == 0 {
				return
			}
			widgets.SectionLabel(c, "批量操作 · 整个资源库")
			for _, action := range []string{groupAssign, groupWithdraw} {
				widgets.LinkRow(c, action, "全局 Agent 分配", func() { d.editSkillGroup(lib, "", action) })
			}
			for _, batch := range batches {
				widgets.LinkRow(c, batch.action, fmt.Sprintf("%d 个可选技能", len(batch.rows)), func() {
					d.pickSkills(lib, batch, func(ctx context.Context, names []string) (string, error) {
						return lib.applyManagedSkills(ctx, batch.action, names)
					})
				})
			}
		}}, nil
	})
}

func (d *Library) autoUpdateSkills(lib *ResourceLibrary, enabled bool, remote []string) {
	verb := "开启自动更新"
	if enabled {
		verb = "关闭自动更新"
	}
	d.Host.PromptSheet(&core.Sheet{Title: "技能自动更新", Submit: verb, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "本机", widgets.EnabledText(enabled))
		if enabled {
			widgets.Paragraph(c, "关闭后，仍可手动检查和更新技能。")
		} else {
			widgets.Paragraph(c, "开启时立即检查 GitHub 和 Git 来源，之后由运行中的网关约每 12 小时检查更新。整组安装的目录还可能自动加入新技能。")
			widgets.Paragraph(c, "本地改动、来源已移除的技能会保留。开启技能扫描时，新增警告需逐项确认。")
		}
		widgets.Paragraph(c, syncScope("技能"))
		if len(remote) > 0 {
			widgets.SectionLabel(c, "当前远程技能")
			widgets.Paragraph(c, strings.Join(remote, "、"))
		}
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		saved, err := lib.skillCatalog(ctx)
		if err != nil {
			return "", err
		}
		if saved.AutoUpdateSkills != enabled {
			return "", core.ErrChanged
		}
		if !enabled {
			for _, s := range saved.Skills {
				if remoteSkill(s) && (!validSkillSource(s) || s.Bundle != "" || linkedSkill(s.Name)) {
					return "", fmt.Errorf("请先核对「%s」的来源、插件归属或外部链接", s.Name)
				}
			}
		}
		res, err := library.SetAutoUpdateSkillsCtx(ctx, !enabled)
		return skillOperationResult(verb, nil, res, err)
	}, Success: func(message string) { d.skillOperationDone(message, !enabled) }})
}

type skillBatch struct {
	action, note string
	rows         []Resource
}

func (d *Library) pickSkills(lib *ResourceLibrary, batch skillBatch, apply func(context.Context, []string) (string, error)) {
	var query string
	selected := make([]bool, len(batch.rows))
	form := &core.Sheet{Title: batch.action, Transient: true}
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, batch.note)
		skillPicker(c, batch.rows, selected, &query, true)
	}
	if len(selected) == 0 {
		d.Host.PromptSheet(form)
		return
	}
	var preview *core.Sheet
	form.Submit = "预览操作"
	form.Apply = func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := lib.current(); err != nil {
			return "", err
		}
		var names, details []string
		for i, row := range batch.rows {
			if !selected[i] {
				continue
			}
			names = append(names, row.Name)
			line := row.Name
			if row.group != "" {
				line += " · " + row.group
			}
			if row.Note != "" {
				line += "\n" + row.Note
			}
			if row.Agents != nil || len(row.projects) > 0 || row.disabled || row.external || row.bundle != "" {
				line += "\n" + impact(row)
			}
			details = append(details, line)
		}
		if len(names) == 0 {
			return "", errors.New("请至少选择一个技能")
		}
		if err := uniqueSkillNames(names); err != nil {
			return "", err
		}
		// Capture this preview's names. Going back and selecting different
		// rows must never change a confirmation already on display.
		preview = &core.Sheet{Title: "操作预览", Submit: "确认" + batch.action, Body: func(c *ui.Context) {
			widgets.KeyValue(c, batch.action, fmt.Sprintf("%d 个技能", len(names)))
			widgets.Paragraph(c, batch.note)
			if batch.action != skillLeave {
				widgets.Paragraph(c, syncScope("技能"))
			}
			widgets.Button(c, "返回修改", false, func() { d.Host.PromptSheet(form) })
			for _, line := range details {
				widgets.Rule(c)
				widgets.Paragraph(c, line)
			}
		}, Apply: func(ctx context.Context) (string, error) {
			return apply(ctx, names)
		}, Success: func(message string) { d.skillOperationDone(message, batch.action == skillUpdate) }}
		return "", nil
	}
	form.Success = func(string) { d.Host.PromptSheet(preview) }
	d.Host.PromptSheet(form)
}

func (d *Library) skillOperationDone(message string, updates bool) {
	d.skillChecks = nil
	d.Host.PromptSheet(&core.Sheet{Title: "技能操作结果", Body: func(c *ui.Context) {
		widgets.Paragraph(c, message)
		if updates {
			widgets.LinkRow(c, "检查更新", "逐项查看来源状态、改动和警告", d.CheckSkillUpdates)
		}
	}})
}

// Magpie may save part of a batch before reporting failures. Show the names
// and recovery steps, never raw git diagnostics, source addresses or commands.
func skillOperationResult(action string, names []string, res *library.Result, err error) (string, error) {
	if res == nil {
		if err != nil {
			return "", errors.New(action + "未完成，请刷新并核对来源、目录权限与资源库状态")
		}
		return "", errors.New("未收到技能操作结果，请刷新资源库")
	}
	var lines []string
	handled := make(map[string]bool)
	add := func(label string, items []string) {
		if len(items) > 0 {
			lines = append(lines, fmt.Sprintf("%s %d 项　%s", label, len(items), strings.Join(items, "、")))
			for _, name := range items {
				handled[name] = true
			}
		}
	}
	add("已更新", res.Updated)
	add("已是最新", res.Current)
	add("已新装", res.Installed)
	add("来源已移除，保留本地版", res.Gone)
	var warned []string
	for _, h := range res.Warned {
		warned = append(warned, h.Name)
	}
	add("新增警告，请逐项确认", warned)
	problems := func(label string, list []library.Problem) {
		var failed []string
		for _, p := range list {
			name, ok := strings.CutPrefix(p.What, "skill:")
			if !ok || !simpleName(name) {
				name = "未知技能"
			}
			failed = append(failed, name)
		}
		add(label, failed)
	}
	problems("更新失败，请逐项检查本地改动与来源", res.Unupdated)
	problems("导入失败，请重新扫描", res.Unimported)
	problems("移交失败，请检查共享目录", res.Unmoved)
	problems("移除失败，请检查目录权限", res.Unremoved)
	problems("已跳过", res.Skipped)
	if len(names) == 0 {
		lines = append([]string{"已" + action}, lines...)
	} else {
		// Import, takeover and removal list only their failures. Updates
		// explicitly list successes, so an unreported update is unresolved.
		var other []string
		for _, name := range names {
			if !handled[name] {
				other = append(other, name)
			}
		}
		if action == skillUpdate {
			add("未确认更新，请重新检查", other)
		} else {
			add(action+"成功", other)
		}
	}
	if len(res.Problems) > 0 {
		lines = append(lines, fmt.Sprintf("%d 个同步问题，请检查「同步分配」", len(res.Problems)))
	}
	if err != nil {
		lines = append(lines, "操作已保存，同步记录写入失败，请检查「同步分配」")
	}
	return strings.Join(lines, "\n"), nil
}
