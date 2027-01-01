package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const (
	batchAssign   = "批量分配"
	batchWithdraw = "批量撤下"
	batchEnable   = skillEnable
	batchDisable  = skillDisable
	batchRecycle  = skillTrash
)

type batchChange struct {
	row     Resource
	after   []string
	version [32]byte
}

type resourceBatch struct {
	kind, dir, action string
	ids               []string
	changes           []batchChange
	skipped           []string
}

func directAgents(r Resource, dir string) []string {
	if dir != "" {
		return r.useIn(dir).Agents
	}
	return r.Agents
}

func (lib *ResourceLibrary) planBatch(ctx context.Context, category, dir string, rows []Resource, action string, ids []string) (resourceBatch, error) {
	b := resourceBatch{kind: batchKind(category), dir: dir, action: action, ids: ids}
	raw, err := lib.current()
	if err != nil {
		return b, err
	}
	project, err := installProject(lib.projects, dir)
	if err != nil {
		return b, err
	}
	assigning := action == batchAssign || action == batchWithdraw
	if !batchSupported(category) || len(rows) == 0 || assigning != (len(ids) > 0) || (dir != "" && (!assigning || !supportsProjectFilter(category))) {
		return b, core.ErrChanged
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		if r.native != nil || r.Name == "" || seen[r.Name] || !slices.ContainsFunc(lib.Categories[category], func(row Resource) bool { return row.Name == r.Name }) {
			return b, core.ErrChanged
		}
		seen[r.Name] = true
		change := batchChange{row: r}
		reason := ""
		switch action {
		case batchEnable, batchDisable:
			if r.disabled != (action == batchEnable) {
				reason = "状态已符合"
			}
		case batchRecycle:
			if r.bundle != "" {
				reason = "请从所属插件「" + r.bundle + "」管理"
			}
		case batchAssign, batchWithdraw:
			before := directAgents(r, dir)
			if action == batchAssign {
				change.after = withInstallAgents(before, ids)
			} else {
				change.after = slices.DeleteFunc(slices.Clone(before), func(id string) bool { return slices.Contains(ids, id) })
			}
			switch {
			case sameAgents(before, change.after):
				reason = "分配已符合"
			case r.disabled && b.kind == "MCP 服务" && (dir == "" || action == batchAssign):
				reason = "服务已禁用"
			case project != nil && action == batchAssign:
				if err := r.useIn(dir).checkAgents(r.Name, change.after); err != nil {
					reason = err.Error()
				}
			}
			if reason == "" && b.kind == "子 Agent" && action == batchAssign {
				if err := lib.checkSubagentAssignment([]string{r.Name}, change.after); err != nil {
					reason = core.ErrorText(err)
				}
			}
		default:
			return b, core.ErrChanged
		}
		if reason != "" {
			b.skipped = append(b.skipped, r.Name+"  "+reason)
			continue
		}
		if b.sequential() && action != batchRecycle {
			change.version, err = batchVersion(raw, b.kind, r)
			if err != nil {
				return b, err
			}
		}
		b.changes = append(b.changes, change)
	}
	return b, nil
}

// The SDK can update a shared list of targets in one call. For operations
// that replace each resource's own target list, preserve the other grants.
func (b resourceBatch) sequential() bool {
	if b.dir != "" {
		return b.kind != "MCP 服务"
	}
	switch b.action {
	case batchAssign, batchWithdraw:
		return b.kind != "技能" && b.kind != "MCP 服务" && b.kind != "Hooks"
	case batchEnable, batchDisable:
		return b.kind == "插件"
	default:
		return true
	}
}

// A sync advances library.json between two writes. Compare the remaining
// definition, bundle components and project grants without list positions.
func batchVersion(raw []byte, kind string, row Resource) ([32]byte, error) {
	var empty [32]byte
	saved, err := decodeLibrary(raw)
	if err != nil {
		return empty, err
	}
	parts := selectedParts(saved, kind, row)
	fields := map[string]any{}
	for i := range parts {
		p := &parts[i]
		// The first sync of an older catalog creates the local Markdown
		// file and fills FileHash for every role. Check it against disk,
		// then compare the definition independently of that derived hash.
		if p.Kind == "子 Agent" {
			for _, s := range saved.Subagents {
				if s.Name != p.Key {
					continue
				}
				if err := checkSubagentEdit(saved, *s, *s); err != nil {
					return empty, err
				}
				if s.File == "" {
					s.FileHash = ""
				}
				break
			}
		}
		if err := p.change(saved, fields, false); err != nil {
			return empty, err
		}
		if err := p.changeProjects(saved, false, false); err != nil {
			return empty, err
		}
		p.Position = 0
		// Magpie serializes an empty assignment as [] on the first sync.
		var def map[string]json.RawMessage
		if err := json.Unmarshal(p.Definition, &def); err != nil {
			return empty, err
		}
		if string(def["agents"]) == "null" {
			def["agents"] = json.RawMessage("[]")
		}
		p.Definition, err = json.Marshal(def)
		if err != nil {
			return empty, err
		}
	}
	data, err := json.Marshal(parts)
	if err != nil {
		return empty, err
	}
	defer clear(data)
	return sha256.Sum256(data), nil
}

func (lib *ResourceLibrary) applyBatch(ctx context.Context, b resourceBatch) (string, error) {
	if len(b.changes) == 0 {
		return "", core.ErrChanged
	}
	if err := bundleCurrent(ctx, lib); err != nil {
		return "", err
	}
	msg, err := lib.runBatch(ctx, b)
	if err != nil {
		return "", err
	}
	if len(b.skipped) > 0 {
		msg += "\n跳过\n" + strings.Join(b.skipped, "\n")
	}
	return msg, nil
}

func (lib *ResourceLibrary) runBatch(ctx context.Context, b resourceBatch) (string, error) {
	if b.sequential() {
		return lib.batchInOrder(ctx, b)
	}
	names := make([]string, len(b.changes))
	for i, item := range b.changes {
		names[i] = item.row.Name
	}
	summary := i18n.F("%s完成，共 %d 项", i18n.T(b.action), len(names))
	if b.dir != "" {
		changes := map[string][]string{}
		for _, item := range b.changes {
			changes[item.row.Name] = item.after
		}
		return changeResult(summary, lib.projectServers(ctx, b.dir, changes))
	}
	if b.kind == "技能" && len(b.ids) == 0 {
		return lib.applyManagedSkills(ctx, b.action, names)
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := bundleCurrent(ctx, lib); err != nil {
		return "", err
	}
	var res *library.Result
	var err error
	switch {
	case b.action == batchEnable || b.action == batchDisable:
		res, err = library.ServersOn(names, b.action == batchEnable)
	case b.kind == "技能":
		res, err = library.SomeSkillsAgents(names, b.ids, b.action == batchAssign)
	case b.kind == "MCP 服务":
		res, err = library.SomeServersAgents(names, b.ids, b.action == batchAssign)
	case b.kind == "Hooks":
		res, err = library.SomeHooksAgents(names, b.ids, b.action == batchAssign)
	default:
		return "", core.ErrChanged
	}
	if err != nil {
		if res != nil {
			return "分配已保存，同步记录写入失败，请检查「同步分配」", nil
		}
		return "", err
	}
	if err := libraryResult(res, nil); err != nil {
		summary = core.ErrorText(err)
	}
	if len(b.ids) > 0 {
		return b.verifyTargets(summary), nil
	}
	return summary, nil
}

// SomeServersAgents and SomeHooksAgents skip unsupported transports or
// events silently. Report what was actually saved for each requested pair.
func (b resourceBatch) verifyTargets(summary string) string {
	saved, err := storedLibrary()
	if err != nil {
		return "操作已提交，读取结果失败，请刷新资源库"
	}
	actual := map[string][]string{}
	switch b.kind {
	case "MCP 服务":
		for _, s := range saved.MCP {
			actual[s.Name] = s.Agents
		}
	case "Hooks":
		for _, h := range saved.Hooks {
			actual[h.Name] = h.Agents
		}
	case "技能":
		for _, s := range saved.Skills {
			actual[s.Name] = s.Agents
		}
	}
	var skipped []string
	for _, item := range b.changes {
		for _, id := range b.ids {
			got, exists := actual[item.row.Name]
			if !exists || slices.Contains(got, id) != (b.action == batchAssign) {
				skipped = append(skipped, item.row.Name+"  "+id)
			}
		}
	}
	if len(skipped) > 0 {
		return i18n.F("已处理 %d 项，下列分配未生效，请检查 Agent 支持情况或共用配置。\n%s", len(b.changes), strings.Join(skipped, "\n"))
	}
	return summary
}

func (lib *ResourceLibrary) batchInOrder(ctx context.Context, b resourceBatch) (message string, resultErr error) {
	cursor := &ResourceLibrary{dir: lib.dir, revision: lib.revision}
	var done []string
	if b.action == batchRecycle {
		trashMu.Lock()
		defer trashMu.Unlock()
		defer func() {
			if len(done) > 0 {
				if err := syncCommitted(b.kind, "已移入回收站"); err != nil {
					message += "\n" + core.ErrorText(err)
				}
			}
		}()
	}
	for i, item := range b.changes {
		err := cursor.batchStep(ctx, b, item)
		var issue committedIssue
		if err == nil || errors.As(err, &issue) {
			done = append(done, item.row.Name)
		}
		if err == nil && b.action != batchRecycle && i+1 < len(b.changes) {
			var raw []byte
			raw, err = libraryBytes()
			cursor.revision = sha256.Sum256(raw)
		}
		if err != nil {
			if len(done) == 0 {
				return "", err
			}
			return i18n.F("已保存 %d / %d 项　%s\n「%s」处理时中止　%s", len(done), len(b.changes), strings.Join(done, "、"), item.row.Name, core.ErrorText(err)), nil
		}
	}
	return i18n.F("%s完成，共 %d 项　%s", i18n.T(b.action), len(done), strings.Join(done, "、")), nil
}

func (lib *ResourceLibrary) batchStep(ctx context.Context, b resourceBatch, item batchChange) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.action == batchRecycle {
		return lib.recycleOne(b.kind, item.row)
	}
	raw, err := lib.current()
	if err != nil {
		return err
	}
	version, err := batchVersion(raw, b.kind, item.row)
	if err != nil || version != item.version {
		return core.ErrChanged
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := bundleCurrent(ctx, lib); err != nil {
		return err
	}
	name, ids := item.row.Name, item.after
	if b.kind == "子 Agent" && b.action == batchAssign {
		if err := lib.checkSubagentAssignment([]string{name}, ids); err != nil {
			return err
		}
	}
	var res *library.Result
	switch {
	case b.action == batchEnable || b.action == batchDisable:
		res, err = library.PluginOn(name, b.action == batchEnable)
	case b.dir == "":
		res, err = assignResource[b.kind](name, ids)
	case b.kind == "技能":
		res, err = library.ProjectSkill(b.dir, name, ids)
	case b.kind == "子 Agent":
		res, err = library.ProjectSubagents(b.dir, []string{name}, ids)
	case b.kind == "Hooks":
		res, err = library.ProjectHooks(b.dir, []string{name}, ids)
	case b.kind == "插件":
		res, err = library.ProjectPlugin(b.dir, name, ids)
	default:
		return core.ErrChanged
	}
	if res != nil && err != nil {
		return committedIssue("已保存，同步记录写入失败，请检查「同步分配」")
	}
	return libraryResult(res, err)
}
