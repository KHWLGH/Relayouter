package resources

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Library) memoryView(c *ui.Context, lib *ResourceLibrary) {
	data := &lib.memories
	load := func() { core.LoadData(d.Runtime, data, true, lib.readMemories) }
	if !data.Busy && (data.Stale || data.Data == nil && data.Issue == "") {
		load()
	}
	core.ShowData(load, c, data, func(c *ui.Context, b *memoryBook) {
		scope, tab := d.selectedMemoryScope(b), memoryTab(d.resourceFilter)
		shown := b.filter(tab, scope, d.ResourceQuery)
		widgets.TitleRow(c, memoryKind, i18n.F("%s   /   %d 项", widgets.NameOf(memoryStates, tab), len(shown)), func() {
			widgets.Button(c, "指令摘要", false, func() { d.memoryDigest(b) }).Disabled(data.Busy)
			widgets.IconButton(c, "plus", "新建记忆", true, d.NewMemory).Disabled(data.Busy)
		})
		widgets.Rule(c)
		widgets.Row(c, 43).Gap(6).Children(func() {
			search := widgets.Flex(widgets.SearchField(c, "本机资源查询", &d.ResourceQuery, "搜索记忆、原因或标签"))
			if d.FocusResource {
				d.FocusResource = false
				search.Focus()
			}
			scopes := slices.Insert(slices.Clone(b.scopes), 0, widgets.NamedValue{Name: "全部范围"})
			widgets.PickValue(c, "记忆范围", "项目", widgets.NameOf(scopes, scope), scope, scopes, func(value string) {
				d.AgentFilter, d.projectFilter, d.memoryScope = "", "", value
			}).Width(min(165, d.DetailWidth()*.42))
		})
		widgets.Row(c, 37).Gap(6).Children(func() {
			widgets.ChoiceBar(c, "记忆状态", tab, memoryStates, false, func(value string) { d.resourceFilter = value })
			if scope != "" || d.ResourceQuery != "" {
				widgets.Quick(c, "close", "清除记忆筛选", func() { d.AgentFilter, d.projectFilter, d.memoryScope, d.ResourceQuery = "", "", "", "" })
			}
		})
		widgets.Rule(c)
		if len(shown) == 0 {
			widgets.Empty(c, "暂无匹配的记忆")
			return
		}
		widgets.List(c.Key(tab+"\x00"+scope+"\x00"+d.ResourceQuery), nil, len(shown), func(i int) {
			m := shown[i].item
			row := c.Key(m.ID)
			widgets.Row(row, 55).Gap(5).Children(func() {
				widgets.Flex(widgets.Action(row, "记忆详情 "+m.ID, func() { d.memoryDetail(b, m) })).Height(50).PaddingX(5).Children(func() {
					widgets.Flex(ui.Column(row)).Gap(4).Children(func() {
						title, _, more := strings.Cut(strings.TrimSpace(m.Text), "\n")
						if more {
							title = strings.TrimSpace(title) + " …"
						}
						widgets.Label(row, title, 15, widgets.Ink).FontWeight(600)
						note := widgets.NameOf(memoryKinds, m.Kind) + "  " + b.names[m.Scope]
						if m.Pinned {
							note = "置顶  " + note
						}
						if len(m.Tags) > 0 {
							note += "  #" + strings.Join(m.Tags, " #")
						}
						widgets.Tip(row, widgets.Label(row, note, 13, widgets.Body), note)
					})
				})
				widgets.Quick(row, "edit", "编辑记忆 "+m.ID, func() { d.Host.PromptSheet(d.memoryEditor(b, m, scope)) }).Disabled(data.Busy)
				d.memoryStatusButton(row, b, m).Disabled(data.Busy)
			})
			widgets.Rule(row)
		})
	})
}

// NewMemory can also be opened by the command palette outside Library.
func (d *Library) NewMemory() {
	lib := d.Shelf.Data
	if lib != nil && lib.memories.Data != nil && !lib.memories.Stale && !lib.memories.Busy && lib.memories.Issue == "" {
		b := lib.memories.Data
		d.Host.PromptSheet(d.memoryEditor(b, nil, d.selectedMemoryScope(b)))
		return
	}
	agent, project, scope := d.AgentFilter, d.projectFilter, d.memoryScope
	d.Host.Prepare("新建记忆", func(ctx context.Context) (*core.Sheet, error) {
		if lib == nil {
			var err error
			lib, err = ReadLibrary(ctx)
			if err != nil {
				return nil, err
			}
		}
		b, err := lib.readMemories(ctx)
		if err != nil {
			return nil, err
		}
		view := Library{AgentFilter: agent, projectFilter: project, memoryScope: scope}
		return d.memoryEditor(b, nil, view.selectedMemoryScope(b)), nil
	})
}

func (d *Library) memoryEditor(b *memoryBook, m *memory.Memory, scope string) *core.Sheet {
	v := memoryDraft{kind: memory.Preference, scope: memory.Global}
	title, submit := "新建记忆", "记住"
	if m != nil {
		title, submit = "编辑记忆", "保存"
		v = memoryDraft{text: m.Text, why: m.Why, tags: strings.Join(m.Tags, ", "), kind: m.Kind, scope: m.Scope}
	}
	if m == nil && scope != "" {
		v.scope = scope
	}
	initial := v
	return &core.Sheet{Title: title, Submit: submit, Dirty: func() bool { return v != initial }, Body: func(c *ui.Context) {
		widgets.Row(c, 34).Gap(8).Children(func() {
			widgets.Flex(widgets.SelectValue(c, "记忆类型", v.kind, memoryKinds, func(kind string) {
				v.kind = kind
			}))
			label := widgets.Fallback(b.names[v.scope], v.scope)
			widgets.Flex(widgets.PickValue(c, "适用范围", "项目", label, v.scope, b.scopes, func(scope string) {
				v.scope = scope
			}))
		})
		widgets.Area(c, "记忆内容", &v.text, 115)
		widgets.Input(c, "标签", "用逗号分隔", &v.tags)
		widgets.Input(c, "原因", "选填", &v.why)
		if m != nil && m.Origin != memory.FromUser {
			widgets.Paragraph(c, "保存后，这条记忆将标为你亲自编辑。")
		}
	}, Apply: func(ctx context.Context) (string, error) { return b.save(ctx, m, v) }, Success: func(msg string) {
		if d.ResourceMenu.Selected == memoryKind && (m == nil || m.Scope != v.scope) {
			d.AgentFilter, d.projectFilter, d.ResourceQuery, d.memoryScope = "", "", "", v.scope
			if m == nil {
				d.resourceFilter = memory.Active
			}
		}
		d.Tell(msg)
	}}
}

func (d *Library) memoryDetail(b *memoryBook, m *memory.Memory) {
	pin := "置顶"
	if m.Pinned {
		pin = "取消置顶"
	}
	d.Host.PromptSheet(&core.Sheet{Title: "记忆详情", Body: func(c *ui.Context) {
		widgets.Row(c, 40).Gap(8).Children(func() {
			widgets.Button(c, "编辑", false, func() { d.Host.PromptSheet(d.memoryEditor(b, m, m.Scope)) })
			widgets.Button(c, pin, false, func() {
				v := !m.Pinned
				d.confirmMemory(b, m, pin, "置顶记忆优先进入指令摘要。", func() error {
					_, err := memory.Edit(m.ID, memory.Input{Pinned: &v}, true)
					return err
				})
			})
			d.memoryStatusButton(c, b, m)
			if m.Status == memory.Candidate {
				widgets.Button(c, "归档", false, func() { d.setMemoryStatus(b, m, memory.Archived, "归档") })
			}
			widgets.Button(c, "彻底删除", false, func() {
				d.confirmMemory(b, m, "彻底删除", "此操作永久删除这条记忆。若需稍后恢复，请使用归档。", func() error { return memory.Remove(m.ID) })
			})
		})
		widgets.RawParagraph(c, m.Text)
		if m.Why != "" {
			widgets.Paragraph(c, "原因　"+m.Why)
		}
		if m.Skill != "" {
			widgets.KeyValue(c, "已转为技能", m.Skill)
		} else if m.Kind == memory.Procedure && m.Status == memory.Active {
			widgets.SheetLink(c, "转为技能", "预览全局分配并归档原记忆", func() { d.memorySkill(b, m) })
		}
		widgets.KeyValue(c, "类型", widgets.NameOf(memoryKinds, m.Kind))
		widgets.KeyValue(c, "适用范围", b.names[m.Scope])
		if len(m.Tags) > 0 {
			widgets.KeyValue(c, "标签", strings.Join(m.Tags, "、"))
		}
		state := widgets.NameOf(memoryStates, memoryTab(m.Status))
		if m.Status == memory.Superseded {
			state = "已被替代"
		}
		widgets.KeyValue(c, "状态", state)
		origins := map[string]string{memory.FromUser: "用户", memory.FromAgent: "Agent", memory.FromImported: "导入", memory.FromInferred: "会话提炼"}
		widgets.KeyValue(c, "来源", widgets.Fallback(origins[m.Origin], m.Origin))
		var agents []string
		for _, src := range m.Sources {
			if src.Agent != "" && !slices.Contains(agents, src.Agent) {
				agents = append(agents, src.Agent)
			}
		}
		if len(agents) > 0 {
			widgets.KeyValue(c, "来源 Agent", strings.Join(agents, "、"))
		}
		widgets.KeyValue(c, "调用次数", widgets.Number(m.Uses))
		widgets.KeyValue(c, "最近更新", m.Updated.In(widgets.DisplayZone()).Format("2006-01-02 15:04"))
	}})
}

func (d *Library) memoryStatusButton(c *ui.Context, b *memoryBook, m *memory.Memory) ui.Element {
	status, verb := memory.Active, "恢复"
	switch m.Status {
	case memory.Active:
		status, verb = memory.Archived, "归档"
	case memory.Candidate:
		verb = "批准"
	}
	return widgets.Button(c, verb, false, func() { d.setMemoryStatus(b, m, status, verb) })
}

func (d *Library) setMemoryStatus(b *memoryBook, m *memory.Memory, status, verb string) {
	note := "记忆将用于 Agent 检索和已启用的指令摘要。"
	if status == memory.Archived {
		note = "从 Agent 检索和指令摘要移除，可在「已归档」恢复。"
	}
	d.confirmMemory(b, m, verb, note, func() error {
		_, err := memory.SetStatus(status, m.ID)
		return err
	})
}

func (d *Library) confirmMemory(b *memoryBook, m *memory.Memory, verb, note string, write func() error) {
	d.Host.PromptSheet(&core.Sheet{Title: verb + "记忆", Submit: verb, Body: func(c *ui.Context) {
		widgets.Paragraph(c, note)
		widgets.KeyValue(c, "适用范围", b.names[m.Scope])
		widgets.RawParagraph(c, m.Text)
	}, Apply: func(ctx context.Context) (string, error) {
		return b.change(ctx, m, func() (string, error) { return "已" + verb, write() })
	}, Success: d.Tell})
}

func (d *Library) memoryDigest(b *memoryBook) {
	s := &core.Sheet{Title: "指令摘要", Body: func(c *ui.Context) {
		widgets.SheetSwitch(c, "写入 Agent 指令", !b.digestOff, false, func(on bool) {
			d.confirmDigest(b, true, on)
		})
		widgets.Rule(c)
		widgets.SheetSwitch(c, "在摘要中包含原因", !b.omitWhy, false, func(on bool) {
			d.confirmDigest(b, false, on)
		})
		widgets.Rule(c)
		widgets.Paragraph(c, "使用中的记忆按适用范围进入摘要，置顶内容优先。手动修改后立即发布，Agent 写入的记忆随后台同步每天发布。")
		d.backgroundStatus(c)
		if len(b.digestAgents) > 0 {
			widgets.Paragraph(c, "指令分配　"+strings.Join(b.digestAgents, "、"))
		} else {
			widgets.Paragraph(c, "尚未分配指令，可到「指令集 → 编辑共享指令」选择 Agent。")
		}
	}}
	if !b.digestOff && len(b.digestAgents) > 0 {
		s.Submit = "重新发布"
		s.Apply = func(ctx context.Context) (string, error) {
			if err := b.checkDigest(ctx); err != nil {
				return "", err
			}
			res, err := library.PublishMemory(false)
			if err == nil && res == nil {
				// The last publish may have saved the digest but failed to write it.
				res, err = library.SaveInstructions(library.InstructionsChange{})
			}
			return changeResult("已发布记忆摘要", libraryResult(res, err))
		}
		s.Success = d.Tell
	}
	d.Host.PromptSheet(s)
}
