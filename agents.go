package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type agentCatalog struct {
	items     []item
	agents    map[string]agentInfo
	supported []string
	targets   map[string][]modelTarget
}

type modelTarget struct {
	agentID, value string
	field          item
}

// Agent values may carry an agent-specific prefix. Ref is the catalog ID
// Magpie supplies specifically for matching options across different agents.
func (catalog *agentCatalog) addTargets(id string, field item, options []agent.Option) {
	if field.id != "model" {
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

type agentInfo struct {
	id, name  string
	connected bool
	fields    []item
	choices   map[string][]namedValue
}

func readAgents(ctx context.Context) (*agentCatalog, error) {
	defer filememo.Hold()()
	defer provider.Hold()()
	out := &agentCatalog{agents: map[string]agentInfo{}}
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
		info := agentInfo{id: a.ID, name: a.Name, connected: a.Wired(), choices: map[string][]namedValue{}}
		note := "未接入"
		if info.connected {
			note = "已接入"
		}
		values := a.Values()
		for _, f := range a.Fields {
			if f.CLI || f.Wire || f.Options == nil || f.Get == nil {
				continue
			}
			v := values[f.Key]
			picks := a.Picks(f, values)
			info.choices[f.Key] = agentChoices(picks)
			if len(info.fields) == 0 && v != "" {
				note += "   /   " + v
			}
			name := fallback(f.Label, f.Key)
			switch strings.ToLower(f.Key) {
			case "model":
				name = "主模型"
			case "effort", "reasoning_effort":
				name = "推理强度"
			case "small":
				name = "轻量模型"
			}
			field := item{f.Key, name, v}
			info.fields = append(info.fields, field)
			out.addTargets(a.ID, field, picks)
		}
		out.items = append(out.items, item{a.ID, a.Name, note})
		out.agents[a.ID] = info
	}
	return out, nil
}

func (d *desktop) agentView(c *ui.Context, catalog *agentCatalog) {
	if len(catalog.items) == 0 {
		empty(c, "尚未检测到本机 Agent")
		paragraph(c, strings.Join(catalog.supported, "    /    "))
		button(c, "重新检测", false, d.reload)
		return
	}
	d.split(c, &d.agentMenu, "本机 Agent", catalog.items, nil, func(id string) {
		a := catalog.agents[id]
		state, wire := "未接入", "接入网关"
		if a.connected {
			state, wire = "已接入", "断开接入"
		}
		titleRow(c, a.name, "本机   /   "+state, func() {
			button(c, wire, false, func() { d.wireAgent(a) })
			button(c, "查看会话", true, func() {
				d.requestedSession = ""
				d.resetBookNavigation()
				d.sessionAgent = id
				d.visit("Sessions", "")
			})
		})
		rule(c)
		scrollPage(c, "agent-settings", func() {
			for n := 0; n < len(a.fields); n += 2 {
				row(c, 81).Gap(12).Children(func() {
					for _, f := range a.fields[n:min(n+2, len(a.fields))] {
						v := a.choices[f.id]
						weight := float32(1)
						if f.id == "model" {
							weight = 1.7
						}
						ui.Column(c).MinWidth(0).Grow(weight).Basis(0).Gap(6).Children(func() {
							label(c, f.name, 14, body)
							if len(v) == 0 {
								label(c, fallback(f.note, "暂无可选项"), 14, ink)
								return
							}
							d.agentPicker(c, a, f, v)
						})
					}
				})
			}
			if !a.connected && len(a.fields) > 0 {
				label(c, "选择网关模型会自动接入此 Agent。", 13, body).MarginBottom(8)
			}
			if len(a.fields) == 0 {
				keyValue(c, "模型选择", "在 Agent 内设置")
			}
			d.showUsage(c, id, true)
			sectionLabel(c, "关联资源")
			for _, kind := range []string{"技能", "MCP 服务"} {
				linkRow(c, kind, "管理分配", func() { d.visit("Library", kind) })
			}
		})
	})
}

func (d *desktop) showUsage(c *ui.Context, id string, byAgent bool) {
	q := d.base()
	var groups []stats.Group
	if byAgent {
		q.Agent = id
		if d.page != nil {
			groups = d.page.Agents
		}
	} else {
		q.Provider = id
		if d.page != nil {
			groups = d.page.Providers
		}
	}
	row(c, 55).Gap(12).Children(func() {
		heading(c, "用量")
		label(c, periods[q.Period], 14, body)
		ui.Spacer(c)
		button(c, "查看请求", false, func() { d.requests(q) })
	})
	rule(c)
	for _, g := range groups {
		if g.ID != id {
			continue
		}
		row(c, 77).Gap(12).Children(func() {
			for _, v := range [][2]string{
				{"请求次数", number(g.Calls)}, {"Token", shortNum(g.Tokens)},
				{"平均首字", seconds(g.TTFT)}, {"首字 P95", seconds(g.P95)}, {"估算费用", fmt.Sprintf("$%.2f", g.Cost)},
			} {
				flex(ui.Column(c)).Gap(8).Children(func() {
					label(c, v[0], 14, body)
					label(c, v[1], 18, ink).FontWeight(600).Tooltip(v[1])
				})
			}
		})
		if len(g.Recent) > 0 {
			d.recentStrip(c, g, q)
		}
		return
	}
	empty(c, "此时间范围暂无用量记录")
}

func (d *desktop) wireAgent(a agentInfo) {
	verb, msg := "接入网关", "将 "+a.name+" 的本机配置接入 Magpie 网关。请在保存后重新打开对应的 Agent。"
	if a.connected {
		verb = "断开接入"
		msg = "移除 " + a.name + " 的网关接入，按 Magpie 的记录还原原有配置。"
	}
	d.confirm(verb+"   /   "+a.name, msg, verb, func() error {
		live, err := agent.Find(a.id)
		if err != nil {
			return err
		}
		if live.ID != a.id || live.Wired() != a.connected {
			return errChanged
		}
		if a.connected {
			return live.Disconnect()
		}
		return live.Connect()
	})
}

func agentChoices(options []agent.Option) []namedValue {
	out := make([]namedValue, 0, len(options))
	labels := make(map[string]bool, len(options))
	for i, v := range options {
		name := fallback(v.Label, fallback(v.Value, "默认"))
		if v.Group != "" {
			name = v.Group + "  /  " + name
		}
		if labels[name] {
			name += fmt.Sprintf("  ·  %d", i+1)
		}
		labels[name] = true
		out = append(out, namedValue{v.Value, name})
	}
	return out
}

func (d *desktop) agentPicker(c *ui.Context, a agentInfo, f item, options []namedValue) {
	selected := fallback(nameOf(options, f.note), "默认")
	labels := make([]string, len(options))
	for i, v := range options {
		labels[i] = v.name
	}
	ui.Combobox(c.Key(f.id), &selected, labels).Label(f.name).Tooltip(selected).Height(36).FillWidth().Background(soft).Border(1, line).FontSize(14).Disabled(d.saving || d.agents.busy).OnChange(func() {
		i := slices.Index(labels, selected)
		if i < 0 || options[i].value == f.note {
			return
		}
		d.applyChoice(a, f, options[i].value)
	})
}

func (d *desktop) applyChoice(a agentInfo, f item, value string) {
	d.change("已更新 "+a.name+" 的"+f.name, func() error {
		updated, err := agent.Find(a.id)
		if err != nil {
			return err
		}
		return saveAgentChoice(updated, a, f, value)
	})
}

func (d *desktop) assignModel(c *ui.Context, ref string) {
	cat := d.agents.data
	if cat == nil || len(cat.targets[ref]) == 0 {
		return
	}
	targets := cat.targets[ref]
	labels := make([]string, 0, len(targets))
	var using []string
	for _, target := range targets {
		a := cat.agents[target.agentID]
		name := a.name
		if target.value == target.field.note {
			using = append(using, a.name)
			name += "   ✓"
		} else if !a.connected {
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
	ui.Select(c.Key(ref), &selected, labels).Label("设为主模型 "+ref).Tooltip(tip).Width(116).Height(31).FontSize(13).Border(1, line).Background(soft).Radius(4).Disabled(d.saving || d.agents.busy || d.providers.busy).OnChange(func() {
		i := slices.Index(labels, selected)
		if i < 0 {
			return
		}
		t := targets[i]
		if t.field.note != t.value {
			d.applyChoice(cat.agents[t.agentID], t.field, t.value)
		}
	})
}

func saveAgentChoice(updated *agent.Agent, a agentInfo, f item, value string) error {
	field := updated.Field(f.id)
	if field == nil || updated.ID != a.id || updated.Wired() != a.connected {
		return errChanged
	}
	cur := updated.Values()
	if cur[f.id] != f.note || !slices.ContainsFunc(updated.Picks(*field, cur), func(o agent.Option) bool { return o.Value == value }) {
		return errChanged
	}
	return updated.Pick(f.id, value)
}

func (d *desktop) recentStrip(c *ui.Context, g stats.Group, q stats.Query) {
	row(c, 28).Children(func() {
		label(c, fmt.Sprintf("最近 %d 次请求", len(g.Recent)), 13, body)
		ui.Spacer(c)
		action(c, "查看失败请求", func() { q.Outcome = "failed"; d.requests(q) }).PaddingX(4).Height(26).Children(func() {
			label(c, "失败 "+number(g.Errors)+"  →", 13, ink)
		})
	})
	row(c, 30).Gap(2).Children(func() {
		for i := len(g.Recent) - 1; i >= 0; i-- {
			code := g.Recent[i]
			state, col := "成功", line
			switch {
			case code >= 400 || code == -3:
				state, col = "失败", ink
			case code == -1:
				state, col = "转交", body
			case code == -2:
				state, col = "取消", dim
			}
			if code > 0 {
				state += "   /   " + number(code)
			}
			flex(ui.Box(c)).Height(23).Background(col).Tooltip(state)
		}
	})
}
