package connections

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Manager) OpenAgent(id string) {
	if id != "" {
		d.agentMenu = core.Collection{Selected: id}
	}
	d.Host.Visit("Agents", "")
}

func (d *Manager) AgentView(c *ui.Context, catalog *AgentCatalog) {
	if len(catalog.Items) == 0 {
		widgets.Empty(c, "尚未检测到本机 Agent")
		widgets.Paragraph(c, strings.Join(catalog.supported, "    /    "))
		widgets.Button(c, "重新检测", false, d.Host.Reload)
		return
	}
	d.agentMenu.Mark = func(id string) string { return catalog.Agents[id].Icon }
	d.Split(c, &d.agentMenu, "本机 Agent", catalog.Items, nil, func(id string) {
		a := catalog.Agents[id]
		state, wire := "未接入", "接入网关"
		if a.Connected {
			state, wire = "已接入", "断开接入"
		}
		if a.Hidden {
			state += " · 已隐藏"
		}
		compact := d.DetailWidth() < 540
		identityBar(c, a.ID, a.Icon, a.Name, state, func() {
			d.Host.PluginActions(c, "agent", a.ID, a.Name)
			if len(a.Options) != 0 && (len(catalog.Quick) == 0 || catalog.Quick[0] != id) {
				tip := "移到 Agent 列表和托盘首位"
				if a.Hidden {
					tip = "取消隐藏并移到 Agent 列表和托盘首位"
				}
				widgets.Quick(c, "up", tip, func() {
					d.agentMenu.Revealed = ""
					d.Host.Change(a.Name+" 已移到首位", a.moveFirst)
				}).Disabled(d.Saving || d.Agents.Busy)
			}
			editList := func() { d.editAgentModels(a) }
			identityAction(c, compact, "model", "模型列表", editList).Disabled(d.Saving || d.Agents.Busy)
			identityAction(c, compact, "03-Providers", wire, func() { d.wireAgent(a) })
			open := func() { d.Host.OpenAgentHistory(id) }
			if d.DetailWidth() < 395 {
				widgets.Quick(c, "Sessions", "查看会话", open)
			} else {
				widgets.IconButton(c, "Sessions", "查看会话", true, open)
			}
		})
		model := slices.IndexFunc(a.Fields, func(f widgets.Item) bool { return f.ID == "model" })
		width := d.DetailWidth()
		if width < parallelModelsWidth || model < 0 || len(a.Choices["model"]) < 2 {
			d.agentSettings(c, a, a.Fields, width)
			return
		}
		fields := slices.Delete(slices.Clone(a.Fields), model, model+1)
		left := min(510, width*.49)
		widgets.Flex(ui.Row(c)).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(16).Children(func() {
			ui.Column(c).Width(left).Children(func() { d.agentSettings(c, a, fields, left) })
			ui.Box(c).Width(1).Background(widgets.Line)
			widgets.Flex(ui.Column(c)).Children(func() { d.agentModels(c, a, a.Fields[model]) })
		})
	})
}

func (d *Manager) agentSettings(c *ui.Context, a AgentInfo, fields []widgets.Item, width float32) {
	widgets.ScrollPage(c, "agent-settings", func() {
		d.agentFields(c, a, fields, width)
		if !a.Connected && len(a.Fields) > 0 {
			widgets.Label(c, "选择网关模型会自动接入此 Agent。", 13, widgets.Body).MarginBottom(8)
		}
		if len(a.Fields) == 0 {
			widgets.KeyValue(c, "模型选择", "在 Agent 内设置")
		}
		d.showUsage(c, a.ID, true, width)
		widgets.Row(c, 54).Gap(4).Children(func() {
			for _, link := range []struct{ icon, title, section, sub string }{
				{"技能", "技能", "Library", "技能"}, {"MCP 服务", "MCP 服务", "Library", "MCP 服务"},
				{"Gateway", "网关", "Gateway", ""}, {"请求路由", "请求路由", "02-Requests", "请求路由"},
			} {
				widgets.Flex(widgets.Action(c, link.title, func() { d.Host.Visit(link.section, link.sub) })).Height(32).Gap(5).Background(widgets.Soft).Children(func() {
					if width > 385 || link.title != "请求路由" {
						widgets.Icon(c, link.icon, 15, widgets.Body)
					}
					widgets.Label(c, link.title, 13, widgets.Ink)
				})
			}
		})
	})
}

func (d *Manager) agentModels(c *ui.Context, a AgentInfo, field widgets.Item) {
	options := a.Choices[field.ID]
	header := widgets.Row(c, 49).Gap(8)
	search := ui.Local(header, a.ID, func() string { return "" })
	header.Children(func() {
		widgets.Icon(c, "model", 16, widgets.Body)
		widgets.Heading(c, field.Name)
		widgets.Flex(widgets.SearchField(c, "查找 Agent 模型", search, fmt.Sprintf("搜索 %d 个模型", len(options))))
	})
	if *search != "" {
		var matches []widgets.NamedValue
		for _, o := range options {
			if widgets.Matches(*search, o.Value, o.Name) {
				matches = append(matches, o)
			}
		}
		options = matches
	}
	if len(options) == 0 {
		widgets.Empty(c, "没有匹配的模型")
		return
	}
	ui.List(c.Key(*search), nil, len(options), func(i int) {
		entry := options[i]
		active := entry.Value == field.Note
		row := widgets.Tip(c, widgets.Action(c, "使用模型 "+entry.Name, func() {
			if !active {
				d.applyChoice(a, field, entry.Value)
			}
		}).FillWidth().Height(39).Gap(7).PaddingX(9), entry.Name).Disabled(d.Saving || d.Agents.Busy)
		if active {
			row.Background(widgets.Shade)
		}
		row.Children(func() {
			widgets.Flex(widgets.Label(c, entry.Name, 14, widgets.Ink))
			if active {
				widgets.Icon(c, "ok", 16, widgets.Ink)
			} else if row.Hovered() {
				widgets.Icon(c, "next", 15, widgets.Body)
			}
		})
	}).FillWidth().Grow(1).Basis(0).MinHeight(0)
}

func (d *Manager) showUsage(c *ui.Context, id string, byAgent bool, width float32) {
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
	widgets.Row(c, 45).Gap(8).Children(func() {
		widgets.Heading(c, widgets.Periods[q.Period]+"用量")
		ui.Spacer(c)
		if byAgent {
			widgets.IconButton(c, "02-Requests", "查看请求", false, func() { d.Host.Requests(q) })
		} else {
			widgets.Quick(c, "额度", "查看供应商额度", func() { d.Host.OpenProviderQuota(id) })
		}
	})
	for _, g := range groups {
		if g.ID != id {
			continue
		}
		widgets.Row(c, 70).PaddingX(12).Gap(8).Background(widgets.Soft).Radius(9).Children(func() {
			values := [][2]string{{"请求次数", widgets.Number(g.Calls)}, {"Token", widgets.ShortNum(g.Tokens)}, {"估算费用", widgets.Money(g.Cost, g.Provider, -1)}}
			if width >= 480 {
				values = append(values, [2]string{"平均首字", widgets.Seconds(g.TTFT)}, [2]string{"首字 P95", widgets.Seconds(g.P95)})
			}
			for _, v := range values {
				widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
					widgets.Label(c, v[0], 12, widgets.Body)
					widgets.Tip(c, widgets.Label(c, v[1], 18, widgets.Ink).FontWeight(660), v[1])
				})
			}
		})
		if width < 480 {
			widgets.Row(c, 33).Gap(8).Children(func() {
				widgets.Label(c, "平均首字", 12, widgets.Body)
				widgets.Label(c, widgets.Seconds(g.TTFT), 13, widgets.Ink)
				ui.Spacer(c)
				widgets.Label(c, "首字 P95", 12, widgets.Body)
				widgets.Label(c, widgets.Seconds(g.P95), 13, widgets.Ink)
			})
		}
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

func (d *Manager) agentFields(c *ui.Context, a AgentInfo, all []widgets.Item, width float32) {
	for n := 0; n < len(all); n += 2 {
		fields := all[n:min(n+2, len(all))]
		widgets.Row(c, 70).Gap(12).Children(func() {
			for _, f := range fields {
				options := a.Choices[f.ID]
				widgets.Flex(ui.Column(c.Key(f.ID))).Gap(5).Children(func() {
					widgets.Label(c, f.Name, 13, widgets.Body)
					if len(options) == 0 {
						widgets.Label(c, widgets.Fallback(f.Note, "暂无可选项"), 14, widgets.Ink)
						return
					}
					choose := func(value string) { d.applyChoice(a, f, value) }
					busy := d.Saving || d.Agents.Busy
					available := (width+12)/float32(len(fields)) - 12
					if widgets.FitsChoices(c, options, available) {
						widgets.ChoiceBar(c, f.Name, f.Note, options, busy, choose).AlignSelf(ui.Start)
					} else {
						widgets.SelectValue(c, f.Name, f.Note, options, choose).FillWidth().Disabled(busy)
					}
				})
			}
		})
	}
}

func (d *Manager) applyChoice(a AgentInfo, f widgets.Item, value string) {
	d.Host.Change("已更新 "+a.Name+" 的"+f.Name, func() error {
		return a.SaveChoice(f, value)
	})
}

func (d *Manager) assignModel(c *ui.Context, ref string) {
	cat := d.Agents.Data
	if cat == nil || len(cat.targets[ref]) == 0 {
		return
	}
	targets := cat.targets[ref]
	busy := d.Saving || d.Agents.Busy || d.Providers.Busy
	apply := func(t modelTarget) {
		if t.field.Note != t.value {
			d.applyChoice(cat.Agents[t.agentID], t.field, t.value)
		}
	}
	if len(targets) == 1 {
		t := targets[0]
		a := cat.Agents[t.agentID]
		title, icon := "用于 "+a.Name, "Agents"
		active := t.value == t.field.Note
		if active {
			title, icon = a.Name, "ok"
		} else if !a.Connected {
			title = "接入 " + a.Name
		}
		widgets.Tip(c, widgets.Action(c, "设为主模型 "+ref, func() { apply(t) }).Height(28).MaxWidth(105).Gap(5).PaddingX(6), title+"   ·   "+ref).Disabled(busy || active).Children(func() {
			widgets.Icon(c, icon, 14, widgets.Body)
			widgets.Label(c, title, 13, widgets.Ink)
		})
		return
	}
	options := make([]widgets.NamedValue, 0, len(targets))
	var using []string
	for _, target := range targets {
		a := cat.Agents[target.agentID]
		name := a.Name
		if target.value == target.field.Note {
			using = append(using, name)
			name += "   ✓"
		} else if !a.Connected {
			name += "   · 接入并使用"
		}
		options = append(options, widgets.NamedValue{Value: target.agentID, Name: name})
	}
	title := "设为主模型"
	if len(using) > 0 {
		title = strings.Join(using, "、")
	}
	widgets.PickValue(c, "设为主模型 "+ref, "Agents", title, "", options, func(id string) {
		for _, t := range targets {
			if t.agentID == id {
				apply(t)
				return
			}
		}
	}).Width(106).Disabled(busy)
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
			widgets.Tip(c, widgets.Flex(ui.Box(c)).Height(23).Background(col), state)
		}
	})
}
