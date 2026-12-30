package resources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// GroupSkills adds to a group. Separate additions from removals so each
// edit takes one native operation and one sync, including cross-group moves.
const (
	groupCreate   = "新建分组"
	groupAdd      = "添加成员"
	groupRemove   = "移出成员"
	groupRename   = "重命名"
	groupDissolve = "解散分组"
	groupAssign   = "批量分配"
	groupWithdraw = "批量撤下"
)

type skillGroupChange struct {
	action, group, name string
	skills, agents      []string
}

func (d *Library) skillGroups(lib *ResourceLibrary) {
	d.Host.PromptSheet(d.skillGroupSheet(lib))
}

func (d *Library) skillGroupSheet(lib *ResourceLibrary) *core.Sheet {
	// Group operations use the whole library, even when the page is scoped
	// to a project, a single agent, or a search result.
	skills := lib.Categories["技能"]
	groups := map[string][]string{}
	for _, skill := range skills {
		if skill.group != "" {
			groups[skill.group] = append(groups[skill.group], skill.Name)
		}
	}
	names := slices.Sorted(maps.Keys(groups))
	form := &core.Sheet{Title: "技能分组"}
	form.Body = func(c *ui.Context) {
		widgets.Row(c, 40).Gap(8).Children(func() {
			widgets.IconButton(c, "plus", groupCreate, true, func() { d.editSkillGroup(lib, "", groupCreate) }).Disabled(len(skills) == 0)
			widgets.Button(c, groupAssign, false, func() { d.editSkillGroup(lib, "", groupAssign) }).Disabled(len(skills) == 0)
			widgets.Button(c, groupWithdraw, false, func() { d.editSkillGroup(lib, "", groupWithdraw) }).Disabled(len(skills) == 0)
			ui.Spacer(c)
			widgets.Label(c, fmt.Sprintf("%d 组 · 共 %d 个技能", len(groups), len(skills)), 13, widgets.Body)
		})
		if len(names) == 0 {
			widgets.Empty(c, "暂无技能分组")
			return
		}
		for _, name := range names {
			row := c.Key(name)
			members := groups[name]
			action := func(verb string) ui.Element {
				return widgets.Button(row, verb, false, func() { d.editSkillGroup(lib, name, verb) }).Label(verb + " " + name)
			}
			widgets.Rule(row)
			widgets.Row(row, 44).Gap(6).Children(func() {
				widgets.Tip(row, widgets.Flex(widgets.Label(row, name, 15, widgets.Ink)).FontWeight(600), name)
				widgets.Label(row, fmt.Sprintf("%d 个技能", len(members)), 13, widgets.Body)
				action(groupRename)
				action(groupDissolve)
			})
			note := strings.Join(members, "、")
			widgets.Tip(row, widgets.Label(row, note, 13, widgets.Body).FillWidth(), note)
			widgets.Row(row, 48).Gap(6).Children(func() {
				action(groupAdd).Disabled(len(members) == len(skills))
				action(groupRemove).Disabled(len(members) < 2)
				ui.Spacer(row)
				action(groupAssign)
				action(groupWithdraw)
			})
		}
	}
	return form
}

// Only installed, eligible targets may receive a new assignment. An agent
// that is no longer available can still have its saved assignment withdrawn.
func (lib *ResourceLibrary) skillGroupAgents(skills []Resource, withdraw bool) []assignment {
	var current []string
	if withdraw {
		for _, skill := range skills {
			current = append(current, skill.Agents...)
		}
		slices.Sort(current)
		current = slices.Compact(current)
	}
	options := assignments(lib.agentsFor("技能"), current)
	if withdraw {
		options = slices.DeleteFunc(options, func(a assignment) bool { return !a.on })
		for i := range options {
			options[i].on = false
		}
	}
	return options
}

func (d *Library) editSkillGroup(lib *ResourceLibrary, group, action string) {
	draft := skillGroupChange{action: action, group: group}
	if action == groupRename {
		draft.name = group
	}
	batch := action == groupAssign || action == groupWithdraw
	var candidates []Resource
	for _, skill := range lib.Categories["技能"] {
		if action == groupAdd && skill.group == group {
			continue
		}
		if group != "" && action != groupAdd && skill.group != group {
			continue
		}
		candidates = append(candidates, skill)
	}
	selected := make([]bool, len(candidates))
	if batch && group != "" {
		for i := range selected {
			selected[i] = true
		}
	}
	var options []assignment
	if batch {
		options = lib.skillGroupAgents(candidates, action == groupWithdraw)
	}
	var query string
	form := &core.Sheet{Back: true, Title: action, Submit: "预览操作", Transient: true}
	form.Body = func(c *ui.Context) {
		if group != "" {
			widgets.KeyValue(c, "当前分组", group)
		}
		if action == groupCreate || action == groupRename {
			widgets.Input(c, "分组名称", "填写分组名称", &draft.name).Label("输入分组名称")
		}
		if action == groupRename || action == groupDissolve {
			names := make([]string, len(candidates))
			for i, s := range candidates {
				names[i] = s.Name
			}
			widgets.SectionLabel(c, "组内技能")
			widgets.Paragraph(c, strings.Join(names, "、"))
			if action == groupDissolve {
				widgets.Paragraph(c, "解散后保留技能文件及其分配。")
			}
			return
		}
		switch action {
		case groupAssign:
			pickAgents(c, options)
		case groupWithdraw:
			widgets.SectionLabel(c, "从所选 Agent 撤下全局分配")
			if len(options) == 0 {
				widgets.Empty(c, "这些技能尚未分配给 Agent")
				return
			}
			ui.Row(c).FillWidth().Wrap().Gap(7).PaddingY(10).Children(func() {
				for i := range options {
					a := &options[i]
					widgets.Tip(c, agentButton(c, "选择 "+a.agent.ID, a.agent, a.on, func() { a.on = !a.on }).MaxWidth(210), a.agent.Name)
				}
			})
		}
		skillPicker(c, candidates, selected, &query, false)
	}
	form.SubmitLocal = func() {
		form.Issue = ""
		change := draft
		for i, skill := range candidates {
			if selected[i] {
				change.skills = append(change.skills, skill.Name)
			}
		}
		change.agents = chosenAgents(options)
		if (action == groupCreate || action == groupRename) && strings.TrimSpace(change.name) == "" {
			form.Issue = "请填写分组名称"
			return
		}
		if action != groupRename && action != groupDissolve && len(change.skills) == 0 {
			form.Issue = "请至少选择一个技能"
			return
		}
		if batch && len(change.agents) == 0 {
			form.Issue = "请至少选择一个 Agent"
			return
		}
		d.Host.Prepare("操作预览", func(ctx context.Context) (*core.Sheet, error) {
			summary, err := lib.skillGroupPreview(ctx, change)
			if err != nil {
				return nil, err
			}
			return &core.Sheet{Back: true, Title: "操作预览", Submit: "确认" + action, Body: func(c *ui.Context) {
				widgets.Paragraph(c, summary)
				widgets.Paragraph(c, syncScope("技能"))
			}, Apply: func(ctx context.Context) (string, error) {
				return lib.applySkillGroup(ctx, change)
			}, Success: d.reopen(lib, "技能分组", func(_ context.Context, fresh *ResourceLibrary) (*core.Sheet, error) {
				return d.skillGroupSheet(fresh), nil
			})}, nil
		})
	}
	d.Host.PromptSheet(form)
}

func skillPicker(c *ui.Context, skills []Resource, selected []bool, query *string, showNotes bool) {
	resourcePicker(c, "技能", skills, selected, query, showNotes)
}

func resourcePicker(c *ui.Context, kind string, rows []Resource, selected []bool, query *string, showNotes bool) {
	if len(rows) == 0 {
		widgets.Empty(c, "没有可选择的"+kind)
		return
	}
	var visible []int
	count := 0
	for i, item := range rows {
		if selected[i] {
			count++
		}
		if widgets.Matches(*query, item.Name, item.group, item.Note) {
			visible = append(visible, i)
		}
	}
	widgets.Row(c, 46).Gap(6).Children(func() {
		widgets.Flex(widgets.SearchField(c, "筛选"+kind, query, "搜索"+kind+"名称或说明")).Label("筛选" + kind)
		widgets.Label(c, fmt.Sprintf("已选 %d", count), 13, widgets.Body)
		widgets.Button(c, "全选匹配", false, func() {
			for _, i := range visible {
				selected[i] = true
			}
		}).Disabled(len(visible) == 0)
		widgets.Button(c, "清空", false, func() { clear(selected) }).Disabled(count == 0)
	})
	if len(visible) == 0 {
		widgets.Empty(c, "没有匹配的"+kind)
	}
	draw := func(i int) {
		s := rows[i]
		row := c.Key(fmt.Sprintf("%s:%d", kind, i))
		widgets.Row(row, 36).Gap(6).Children(func() {
			widgets.Flex(ui.Checkbox(row, &selected[i], s.Name).Label("选择" + kind + " " + s.Name))
			if s.disabled {
				widgets.Label(row, "已禁用", 13, widgets.Body)
			}
			if s.group != "" {
				widgets.Tip(row, widgets.Label(row, s.group, 13, widgets.Body).MaxWidth(150), s.group)
			}
		})
		if showNotes && s.Note != "" {
			widgets.Row(row, 22).PaddingLeft(24).MarginBottom(5).Children(func() {
				widgets.Tip(row, widgets.Flex(widgets.Label(row, s.Note, 13, widgets.Body)), s.Note)
			})
		}
	}
	if len(visible) > 20 {
		_, height := c.Size()
		ui.List(c.Key(kind+":"+*query), nil, len(visible), func(i int) {
			draw(visible[i])
		}).FillWidth().Height(max(150, height-360)).PaddingRight(widgets.ScrollGutter)
		return
	}
	for _, i := range visible {
		draw(i)
	}
}

// Validate against the original bytes. The page flattens group membership
// and cannot represent duplicate group names or conflicting owners.
func (lib *ResourceLibrary) skillGroupPreview(ctx context.Context, change skillGroupChange) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	data, err := lib.current()
	if err != nil {
		return "", err
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return "", err
	}
	skills := map[string]*library.Skill{}
	for _, s := range saved.Skills {
		if s.Name == "" || skills[s.Name] != nil {
			return "", errors.New("技能名称为空或重复，请检查资源库")
		}
		skills[s.Name] = s
	}
	groups := map[string][]string{}
	owner := map[string]string{}
	for _, g := range saved.SkillGroups {
		if _, exists := groups[g.Name]; exists || g.Name == "" || strings.TrimSpace(g.Name) != g.Name {
			return "", errors.New("资源库中的分组名称无效或重复，请检查分组")
		}
		groups[g.Name] = nil
		for _, name := range g.Skills {
			// Magpie prunes absent skills when editing a group.
			if skills[name] == nil {
				continue
			}
			if owner[name] != "" {
				return "", errors.New("技能存在重复的分组记录，请检查分组")
			}
			owner[name] = g.Name
			groups[g.Name] = append(groups[g.Name], name)
		}
	}
	if change.group != "" && len(groups[change.group]) == 0 {
		return "", core.ErrChanged
	}
	if change.action == groupCreate || change.action == groupRename {
		change.name = strings.TrimSpace(change.name)
		if change.name == "" || strings.IndexFunc(change.name, unicode.IsControl) >= 0 {
			return "", errors.New("请填写单行分组名称")
		}
		if _, exists := groups[change.name]; exists {
			return "", errors.New("分组名称已被使用，请换一个名称")
		}
	}
	if change.action == groupRename || change.action == groupDissolve {
		members := strings.Join(groups[change.group], "、")
		if change.group == "" {
			return "", core.ErrChanged
		}
		if change.action == groupRename {
			return fmt.Sprintf("将「%s」重命名为「%s」。\n组内技能　%s", change.group, change.name, members), nil
		}
		return fmt.Sprintf("解散「%s」，保留全部技能文件和分配。\n组内技能　%s", change.group, members), nil
	}
	if len(change.skills) == 0 {
		return "", errors.New("请至少选择一个技能")
	}
	seen := map[string]bool{}
	moved := map[string][]string{}
	for _, name := range change.skills {
		if skills[name] == nil || seen[name] {
			return "", core.ErrChanged
		}
		seen[name] = true
		switch change.action {
		case groupCreate, groupAdd:
			if owner[name] != "" {
				moved[owner[name]] = append(moved[owner[name]], name)
			}
		default:
			if change.group != "" && owner[name] != change.group {
				return "", core.ErrChanged
			}
		}
	}
	switch change.action {
	case groupCreate, groupAdd:
		target := change.group
		if change.action == groupCreate {
			target = change.name
		}
		if target == "" || len(moved[target]) > 0 {
			return "", core.ErrChanged
		}
		lines := []string{fmt.Sprintf("%s「%s」\n加入 %d 个技能　%s", change.action, target, len(change.skills), strings.Join(change.skills, "、"))}
		for _, from := range slices.Sorted(maps.Keys(moved)) {
			line := "从「" + from + "」移入　" + strings.Join(moved[from], "、")
			if len(groups[from]) == len(moved[from]) {
				line += "（原分组将自动解散）"
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n"), nil
	case groupRemove:
		if change.group == "" {
			return "", core.ErrChanged
		}
		if len(change.skills) == len(groups[change.group]) {
			return "", errors.New("移出全部成员会解散分组，请使用「解散分组」")
		}
		return fmt.Sprintf("从「%s」移出 %d 个技能，保留技能文件和分配。\n%s", change.group, len(change.skills), strings.Join(change.skills, "、")), nil
	case groupAssign, groupWithdraw:
		return lib.skillAssignmentPreview(change, skills)
	}
	return "", core.ErrChanged
}

func (lib *ResourceLibrary) skillAssignmentPreview(change skillGroupChange, skills map[string]*library.Skill) (string, error) {
	if len(change.agents) == 0 {
		return "", errors.New("请至少选择一个 Agent")
	}
	on := change.action == groupAssign
	targets := lib.agentsFor("技能")
	var lines []string
	seen := map[string]bool{}
	for _, id := range change.agents {
		if id == "" || seen[id] {
			return "", core.ErrChanged
		}
		seen[id] = true
		if on && !slices.ContainsFunc(targets, func(a widgets.Item) bool { return a.ID == id }) {
			return "", core.ErrChanged
		}
		var changed []string
		for _, name := range change.skills {
			s := skills[name]
			if slices.Contains(s.Agents, id) == on {
				continue
			}
			if s.OffHere {
				name += "（本机禁用）"
			}
			changed = append(changed, name)
		}
		if len(changed) > 0 {
			lines = append(lines, fmt.Sprintf("%s · %d 个技能　%s", id, len(changed), strings.Join(changed, "、")))
		}
	}
	if len(lines) == 0 {
		return "", errors.New("选中的技能和 Agent 没有需要变更的分配")
	}
	title := "添加全局分配"
	if !on {
		title = "撤下全局分配"
	}
	if change.group != "" {
		title += " · 「" + change.group + "」"
	}
	return title + "\n" + strings.Join(lines, "\n") + "\n共用技能目录的 Agent 会联动。", nil
}

func (lib *ResourceLibrary) applySkillGroup(ctx context.Context, change skillGroupChange) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if _, err := lib.skillGroupPreview(ctx, change); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var res *library.Result
	var err error
	switch change.action {
	case groupCreate:
		res, err = library.GroupSkills("", change.name, change.skills)
	case groupAdd:
		res, err = library.GroupSkills("", change.group, change.skills)
	case groupRemove:
		res, err = library.UngroupSkills(change.group, change.skills)
	case groupRename:
		res, err = library.GroupSkills(change.group, change.name, nil)
	case groupDissolve:
		res, err = library.UngroupSkills(change.group, nil)
	case groupAssign, groupWithdraw:
		res, err = library.SomeSkillsAgents(change.skills, change.agents, change.action == groupAssign)
	}
	// changeLocked saves before syncing. A result with a final save error
	// already committed the edit, so the dialog must not invite a retry.
	if res != nil && err != nil {
		err = committedIssue("分组操作已保存，同步记录写入失败，请检查「同步分配」")
	}
	return changeResult("已完成"+change.action, libraryResult(res, err))
}
