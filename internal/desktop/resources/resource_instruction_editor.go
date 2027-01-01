package resources

import (
	"context"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func saveInstructionFiles(change library.InstructionsChange, setID string) error {
	var paths []string
	if change.Shared != nil || change.Texts[setID] != nil {
		paths = append(paths, instructionPath(setID))
	}
	for name := range change.SubTexts[setID] {
		paths = append(paths, filepath.Join(library.Dir(), "instruction-sets", setID, name))
	}
	return libraryResult(saveSourceFiles(func() (*library.Result, error) {
		return library.SaveInstructionsAPI(change)
	}, paths...))
}

func (d *Library) newInstructionSet() {
	name, body := "", ""
	id := "s" + strings.ToLower(rand.Text())
	d.Host.PromptSheet(&core.Sheet{Title: "新建指令集", Submit: "创建", Dirty: func() bool {
		return name != "" || body != ""
	}, Body: func(c *ui.Context) {
		widgets.Input(c, "名称", "指令集名称", &name)
		widgets.Area(c, "指令内容", &body, 220)
		widgets.Paragraph(c, "创建后可在分配面板选择 Agent 并启用。")
	}, Apply: func(context.Context) (string, error) {
		if strings.TrimSpace(name) == "" {
			return "", fmt.Errorf("请填写指令集名称")
		}
		change := library.InstructionsChange{Create: &library.InstrSet{ID: id, Name: strings.TrimSpace(name)}, Texts: map[string]*string{id: &body}, On: map[string]bool{id: false}}
		return changeResult("已创建指令集", saveInstructionFiles(change, id))
	}, Success: d.Tell})
}

// SetAgents with an empty slice can mean "every Agent" in Magpie.
// An explicit empty selection here must stay empty (Picked).
func (lib *ResourceLibrary) assignSet(id string, ids []string) error {
	trashMu.Lock()
	defer trashMu.Unlock()
	raw, err := lib.current()
	if err != nil {
		return err
	}
	saved, err := decodeLibrary(raw)
	if err != nil {
		return err
	}
	in := &saved.Instructions
	normalizeSets(in)
	i := slices.IndexFunc(in.Sets, func(s library.InstrSet) bool { return s.ID == id })
	if i < 0 {
		return core.ErrChanged
	}
	s := &in.Sets[i]
	if sameAgents(setAgents(*s, in.Agents), ids) && (s.Picked || len(ids) > 0) {
		return nil
	}
	s.Agents, s.Picked = ids, true
	data, err := patchLibrary(raw, map[string]any{"instructions": in})
	if err != nil {
		return err
	}
	if err := lib.commit(data, nil, nil); err != nil {
		return err
	}
	return syncCommitted("指令集", "已更新分配")
}

func sameAgents(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func (d *Library) editInstructions(id string) {
	lib := d.Shelf.Data
	d.Host.Prepare("指令集", func(context.Context) (*core.Sheet, error) {
		v, err := library.ReadInstructionsAPI()
		if err != nil {
			return nil, err
		}
		saved, err := storedLibrary()
		if err != nil {
			return nil, err
		}
		global := saved.Instructions.Agents
		if id == "" {
			return d.sharedInstructions(v, global), nil
		}
		for _, set := range v.Sets {
			if set.ID == id {
				return d.instructionSet(lib, v, global, set), nil
			}
		}
		return nil, core.ErrChanged
	})
}

// A view can fold multiple agents using the same file into one row, or
// omit an unavailable agent. Check the full assignment as well as the view.
func checkInstructions(v *library.InstructionsView, global []string) error {
	fresh, err := library.ReadInstructionsAPI()
	if err != nil {
		return err
	}
	saved, err := storedLibrary()
	if err != nil {
		return err
	}
	if !sameAgents(global, saved.Instructions.Agents) || !reflect.DeepEqual(v, fresh) {
		return core.ErrChanged
	}
	return nil
}

func sharedAgents(global []string, agents []library.AgentInstructions, options []assignment) []string {
	// A non-nil empty list switches off the last agent. nil means no edit.
	ids := append([]string{}, global...)
	for i, a := range agents {
		if options[i].on == a.On {
			continue
		}
		if options[i].on {
			ids = append(ids, a.Agent)
		} else {
			ids = slices.DeleteFunc(ids, func(id string) bool {
				return id == a.Agent || slices.Contains(a.Same, id)
			})
		}
	}
	return ids
}

func (d *Library) sharedInstructions(v *library.InstructionsView, global []string) *core.Sheet {
	var source library.SetView
	for _, set := range v.Sets {
		if set.On || set.ID == "default" {
			source = set
		}
		if set.On {
			break
		}
	}
	text := v.Shared
	agents := slices.Clone(v.Agents)
	var options []assignment
	var choices []widgets.NamedValue
	var selected string
	for _, a := range agents {
		options = append(options, assignment{agent: widgets.Item{ID: a.Agent, Name: a.Name}, on: a.On})
		choices = append(choices, widgets.NamedValue{Value: a.Agent, Name: a.Name})
		if selected == "" {
			selected = a.Agent
		}
	}
	dirty := func() bool {
		return text != v.Shared || !reflect.DeepEqual(agents, v.Agents) || !sameAgents(sharedAgents(global, agents, options), global)
	}
	return &core.Sheet{Back: true, Title: "共享指令", Width: 750, Dirty: dirty, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "共享正文来源", widgets.Fallback(source.Name, "默认指令集"))
		if source.Managed {
			widgets.Paragraph(c, "正文由外部文件管理。可在这里调整接收指令的 Agent。")
		} else {
			widgets.Area(c, "指令内容", &text, 285)
		}
		pickAgents(c, options)
		if len(choices) > 0 {
			widgets.NamedChoice(c, "Agent 专属指令", &selected, choices)
			for i := range agents {
				if agents[i].Agent == selected {
					ui.Column(c.Key("extra " + selected)).FillWidth().Children(func() {
						a := agents[i]
						widgets.Area(c, "附加内容", &agents[i].Extra, 145)
						if a.Path != "" && !a.Unseen && a.Asleep == "" && len(a.Elsewhere) == 0 {
							widgets.KeyValue(c, "指令文件", a.Path)
							if a.Override != "" {
								widgets.Paragraph(c, "此 Agent 优先读取 "+a.Override)
							}
							if a.Edited {
								widgets.Paragraph(c, "此文件中的托管段已在外部修改。")
							}
							if !dirty() {
								widgets.LinkRow(c, "预览写入内容", a.Name, func() { d.previewInstructions(v, global, a, library.InstructionsChange{}) })
								if a.Own > 0 && !a.Profile {
									widgets.LinkRow(c, "导入已有指令", fmt.Sprintf("%d 行自有内容", a.Own), func() { d.importInstructions(v, global, a) })
								}
							} else {
								widgets.Paragraph(c, "保存共享分配和附加内容后可预览或导入。")
							}
						}
					})
					break
				}
			}
		}
	}, Apply: func(context.Context) (string, error) {
		if err := checkInstructions(v, global); err != nil {
			return "", err
		}
		change := library.InstructionsChange{}
		if !source.Managed && text != v.Shared {
			change.Shared = &text
		}
		if ids := sharedAgents(global, agents, options); !sameAgents(ids, global) {
			change.Agents = ids
		}
		for i, a := range agents {
			if a.Extra != v.Agents[i].Extra {
				if change.Extra == nil {
					change.Extra = make(map[string]*string)
				}
				change.Extra[a.Agent] = &agents[i].Extra
			}
		}
		if change.Shared == nil && change.Agents == nil && change.Extra == nil {
			return "指令未修改", nil
		}
		return changeResult("已保存指令", saveInstructionFiles(change, source.ID))
	}, Success: d.Tell}
}

func (d *Library) instructionSet(lib *ResourceLibrary, v *library.InstructionsView, global []string, set library.SetView) *core.Sheet {
	var agents []widgets.Item
	for _, a := range v.Agents {
		if a.On {
			agents = append(agents, widgets.Item{ID: a.Agent, Name: a.Name})
		}
	}
	assigned := set.Agents
	if !set.Picked && len(assigned) == 0 {
		assigned = global
	}
	options := assignments(agents, assigned)
	draft := set
	draft.Subs = slices.Clone(set.Subs)
	title := widgets.Fallback(set.Name, "默认指令集")
	var targets []widgets.NamedValue
	for _, a := range v.Agents {
		if a.On && a.Path != "" && a.Asleep == "" && !a.Unseen && len(a.Elsewhere) == 0 && (slices.Contains(assigned, a.Agent) || slices.ContainsFunc(a.Same, func(id string) bool { return slices.Contains(assigned, id) })) {
			targets = append(targets, widgets.NamedValue{Name: a.Name, Value: a.Agent})
		}
	}
	var target string
	if len(targets) > 0 {
		target = targets[0].Value
	}
	dirty := func() bool {
		return !reflect.DeepEqual(draft, set) || !sameAgents(assigned, chosenAgents(options))
	}
	return &core.Sheet{Back: true, Title: title, Width: 750, Dirty: dirty, Body: func(c *ui.Context) {
		if set.Managed {
			widgets.Paragraph(c, "正文由外部文件管理。可在这里调整接收指令的 Agent。")
			widgets.LinkRow(c, "查看外部指令", "只读预览与重新加载", func() { d.previewExternalSet(lib, set.ID) })
		} else {
			widgets.Input(c, "指令集名称", title, &draft.Name)
			widgets.Checked(c, "启用指令集", &draft.On)
			widgets.Area(c, "指令内容", &draft.Text, 285)
		}
		pickAgents(c, options)
		clean := !set.Managed && !dirty()
		if len(targets) > 0 && set.On && !set.Managed {
			widgets.Row(c, 48).Gap(10).Children(func() {
				widgets.Flex(widgets.SelectValue(c, "预览 Agent", target, targets, func(id string) { target = id }))
				widgets.Button(c, "预览写入内容", false, func() {
					change, err := setEdits(set, draft)
					if err != nil {
						d.Tell(err.Error())
						return
					}
					for _, a := range v.Agents {
						if a.Agent == target {
							d.previewInstructions(v, global, a, change)
							return
						}
					}
				}).Disabled(!draft.On || !sameAgents(assigned, chosenAgents(options)))
			})
		}
		for _, issue := range set.Issues {
			widgets.KeyValue(c, widgets.Fallback(issue.File, "正文")+"（链接失效）", issue.Target)
		}
		for i := range draft.Subs {
			sub := &draft.Subs[i]
			ui.Column(c.Key("sub " + sub.Name)).FillWidth().Children(func() {
				if set.Subs[i].Locked {
					widgets.SectionLabel(c, sub.Name+"（已锁定）")
					widgets.RawParagraph(c, sub.Text)
				} else {
					widgets.Area(c, sub.Name, &sub.Text, 150)
				}
				widgets.Checked(c, "锁定子规则", &sub.Locked)
				if clean {
					widgets.Row(c, 38).Gap(7).Children(func() {
						move := func(delta int) { d.subruleAction(v, global, set, i, delta, "调整顺序") }
						widgets.Button(c, "上移", false, func() { move(-1) }).Disabled(i == 0)
						widgets.Button(c, "下移", false, func() { move(1) }).Disabled(i+1 == len(set.Subs))
						if !sub.Locked {
							ui.Spacer(c)
							widgets.Button(c, "移动或改名", false, func() { d.subruleAction(v, global, set, i, 0, "移动或改名") })
							widgets.Button(c, "删除", false, func() { d.subruleAction(v, global, set, i, 0, "删除") })
						}
					})
				}
			})
		}
		if clean {
			widgets.IconButton(c, "plus", "添加子规则", false, func() {
				d.addSubrule(v, global, set.ID)
			}).MarginTop(14)
		}
	}, Apply: func(context.Context) (string, error) {
		change, err := setEdits(set, draft)
		if err != nil {
			return "", err
		}
		if err := checkInstructions(v, global); err != nil {
			return "", err
		}
		ids := chosenAgents(options)
		changed := !reflect.DeepEqual(change, library.InstructionsChange{})
		if !sameAgents(ids, assigned) {
			if !changed && lib != nil {
				return changeResult("已更新指令集分配", lib.assignSet(set.ID, ids))
			}
			if set.Managed || len(ids) == 0 && !set.Picked {
				return "", fmt.Errorf("请先保存指令内容，再在分配面板调整分配")
			}
			change.SetAgents = map[string][]string{set.ID: ids}
		} else if !changed {
			return "指令未修改", nil
		} else if draft.On && !set.On && !set.Picked && len(set.Agents) == 0 && len(ids) > 0 {
			// Magpie otherwise starts a second inherited set with no recipients.
			change.SetAgents = map[string][]string{set.ID: ids}
		}
		return changeResult("已保存指令", saveInstructionFiles(change, set.ID))
	}, Success: d.Tell}
}

func (d *Library) previewExternalSet(lib *ResourceLibrary, id string) {
	read := func(ctx context.Context) (*library.SetView, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		view, err := library.ReadInstructions()
		if err != nil {
			return nil, err
		}
		for _, set := range view.Sets {
			if set.ID == id {
				if set.File == "" {
					set.File = instructionPath(set.ID)
				}
				return &set, ctx.Err()
			}
		}
		return nil, core.ErrChanged
	}
	d.Host.Prepare("外部指令", func(ctx context.Context) (*core.Sheet, error) {
		set, err := read(ctx)
		if err != nil {
			return nil, err
		}
		state := core.Dataset[library.SetView]{Data: set}
		reload := func() { core.LoadData(d.Runtime, &state, true, read) }
		return &core.Sheet{Title: "外部指令", Back: true, Width: 750, Dismiss: func() { core.DiscardData(&state) }, Body: func(c *ui.Context) {
			widgets.Button(c, "重新加载", false, reload).Disabled(state.Busy)
			core.ShowData(reload, c, &state, func(c *ui.Context, set *library.SetView) {
				widgets.Paragraph(c, set.File)
				widgets.SectionLabel(c, "正文")
				widgets.Paragraph(c, widgets.Fallback(set.Text, "文件为空或无法读取"))
				for _, sub := range set.Subs {
					widgets.SectionLabel(c, sub.Name)
					widgets.RawParagraph(c, sub.Text)
				}
			})
		}}, ctx.Err()
	})
}

func setEdits(set, draft library.SetView) (library.InstructionsChange, error) {
	var change library.InstructionsChange
	id := set.ID
	if name := strings.TrimSpace(draft.Name); draft.Name != set.Name && name != set.Name {
		if name == "" && id != "default" {
			return change, fmt.Errorf("请填写指令集名称")
		}
		change.Rename = &library.InstrSet{ID: id, Name: name}
	}
	if draft.Text != set.Text {
		change.Texts = map[string]*string{id: &draft.Text}
	}
	// Sending a text without On can activate a previously disabled set.
	if draft.On != set.On || change.Texts != nil {
		change.On = map[string]bool{id: draft.On}
	}
	texts := map[string]*string{}
	for i, sub := range draft.Subs {
		if !set.Subs[i].Locked && sub.Text != set.Subs[i].Text {
			texts[sub.Name] = &draft.Subs[i].Text
		}
		if sub.Locked != set.Subs[i].Locked {
			if change.SubLock != nil {
				return change, fmt.Errorf("每次保存可调整一条子规则的锁定状态")
			}
			change.SubLock = &library.SubLockChange{Set: id, Name: sub.Name, Locked: sub.Locked}
		}
	}
	if len(texts) > 0 {
		change.SubTexts = map[string]map[string]*string{id: texts}
	}
	return change, nil
}

// Magpie writes edited texts before validating a new sub-rule's path.
// Keep creation in its own sheet so a rejected path never partly saves edits.
func (d *Library) addSubrule(v *library.InstructionsView, global []string, id string) {
	sub := library.SubChange{Set: id}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "添加子规则", Submit: "添加", Dirty: func() bool {
		return sub.Name != "" || sub.Text != ""
	}, Body: func(c *ui.Context) {
		widgets.Input(c, "相对路径", "例如 guides/style.md", &sub.Name)
		widgets.Area(c, "子规则内容", &sub.Text, 250)
	}, Apply: func(context.Context) (string, error) {
		if err := checkInstructions(v, global); err != nil {
			return "", err
		}
		return changeResult("", libraryResult(library.SaveInstructionsAPI(library.InstructionsChange{SubAdd: &sub})))
	}, Success: func(issue string) {
		if issue != "" {
			d.Tell(issue)
			return
		}
		d.editInstructions(id)
	}})
}
