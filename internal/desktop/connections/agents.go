package connections

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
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
			widgets.IconButton(c, "model", "全局模型显隐", false, d.EditGlobalAgentModels).Disabled(d.Saving || d.Agents.Busy)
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
		brandSize, actionGap = 25, 2
		if base, profile, ok := strings.Cut(a.Name, " · "); ok {
			name, status = base, status+"  "+widgets.MagpieCaption(profile)
		}
	}
	widgets.Row(c, 48).Gap(6).Children(func() {
		widgets.Brand(c, a.ID, widgets.Fallback(d.Clients.Icons[a.ID], a.Icon), brandSize)
		widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
			widgets.RawTip(c, widgets.RawLabel(c, name, 16, widgets.Ink).FontWeight(680).TruncateMiddle(), widgets.MagpieCaption(a.Name)+"\n"+a.ID)
			widgets.Tip(c, widgets.Label(c, status, 12, widgets.Body).TruncateMiddle(), status)
		})
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(actionGap).Children(func() {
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
			identityAction(c, width < 510, "model", "模型列表", func() { d.editAgentModels(a) }).Disabled(busy)
			wire := func() { d.wireAgent(a) }
			if a.Connected {
				const tip = "断开接入前预览配置恢复内容"
				if width < 380 {
					widgets.Tip(c, widgets.IconAction(c, "wire-break", "断开接入", wire), tip).Disabled(busy)
				} else {
					widgets.Tip(c, widgets.IconButton(c, "wire-break", "断开接入", false, wire), tip).Disabled(busy)
				}
			} else {
				identityAction(c, width < 380, "03-Providers", "接入网关", wire).Disabled(busy)
			}
			if !d.DisabledPages.Sessions {
				open := func() { d.Host.OpenAgentHistory(a.ID) }
				if width < 440 {
					widgets.Quick(c, "Sessions", "查看会话", open)
				} else {
					widgets.IconButton(c, "Sessions", "查看会话", true, open)
				}
			}
		})
	})
	widgets.Row(c, 34).Gap(4).Children(func() {
		link := func(icon, name string, open func()) {
			textWidth, _ := c.MeasureText(0, ui.Span{Text: i18n.T(name), Font: c.Theme().Font, Size: 13})
			b := widgets.Action(c, name, open).Basis(textWidth).Grow(1).Height(28).Gap(4)
			b.Children(func() {
				if width >= 395 {
					widgets.Icon(c, icon, 14, widgets.Body)
				}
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
	})
}

func (d *Manager) agentDetail(c *ui.Context, a AgentInfo) {
	width := d.DetailWidth()
	tabs := widgets.Row(c, 33).Gap(3)
	tab := ui.Local(tabs, "详情", func() string { return "快捷切换" })
	if d.requestedAgentTab != "" && d.agentMenu.Selected == a.ID {
		*tab, d.requestedAgentTab = d.requestedAgentTab, ""
	}
	tabs.Children(func() {
		for _, name := range []string{"快捷切换", "上下文与压缩", "高级设置", "配置预览"} {
			button := widgets.TabControl(c, name, name, *tab == name, func() { *tab = name; d.agentTarget = fieldTarget{} })
			if width < 315 {
				button.PaddingX(3)
			}
		}
	})
	widgets.Rule(c)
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
	left := min(510, width*.49)
	widgets.Flex(ui.Row(c)).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(16).Children(func() {
		ui.Column(c).Width(left).Children(func() { d.agentSettings(c, a, fields, left) })
		widgets.PaneDivider(c)
		widgets.Flex(ui.Column(c)).Children(func() { d.agentModels(c, a, main) })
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
		d.showUsage(c, a.ID, true, width)
	})
}

func (d *Manager) agentModels(c *ui.Context, a AgentInfo, field widgets.Item) {
	options := a.Choices[field.ID]
	header := widgets.Row(c, 49).Gap(8)
	d.agentTarget.reveal(c, field.Name, header)
	menu := ui.Local(header, a.ID, func() core.Collection { return core.Collection{} })
	header.Children(func() {
		widgets.Icon(c, "model", 16, widgets.Body)
		widgets.Heading(c, field.Name)
		search := widgets.Flex(widgets.SearchField(c, "查找 Agent 模型", &menu.Search, fmt.Sprintf("搜索 %d 个模型", len(options)))).Label(i18n.T("查找 Agent 模型"))
		if menu.FocusSearch {
			menu.FocusSearch = false
			search.Focus()
		}
		search.OnChange(func() {
			menu.Lists.ScrollTo(0, ui.Start)
			menu.Revealed = ""
		})
		if menu.Search != "" {
			clear := func() {
				menu.Search = ""
				menu.FocusSearch = true
				menu.Lists.ScrollTo(0, ui.Start)
			}
			search.OnShortcut(0, ui.KeyEscape, clear)
			widgets.Quick(c, "close", "清除 Agent 模型搜索", clear)
		}
	})
	optionAt := func(i int) *agent.Option {
		choices := a.Options[field.ID]
		if i < len(choices) && choices[i].Value == options[i].Value {
			return &choices[i]
		}
		return a.selectedOption(widgets.Item{ID: field.ID, Note: options[i].Value})
	}
	var filtered []int
	count := len(options)
	if menu.Search != "" {
		for i, entry := range options {
			var ref string
			if option := optionAt(i); option != nil {
				ref = option.Ref
			}
			if widgets.Matches(menu.Search, entry.Value, entry.Name, ref) {
				filtered = append(filtered, i)
			}
		}
		count = len(filtered)
	} else if menu.Revealed != field.Note {
		current := slices.IndexFunc(options, func(o widgets.NamedValue) bool { return field.Note == o.Value })
		menu.Lists.ScrollIntoView(max(0, current))
		menu.Revealed = field.Note
	}
	if count == 0 {
		widgets.Empty(c, "没有匹配的模型")
		return
	}
	widgets.List(c.Key(menu.Search), &menu.Lists, count, func(i int) {
		if filtered != nil {
			i = filtered[i]
		}
		entry := options[i]
		sub := entry.Value
		o := optionAt(i)
		var window string
		if o != nil {
			sub = widgets.Fallback(o.Ref, sub)
			window = widgets.ContextWindow(o.Context)
			if o.Direct != "" && !o.Via && !strings.HasPrefix(entry.Name, "直连 ") {
				sub = agentRoute(entry.Value, o)
			}
		}
		tip := entry.Name
		if sub != "" && sub != entry.Name {
			tip += "\n" + sub
		}
		if agentModelShowsRef(entry.Name, sub) {
			sub = ""
		}
		active := entry.Value == field.Note
		row := widgets.Tip(c, widgets.Action(c, "使用模型 "+entry.Name, func() {
			if !active {
				d.applyChoice(a, field, entry.Value)
			}
		}).FillWidth().Height(46).Gap(8).PaddingX(9), tip).Disabled(d.Saving || d.Agents.Busy)
		if active {
			row.Background(widgets.Shade)
		}
		row.Children(func() {
			d.agentModelBrand(c, o, 23)
			widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
				widgets.Label(c, entry.Name, 14, widgets.Ink).FontWeight(600).TruncateMiddle()
				if sub != "" {
					widgets.Label(c, sub, 12, widgets.Body).TruncateMiddle()
				}
			})
			if window != "" {
				widgets.Label(c, window, 12, widgets.Body)
			}
			if active {
				widgets.Icon(c, "ok", 16, widgets.Ink)
			} else if row.Hovered() {
				widgets.Icon(c, "next", 15, widgets.Body)
			}
		})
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
			if f.ID == key {
				quick = append(quick, f)
				break
			}
		}
	}
	for _, f := range a.Fields {
		if slices.Contains(keys, f.ID) {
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
	if len(options) == 0 {
		value := widgets.Fallback(f.Note, "暂无可选项")
		widgets.Tip(c, widgets.Label(c, value, 14, widgets.Ink).TruncateMiddle(), value)
		return
	}
	choose := func(value string) { d.applyChoice(a, f, value) }
	busy := d.Saving || d.Agents.Busy
	if f.ID != "model" && !strings.Contains(f.Name, "模型") && widgets.FitsChoices(c, options, available) {
		widgets.ChoiceBar(c, f.Name, f.Note, options, busy, choose).AlignSelf(ui.Start)
	} else {
		d.agentSelect(c, f.Name, f.Note, options, a.selectedOption(f), choose).FillWidth().Disabled(busy)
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
	// Keep the adjacent model name readable in both split and full-width rows.
	size := func(button ui.Element, title string) {
		width, _ := c.MeasureText(0, ui.Span{Text: i18n.T(title), Size: 13, Font: c.Theme().Font})
		button.Width(width + 44).MaxWidthPercent(40)
	}
	apply := func(t modelTarget) {
		if d.Agents.Data == cat && !d.Saving && !d.Agents.Busy && !d.Providers.Busy && t.field.Note != t.value {
			d.applyChoice(cat.Agents[t.agentID], t.field, t.value)
		}
	}
	key := "设为主模型 " + ref
	if len(targets) == 1 {
		t := targets[0]
		a := cat.Agents[t.agentID]
		title := i18n.F("用于 %s", a.Name)
		active := t.value == t.field.Note
		if active {
			title = a.Name
		} else if !a.Connected {
			title = i18n.F("接入 %s", a.Name)
		}
		button := widgets.Action(c, key, func() { apply(t) }).Height(28).Gap(5).PaddingX(6).Disabled(busy || active)
		size(button, title)
		widgets.Tip(c, button, title+"\n"+ref).Children(func() {
			if active {
				widgets.Icon(c, "ok", 14, widgets.Body)
			} else {
				widgets.Brand(c, a.ID, widgets.Fallback(d.Clients.Icons[a.ID], a.Icon), 16)
			}
			widgets.Flex(widgets.Label(c, title, 13, widgets.Ink)).TruncateMiddle()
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
			name = i18n.F("%s（接入并使用）", name)
		}
		options = append(options, widgets.NamedValue{Value: target.agentID, Name: name})
	}
	title := "设为主模型"
	if len(using) > 0 {
		title = strings.Join(using, "、")
	}
	// The menu caches its options while open. Retire it on catalog replacement.
	box := ui.Column(c.Key(agentPickerKey{key, cat})).Shrink(0)
	size(box, title)
	box.Children(func() {
		widgets.PickValue(c, key, "Agents", title, "", options, func(id string) {
			for _, t := range targets {
				if t.agentID == id {
					apply(t)
					return
				}
			}
		}).FillWidth().Disabled(busy)
	})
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
