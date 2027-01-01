package resources

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Magpie v0.1.7906 keeps the parsed definition in SubagentCandidate.s.
// Read just the model it will import, including for a cached Git probe.
// A leftover model key means Magpie could not lift it into the definition.
func candidateModel(candidate library.SubagentCandidate) (string, error) {
	parsed := reflect.ValueOf(candidate).FieldByName("s")
	if parsed.Kind() != reflect.Pointer || parsed.IsNil() || parsed.Type() != reflect.TypeFor[*library.Subagent]() {
		return "", core.ErrChanged
	}
	definition := parsed.Elem()
	front := definition.FieldByName("Front")
	for i := 0; i < front.Len(); i++ {
		if front.Index(i).FieldByName("Key").String() == "model" {
			return "", errors.New("请检查 Markdown 中的模型 ID")
		}
	}
	model := definition.FieldByName("Model").String()
	if !validModelID(model) {
		return "", errors.New("模型 ID 无效")
	}
	return model, nil
}

func (p *sourceImport) readSubagents(ctx context.Context) error {
	probe, err := library.ProbeSubagents(p.source)
	if err != nil {
		return errors.New("未读到子 Agent，请检查来源和 Markdown 文件开头的 name、description")
	}
	saved, err := storedLibrary()
	if err != nil {
		return err
	}
	existing := make(map[string]*library.Subagent, len(saved.Subagents))
	for _, s := range saved.Subagents {
		existing[s.Name] = s
	}
	p.local = probe.Kind == "folder"
	p.models = readSubagentModels()
	for _, item := range probe.Candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := widgets.Fallback(item.As, item.Name)
		row := Resource{Name: name, Note: bundleText(item.Description), group: "新增"}
		switch item.State {
		case "have":
			if p.project == "" {
				p.skipped = append(p.skipped, name+"（已是相同版本）")
				continue
			}
			row.group = "分配已有子 Agent"
		case "edited":
			p.skipped = append(p.skipped, name+"（保留本地修改）")
			continue
		case "update":
			row.group = "更新共享定义"
		}
		row.model, err = candidateModel(item)
		if err != nil {
			p.skipped = append(p.skipped, name+"  "+err.Error())
			continue
		}
		entry := sourceItem{row: row, path: item.Path, scan: item.Scan, sub: &item}
		if item.State != "" {
			previous := existing[name]
			if previous == nil {
				return core.ErrChanged
			}
			// The importer replaces the model, but retains the library's
			// reasoning effort and every existing global/project recipient.
			entry.effort = previous.Effort
			entry.row.Agents = previous.Agents
			entry.projectAgents = subagentProjectAgents(saved, *previous)
			for _, project := range saved.Projects {
				use := projectAssignment(project, "子 Agent", name)
				if use.configured() {
					entry.row.projects = append(entry.row.projects, use)
				}
			}
		}
		p.items = append(p.items, entry)
	}
	for _, left := range probe.Left {
		p.skipped = append(p.skipped, bundleText(left.Path)+"（内容无效或名称重复）")
	}
	return ctx.Err()
}

func (p *sourceImport) subagentTargets(item sourceItem, ids []string) (global, project []string) {
	global, project = item.row.Agents, item.projectAgents
	if p.project != "" {
		project = withInstallAgents(project, ids)
	} else if item.sub.State == "" {
		global = ids
	}
	return global, project
}

func (p *sourceImport) showSubagent(c *ui.Context, item sourceItem, ids []string) {
	global, project := p.subagentTargets(item, ids)
	if item.sub.State == "update" {
		widgets.KeyValue(c, "沿用全局分配", widgets.Fallback(strings.Join(global, "、"), "未分配"))
		for _, use := range item.row.projects {
			widgets.KeyValue(c, "同步更新项目", use.Dir+"  "+use.note())
		}
	}
	widgets.KeyValue(c, "定义模型", widgets.Fallback(bundleText(item.row.model), "由 Agent 选择"))
	widgets.KeyValue(c, "推理强度", widgets.Fallback(item.effort, "默认"))
	p.models.showTargets(c, item.row.model, item.effort, global, project)
}

func (p *sourceImport) checkSubagents(picked []sourceItem, ids []string, current subagentModels) error {
	for _, item := range picked {
		global, project := p.subagentTargets(item, ids)
		if (slices.Contains(project, "agy") || slices.Contains(project, "antigravity")) &&
			slices.Contains([]string{"self", "browser", "research", "deepagent", "review-agent"}, item.row.Name) {
			return fmt.Errorf("%s 是 Antigravity 保留名称，请调整名称或分配", item.row.Name)
		}
		if !current.sameTargets(p.models, item.row.model, global, project) {
			return core.ErrChanged
		}
		if err := current.checkTargets(item.row.Name, item.row.model, item.effort, withInstallAgents(global, project)); err != nil {
			return err
		}
	}
	return nil
}

func checkSubagentFiles(picked []sourceItem) error {
	saved, err := storedLibrary()
	if err != nil {
		return err
	}
	for _, item := range picked {
		if item.sub.State == "" {
			continue
		}
		i := slices.IndexFunc(saved.Subagents, func(s *library.Subagent) bool { return s.Name == item.row.Name })
		if i < 0 {
			return core.ErrChanged
		}
		s := saved.Subagents[i]
		if err := checkSubagentEdit(saved, *s, *s); err != nil {
			return err
		}
	}
	return nil
}

// ProjectSubagents replaces the complete recipient set for every name.
// Group identical unions so a mixed import preserves each row's old grants.
func (p *sourceImport) finishSubagents(res *library.Result, picked []sourceItem, ids []string) string {
	const incomplete = "子 Agent 已入库，请核对所选项的模型和分配"
	imported := res.Subagents
	saved, err := storedLibrary()
	if err != nil {
		return incomplete
	}
	project, err := installProject(saved.Projects, p.project)
	if err != nil {
		return incomplete
	}
	byName := make(map[string]*library.Subagent, len(saved.Subagents))
	for _, role := range saved.Subagents {
		byName[role.Name] = role
	}
	groups := make(map[string][]string)
	for _, item := range picked {
		name := item.row.Name
		s := byName[name]
		global, _ := p.subagentTargets(item, ids)
		if s == nil || !sameAgents(s.Agents, global) || subagentModelID(*s) != item.row.model || s.Effort != item.effort {
			return incomplete
		}
		if project == nil {
			continue
		}
		if !slices.Contains(imported.Added, name) && !slices.Contains(imported.Updated, name) && !slices.Contains(imported.Had, name) {
			return incomplete
		}
		existing := project.Subagents[name]
		targets := withInstallAgents(existing, ids)
		if !sameAgents(existing, targets) {
			key := strings.Join(targets, "\x00")
			groups[key] = append(groups[key], name)
		}
	}
	issues := len(res.Problems) > 0
	for targets, names := range groups {
		result, err := library.ProjectSubagents(p.project, names, strings.Split(targets, "\x00"))
		if err != nil || result == nil {
			return incomplete
		}
		issues = issues || len(result.Problems) > 0
	}
	if issues {
		return "子 Agent 已保存，部分同步未完成，请检查「同步分配」"
	}
	summary := fmt.Sprintf("新增 %d 个子 Agent，更新 %d 个", len(imported.Added), len(imported.Updated))
	if project != nil {
		return i18n.F("%s，项目分配 %d", summary, len(picked))
	}
	return i18n.F("%s  保留 %d", summary, len(imported.Had)+len(imported.Kept))
}
