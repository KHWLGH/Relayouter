package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/tray"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const (
	trayWidth  = 426
	trayHeight = 488
	trayGap    = 6
)

// Only the e2e build sets this. MyGo can drive the flyout while it is hidden.
var backgroundAutomation bool

func (d *desktop) canOpenPanel() bool {
	return d.Win != nil && (d.tray != nil || backgroundAutomation)
}

func (d *desktop) openPanel(models bool, click *mygo.Point) {
	if d.quitting || !d.canOpenPanel() {
		return
	}
	if d.trayPanel != nil {
		if models {
			d.trayModels.All()
			d.trayPanel.Invalidate()
		}
		return
	}
	// A left click already refreshed the choices to decide what to open.
	if click == nil {
		d.refreshDisplay(settings.RefWhole())
	}
	d.trayPage = 0
	d.trayModels = tray.Switcher{}
	if models {
		d.trayModels.All()
	}
	d.trayCopiedUntil = time.Time{}
	opts := mygo.FlyoutOptions{
		Tray: d.tray, Placement: mygo.PlacementTop, Gap: trayGap,
		Width: trayWidth, Height: trayHeight, FitContent: true,
		MinWidth: trayWidth, MaxWidth: trayWidth,
		Shadow: true, Focusable: true, Hidden: true,
		BackgroundColor: d.paperColor(), Content: ui.View(d.trayView),
	}
	var display mygo.Display
	var anchor mygo.Point
	if backgroundAutomation {
		// Background tests have a hidden parent instead of a tray icon.
		opts.Parent = d.Win
	} else {
		// Windows may move the icon as soon as the overflow popup loses
		// focus. Capture the opening location before creating the flyout.
		icon := d.tray.Bounds()
		switch {
		case click != nil && (click.X < icon.X || click.X >= icon.X+icon.Width || click.Y < icon.Y || click.Y >= icon.Y+icon.Height):
			anchor = *click
		case icon.Width > 0 && icon.Height > 0:
			anchor = mygo.Point{X: icon.X + icon.Width/2, Y: icon.Y + icon.Height/2}
		default:
			anchor = mygo.Screen.CursorScreenPoint()
		}
		display = mygo.Screen.DisplayNearestPoint(anchor)
		opts.MaxHeight = max(0, display.WorkArea.Height-2*trayGap)
	}
	panel := mygo.NewFlyout(opts)
	d.trayPanel = panel
	panel.OnClosed(func() {
		if d.trayPanel == panel {
			d.trayPanel = nil
			d.trayModels = tray.Switcher{}
			core.DiscardData(&d.trayToday)
			d.scheduleTrayRefresh()
		}
	})
	d.readTrayAgents()
	if !backgroundAutomation {
		place := func() {
			b := panel.Bounds()
			if target := trayPanelBounds(display, anchor, b, trayGap); target != b {
				panel.SetBounds(target)
			}
		}
		place()
		if !pinTrayPanel(panel, display, anchor) {
			panel.OnResize(place)
			panel.OnShow(place)
		}
		panel.Show()
	}
	d.readTrayToday()
	d.FetchTrayCards()
	d.scheduleTrayRefresh()
	panel.Invalidate()
	// Check once on opening. A hidden main window has no polling timer.
	if !d.Refreshing {
		observed, last := d.observed, d.lastScan
		go func() {
			if observed != nil && time.Since(last) < 5*time.Minute {
				if changed, _ := observed.Check(time.Now()); !changed {
					return
				}
			}
			panel.Update(func() {
				if d.trayPanel == panel && d.observed == observed && !d.Refreshing {
					d.startRefresh(false)
				}
			})
		}()
	}
}

func trayPanelBounds(display mygo.Display, anchor mygo.Point, panel mygo.Rectangle, gap int) mygo.Rectangle {
	work, screen := display.WorkArea, display.Bounds
	if work.Width <= 0 || work.Height <= 0 || panel.Width <= 0 || panel.Height <= 0 {
		return panel
	}
	left, top := work.X-screen.X, work.Y-screen.Y
	right := screen.X + screen.Width - work.X - work.Width
	bottom := screen.Y + screen.Height - work.Y - work.Height
	// An overflow icon disappears when the panel takes focus. Use the
	// taskbar corner for it, and center only on icons on the bar itself.
	xMax := work.X + work.Width - panel.Width
	yMax := work.Y + work.Height - panel.Height
	xGap := min(gap, max(0, (work.Width-panel.Width)/2))
	yGap := min(gap, max(0, (work.Height-panel.Height)/2))
	x, y := xMax-xGap, yMax-yGap
	switch max(bottom, top, left, right) {
	case bottom:
		if anchor.Y >= work.Y+work.Height {
			x = anchor.X - panel.Width/2
		}
	case top:
		y = work.Y + yGap
		if anchor.Y < work.Y {
			x = anchor.X - panel.Width/2
		}
	case left:
		x = work.X + xGap
		if anchor.X < work.X {
			y = anchor.Y - panel.Height/2
		}
	case right:
		if anchor.X >= work.X+work.Width {
			y = anchor.Y - panel.Height/2
		}
	}
	panel.X = max(work.X+xGap, min(x, xMax-xGap))
	panel.Y = max(work.Y+yGap, min(y, yMax-yGap))
	return panel
}

func (d *desktop) readTrayAgents() {
	if !d.Agents.Busy {
		core.LoadData(d.Runtime, &d.Agents, true, connections.ReadAgents)
	}
}

func (d *desktop) switchBlocked() string {
	switch {
	case d.Dialog != nil:
		return "请先处理主窗口中的对话框"
	case d.Saving:
		return "正在保存配置…"
	case d.Agents.Busy:
		return "正在检测本机 Agent…"
	case d.Agents.Stale || d.Agents.Issue != "":
		return "请按 Ctrl+R 重新检测 Agent"
	}
	return ""
}

func (d *desktop) switchAgent(a connections.AgentInfo, field widgets.Item, option agent.Option) {
	if d.switchBlocked() != "" {
		return
	}
	name := widgets.Fallback(option.Label, widgets.Fallback(option.Value, "默认"))
	message := a.Name + " → " + name
	d.writeTrayChoice(a.ID, field.ID, message, d.PrepareAgentChoice(a, field, option.Value), a.ModelField(field))
}

func (d *desktop) switchTier(a connections.AgentInfo, field widgets.Item, option agent.Option, tier string) {
	if d.switchBlocked() != "" {
		return
	}
	d.writeTrayChoice(a.ID, field.ID, "已更新模型加速", func() error {
		return a.SaveModelTier(field, option, tier)
	}, false)
}

func (d *desktop) writeTrayChoice(id, field, message string, save func() error, goBack bool) {
	panel := d.trayPanel
	d.writeChange(message, save, func(ok bool) {
		// A failed connect may already have written part of the wiring.
		// Re-read the live configuration even after the flyout closed.
		d.InvalidateRelated()
		core.LoadData(d.Runtime, &d.Agents, true, connections.ReadAgents)
		if d.Section == "03-Providers" || d.Section == "Gateway" || d.Section == "Advanced" {
			d.loadSection()
		}
		if d.trayPanel != nil {
			if d.trayPanel == panel {
				if goBack {
					d.trayModels.Result(id, field, d.Notice, ok)
				} else {
					d.trayModels.TierResult(id, field, d.Notice)
				}
			}
			d.trayPanel.Invalidate()
		}
	})
}

func (d *desktop) readTrayToday() {
	if d.trayPanel == nil {
		return
	}
	idx := d.Index
	if idx == nil {
		d.trayPanel.Invalidate()
		return
	}
	// Keep the dashboard's period, search, selection and read cancellation
	// independent from the tray's unfiltered daily publication.
	panel := &core.Runtime{Win: d.trayPanel, Ctx: d.Ctx}
	core.LoadData(panel, &d.trayToday, true, func(ctx context.Context) (*stats.Page, error) {
		return idx.Read(ctx, stats.Query{Period: usage.Today})
	})
}

func (d *desktop) trayView(c *ui.Context) {
	c.SetTheme(widgets.WindowTheme)
	d.trayModels.Navigate(c)
	refresh := func() {
		if !d.Agents.Busy && !d.Saving {
			core.LoadData(d.Runtime, &d.Agents, true, connections.RescanAgents)
		}
		if d.trayModels.Open() {
			return
		}
		if !d.Refreshing {
			d.startRefresh(false)
		}
		if !d.QuotaLoading {
			d.FetchQuota(true, nil)
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		refresh()
	}
	if d.Agents.Busy || d.Saving {
		c.After(120 * time.Millisecond)
	}
	agentID := d.trayModels.AgentID()
	agents := d.DisplayAgents(d.Agents.Data)
	manage := d.fromTray(func() { d.OpenAgent(agentID) })
	ui.Scroll(c.Key("tray-scroll")).FillWidth().Background(widgets.Paper).Children(func() {
		ui.Column(c).FillWidth().Shrink(0).PaddingX(16).PaddingY(8).Font(widgets.Tokens.Font.En).Children(func() {
			if d.Agents.Issue != "" {
				widgets.Tip(c, widgets.TextAction(c, "重新检测 Agent", d.readTrayAgents).FillWidth().Height(33), d.Agents.Issue).Children(func() {
					widgets.Label(c, "读取 Agent 失败，点击重试", 13, widgets.Body)
				})
			}
			if d.trayModels.Open() && agents != nil {
				d.trayModels.ViewWithModels(c, agents, d.switchBlocked(), d.switchAgent, manage, d.trayToday.Data, func(page, ref string) {
					d.fromTray(func() { d.OpenModelNote(agentID, page, ref) })()
				}, d.switchTier)
				return
			}
			widgets.Row(c, 40).Gap(6).Children(func() {
				widgets.Label(c, "Relayouter", 18, widgets.Ink).FontWeight(750).LetterSpacing(-.6)
				ui.Spacer(c)
				if d.QuotaLoading || d.Refreshing {
					widgets.Label(c, "更新中", 12, widgets.Body)
					c.After(300 * time.Millisecond)
				} else {
					widgets.Quick(c, "refresh", "刷新模型、用量和额度  Ctrl+R", refresh)
				}
				widgets.Quick(c, "Advanced", "托盘设置", d.fromTray(func() { d.OpenSettings("托盘") }))
				widgets.IconButton(c, "up", "主窗口", true, d.fromTray(nil))
			})
			widgets.Rule(c)
			d.trayModels.Home(c, agents, manage)
			widgets.Rule(c)
			d.trayUsage(c)
			ui.Box(c).Height(3)
			widgets.Rule(c)
			d.trayQuotas(c)
			widgets.Rule(c)
			d.trayGateway(c)
		})
	})
}

func (d *desktop) trayUsage(c *ui.Context) {
	p := d.trayToday.Data
	if d.trayToday.Issue != "" {
		p = nil
	}
	title := "今日用量"
	if d.Options.Through && p != nil && p.Through != nil {
		p = p.Through
		title = "今日经网关"
	}
	requests := stats.Query{Period: usage.Today, Through: d.Options.Through}
	openToday := d.fromTray(func() {
		d.Navigate(core.Location{Section: "01-Usage", Tab: "概览", Query: stats.Query{Period: usage.Today}})
		d.OverviewScroll.Y = 0
	})
	widgets.Row(c, 36).Gap(9).Children(func() {
		widgets.TextAction(c, "打开今日概览", openToday).Height(30).Gap(6).Children(func() {
			widgets.Icon(c, "01-Usage", 16, widgets.Ink)
			widgets.Heading(c, title)
		})
		if d.RefreshError != "" || d.trayToday.Issue != "" && !d.Refreshing {
			widgets.Label(c, "更新失败", 12, widgets.Body)
		} else if p != nil {
			widgets.Label(c, p.Updated.Local().Format("15:04"), 12, widgets.Body)
		}
		ui.Spacer(c)
		if p != nil && p.Sum.Errors > 0 {
			widgets.TextAction(c, "今日失败请求", d.fromTray(func() {
				failed := requests
				failed.Outcome = "failed"
				d.Requests(failed)
			})).Height(28).Gap(5).Children(func() {
				widgets.Label(c, i18n.F("%s 次失败", widgets.Number(p.Sum.Errors)), 13, widgets.Body)
				widgets.Icon(c, "next", 14, widgets.Body)
			})
		}
	})
	if p == nil {
		label := "正在读取今日用量…"
		if !d.Refreshing && !d.trayToday.Busy {
			label = "打开概览检查用量索引"
		}
		widgets.Action(c, label, openToday).Height(60).FillWidth().Children(func() {
			widgets.Label(c, label, 14, widgets.Body)
		})
		return
	}
	m := p.Sum
	widgets.TextAction(c, "今日请求列表", d.fromTray(func() {
		d.Requests(requests)
	})).FillWidth().Height(60).Gap(10).Children(func() {
		type metric struct{ title, value string }
		metrics := []metric{
			{"请求", widgets.Number(m.Calls)},
			{"Token", widgets.ShortNum(d.CountTokens(m.Tokens, m.Input, m.Output))},
		}
		if !d.TrayPrefs.HideCost {
			metrics = append(metrics, metric{"预估费用", widgets.TrayCost(m.Cost, m.Unpriced > 0)})
		}
		for _, item := range metrics {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Tip(c, widgets.Label(c, item.value, 19, widgets.Ink).Height(24).FontWeight(650).LetterSpacing(-.5), item.value)
				widgets.Label(c, item.title, 12, widgets.Body).Font(c.Theme().Font).Height(17)
			})
		}
	})
}

func (d *desktop) trayQuotas(c *ui.Context) {
	all := d.TrayCards(d.TrayPrefs.Hidden)
	cards := allowance.PickTrayCards(all, d.TrayPrefs.Picks)
	if len(cards) == 0 {
		cards = all[:min(len(all), 3)]
	}
	title := "剩余额度"
	if d.Options.QuotaUsed {
		title = "已用额度"
	}
	pages := max(1, (len(cards)+2)/3)
	d.trayPage = min(d.trayPage, pages-1)
	widgets.Row(c, 36).PaddingLeft(8).Gap(6).Children(func() {
		widgets.Icon(c, "额度", 16, widgets.Ink)
		widgets.Heading(c, title)
		if pages > 1 {
			widgets.Quick(c, "prev", "上一页额度", func() { d.trayPage-- }).Disabled(d.trayPage == 0)
			widgets.Label(c, widgets.Number(d.trayPage+1)+" / "+widgets.Number(pages), 12, widgets.Body)
			widgets.Quick(c, "next", "下一页额度", func() { d.trayPage++ }).Disabled(d.trayPage+1 >= pages)
		}
		ui.Spacer(c)
		widgets.TextAction(c, "全部额度", d.fromTray(d.OpenAllQuotas)).Height(32).Gap(5).Children(func() {
			widgets.Label(c, "全部额度", 13, widgets.Body)
			widgets.Label(c, widgets.Number(len(all)), 13, widgets.Body)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	})
	if len(cards) == 0 {
		widgets.Row(c, 40).Children(func() {
			if d.QuotaLoading {
				widgets.Label(c, "正在读取账号额度…", 13, widgets.Body)
				return
			}
			widgets.Label(c, "暂无可显示的额度", 13, widgets.Body)
			ui.Spacer(c)
			widgets.IconButton(c, "plus", "登录订阅", false, d.fromTray(func() {
				d.Visit("03-Providers", "")
				d.ChooseLogin()
			}))
		})
	}
	start := d.trayPage * 3
	for _, q := range cards[start:min(len(cards), start+3)] {
		value, share, tip := d.trayReading(q)
		action := widgets.TextAction(c, "托盘额度 "+allowance.CardID(q), d.fromTray(func() { d.OpenCard(q) })).FillWidth().Height(32).Gap(7)
		if i18n.Lang() != "zh" {
			action.Label(i18n.T("额度") + " " + d.TrayCardName(q))
		}
		widgets.CardTip(c, action, tip).Children(func() {
			d.QuotaBrand(c, q, 17)
			widgets.Flex(widgets.RawLabel(c, d.TrayCardName(q), 13, widgets.Body)).TruncateMiddle()
			if share < 0 {
				widgets.Label(c, value, 14, widgets.Ink).FontWeight(600).MaxWidth(116)
				return
			}
			width := float32(76)
			if d.TrayPrefs.Pace {
				width = 116
			}
			ui.Column(c).Width(width).Shrink(0).Gap(3).Children(func() {
				widgets.Label(c, value, 14, widgets.Ink).FontWeight(600).FillWidth().TextAlign(ui.End)
				widgets.Meter(c, share/100, 4)
			})
		})
	}
	ui.Box(c).Height(6)
}

func (d *desktop) trayGateway(c *ui.Context) {
	widgets.Row(c, 51).Gap(6).Children(func() {
		widgets.Flex(widgets.TextAction(c, "网关详情", d.fromTray(func() { d.Visit("Gateway", "") }))).Height(44).Gap(7).Children(func() {
			widgets.Icon(c, "Gateway", 17, widgets.Ink)
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Tip(c, widgets.Label(c, d.GatewayStatus(), 14, widgets.Ink).FontWeight(600), d.GatewayFailure)
				widgets.Label(c, gateway.Addr(), 12, widgets.Body)
			})
		})
		if remaining := time.Until(d.trayCopiedUntil); remaining > 0 {
			widgets.Label(c, "已复制", 12, widgets.Body)
			c.After(remaining)
		} else {
			widgets.Quick(c, "copy", "复制 OpenAI 兼容地址", func() {
				mygo.Clipboard.WriteText(gateway.URL() + "/v1")
				d.trayCopiedUntil = time.Now().Add(1500 * time.Millisecond)
			})
		}
		if d.GatewayBusy || d.externalGateway {
			return
		}
		if d.Running == nil {
			widgets.IconButton(c, "start", "启动", false, d.StartGateway)
		} else {
			widgets.IconButton(c, "stop", "停止", false, d.StopGateway)
		}
	})
}
