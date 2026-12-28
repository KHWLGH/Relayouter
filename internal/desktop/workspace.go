package desktop

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *desktop) EditText(title, field, value string, private bool, save func(string) error) {
	d.PromptSheet(&core.Sheet{Title: title, Body: func(c *ui.Context) {
		e := widgets.Input(c, field, "", &value)
		if private {
			e.Password()
		}
	}, Apply: func(context.Context) (string, error) { return "", save(strings.TrimSpace(value)) }})
}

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
	core.DiscardData(&d.Budgets)
	d.QuotaEpoch++
	core.DiscardData(&d.QuotaHistory)
	d.Quotas = nil
	d.QuotaDisplay = allowance.QuotaPresentation{}
	d.QuotaReadAt = time.Time{}
}

func (d *desktop) Reload() {
	if d.Section == "02-Requests" && d.Sub != "" {
		d.FetchSection(true)
		return
	}
	if d.Section == "01-Usage" || d.Section == "02-Requests" {
		switch d.usageTab() {
		case "额度", "概览":
			d.FetchQuota(true, nil)
		case "会话", "上下文":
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

func (d *desktop) FetchSection(force bool) {
	if (d.Section != "02-Requests" || d.Sub != "请求路由") && d.Trace.Stop != nil {
		d.Trace.Stop()
		d.Trace = core.Dataset[inspector.TraceView]{}
	}
	switch d.Section {
	case "02-Requests":
		switch d.Sub {
		case "":
			d.ReadQuota(force)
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
			d.ResourceMenu = core.Collection{Selected: d.Sub}
			d.ResourceQuery = ""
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
					widgets.Button(c, "返回上下文", false, func() { d.Back(false) }).Tooltip("返回之前的会话窗口   Esc")
					return
				}
				for _, live := range []bool{true, false} {
					name := "历史"
					if live {
						name = "实时"
					}
					widgets.TabButton(c, name, d.Live == live, func() { d.Live = live; d.RouteMenu = core.Collection{}; d.RouteID = 0; d.LoadTrace(true) })
				}
				if !d.Live {
					ui.DateInput(c.Key("路由日期"), &d.TraceDate).Label("路由日期").Width(148).Height(33).OnChange(func() { d.RouteMenu = core.Collection{}; d.RouteID = 0; d.LoadTrace(true) })
				}
				widgets.Button(c, "路由组", false, func() { d.Visit("03-Providers", "路由组") })
			} else {
				widgets.Button(c, "脱敏规则", false, d.EditRules)
				widgets.Button(c, "测试脱敏", true, func() { d.Visit("Advanced", "脱敏") })
			}
		case "Agents":
			widgets.Button(c, "路由组", false, func() { d.Visit("03-Providers", "路由组") })
			widgets.Button(c, "供应商", false, func() { d.Visit("03-Providers", "") })
		case "03-Providers":
			if d.Sub == "路由组" {
				widgets.Button(c, "＋  新建路由组", true, func() { d.EditGroup("") }).Disabled(d.Providers.Data == nil)
			} else {
				widgets.Button(c, "登录订阅", false, d.ChooseLogin)
				widgets.Button(c, "＋  添加供应商", true, d.AddProvider).Disabled(d.Providers.Data == nil)
			}
		case "Gateway":
			if d.Sub == "网关密钥" {
				widgets.Button(c, "＋  新建密钥", true, d.CreateKey)
			} else {
				widgets.Button(c, "接入说明", false, d.ConnectGuide).Disabled(d.Gate.Data == nil)
				widgets.Button(c, "＋  新建密钥", true, d.CreateKey)
			}
		case "Sessions":
			d.BookActions(c)
		case "Library":
			widgets.Button(c, "扫描本机资源", false, d.Discover).Disabled(d.Shelf.Busy)
			widgets.Button(c, "同步分配", true, d.SyncLibrary).Disabled(d.Shelf.Data == nil)
		case "Artifacts":
			for _, name := range []string{"当前作品", "已归档"} {
				widgets.TabButton(c, name, (d.ArtifactTab == "已归档") == (name == "已归档"), func() { d.ArtifactTab = name })
			}
		case "Advanced":
			for _, v := range []widgets.NamedValue{{Value: "Magpie 设置", Name: "设置"}, {Value: "本机偏好", Name: "本机偏好"}, {Value: "备份", Name: "备份恢复"}, {Value: "诊断", Name: "诊断"}} {
				if d.Sub != v.Value {
					widgets.Button(c, v.Name, false, func() { d.Visit("Advanced", v.Value) })
				}
			}
		}
		widgets.Action(c, "刷新当前页面", d.Reload).Size(38, 38).Tooltip("刷新   F5").Children(func() { widgets.Icon(c, "refresh", 18, widgets.Body) })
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
				d.InvalidateRelated()
				if after != nil {
					after()
				}
			}
			d.FetchSection(true)
		})
	}()
}

func (d *desktop) Toggle(c *ui.Context, title string, on bool, apply func() error) {
	widgets.Row(c, 46).PaddingX(6).Children(func() {
		widgets.Flex(widgets.Label(c, title, 14, widgets.Ink))
		ui.Switch(c.Key(title), &on).Label(title).Disabled(d.Saving || d.Gate.Busy && d.Section == "Gateway" || d.Settings.Busy && d.Section == "Advanced").OnChange(func() { d.Change("已更新"+title, apply) })
	})
	widgets.Rule(c)
}

func (d *desktop) PromptSheet(s *core.Sheet) {
	d.Picker = widgets.UsagePicker{}
	if prev := d.Dialog; prev != nil && prev.Dismiss != nil {
		prev.Dismiss()
	}
	d.Dialog = s
	if s != nil && s.Opened != nil {
		s.Opened()
	}
}

// Read a single editor's choices only when it opens. Closing it revokes
// ownership of the result, even if another editor is opened immediately.
func (d *desktop) Prepare(title string, read func(context.Context) (*core.Sheet, error)) {
	pending := &core.Sheet{Title: title, Body: func(c *ui.Context) { widgets.Empty(c, "正在读取…") }}
	d.PromptSheet(pending)
	if d.Win == nil {
		return
	}
	go func() {
		form, err := read(d.Ctx)
		release := func() {
			if form != nil && form.Dismiss != nil {
				form.Dismiss()
			}
		}
		if d.Ctx.Err() != nil {
			release()
			return
		}
		d.Win.Update(func() {
			if d.Dialog != pending {
				release()
				return
			}
			if err != nil {
				pending.Body = func(c *ui.Context) { widgets.Paragraph(c, core.ErrorText(err)) }
				return
			}
			d.PromptSheet(form)
		})
	}()
}

func (d *desktop) Confirm(title, explanation, verb string, apply func() error) {
	d.PromptSheet(&core.Sheet{Title: title, Submit: verb, Body: func(c *ui.Context) {
		widgets.Paragraph(c, explanation)
	}, Apply: func(context.Context) (string, error) { return "", apply() }})
}

func (d *desktop) submitSheet(s *core.Sheet) {
	if d.Saving || d.Win == nil || s.Working || s.Apply == nil || d.Dialog != s {
		return
	}
	d.Saving = true
	s.Working = true
	s.Issue = ""
	go func() {
		value, err := s.Apply(d.Ctx)
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			d.Saving = false
			s.Working = false
			if d.Dialog != s {
				return
			}
			if err != nil {
				s.Issue = core.ErrorText(err)
				return
			}
			d.PromptSheet(nil)
			if s.Success != nil {
				s.Success(value)
			} else {
				d.Tell("已保存")
			}
			if !s.Transient {
				d.InvalidateRelated()
				d.FetchSection(true)
			}
		})
	}()
}

func (d *desktop) renderDialog(c *ui.Context, h float32) {
	s := d.Dialog
	open := true
	ui.DialogBase(c.Key(s.Title), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .32))
		width := s.Width
		if width == 0 {
			width = 510
		}
		available, _ := c.Size()
		panel.Absolute().Right(0).Top(0).Height(h).Width(min(width, available)).PaddingX(26).Background(widgets.Paper).Font(widgets.Tokens.Font.En)
		widgets.Row(c, 66).Children(func() {
			widgets.Flex(widgets.Label(c, s.Title, 24, widgets.Ink)).FontWeight(700)
			widgets.Action(c, "关闭面板", func() { d.PromptSheet(nil) }).Size(38, 38).Disabled(s.Working).Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(20, 20).TextColor(widgets.Ink)
			})
		})
		widgets.Rule(c)
		if s.FullBody != nil {
			s.FullBody(c)
			return
		}
		widgets.ScrollPage(c, "form", func() {
			ui.Box(c).Height(20)
			if s.Working {
				widgets.Empty(c, "正在处理…")
				return
			}
			s.Body(c)
		})
		if s.Issue != "" {
			widgets.Paragraph(c, s.Issue)
		}
		widgets.Rule(c)
		widgets.Row(c, 66).Gap(12).Justify(ui.End).Children(func() {
			name := "取消"
			if s.Apply == nil && s.SubmitLocal == nil && s.Dismiss == nil {
				name = "完成"
			}
			widgets.Button(c, name, false, func() { d.PromptSheet(nil) }).Disabled(s.Working)
			if s.SubmitLocal != nil {
				widgets.Button(c, s.Submit, true, s.SubmitLocal)
			} else if s.Apply != nil {
				widgets.Button(c, widgets.Fallback(s.Submit, "保存"), true, func() { d.submitSheet(s) }).Disabled(d.Saving || s.Working)
			}
		})
	})
	if !open && !s.Working && d.Dialog == s {
		d.PromptSheet(nil)
	}
}
