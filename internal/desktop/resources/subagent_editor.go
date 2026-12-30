package resources

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type subagentEditor struct {
	saved                      *library.Library
	original                   library.Subagent
	models                     subagentModels
	agents                     []assignment
	projectAgents              []string
	model, effort              string
	manual                     bool
	skills, servers            subagentLinks
	front, initialFront, shape string
	advanced                   bool
}

func newSubagentEditor(saved *library.Library, s library.Subagent, models subagentModels) *subagentEditor {
	var lib ResourceLibrary
	lib.readTargets(saved)
	e := &subagentEditor{
		saved: saved, original: s, models: models, model: subagentModelID(s), effort: s.Effort,
		agents:        assignments(lib.agentsFor("子 Agent"), s.Agents),
		projectAgents: subagentProjectAgents(saved, s),
		shape:         cmp.Or(s.Shape, "claude"),
	}
	_, known := models.byID[e.model]
	e.manual = !known
	var lines []string
	for _, key := range s.Front {
		if key.Key != "model" {
			lines = append(lines, key.YAML)
		}
	}
	e.initialFront = strings.Join(lines, "\n")
	e.front = e.initialFront
	e.skills = subagentLinks{kind: "技能", text: strings.Join(s.Skills, "\n")}
	for _, skill := range saved.Skills {
		e.skills.rows = append(e.skills.rows, Resource{Name: skill.Name, Note: skill.Note, disabled: skill.OffHere})
	}
	e.servers = subagentLinks{kind: "MCP 服务", text: strings.Join(s.MCP, "\n")}
	for _, server := range saved.MCP {
		e.servers.rows = append(e.servers.rows, Resource{Name: server.Name, Note: server.Note, disabled: server.Hidden})
	}
	e.skills.manual = e.skills.hasMissing(s.Skills)
	e.servers.manual = e.servers.hasMissing(s.MCP)
	return e
}

func (e *subagentEditor) fields(c *ui.Context, d *Library, parent *core.Sheet) {
	if e.original.File != "" {
		widgets.Paragraph(c, "保存时会同步更新关联的外部文件。")
	}
	e.modelField(c, d, parent)
	pickAgents(c, e.agents)
	e.skills.field(c, d, parent)
	e.servers.field(c, d, parent)
	widgets.Checked(c, "编辑附加 YAML 配置", &e.advanced)
	if e.advanced {
		widgets.NamedChoice(c, "适用格式", &e.shape, []widgets.NamedValue{{Value: "claude", Name: "Claude Code"}, {Value: "opencode", Name: "OpenCode"}})
		widgets.Area(c, "附加配置", &e.front, 135)
	}
}

func (e *subagentEditor) modelField(c *ui.Context, d *Library, parent *core.Sheet) {
	id := strings.TrimSpace(e.model)
	current := e.models.byID[id]
	selected := append(chosenAgents(e.agents), e.projectAgents...)
	open := func() {
		d.Host.PromptSheet(e.models.picker(id, selected, func(next string) {
			e.model = next
			_, ok := e.models.byID[next]
			e.manual = !ok
			parent.Issue = ""
			d.Host.PromptSheet(parent)
		}))
	}
	if e.manual {
		widgets.Row(c, 82).Gap(8).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "模型", "模型 ID 或 供应商/模型", &e.model) })
			widgets.Button(c, "选择模型", false, open).MarginTop(40)
		})
	} else {
		widgets.Label(c, "模型", 14, widgets.Body).MarginTop(14).MarginBottom(8)
		widgets.Row(c, 38).Gap(8).Children(func() {
			b := widgets.Flex(widgets.Action(c, "选择模型", open)).Height(38).PaddingX(10).Gap(8).Border(1, widgets.Line)
			b.Children(func() {
				current.mark(c)
				title := current.name
				if id != "" && current.source != "" {
					title += " · " + current.source
				}
				widgets.Tip(c, widgets.Flex(widgets.Label(c, title, 14, widgets.Ink)), cmp.Or(id, title))
				ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
			})
			widgets.Quick(c, "edit", "手动输入模型 ID", func() { e.manual = true })
		})
	}
	codex := hasCodex(selected)
	claude := includesAgent(selected, "claude")
	openCode := includesAgent(selected, "opencode")
	var allowed []string
	if codex {
		allowed = e.models.codexModel(id).efforts
	}
	values := []widgets.NamedValue{{Name: "默认"}}
	for _, value := range library.SubagentEfforts {
		if len(allowed) == 0 || slices.Contains(allowed, value) {
			values = append(values, widgets.NamedValue{Value: value, Name: value})
		}
	}
	widgets.NamedChoice(c, "推理强度", &e.effort, values)
	if len(selected) > 0 && !codex && !claude && !openCode {
		widgets.Paragraph(c, "当前分配的 Agent 自行决定模型和推理强度。")
	}
	if id != "" && claude && !claudeModelID(id) {
		widgets.Paragraph(c, "Claude Code 将自行选择模型。如需指定，请选择 Claude Code 别名或填写 claude- 开头的模型 ID。")
	}
	if id != "" && openCode {
		widgets.Paragraph(c, "OpenCode 使用「供应商/模型」格式的 ID，需要先在本机接入该供应商。")
	}
	if codex {
		if gateway := e.models.gateway; gateway != "" {
			label := cmp.Or(e.models.byID[gateway].name, gateway)
			if gateway == provider.CodexSubagentLead {
				label = "跟随主模型"
			}
			widgets.Paragraph(c, "Codex 网关优先使用「"+label+"」。可在 Agents 的子 Agent 路由模型中修改。")
		}
		if claudeModelID(id) {
			widgets.Paragraph(c, "该模型仅写入 Claude Code 配置，Codex 由主 Agent 或网关选择。")
		}
		if err := e.models.checkEffort("子 Agent", id, e.effort); err != nil {
			widgets.Paragraph(c, err.Error())
		}
	}
}

func (e *subagentEditor) build(name, description, prompt string) (library.Subagent, error) {
	next := e.original
	if strings.TrimSpace(description) == "" {
		return next, errors.New("请填写子 Agent 说明")
	}
	next.Name, next.Prompt, next.Description = name, prompt, description
	next.Model, next.Effort = strings.TrimSpace(e.model), e.effort
	next.Agents = chosenAgents(e.agents)
	next.Skills, next.MCP = widgets.SplitList(e.skills.text), widgets.SplitList(e.servers.text)
	if err := checkSubagentEdit(e.saved, e.original, next); err != nil {
		return next, err
	}
	if hasCodex(next.Agents) || hasCodex(e.projectAgents) {
		// Recheck at save time, as the gateway or catalog may have changed.
		models := readSubagentModels()
		_, wasListed := e.models.byID[next.Model]
		_, listed := models.byID[next.Model]
		if wasListed && !listed || models.gateway != e.models.gateway ||
			!slices.Equal(models.codexModel(next.Model).efforts, e.models.codexModel(next.Model).efforts) {
			return next, core.ErrChanged
		}
		if err := models.checkEffort(name, next.Model, next.Effort); err != nil {
			return next, err
		}
	}
	// Pass an explicit empty slice when the last header key was the model.
	// A nil slice restores the old header, undoing a reset on the next read.
	next.Front = slices.DeleteFunc(slices.Clone(next.Front), func(k library.SubagentFront) bool { return k.Key == "model" })
	if e.front != e.initialFront || len(next.Front) > 0 && e.shape != next.Shape {
		front, err := library.SubagentFrontOf(e.front, e.shape)
		if err != nil {
			return next, err
		}
		for _, key := range front {
			if key.Key == "model" || key.Key == "name" || key.Key == "description" ||
				e.shape == "claude" && slices.Contains([]string{"effort", "skills", "mcpServers"}, key.Key) {
				return next, errors.New("请在对应的表单项设置 " + key.Key + "，以免和附加配置重复")
			}
		}
		next.Front, next.Shape = front, e.shape
	}
	return next, nil
}

type subagentLinks struct {
	kind, text string
	rows       []Resource
	manual     bool
}

func (l *subagentLinks) hasMissing(names []string) bool {
	for _, name := range names {
		if !slices.ContainsFunc(l.rows, func(r Resource) bool { return r.Name == name }) {
			return true
		}
	}
	return false
}

func (l *subagentLinks) field(c *ui.Context, d *Library, parent *core.Sheet) {
	names := widgets.SplitList(l.text)
	applies := "适用于 Claude Code"
	if l.kind == "MCP 服务" {
		applies += "、Droid"
	}
	note := applies
	if len(names) > 0 {
		note = strings.Join(names, "、")
	}
	title := "选择" + l.kind
	if l.kind == "MCP 服务" {
		title = "选择 MCP 服务"
	}
	widgets.LinkRow(c, title, note, func() {
		query := ""
		rows := slices.Clone(l.rows)
		for _, name := range names {
			if !slices.ContainsFunc(rows, func(r Resource) bool { return r.Name == name }) {
				rows = append(rows, Resource{Name: name, Note: "资源库中未找到"})
			}
		}
		selected := make([]bool, len(rows))
		for i, r := range rows {
			selected[i] = slices.Contains(names, r.Name)
		}
		d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Submit: "应用选择", Body: func(c *ui.Context) {
			widgets.Paragraph(c, applies)
			resourcePicker(c, l.kind, rows, selected, &query, true)
		}, SubmitLocal: func() {
			var picked []string
			for i, on := range selected {
				if on {
					picked = append(picked, rows[i].Name)
				}
			}
			l.text = strings.Join(picked, "\n")
			l.manual = l.hasMissing(picked)
			parent.Issue = ""
			d.Host.PromptSheet(parent)
		}})
	})
	if l.manual {
		widgets.Area(c, l.kind+"名称   /   每行一个", &l.text, 86)
	}
}
