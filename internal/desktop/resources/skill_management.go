package resources

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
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
		var gone skillBatch
		for _, batch := range managedSkillBatches(lib, saved, nil) {
			if batch.action == skillGone {
				gone = batch
			}
		}
		skip := assignments(lib.agentsFor("技能"), saved.FoundSkip)
		skipped := len(saved.FoundSkip)
		return &core.Sheet{Title: "技能管理", Body: func(c *ui.Context) {
			widgets.LinkRow(c, "自动更新", i18n.F("%s  %d 个 GitHub / Git 技能", widgets.EnabledText(auto), len(remote)), func() {
				d.autoUpdateSkills(lib, auto, remote)
			})
			widgets.LinkRow(c, "同步与路由", "分配方式、同名冲突与技能入口", func() { d.skillRouting(lib, saved) })
			widgets.LinkRow(c, "技能更新", "检查版本、同仓库新增和来源已移除项", func() {
				d.openSkillOffers(lib, skillBatch{})
			})
			if len(gone.rows) > 0 {
				widgets.LinkRow(c, skillGone, fmt.Sprintf("%d 个技能 将移入回收站", len(gone.rows)), func() {
					d.Host.PromptSheet(d.skillBatchSheet(lib, gone, nil, lib.applyManagedSkills))
				})
			}
			widgets.LinkRow(c, "发现本机资源", "筛选技能，导入、接管或处理同名副本", func() { d.discoverSkills(lib) })
			if len(skip) > 0 {
				widgets.LinkRow(c, "扫描范围", fmt.Sprintf("技能发现已跳过 %d 个 Agent", skipped), func() { d.skillScanScope(lib, skip) })
			}
		}}, nil
	})
}

const skillAutoEnable = "开启自动更新"

func (d *Library) autoUpdateSkills(lib *ResourceLibrary, enabled bool, remote []string) {
	verb := skillAutoEnable
	if enabled {
		verb = "关闭自动更新"
	}
	d.Host.PromptSheet(&core.Sheet{Title: "技能自动更新", Back: true, Submit: verb, Body: func(c *ui.Context) {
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
	}, Success: func(message string) { d.skillOperationDone(message, verb) }})
}

type skillBatch struct {
	action, note string
	rows         []Resource
}

func (d *Library) skillBatchSheet(lib *ResourceLibrary, batch skillBatch, offers []library.NewSkill,
	apply func(context.Context, string, []string, ...library.NewSkill) (string, error)) *core.Sheet {
	var query, newQuery string
	selected := make([]bool, len(batch.rows))
	newRows := skillOfferRows(offers)
	picked := make([]bool, len(offers))
	form := &core.Sheet{Title: batch.action, Back: true, Transient: true, Submit: "预览操作"}
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, batch.note)
		if len(batch.rows) > 0 {
			skillPicker(c, batch.rows, selected, &query, true)
		}
		if len(offers) > 0 {
			if batch.action == skillUpdate {
				widgets.SectionLabel(c, "可随更新添加  整组安装的目录")
			}
			resourcePicker(c.Key("new"), "新增技能", newRows, picked, &newQuery, true)
		}
	}
	form.SubmitLocal = func() {
		form.Issue = ""
		var chosen []Resource
		for i, row := range batch.rows {
			if selected[i] {
				chosen = append(chosen, row)
			}
		}
		var additions []library.NewSkill
		for i, on := range picked {
			if on {
				additions = append(additions, offers[i])
			}
		}
		if len(chosen)+len(additions) == 0 {
			form.Issue = "请至少选择一个技能"
			return
		}
		d.previewSkillBatch(lib, batch, chosen, additions, apply)
	}
	return form
}

func (d *Library) previewSkillBatch(lib *ResourceLibrary, batch skillBatch, chosen []Resource, additions []library.NewSkill,
	apply func(context.Context, string, []string, ...library.NewSkill) (string, error)) {
	var names, details []string
	for _, row := range chosen {
		names = append(names, row.Name)
		line := row.Name
		if row.group != "" {
			line += "  " + row.group
		}
		if row.Note != "" {
			line += "\n" + row.Note
		}
		if row.Agents != nil || len(row.projects) > 0 || row.disabled || row.external || row.bundle != "" {
			line += "\n" + impact(row)
		}
		details = append(details, line)
	}
	action := batch.action
	if action == skillUpdate && len(names) == 0 {
		action = skillAddNew
	}
	d.Host.Prepare("操作预览", func(ctx context.Context) (*core.Sheet, error) {
		if err := uniqueSkillNames(names); err != nil {
			return nil, err
		}
		if _, err := lib.current(); err != nil {
			return nil, err
		}
		preview := &core.Sheet{Title: "操作预览", Back: true, Submit: "确认" + action}
		if action == skillAddNew && slices.ContainsFunc(additions, func(n library.NewSkill) bool { return n.Scan != nil }) {
			preview.Submit = "确认警告并添加"
		}
		preview.Body = func(c *ui.Context) {
			if len(names) > 0 {
				widgets.KeyValue(c, action, fmt.Sprintf("%d 个技能", len(names)))
				widgets.Paragraph(c, batch.note)
			}
			if action != skillLeave && action != skillIgnoreNew {
				widgets.Paragraph(c, syncScope("技能"))
			}
			for _, line := range details {
				widgets.Rule(c)
				widgets.Paragraph(c, line)
			}
			previewSkillOffers(c, additions, action == skillIgnoreNew)
		}
		preview.Apply = func(ctx context.Context) (string, error) {
			return apply(ctx, action, names, additions...)
		}
		preview.Success = func(message string) { d.skillOperationDone(message, action) }
		return preview, ctx.Err()
	})
}

func (d *Library) skillOperationDone(message, action string) {
	// After an addition or dismissal, match the other cached checks
	// against the new revision before offering another action.
	if action != skillAddNew && action != skillIgnoreNew {
		d.skillChecks = nil
	}
	d.Host.PromptSheet(&core.Sheet{Title: "技能操作结果", Body: func(c *ui.Context) {
		widgets.Paragraph(c, message)
		switch action {
		case skillRemoveFound:
			widgets.KeyValue(c, "备份目录", library.BackupDir())
			widgets.Paragraph(c, "按备份时间找到原 Agent 的 skills 目录，将所需文件夹复制回原位置。")
		case skillTakeOver, skillLeave, skillHandOver, skillImport:
			widgets.LinkRow(c, "重新发现技能", "核对剩余技能及处理失败的项目", func() { d.discover(nil, "skill", nil) })
		case skillAddNew, skillIgnoreNew, skillGone:
			widgets.LinkRow(c, "查看检查结果", "继续处理其他更新和新增技能", func() { d.skillUpdateList("", true) })
		case skillUpdate, skillAutoEnable:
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
			lines = append(lines, i18n.F("%s %d 项　%s", i18n.T(label), len(items), strings.Join(items, "、")))
			for _, name := range items {
				handled[name] = true
			}
		}
	}
	add("已更新", res.Updated)
	add("已是最新", res.Current)
	add("已新装", res.Installed)
	add("已有同源技能", res.Had)
	add("已链接", res.Linked)
	add("已备份原版", res.LinkedKept)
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
		if action != skillAddNew {
			lines = append([]string{"已" + action}, lines...)
		} else if len(lines) == 0 {
			lines = append(lines, "未确认添加结果，请重新检查新增技能")
		}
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
