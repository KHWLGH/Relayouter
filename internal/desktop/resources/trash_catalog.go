package resources

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

const trashKind = "回收站"

// Keep only the removed records. A restore merges them into the current
// library. It must never replay an old library.json or its Applied ledger.
type trashRecord struct {
	ID         string
	Removed    time.Time
	Before     [32]byte
	Parts      []trashPart
	BundleKind string `json:",omitempty"`
	Files      []trashFile
	Icons      map[string][]byte `json:",omitempty"`
	Detached   bool              `json:",omitempty"`
	filename   string
}

type trashPart struct {
	Kind, Key  string
	Definition json.RawMessage
	Position   int
	Projects   []projectUse
	Groups     []string
	BridgeOn   bool
	Inherited  []string
	SignIn     json.RawMessage `json:",omitempty"`
}

// A bundle owns only entries still carrying its name. Its old lists may
// include missing entries whose names have since been reused.
func selectedParts(l *library.Library, kind string, r Resource) []trashPart {
	key := r.Name
	if kind == "指令集" {
		key = r.Note
	}
	parts := []trashPart{{Kind: kind, Key: key}}
	if kind != "插件" {
		return parts
	}
	visitComponents(l, func(kind, name, bundle string) {
		if bundle == key {
			parts = append(parts, trashPart{Kind: kind, Key: name})
		}
	})
	return parts
}

func visitComponents(l *library.Library, visit func(kind, name, bundle string)) {
	for _, s := range l.Skills {
		visit("技能", s.Name, s.Bundle)
	}
	for _, s := range l.MCP {
		visit("MCP 服务", s.Name, s.Bundle)
	}
	for _, s := range l.Hooks {
		visit("Hooks", s.Name, s.Bundle)
	}
	for _, s := range l.Subagents {
		visit("子 Agent", s.Name, s.Bundle)
	}
}

// transfer removes or inserts one typed record. The surrounding change is
// still entirely in memory when any conflict (including a bundle part) fails.
func transfer[T any](items *[]T, part *trashPart, restore bool, key func(T) string) error {
	for i, v := range *items {
		if !strings.EqualFold(key(v), part.Key) {
			continue
		}
		if restore {
			return fmt.Errorf("%s「%s」已存在，请先处理同名资源", part.Kind, part.Key)
		}
		if key(v) != part.Key || slices.ContainsFunc((*items)[i+1:], func(other T) bool { return strings.EqualFold(key(other), part.Key) }) {
			return core.ErrChanged
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		part.Definition, part.Position = b, i
		*items = slices.Delete(*items, i, i+1)
		return nil
	}
	if !restore {
		return core.ErrChanged
	}
	var v T
	if err := json.Unmarshal(part.Definition, &v); err != nil || string(part.Definition) == "null" || key(v) != part.Key || part.Position < 0 {
		return errors.New("回收站记录无效")
	}
	*items = slices.Insert(*items, min(part.Position, len(*items)), v)
	return nil
}

func (p *trashPart) change(l *library.Library, fields map[string]any, restore bool) error {
	if p.Key == "" {
		return errors.New("资源缺少标识")
	}
	if restore {
		var meta struct{ Bundle string }
		if err := json.Unmarshal(p.Definition, &meta); err != nil {
			return err
		}
		if meta.Bundle != "" && !slices.ContainsFunc(l.Plugins, func(b *library.Plugin) bool {
			return b.Name == meta.Bundle && pluginHas(b, p.Kind, p.Key)
		}) {
			return fmt.Errorf("请先恢复包含此组件的原插件「%s」", meta.Bundle)
		}
		if slices.ContainsFunc(l.Plugins, func(b *library.Plugin) bool {
			return b.Name != meta.Bundle && pluginHas(b, p.Kind, p.Key)
		}) {
			return fmt.Errorf("已有插件引用同名%s「%s」", p.Kind, p.Key)
		}
	}
	switch p.Kind {
	case "指令集":
		fields["instructions"] = &l.Instructions
		return p.changeSet(&l.Instructions, restore)
	case "技能":
		fields["skills"] = &l.Skills
		if err := transfer(&l.Skills, p, restore, func(s *library.Skill) string { return s.Name }); err != nil {
			return err
		}
		if err := p.changeGroups(l, restore); err != nil {
			return err
		}
		if len(p.Groups) > 0 {
			fields["skillGroups"] = &l.SkillGroups
		}
		return nil
	case "MCP 服务":
		fields["mcp"] = &l.MCP
		if err := transfer(&l.MCP, p, restore, func(s *library.Server) string { return s.Name }); err != nil {
			return err
		}
		var server struct{ Bridge string }
		if err := json.Unmarshal(p.Definition, &server); err != nil {
			return err
		}
		if server.Bridge != "" {
			fields["bridgesOn"] = &l.BridgesOn
			if restore {
				if p.BridgeOn && !slices.Contains(l.BridgesOn, server.Bridge) {
					l.BridgesOn = append(l.BridgesOn, server.Bridge)
				}
			} else {
				p.BridgeOn = slices.Contains(l.BridgesOn, server.Bridge)
				l.BridgesOn = slices.DeleteFunc(l.BridgesOn, func(id string) bool { return id == server.Bridge })
			}
		}
		return nil
	case "子 Agent":
		fields["subagents"] = &l.Subagents
		return transfer(&l.Subagents, p, restore, func(s *library.Subagent) string { return s.Name })
	case "命令":
		fields["commands"] = &l.Commands
		return transfer(&l.Commands, p, restore, func(s *library.Command) string { return s.Name })
	case "规则":
		fields["rules"] = &l.Rules
		return transfer(&l.Rules, p, restore, func(s *library.Rule) string { return s.Name })
	case "Hooks":
		fields["hooks"] = &l.Hooks
		return transfer(&l.Hooks, p, restore, func(s *library.Hook) string { return s.Name })
	case "环境变量":
		fields["env"] = &l.Env
		return transfer(&l.Env, p, restore, func(s *library.EnvVar) string { return s.Name })
	case "插件":
		fields["plugins"] = &l.Plugins
		if err := transfer(&l.Plugins, p, restore, func(s *library.Plugin) string { return s.Name }); err != nil || !restore {
			return err
		}
		// Magpie switches components by name, including references to parts
		// removed separately. Check those before inserting the bundled parts.
		plugin := l.Plugins[min(p.Position, len(l.Plugins)-1)]
		var conflict error
		visitComponents(l, func(kind, name, _ string) {
			if conflict == nil && pluginHas(plugin, kind, name) {
				conflict = fmt.Errorf("插件「%s」引用的%s「%s」已存在，请先处理同名资源", p.Key, kind, name)
			}
		})
		return conflict
	}
	return errors.New("此资源没有回收站操作")
}

func (p *trashPart) changeSet(in *library.Instructions, restore bool) error {
	if strings.EqualFold(p.Key, "default") {
		return errors.New("默认指令集可在编辑器中清空")
	}
	normalizeSets(in)
	if err := transfer(&in.Sets, p, restore, func(s library.InstrSet) string { return s.ID }); err != nil {
		return err
	}
	if restore {
		s := &in.Sets[min(p.Position, len(in.Sets)-1)]
		for _, other := range in.Sets {
			if other.ID == s.ID {
				continue
			}
			if s.Name != "" && strings.EqualFold(s.Name, other.Name) || s.File != "" && strings.EqualFold(s.File, other.File) {
				return errors.New("已有同名指令集或相同的外部指令文件")
			}
		}
		// A newly added Agent should not silently inherit restored text.
		if !s.Picked && len(s.Agents) == 0 && !sameAgents(p.Inherited, in.Agents) {
			s.Agents, s.Picked = slices.Clone(p.Inherited), true
		}
	} else {
		p.Inherited = slices.Clone(in.Agents)
	}
	in.Active = ""
	for _, s := range in.Sets {
		if s.On {
			if s.ID != "default" {
				in.Active = s.ID
			}
			break
		}
	}
	return nil
}

func (p *trashPart) changeGroups(l *library.Library, restore bool) error {
	for _, g := range l.SkillGroups {
		if !slices.Contains(g.Skills, p.Key) {
			continue
		}
		if restore {
			return errors.New("技能已有同名分组记录，请先检查分组")
		}
		p.Groups = append(p.Groups, g.Name)
		g.Skills = slices.DeleteFunc(g.Skills, func(n string) bool { return n == p.Key })
	}
	if !restore {
		l.SkillGroups = slices.DeleteFunc(l.SkillGroups, func(g *library.SkillGroup) bool { return len(g.Skills) == 0 && slices.Contains(p.Groups, g.Name) })
		return nil
	}
	for _, name := range p.Groups {
		idx := slices.IndexFunc(l.SkillGroups, func(g *library.SkillGroup) bool { return g.Name == name })
		if idx < 0 {
			l.SkillGroups = append(l.SkillGroups, &library.SkillGroup{Name: name, Skills: []string{p.Key}})
		} else {
			g := l.SkillGroups[idx]
			g.Skills = append(g.Skills, p.Key)
		}
	}
	return nil
}

func (p *trashPart) changeProjects(l *library.Library, restore, withProjects bool) error {
	if !slices.Contains(projectKinds, p.Kind) {
		return nil
	}
	for _, project := range l.Projects {
		use := projectAssignment(project, p.Kind, p.Key)
		if !use.configured() {
			continue
		}
		if restore {
			return fmt.Errorf("项目 %s 已有同名分配", project.Dir)
		}
		use.Identity, _ = entryID(project.Dir)
		p.Projects = append(p.Projects, use)
		on, off := projectFields(project, p.Kind)
		delete(*on, p.Key)
		if off != nil {
			delete(*off, p.Key)
		}
	}
	if !restore || !withProjects {
		return nil
	}
	for _, u := range p.Projects {
		i := slices.IndexFunc(l.Projects, func(project *library.Project) bool { return project.Dir == u.Dir })
		if i < 0 {
			return fmt.Errorf("项目已移出列表，可取消恢复项目分配后重试。%s", u.Dir)
		}
		if fi, err := os.Stat(u.Dir); err != nil || !fi.IsDir() {
			return fmt.Errorf("项目目录不可用，可取消恢复项目分配后重试。%s", u.Dir)
		}
		if id, err := entryID(u.Dir); err != nil || u.Identity != [3]uint32{} && u.Identity != id {
			return fmt.Errorf("项目目录已更换，可取消恢复项目分配后重试。%s", u.Dir)
		}
		on, off := projectFields(l.Projects[i], p.Kind)
		if len(u.Agents) > 0 {
			if *on == nil {
				*on = map[string][]string{}
			}
			(*on)[p.Key] = u.Agents
		}
		if off != nil && len(u.Off) > 0 {
			if *off == nil {
				*off = map[string][]string{}
			}
			(*off)[p.Key] = u.Off
		}
	}
	return nil
}

// Only replace the catalog fields touched by this operation. In particular
// preserve changes to other categories and fields from other Magpie builds.
func (e *trashRecord) apply(l *library.Library, original []byte, restore, withProjects bool) ([]byte, error) {
	fields := map[string]any{}
	for i := range e.Parts {
		part := &e.Parts[i]
		if err := part.change(l, fields, restore); err != nil {
			return nil, err
		}
		if err := part.changeProjects(l, restore, withProjects); err != nil {
			return nil, err
		}
		if len(part.Projects) > 0 && (!restore || withProjects) {
			fields["projects"] = l.Projects
		}
	}
	return patchLibrary(original, fields)
}

func patchLibrary(original []byte, fields map[string]any) ([]byte, error) {
	var base map[string]json.RawMessage
	if len(original) > 0 {
		if err := json.Unmarshal(original, &base); err != nil {
			return nil, err
		}
	}
	if base == nil {
		base = map[string]json.RawMessage{}
	}
	for key, value := range fields {
		b, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		base[key] = b
	}
	out, err := json.MarshalIndent(base, "", "  ")
	return append(out, '\n'), err
}
