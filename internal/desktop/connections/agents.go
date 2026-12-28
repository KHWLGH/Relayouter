package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type AgentCatalog struct {
	Items     []widgets.Item
	Agents    map[string]AgentInfo
	supported []string
	targets   map[string][]modelTarget
}

type modelTarget struct {
	agentID, value string
	field          widgets.Item
}

// Agent values may carry an agent-specific prefix. Ref is the catalog ID
// Magpie supplies specifically for matching options across different agents.
func (catalog *AgentCatalog) AddTargets(id string, field widgets.Item, options []agent.Option) {
	if field.ID != "model" {
		return
	}
	if catalog.targets == nil {
		catalog.targets = make(map[string][]modelTarget)
	}
	for _, option := range options {
		if option.Ref == "" || option.Value == "" {
			continue
		}
		choices := catalog.targets[option.Ref]
		if len(choices) > 0 && choices[len(choices)-1].agentID == id {
			continue
		}
		catalog.targets[option.Ref] = append(choices, modelTarget{id, option.Value, field})
	}
}

type AgentInfo struct {
	ID, Name  string
	Connected bool
	Fields    []widgets.Item
	Choices   map[string][]widgets.NamedValue
}

func ReadAgents(ctx context.Context) (*AgentCatalog, error) {
	defer filememo.Hold()()
	defer provider.Hold()()
	out := &AgentCatalog{Agents: map[string]AgentInfo{}}
	all := agent.All()
	for _, a := range all {
		if !a.Nested {
			out.supported = append(out.supported, a.Name)
		}
	}
	detected := agent.DetectedIn(all)
	for _, a := range detected {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info := AgentInfo{ID: a.ID, Name: a.Name, Connected: a.Wired(), Choices: map[string][]widgets.NamedValue{}}
		note := "未接入"
		if info.Connected {
			note = "已接入"
		}
		values := a.Values()
		for _, f := range a.Fields {
			if f.CLI || f.Wire || f.Options == nil || f.Get == nil {
				continue
			}
			v := values[f.Key]
			picks := a.Picks(f, values)
			info.Choices[f.Key] = agentChoices(picks)
			if len(info.Fields) == 0 && v != "" {
				note += "   /   " + v
			}
			name := widgets.Fallback(f.Label, f.Key)
			switch strings.ToLower(f.Key) {
			case "model":
				name = "主模型"
			case "effort", "reasoning_effort":
				name = "推理强度"
			case "small":
				name = "轻量模型"
			}
			field := widgets.Item{ID: f.Key, Name: name, Note: v}
			info.Fields = append(info.Fields, field)
			out.AddTargets(a.ID, field, picks)
		}
		out.Items = append(out.Items, widgets.Item{ID: a.ID, Name: a.Name, Note: note})
		out.Agents[a.ID] = info
	}
	return out, nil
}

func (d *Manager) AgentView(c *ui.Context, catalog *AgentCatalog) {
	if len(catalog.Items) == 0 {
		widgets.Empty(c, "尚未检测到本机 Agent")
		widgets.Paragraph(c, strings.Join(catalog.supported, "    /    "))
		widgets.Button(c, "重新检测", false, d.Host.Reload)
		return
	}
	d.Split(c, &d.agentMenu, "本机 Agent", catalog.Items, nil, func(id string) {
		a := catalog.Agents[id]
		state, wire := "未接入", "接入网关"
		if a.Connected {
			state, wire = "已接入", "断开接入"
		}
		widgets.TitleRow(c, a.Name, "本机   /   "+state, func() {
			widgets.Button(c, wire, false, func() { d.wireAgent(a) })
			widgets.Button(c, "查看会话", true, func() {
				d.Host.OpenAgentHistory(id)
			})
		})
		widgets.Rule(c)
		widgets.ScrollPage(c, "agent-settings", func() {
			for n := 0; n < len(a.Fields); n += 2 {
				widgets.Row(c, 81).Gap(12).Children(func() {
					for _, f := range a.Fields[n:min(n+2, len(a.Fields))] {
						v := a.Choices[f.ID]
						weight := float32(1)
						if f.ID == "model" {
							weight = 1.7
						}
						ui.Column(c).MinWidth(0).Grow(weight).Basis(0).Gap(6).Children(func() {
							widgets.Label(c, f.Name, 14, widgets.Body)
							if len(v) == 0 {
								widgets.Label(c, widgets.Fallback(f.Note, "暂无可选项"), 14, widgets.Ink)
								return
							}
							d.agentPicker(c, a, f, v)
						})
					}
				})
			}
			if !a.Connected && len(a.Fields) > 0 {
				widgets.Label(c, "选择网关模型会自动接入此 Agent。", 13, widgets.Body).MarginBottom(8)
			}
			if len(a.Fields) == 0 {
				widgets.KeyValue(c, "模型选择", "在 Agent 内设置")
			}
			d.showUsage(c, id, true)
			widgets.SectionLabel(c, "关联资源")
			for _, kind := range []string{"技能", "MCP 服务"} {
				widgets.LinkRow(c, kind, "管理分配", func() { d.Host.Visit("Library", kind) })
			}
		})
	})
}

func (d *Manager) showUsage(c *ui.Context, id string, byAgent bool) {
	q := d.Base()
	var groups []stats.Group
	if byAgent {
		q.Agent = id
		if d.Page != nil {
			groups = d.Page.Agents
		}
	} else {
		q.Provider = id
		if d.Page != nil {
			groups = d.Page.Providers
		}
	}
	widgets.Row(c, 55).Gap(12).Children(func() {
		widgets.Heading(c, "用量")
		widgets.Label(c, widgets.Periods[q.Period], 14, widgets.Body)
		ui.Spacer(c)
		widgets.Button(c, "查看请求", false, func() { d.Host.Requests(q) })
	})
	widgets.Rule(c)
	for _, g := range groups {
		if g.ID != id {
			continue
		}
		widgets.Row(c, 77).Gap(12).Children(func() {
			for _, v := range [][2]string{
				{"请求次数", widgets.Number(g.Calls)}, {"Token", widgets.ShortNum(g.Tokens)},
				{"平均首字", widgets.Seconds(g.TTFT)}, {"首字 P95", widgets.Seconds(g.P95)}, {"估算费用", fmt.Sprintf("$%.2f", g.Cost)},
			} {
				widgets.Flex(ui.Column(c)).Gap(8).Children(func() {
					widgets.Label(c, v[0], 14, widgets.Body)
					widgets.Label(c, v[1], 18, widgets.Ink).FontWeight(600).Tooltip(v[1])
				})
			}
		})
		if len(g.Recent) > 0 {
			d.recentStrip(c, g, q)
		}
		return
	}
	widgets.Empty(c, "此时间范围暂无用量记录")
}

func (d *Manager) wireAgent(a AgentInfo) {
	verb, msg := "接入网关", "将 "+a.Name+" 的本机配置接入 Magpie 网关。请在保存后重新打开对应的 Agent。"
	if a.Connected {
		verb = "断开接入"
		msg = "移除 " + a.Name + " 的网关接入，按 Magpie 的记录还原原有配置。"
	}
	d.Host.Confirm(verb+"   /   "+a.Name, msg, verb, func() error {
		live, err := agent.Find(a.ID)
		if err != nil {
			return err
		}
		if live.ID != a.ID || live.Wired() != a.Connected {
			return core.ErrChanged
		}
		if a.Connected {
			return live.Disconnect()
		}
		return live.Connect()
	})
}

func agentChoices(options []agent.Option) []widgets.NamedValue {
	out := make([]widgets.NamedValue, 0, len(options))
	labels := make(map[string]bool, len(options))
	for i, v := range options {
		name := widgets.Fallback(v.Label, widgets.Fallback(v.Value, "默认"))
		if v.Group != "" {
			name = v.Group + "  /  " + name
		}
		if labels[name] {
			name += fmt.Sprintf("  ·  %d", i+1)
		}
		labels[name] = true
		out = append(out, widgets.NamedValue{Value: v.Value, Name: name})
	}
	return out
}

func (d *Manager) agentPicker(c *ui.Context, a AgentInfo, f widgets.Item, options []widgets.NamedValue) {
	selected := widgets.Fallback(widgets.NameOf(options, f.Note), "默认")
	labels := make([]string, len(options))
	for i, v := range options {
		labels[i] = v.Name
	}
	ui.Combobox(c.Key(f.ID), &selected, labels).Label(f.Name).Tooltip(selected).Height(36).FillWidth().Background(widgets.Soft).Border(1, widgets.Line).FontSize(14).Disabled(d.Saving || d.Agents.Busy).OnChange(func() {
		i := slices.Index(labels, selected)
		if i < 0 || options[i].Value == f.Note {
			return
		}
		d.applyChoice(a, f, options[i].Value)
	})
}

func (d *Manager) applyChoice(a AgentInfo, f widgets.Item, value string) {
	d.Host.Change("已更新 "+a.Name+" 的"+f.Name, func() error {
		updated, err := agent.Find(a.ID)
		if err != nil {
			return err
		}
		return saveAgentChoice(updated, a, f, value)
	})
}

func (d *Manager) assignModel(c *ui.Context, ref string) {
	cat := d.Agents.Data
	if cat == nil || len(cat.targets[ref]) == 0 {
		return
	}
	targets := cat.targets[ref]
	labels := make([]string, 0, len(targets))
	var using []string
	for _, target := range targets {
		a := cat.Agents[target.agentID]
		name := a.Name
		if target.value == target.field.Note {
			using = append(using, a.Name)
			name += "   ✓"
		} else if !a.Connected {
			name += "   · 接入并使用"
		}
		labels = append(labels, name)
	}
	selected := "设为主模型"
	tip := "选择 Agent 使用 " + ref
	if len(using) > 0 {
		tip = "正在使用   /   " + strings.Join(using, "、")
		selected = using[0]
		if len(using) > 1 {
			selected += fmt.Sprintf(" +%d", len(using)-1)
		}
	}
	ui.Select(c.Key(ref), &selected, labels).Label("设为主模型 "+ref).Tooltip(tip).Width(116).Height(31).FontSize(13).Border(1, widgets.Line).Background(widgets.Soft).Radius(4).Disabled(d.Saving || d.Agents.Busy || d.Providers.Busy).OnChange(func() {
		i := slices.Index(labels, selected)
		if i < 0 {
			return
		}
		t := targets[i]
		if t.field.Note != t.value {
			d.applyChoice(cat.Agents[t.agentID], t.field, t.value)
		}
	})
}

func saveAgentChoice(updated *agent.Agent, a AgentInfo, f widgets.Item, value string) error {
	field := updated.Field(f.ID)
	if field == nil || updated.ID != a.ID || updated.Wired() != a.Connected {
		return core.ErrChanged
	}
	cur := updated.Values()
	if cur[f.ID] != f.Note || !slices.ContainsFunc(updated.Picks(*field, cur), func(o agent.Option) bool { return o.Value == value }) {
		return core.ErrChanged
	}
	return updated.Pick(f.ID, value)
}

func (d *Manager) recentStrip(c *ui.Context, g stats.Group, q stats.Query) {
	widgets.Row(c, 28).Children(func() {
		widgets.Label(c, fmt.Sprintf("最近 %d 次请求", len(g.Recent)), 13, widgets.Body)
		ui.Spacer(c)
		widgets.Action(c, "查看失败请求", func() { q.Outcome = "failed"; d.Host.Requests(q) }).PaddingX(4).Height(26).Children(func() {
			widgets.Label(c, "失败 "+widgets.Number(g.Errors)+"  →", 13, widgets.Ink)
		})
	})
	widgets.Row(c, 30).Gap(2).Children(func() {
		for i := len(g.Recent) - 1; i >= 0; i-- {
			code := g.Recent[i]
			state, col := "成功", widgets.Line
			switch {
			case code >= 400 || code == -3:
				state, col = "失败", widgets.Ink
			case code == -1:
				state, col = "转交", widgets.Body
			case code == -2:
				state, col = "取消", widgets.Dim
			}
			if code > 0 {
				state += "   /   " + widgets.Number(code)
			}
			widgets.Flex(ui.Box(c)).Height(23).Background(col).Tooltip(state)
		}
	})
}
