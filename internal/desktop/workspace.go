package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// A provider, route or permission change can affect lists on other pages.
func (d *desktop) InvalidateRelated() {
	d.Agents.Stale = true
	d.Providers.Stale = true
	d.Gate.Stale = true
	d.Shelf.Stale = true
	d.Books.Stale = true
	d.Works.Stale = true
	d.Settings.Stale = true
	d.KeyChoices.Stale = true
	d.Rankings = nil
	d.InvalidateQuota()
	if len(d.TrayPrefs.Picks) > 0 || d.trayPanel != nil {
		d.QuotaChanged()
		d.FetchTrayCards()
	}
}

func (d *desktop) Reload() {
	if d.Section == "Agents" {
		core.LoadData(d.Runtime, &d.Agents, true, connections.RescanAgents)
		return
	}
	if d.Section == "02-Requests" && d.Sub != "" {
		d.FetchSection(true)
		return
	}
	if d.Section == "01-Usage" || d.Section == "02-Requests" {
		switch d.usageTab() {
		case "额度", "概览":
			d.FetchQuota(true, nil)
		case "会话", "上下文":
			if d.Focus.Hash != "" && (d.Page == nil || d.Page.Revision == 0 || d.ReadError != "" || d.RefreshError != "") {
				d.retryLedger()
			}
			d.LoadAnalysis(true)
		}
		if d.Section == "02-Requests" || d.Tab == "概览" {
			d.Refresh()
		}
		return
	}
	d.FetchSection(true)
}

func (d *desktop) loadSection() { d.FetchSection(false) }

func (d *desktop) OpenAgentResources(agentID, kind string) {
	d.Navigate(core.Location{Section: "Library", Sub: kind, Tab: "概览", Query: d.Base(), ResourceAgent: agentID})
}

func (d *desktop) FetchSection(force bool) {
	if d.Sub != "请求路由" && (d.Trace.Stop != nil || d.TracePaused) {
		core.DiscardData(&d.Trace)
		d.TracePaused = false
	}
	switch d.Section {
	case "02-Requests":
		switch d.Sub {
		case "":
			d.ReadQuota(force)
			d.LoadRequestChoices(true)
			d.LoadRequestPlot()
		case "请求路由":
			d.LoadTrace(force)
		case "脱敏记录":
			d.LoadMasks(force)
		}
	case "Agents":
		core.LoadData(d.Runtime, &d.Agents, force, connections.ReadAgents)
	case "03-Providers":
		core.LoadData(d.Runtime, &d.Providers, force, connections.ReadProviders)
		core.LoadData(d.Runtime, &d.Agents, force, connections.ReadAgents)
	case "Gateway":
		core.LoadData(d.Runtime, &d.Gate, force, connections.ReadGateway)
	case "Library":
		if d.Sub != "" && d.ResourceMenu.Selected != d.Sub {
			d.OpenResourceKind(d.Sub)
		}
		core.LoadData(d.Runtime, &d.Shelf, force, resources.ReadLibrary)
	case "Sessions":
		if d.Sub == "回收站" {
			d.LoadTrash()
		} else {
			d.LoadConversations(force)
		}
	case "Artifacts":
		core.LoadData(d.Runtime, &d.Works, force, resources.ReadWorks)
	case "Advanced":
		if d.Sub == "插件" {
			d.LoadPluginPages(true)
		}
		if d.Sub != "本机偏好" {
			core.LoadData(d.Runtime, &d.Settings, force, preferences.ReadSettings)
		}
	case "01-Usage":
		d.LoadAnalysis(force)
	}
}

func (d *desktop) workspaceActions(c *ui.Context) {
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		switch d.Section {
		case "02-Requests":
			if d.Sub == "请求路由" {
				if d.RouteContext {
					widgets.Button(c, "查看回复", false, func() {
						d.OpenPromptReply(inspector.ContextPoint{ID: d.RouteID, Time: d.TraceDate})
					})
					widgets.Tip(c, widgets.Button(c, "返回上下文", false, func() { d.Back(false) }), "返回之前的会话窗口   Esc")
					return
				}
				d.PluginActions(c, "routing", "", "")
				for _, live := range []bool{true, false} {
					name := "历史"
					if live {
						name = "实时"
					}
					widgets.TabButton(c, name, d.Live == live, func() { d.SetTraceMode(live) })
				}
				if !d.Live {
					ui.DateInput(c.Key("路由日期"), &d.TraceDate).Label("路由日期").Width(148).Height(33).OnChange(func() { d.SetTraceMode(false) })
				}
				widgets.Button(c, "路由组", false, func() { d.Visit("03-Providers", "路由组") })
			} else {
				widgets.Button(c, "脱敏规则", false, d.EditRules)
				widgets.Button(c, "测试脱敏", true, func() { d.Visit("Advanced", "脱敏") })
			}
		case "Agents":
			d.PluginActions(c, "agents", "", "")
			widgets.IconButton(c, "sort", "排序与显示", false, d.EditAgentOrder).Disabled(d.Agents.Busy || d.Saving || d.Agents.Data == nil || len(d.Agents.Data.Items) == 0)
		case "03-Providers":
			if d.Sub == "路由组" {
				widgets.Tip(c, widgets.IconButton(c, "plus", "新建路由组", true, func() { d.EditGroup("") }).Disabled(d.Providers.Data == nil), "新建路由组   Ctrl N")
			} else {
				widgets.IconButton(c, "额度", "登录订阅", false, d.ChooseLogin)
				widgets.Tip(c, widgets.IconButton(c, "plus", "添加供应商", true, d.AddProvider).Disabled(d.Providers.Data == nil), "添加供应商   Ctrl N")
			}
		case "Gateway":
			if d.Sub == "网关密钥" {
				widgets.IconButton(c, "Gateway", "网关", false, func() { d.Visit("Gateway", "") })
			} else {
				widgets.IconButton(c, "details", "接入说明", false, d.ConnectGuide).Disabled(d.Gate.Data == nil)
			}
			widgets.Tip(c, widgets.IconButton(c, "plus", "新建密钥", true, d.CreateKey), "新建网关密钥   Ctrl N")
		case "Sessions":
			d.PluginActions(c, "sessions", "", "")
			d.BookActions(c)
		case "Library":
			d.PluginActions(c, "library", "", "")
			widgets.IconButton(c, "folder", "扫描本机资源", false, d.Discover).Disabled(d.Shelf.Busy || d.Saving)
			widgets.IconButton(c, "switch", "同步分配", true, d.SyncLibrary).Disabled(d.Shelf.Data == nil || d.Shelf.Busy || d.Saving)
		case "Artifacts":
			for _, name := range []string{"当前作品", "已归档"} {
				widgets.TabButton(c, name, (d.ArtifactTab == "已归档") == (name == "已归档"), func() { d.ArtifactTab = name })
			}
		case "Advanced":
			if d.Sub == "Magpie 设置" || d.Sub == "" {
				d.PluginActions(c, "settings", "", "")
				d.SettingsSearch(c)
			}
			for _, v := range []widgets.NamedValue{{Value: "Magpie 设置", Name: "设置"}, {Value: "本机偏好", Name: "本机偏好"}, {Value: "备份", Name: "备份恢复"}, {Value: "诊断", Name: "诊断"}} {
				if d.Sub != v.Value {
					widgets.Button(c, v.Name, false, func() { d.Visit("Advanced", v.Value) })
				}
			}
		}
		widgets.Tip(c, widgets.Action(c, "刷新当前页面", d.Reload).Size(38, 38), "刷新   F5").Children(func() { widgets.Icon(c, "refresh", 18, widgets.Body) })
	})
}

func (d *desktop) workView(c *ui.Context) {
	switch d.Section {
	case "02-Requests":
		if d.Sub == "请求路由" {
			core.ShowData(d.Reload, c, &d.Trace, d.TracePage)
		} else {
			core.ShowData(d.Reload, c, &d.Masks, d.MaskPage)
		}
	case "Agents":
		core.ShowData(d.Reload, c, &d.Agents, d.AgentView)
	case "03-Providers":
		core.ShowData(d.Reload, c, &d.Providers, d.ProviderView)
	case "Gateway":
		core.ShowData(d.Reload, c, &d.Gate, d.GatewayPage)
	case "Sessions":
		if d.Sub == "回收站" {
			core.ShowData(d.Reload, c, &d.Trash, d.TrashView)
		} else if d.Books.Busy && d.Books.Data == nil {
			history.IndexProgress(c, "正在读取会话…")
		} else {
			core.ShowData(d.Reload, c, &d.Books, d.SessionView)
		}
	case "Library":
		core.ShowData(d.Reload, c, &d.Shelf, d.LibraryView)
	case "Artifacts":
		core.ShowData(d.Reload, c, &d.Works, d.Artifacts)
	case "Advanced":
		if d.Sub == "本机偏好" {
			widgets.ScrollPage(c, "preferences", func() { d.preferencePage(c) })
		} else {
			core.ShowData(d.Reload, c, &d.Settings, d.SettingView)
		}
	}
}

// Direct controls issue one write at a time. A fresh read after the
// operation also picks up any dependent changes made by Magpie.
func (d *desktop) Change(message string, apply func() error) {
	d.ChangeAfter(message, apply, nil)
}

func (d *desktop) ChangeAfter(message string, apply func() error, after func()) {
	d.writeChange(message, apply, func(ok bool) {
		if ok {
			d.InvalidateRelated()
			if after != nil {
				after()
			}
		}
		d.FetchSection(true)
	})
}

func (d *desktop) writeChange(message string, apply func() error, done func(bool)) {
	if d.Saving || d.Win == nil {
		return
	}
	d.Saving = true
	go func() {
		err := apply()
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			d.Saving = false
			if err != nil {
				d.Tell(core.ErrorText(err))
			} else {
				d.Tell(message)
			}
			done(err == nil)
		})
	}()
}

func (d *desktop) Toggle(c *ui.Context, title string, on bool, apply func() error) {
	busy := d.Saving || d.Gate.Busy && d.Section == "Gateway" || d.Settings.Busy && d.Section == "Advanced"
	widgets.SwitchRow(c, title, on, busy, func(bool) {
		d.Change("已更新"+title, apply)
	})
}
