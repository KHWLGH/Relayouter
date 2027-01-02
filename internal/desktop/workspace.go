package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A provider, route or permission change can affect lists on other pages.
func (d *desktop) InvalidateRelated() {
	d.Agents.Stale = true
	d.Providers.Stale = true
	d.Gate.Stale = true
	d.Masks.Stale = true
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

// Account discovery changes the set of subscriptions. Do not show a
// previously loaded account while the next catalog is being read.
func (d *desktop) AccountDiscoveryChanged() {
	core.DiscardData(&d.Providers)
	core.DiscardData(&d.Agents)
	core.DiscardData(&d.Gate)
	core.DiscardData(&d.KeyChoices)
	d.HideKeyValues()
	if d.trayPanel != nil {
		d.trayPanel.Invalidate()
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
		case "脱敏记录", "脱敏规则", "测试脱敏":
			if d.Sub == "脱敏记录" {
				d.LoadMasks(force)
			} else if d.Sub == "脱敏规则" {
				d.LoadMaskReaders()
			}
			core.LoadData(d.Runtime, &d.Settings, force, preferences.ReadSettings)
		}
	case "Agents":
		core.LoadData(d.Runtime, &d.Agents, force, connections.ReadAgents)
	case "03-Providers":
		core.LoadData(d.Runtime, &d.Providers, force, connections.ReadProviders)
		core.LoadData(d.Runtime, &d.Agents, force, connections.ReadAgents)
	case "Gateway":
		core.LoadData(d.Runtime, &d.Gate, force, connections.ReadGateway)
	case "Library":
		if d.Sub != "" && d.Sub != "回收站" && d.ResourceMenu.Selected != d.Sub {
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
			// Re-read both lists together when returning from another page.
			// Other Magpie clients can install or disable plugins meanwhile.
			d.LoadPluginPages(true)
			d.LoadPlugins()
			return
		}
		d.refreshLoginItem()
		core.LoadData(d.Runtime, &d.Settings, force, preferences.ReadSettings)
	case "01-Usage":
		d.LoadAnalysis(force)
	}
}

func (d *desktop) workspaceActions(c *ui.Context) {
	gap := float32(10)
	if wideLabels() && d.ContentWidth < 700 {
		gap = 5
	}
	ui.Row(c).AlignItems(ui.Center).Gap(gap).Children(func() {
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
					ui.DateInput(c.Key("路由日期"), &d.TraceDate).Label(i18n.T("路由日期")).Width(148).Height(33).OnChange(func() { d.SetTraceMode(false) })
				}
				if !d.DisabledPages.Groups {
					widgets.Button(c, "路由组", false, func() { d.Visit("03-Providers", "路由组") })
				}
			} else if d.maskingPage() {
				d.MaskingSwitch(c)
			}
		case "Agents":
			d.PluginActions(c, "agents", "", "")
			if d.Agents.Data != nil && len(d.Agents.Data.Items) == 0 {
				return
			}
			if d.Agents.Data != nil {
				widgets.IconButton(c, "sort", "排序与显示", false, d.EditAgentOrder).Disabled(d.Agents.Busy || d.Saving)
			}
		case "03-Providers":
			if d.Sub == "路由组" {
				busy := d.Saving || d.Providers.Busy
				if d.ContentWidth < 630 {
					widgets.Tip(c, widgets.Quick(c, "sort", "路由组管理", d.OpenGroupManager).Disabled(busy), "路由组管理")
				} else {
					widgets.IconButton(c, "sort", "路由组管理", false, d.OpenGroupManager).Disabled(busy)
				}
				widgets.Tip(c, widgets.IconButton(c, "plus", "新建路由组", true, func() { d.EditGroup("") }).Disabled(d.Providers.Data == nil), "新建路由组   Ctrl N")
			} else if d.Providers.Data != nil && len(d.Providers.Data.Items) == 0 {
				widgets.Button(c, "代理管理", false, d.ManageProxies).Disabled(d.Saving || d.Providers.Busy)
			} else {
				d.ProviderActions(c)
			}
		case "Gateway":
			if d.Sub == "模型列表" {
				open := func() { d.Visit("03-Providers", "") }
				if d.ContentWidth < 615 || wideLabels() && d.ContentWidth < 790 {
					widgets.Quick(c, "03-Providers", "供应商与模型", open)
				} else {
					widgets.IconButton(c, "03-Providers", "供应商与模型", false, open)
				}
				return
			}
			if d.Sub == "" {
				widgets.IconButton(c, "details", "接入说明", false, d.ConnectGuide).Disabled(d.Gate.Data == nil)
			}
			widgets.Tip(c, widgets.IconButton(c, "plus", "新建密钥", true, d.CreateKey), "新建网关密钥   Ctrl N")
		case "Sessions":
			d.PluginActions(c, "sessions", "", "")
			d.BookActions(c)
		case "Library":
			if d.Sub == "回收站" {
				widgets.Tip(c, widgets.IconButton(c, "prev", "返回资源库", false, d.leaveResourceTrash), "返回资源库   Esc")
				d.ResourceTrashActions(c)
				break
			}
			d.PluginActions(c, "library", "", "")
			widgets.IconButton(c, "trash", "回收站", false, func() { d.Visit("Library", "回收站") })
			widgets.IconButton(c, "folder", "发现本机资源", false, d.Discover).Disabled(d.Shelf.Busy || d.Saving)
			widgets.IconButton(c, "switch", "同步分配", true, d.SyncLibrary).Disabled(d.Shelf.Data == nil || d.Shelf.Busy || d.Saving)
		case "Artifacts":
			d.ArtifactActions(c)
		case "Advanced":
			if d.Sub != "插件" {
				d.PluginActions(c, "settings", "", "")
				d.SettingsSearch(c)
			}
		}
		widgets.Tip(c, widgets.Action(c, "刷新当前页面", d.Reload).Size(38, 38), "刷新   F5").Children(func() { widgets.Icon(c, "refresh", 18, widgets.Body) })
	})
}

func (d *desktop) leaveResourceTrash() {
	if n := len(d.Previous); n > 0 && d.Previous[n-1].Section == "Library" {
		d.Back(false)
		return
	}
	d.Visit("Library", d.ResourceMenu.Selected)
}

func (d *desktop) workView(c *ui.Context) {
	switch d.Section {
	case "02-Requests":
		if d.Sub == "请求路由" {
			core.ShowData(d.Reload, c, &d.Trace, d.TracePage)
		} else {
			d.maskWorkspace(c)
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
		if d.Sub == "插件" {
			d.SettingView(c, d.Plugins.Data)
			return
		}
		if d.prefError != "" {
			widgets.Paragraph(c, d.prefError)
		} else if d.recoveredFile != "" {
			widgets.Paragraph(c, "已重建本机偏好，原文件另存为 "+d.recoveredFile+"。请在通用和网络与共享中检查后台设置。")
		}
		if issue := d.Settings.Issue; issue != "" {
			widgets.Tip(c, widgets.Action(c, "重试读取设置", d.Reload).FillWidth().Height(38).PaddingX(8).Background(widgets.Shade), issue).Children(func() {
				widgets.Flex(widgets.Label(c, issue, 13, widgets.Body))
				widgets.Label(c, "重试", 13, widgets.Ink)
			})
		} else if d.Settings.Data == nil && d.Settings.Busy {
			widgets.Row(c, 32).Children(func() { widgets.Label(c, "正在读取本机数据…", 13, widgets.Body) })
		}
		d.SettingView(c, d.Settings.Data)
	}
}

func (d *desktop) maskWorkspace(c *ui.Context) {
	showTotals := d.Sub == "脱敏记录" && d.Masks.Data != nil
	tabs := []struct{ sub, name string }{
		{"脱敏记录", "记录"}, {"脱敏规则", "规则与设置"}, {"测试脱敏", "本机测试"},
	}
	var tabWidth float32
	if showTotals {
		for _, tab := range tabs {
			w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(tab.name), Size: 13, Weight: 650, Font: c.Theme().Font})
			tabWidth += w + 22
		}
	}
	separate := showTotals && tabWidth+270 > d.ContentWidth
	widgets.Row(c, 44).Gap(6).Children(func() {
		for _, tab := range tabs {
			widgets.Segment(c, "查看"+tab.sub, tab.name, tab.sub == d.Sub, func() {
				if tab.sub != d.Sub {
					d.Visit("02-Requests", tab.sub)
				}
			})
		}
		ui.Spacer(c)
		if showTotals && !separate {
			d.MaskSummary(c, d.Masks.Data.Summary, d.ContentWidth-tabWidth-56)
		}
	})
	if separate {
		widgets.Row(c, 39).Gap(6).Children(func() {
			d.MaskSummary(c, d.Masks.Data.Summary, d.ContentWidth-50)
		})
	}
	widgets.Rule(c)
	if d.Sub == "脱敏记录" {
		core.ShowData(d.Reload, c, &d.Masks, d.MaskPage)
		return
	}
	core.ShowData(d.Reload, c, &d.Settings, d.MaskSettings)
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

// Per-model writes refresh just the affected catalog entry. The shared
// writer also makes normal shutdown wait for the last queued change.
func (d *desktop) WriteProviderModels(apply func() error, done func(bool)) {
	d.writeChange("", apply, func(ok bool) {
		done(ok)
		if ok && d.Saving {
			return // the next snapshot or client sync is already running
		}
		d.InvalidateRelated()
		if !ok || d.Section != "03-Providers" {
			d.FetchSection(true)
		}
	})
}

func (d *desktop) writeChange(message string, apply func() error, done func(bool)) {
	if d.Saving || d.Win == nil {
		return
	}
	d.Saving = true
	d.WriteStarted = time.Now()
	go func() {
		err := apply()
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			d.Saving = false
			d.WriteStarted = time.Time{}
			if err != nil {
				d.ReportError(err)
			} else if message != "" {
				d.SavedNotice(message)
			}
			done(err == nil)
			// A completion may enqueue another write. Keep the original
			// quit request until the entire queue has drained or a save fails.
			d.resumeQuit(err)
		})
	}()
}

func (d *desktop) Toggle(c *ui.Context, title string, on bool, apply func() error) {
	busy := d.Saving || d.Gate.Busy && d.Section == "Gateway" || d.Settings.Busy && d.Section == "Advanced"
	widgets.SwitchRow(c, title, on, busy, func(bool) {
		d.Change("已更新"+title, apply)
	})
}
