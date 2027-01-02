package connections

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Manager) OpenAgent(id string) {
	d.OpenAgentTab(id, "")
}

func (d *Manager) OpenAgentTab(id, tab string) {
	d.OpenAgentField(id, tab, "")
}

func (d *Manager) OpenAgentField(id, tab, field string) {
	d.requestedAgentTab = tab
	d.agentTarget = fieldTarget{name: field}
	if id != "" {
		d.agentMenu = core.Collection{Selected: id}
	}
	d.Host.Visit("Agents", "")
}

func (d *Manager) AgentView(c *ui.Context, catalog *AgentCatalog) {
	catalog = d.DisplayAgents(catalog)
	d.visibility.agentPanel, d.visibility.widePicker = false, false
	if len(catalog.Items) == 0 {
		widgets.EmptyPage(c).Children(func() {
			widgets.EmptyScene(c, widgets.Platform, "尚未检测到本机 Agent")
			widgets.Row(c, 38).Gap(10).Justify(ui.Center).Children(func() {
				if len(catalog.supported) > 0 {
					widgets.Button(c, "支持的客户端", false, func() {
						d.Host.PromptSheet(&core.Sheet{Title: "支持的客户端", Body: func(c *ui.Context) {
							widgets.Paragraph(c, strings.Join(catalog.supported, "、"))
						}})
					})
				}
				widgets.Button(c, "手动接入网关", false, d.ConnectGuide)
				widgets.IconButton(c, "refresh", "重新检测", true, d.Host.Reload).Disabled(d.Agents.Busy)
			})
		})
		return
	}
	widgets.Flex(ui.Row(c.Key("本机 Agent"))).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(widgets.PaneGap(d.ContentWidth)).Children(func() {
		id := d.agentDirectory(c, catalog)
		if a, ok := catalog.Agents[id]; ok {
			widgets.Flex(ui.Column(c.Key(id))).Children(func() {
				d.agentHeader(c, catalog, a)
				a.Name = widgets.MagpieCaption(a.Name)
				d.agentDetail(c, a)
			})
		} else {
			widgets.Flex(ui.Column(c)).Center().Children(func() {
				widgets.EmptyScene(c, widgets.WindblownPages, "暂无匹配的本机 Agent")
			})
		}
	})
}

func (d *Manager) agentHeader(c *ui.Context, catalog *AgentCatalog, a AgentInfo) {
	width := d.DetailWidth()
	busy := d.Saving || d.Agents.Busy
	name, status := widgets.MagpieCaption(a.Name), a.status()
	brandSize, actionGap := float32(31), float32(4)
	if width < 380 {
		brandSize, actionGap = 25, 1
		if base, profile, ok := strings.Cut(a.Name, " · "); ok {
			name, status = base, status+"  "+widgets.MagpieCaption(profile)
		}
	}
	// Keep the shortcuts in the header when possible. Restore their text
	// on wide layouts, or in a separate row if the header is too narrow.
	oneRow := width >= 358
	links := func() {
		link := func(icon, name string, open func()) {
			if width >= 920 {
				widgets.TextAction(c, name, open).Height(28).Gap(4).Children(func() {
					widgets.Icon(c, icon, 14, widgets.Body)
					widgets.Label(c, name, 13, widgets.Ink)
				})
				return
			}
			if oneRow {
				b := widgets.Quick(c, icon, name, open)
				if width < 410 {
					b.Size(26, 26)
				}
				return
			}
			textWidth, _ := c.MeasureText(0, ui.Span{Text: i18n.T(name), Font: c.Theme().Font, Size: 13})
			widgets.Action(c, name, open).Basis(textWidth).Grow(1).Height(28).Children(func() {
				widgets.Label(c, name, 13, widgets.Ink)
			})
		}
		if !d.DisabledPages.Library {
			for _, kind := range []string{"技能", "MCP 服务", "指令集"} {
				link(kind, kind, func() { d.Host.OpenAgentResources(a.ID, kind) })
			}
			ui.Box(c).Width(1).Height(14).Background(widgets.Line)
		}
		link("Gateway", "网关", func() { d.Host.Visit("Gateway", "") })
		link("请求路由", "请求路由", func() { d.Host.Visit("02-Requests", "请求路由") })
	}
	compact := width < 510
	widgets.Row(c, 44).Gap(6).Children(func() {
		widgets.Brand(c, a.ID, widgets.Fallback(d.Clients.Icons[a.ID], a.Icon), brandSize)
		widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
			widgets.RawTip(c, widgets.RawLabel(c, name, 16, widgets.Ink).FontWeight(680).TruncateMiddle(), widgets.MagpieCaption(a.Name)+"\n"+a.ID)
			widgets.Tip(c, widgets.Label(c, status, 12, widgets.Body).TruncateMiddle(), status)
		})
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(actionGap).Children(func() {
			if oneRow {
				links()
				ui.Box(c).Width(1).Height(14).Background(widgets.Line)
			}
			d.Host.PluginActions(c, "agent", a.ID, a.Name)
			if len(a.Options) != 0 && (len(catalog.Quick) == 0 || catalog.Quick[0] != a.ID) {
				tip := "移到 Agent 列表和托盘首位"
				if a.Hidden {
					tip = "取消隐藏并移到 Agent 列表和托盘首位"
				}
				widgets.Quick(c, "up", tip, func() {
					d.agentMenu.Revealed = ""
					d.Host.Change(widgets.MagpieCaption(a.Name)+" 已移到首位", a.moveFirst)
				}).Disabled(busy)
			}
			wire := func() { d.wireAgent(a) }
			if a.Connected {
				const tip = "断开接入前预览配置恢复内容"
				if compact {
					widgets.Tip(c, widgets.IconAction(c, "wire-break", "断开接入", wire), tip).Disabled(busy)
				} else {
					widgets.Tip(c, widgets.IconButton(c, "wire-break", "断开接入", false, wire), tip).Disabled(busy)
				}
			} else {
				identityAction(c, compact, "03-Providers", "接入网关", wire).Disabled(busy)
			}
			if !d.DisabledPages.Sessions {
				open := func() { d.Host.OpenAgentHistory(a.ID) }
				if width < 630 {
					widgets.Quick(c, "Sessions", "查看会话", open)
				} else {
					widgets.IconButton(c, "Sessions", "查看会话", true, open)
				}
			}
		})
	})
	if !oneRow {
		widgets.Row(c, 30).Gap(4).Children(links)
	}
}

func (d *Manager) agentDetail(c *ui.Context, a AgentInfo) {
	width := d.DetailWidth()
	// Switching between a one- and two-row header must not reset the tab.
	tabs := ui.Row(c.Key("agent-detail-tabs")).FillWidth().Shrink(0).Wrap().Gap(3).PaddingY(2)
	tab := ui.Local(tabs, "详情", func() string { return "快捷切换" })
	if d.requestedAgentTab != "" && d.agentMenu.Selected == a.ID {
		*tab, d.requestedAgentTab = d.requestedAgentTab, ""
	}
	d.visibility.agentPanel = *tab == "模型列表"
	tabs.Children(func() {
		for _, name := range []string{"快捷切换", "模型列表", "上下文与压缩", "高级设置", "配置预览"} {
			button := widgets.TabControl(c, name, name, *tab == name, func() { *tab = name; d.agentTarget = fieldTarget{} })
			if width < 386 {
				button.PaddingX(3)
			}
		}
	})
	widgets.Rule(c)
	if *tab == "模型列表" {
		d.agentModelPanel(c, a, width)
		return
	}
	if *tab != "快捷切换" {
		widgets.ScrollPage(c, *tab, func() {
			switch *tab {
			case "上下文与压缩":
				d.agentContext(c, a)
			case "高级设置":
				d.agentAdvanced(c, a, width)
			case "配置预览":
				d.agentConfig(c, a)
			}
		})
		return
	}

	fields, _ := a.SettingsFields()
	model := slices.IndexFunc(fields, func(f widgets.Item) bool { return f.ID == "model" })
	if width < parallelModelsWidth || model < 0 || len(a.Choices["model"]) < 2 {
		d.agentSettings(c, a, fields, width)
		return
	}
	main := fields[model]
	fields = slices.Delete(fields, model, model+1)
	left := min(480, width*.46)
	const gap = 16
	widgets.Flex(ui.Row(c)).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(gap).Children(func() {
		ui.Column(c).Width(left).Children(func() { d.agentSettings(c, a, fields, left) })
		widgets.PaneDivider(c)
		// Compute the rail and row widths before the first pointer event.
		// Last frame's bounds are empty on open and stale after a resize.
		widgets.Flex(ui.Column(c)).Children(func() { d.agentModels(c, a, main, width-left-2*gap-1) })
	})
}

func (d *Manager) agentSettings(c *ui.Context, a AgentInfo, fields []widgets.Item, width float32) {
	widgets.ScrollPage(c, "agent-settings", func() {
		model, _ := a.configuredModel()
		if !slices.ContainsFunc(fields, func(f widgets.Item) bool { return f.ID == model.ID }) {
			route := a.configuredRoute()
			widgets.Row(c, 36).Gap(10).Children(func() {
				widgets.Label(c, "配置路由", 13, widgets.Body)
				widgets.Tip(c, widgets.Flex(widgets.Label(c, route, 14, widgets.Ink)).FontWeight(600).TruncateMiddle(), route)
			})
		}
		d.agentFields(c, a, fields, width)
		if !a.Connected && len(a.Options["model"]) > 0 {
			widgets.Label(c, "选择网关模型会自动接入此 Agent。", 13, widgets.Body).MarginBottom(6)
		}
		d.agentSpeed(c, a)
		d.agentRecentRequest(c, a)
		widgets.Rule(c)
		d.showUsage(c, a.ID, true, width)
	})
}

func (d *Manager) agentModels(c *ui.Context, a AgentInfo, field widgets.Item, width float32) {
	d.visibility.widePicker = true
	pane := widgets.Flex(ui.Column(c.Key(a.ID))).FillWidth().MinHeight(0)
	d.agentTarget.reveal(c, field.Name, pane)
	picker := ui.Local(pane, "picker", func() AgentPicker { return AgentPicker{} })
	if d.visibility.focusPicker {
		picker.Focus, d.visibility.focusPicker = true, false
	}
	pane.Children(func() {
		view := d.modelView(picker, a, field, true)
		view.Width = width
		view.SearchName, view.ClearName = "查找 Agent 模型", "清除 Agent 模型搜索"
		if field.Note != "" && a.selectedOption(field) == nil {
			widgets.Tip(c, widgets.Label(c, "当前模型不在列表中", 13, widgets.Body), field.Note)
		}
		picker.View(c, view)
	})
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
	headerHeight, valuesHeight := float32(45), float32(70)
	if width < 480 {
		headerHeight, valuesHeight = 36, 46
		if !byAgent {
			headerHeight = 48
		}
	}
	widgets.Row(c, headerHeight).Gap(8).Children(func() {
		widgets.Heading(c, i18n.F("%s用量", i18n.T(widgets.Periods[q.Period])))
		ui.Spacer(c)
		if byAgent {
			widgets.IconButton(c, "02-Requests", "查看请求", false, func() { d.Host.Requests(q) })
		} else {
			d.providerUsageActions(c, id)
		}
	})
	for _, g := range groups {
		if g.ID != id {
			continue
		}
		widgets.Row(c, valuesHeight).Gap(8).Children(func() {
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
			d.recentStrip(c, g.Recent, q)
		}
		return
	}
	widgets.Empty(c, "此时间范围暂无用量记录")
}

// Keep model and effort together even when the upstream fields are interleaved.
// Codex's gateway override and its local default have different semantics.
func (a AgentInfo) SettingsFields() (quick, advanced []widgets.Item) {
	// Keep unsupported effort fields in the snapshot for stale-write
	// checks. Only show them if there is a choice or a saved override.
	visible := func(f widgets.Item) bool {
		return f.Note != "" || len(a.Choices[f.ID]) > 0 || !isEffort(f.ID)
	}
	keys := []string{"model", "effort", "reasoning_effort", "subagent_model", "subagent", "subagent_effort", "small"}
	switch a.listID {
	case "codex":
		keys = []string{"model", "effort", "subagent_model", "subagent_effort"}
	case "claude-desktop":
		keys = []string{"model", "opus", "sonnet", "haiku", "fable", "subagent", "subagent_effort"}
	case "aside":
		keys = []string{"model", "effort", "fast", "standard", "deep", "visual", "image"}
	}
	for _, key := range keys {
		for _, f := range a.Fields {
			if f.ID == key && visible(f) {
				quick = append(quick, f)
				break
			}
		}
	}
	for _, f := range a.Fields {
		if slices.Contains(keys, f.ID) || !visible(f) {
			continue
		}
		if len(quick) == 0 && len(a.Options[f.ID]) > 0 {
			quick = append(quick, f)
			continue
		}
		advanced = append(advanced, f)
	}
	return quick, advanced
}

func (d *Manager) agentFields(c *ui.Context, a AgentInfo, all []widgets.Item, width float32) {
	if width < 520 || len(all) == 1 {
		// Share a label column so that model names can use the rest of the pane.
		labelWidth := float32(72)
		for _, f := range all {
			w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(f.Name), Size: 13, Font: c.Theme().Font})
			labelWidth = max(labelWidth, w+2)
		}
		labelWidth = min(labelWidth, width*.42)
		for _, f := range all {
			row := widgets.Row(c.Key(f.ID), 36).Gap(8)
			d.agentTarget.reveal(c, f.Name, row)
			row.Children(func() {
				agentFieldLabel(c, a, f, labelWidth).Width(labelWidth)
				widgets.Flex(ui.Column(c)).Children(func() {
					d.agentFieldControl(c, a, f, width-labelWidth-8)
				})
			})
		}
		return
	}
	for n := 0; n < len(all); n += 2 {
		fields := all[n:min(n+2, len(all))]
		widgets.Row(c, 56).Gap(10).Children(func() {
			for _, f := range fields {
				group := widgets.Flex(ui.Column(c.Key(f.ID))).Gap(5)
				d.agentTarget.reveal(c, f.Name, group)
				group.Children(func() {
					cellWidth := (width+10)/float32(len(fields)) - 10
					agentFieldLabel(c, a, f, cellWidth).FillWidth()
					d.agentFieldControl(c, a, f, cellWidth)
				})
			}
		})
	}
}

func agentFieldLabel(c *ui.Context, a AgentInfo, f widgets.Item, width float32) ui.Element {
	return ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		label := widgets.Label(c, f.Name, 13, widgets.Ink).MinWidth(0)
		tip := i18n.T(f.Name)
		if f.ID == "model" && f.Note != "" {
			o := a.selectedOption(f)
			if kind := agentRouteKind(o); kind != "" && !strings.HasPrefix(widgets.NameOf(a.Choices[f.ID], f.Note), kind) {
				route := agentRoute(f.Note, o)
				tip += "\n" + route
				w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(f.Name), Size: 13, Font: c.Theme().Font}, ui.Span{Text: i18n.T(kind), Size: 12, Font: c.Theme().Font})
				if w+8 <= width {
					widgets.RawTip(c, widgets.Label(c, kind, 12, widgets.Body), route)
				}
			}
		}
		widgets.RawTip(c, label, tip)
	})
}

func (d *Manager) agentFieldControl(c *ui.Context, a AgentInfo, f widgets.Item, available float32) {
	options := a.Choices[f.ID]
	busy := d.Saving || d.Agents.Busy
	if a.ModelField(f) && a.hasPicker(f.ID) {
		d.agentModelSelect(c, a, f).FillWidth().Disabled(busy)
		return
	}
	if len(options) == 0 {
		value := widgets.Fallback(f.Note, "暂无可选项")
		widgets.Tip(c, widgets.Label(c, value, 14, widgets.Ink).TruncateMiddle(), value)
		return
	}
	choose := func(value string) { d.applyChoice(a, f, value) }
	if isEffort(f.ID) {
		effortSlider(c, a.ID, f, options, busy, false, choose)
		return
	}
	if f.ID != "model" && !strings.Contains(f.Name, "模型") && widgets.FitsChoices(c, options, available) {
		widgets.ChoiceBar(c, f.Name, f.Note, options, busy, choose).AlignSelf(ui.Start)
	} else {
		d.agentSelect(c, f.Name, f.Note, options, a.selectedOption(f), choose).FillWidth().Disabled(busy)
	}
}

func (d *Manager) applyChoice(a AgentInfo, f widgets.Item, value string) {
	if d.Saving || d.Agents.Busy || f.Note == value {
		return
	}
	if warning := a.ChoiceWarning(f, value); warning != "" {
		d.Host.PromptSheet(core.Confirmation("确认切换模型", warning, "切换模型", func() error {
			return a.SaveChoice(f, value)
		}))
		return
	}
	d.Host.Change("已更新 "+a.Name+" 的"+f.Name, d.PrepareAgentChoice(a, f, value))
}

func (d *Manager) recentStrip(c *ui.Context, recent []int, q stats.Query) {
	// stats encodes non-HTTP failures as -3, handoffs as -1 and cancellations as -2.
	failed := func(code int) bool { return code >= 400 || code == -3 }
	failures := 0
	for _, code := range recent {
		if failed(code) {
			failures++
		}
	}
	widgets.Row(c, 28).Children(func() {
		widgets.Label(c, fmt.Sprintf("最近 %d 次请求", len(recent)), 13, widgets.Body)
		ui.Spacer(c)
		widgets.Action(c, "查看失败请求", func() { q.Outcome = "failed"; d.Host.Requests(q) }).PaddingX(4).Height(26).Children(func() {
			widgets.Label(c, "失败 "+widgets.Number(failures)+"  →", 13, widgets.Ink)
		})
	})
	widgets.Row(c, 30).Gap(2).Children(func() {
		for _, code := range slices.Backward(recent) {
			state, col := "成功", widgets.Line
			switch {
			case failed(code):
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
