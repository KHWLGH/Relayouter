package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const (
	trayWidth  = 358
	trayHeight = 347
)

func (d *desktop) showTrayPanel() {
	if d.quitting || d.tray == nil || d.trayPanel != nil {
		return
	}
	s := settings.Ref()
	d.loadAppearance(s)
	d.loadTrayPreferences(s)
	d.trayPage = 0
	d.trayCopiedUntil = time.Time{}
	panel := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: d.tray, Placement: mygo.PlacementTopEnd, Gap: 6,
		Width: trayWidth, Height: trayHeight, FitContent: true,
		MinWidth: trayWidth, MaxWidth: trayWidth,
		Shadow: true, Focusable: true, Hidden: true,
		BackgroundColor: d.paperColor(), Content: ui.View(d.trayView),
	})
	d.trayPanel = panel
	panel.OnClosed(func() {
		if d.trayPanel == panel {
			d.trayPanel = nil
			core.DiscardData(&d.trayToday)
			d.scheduleTrayRefresh()
		}
	})
	panel.Show()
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
	refresh := func() {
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
	ui.Column(c).FillWidth().PaddingX(16).PaddingY(8).Background(widgets.Paper).Font(widgets.Tokens.Font.En).Children(func() {
		widgets.Row(c, 40).Gap(6).Children(func() {
			widgets.Label(c, "Relayouter", 18, widgets.Ink).FontWeight(750).LetterSpacing(-.6)
			ui.Spacer(c)
			if d.QuotaLoading || d.Refreshing {
				widgets.Label(c, "更新中", 12, widgets.Body)
				c.After(300 * time.Millisecond)
			} else {
				widgets.Quick(c, "refresh", "刷新用量和额度  Ctrl+R", refresh)
			}
			widgets.Quick(c, "Advanced", "托盘设置", d.fromTray(func() { d.OpenSettings("托盘") }))
			widgets.IconButton(c, "up", "主窗口", true, d.fromTray(nil))
		})
		widgets.Rule(c)
		d.trayUsage(c)
		widgets.Rule(c)
		d.trayQuotas(c)
		widgets.Rule(c)
		d.trayGateway(c)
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
		title = "今日经 Magpie"
	}
	requests := stats.Query{Period: usage.Today, Through: d.Options.Through}
	openToday := d.fromTray(func() {
		d.Navigate(core.Location{Section: "01-Usage", Tab: "概览", Query: stats.Query{Period: usage.Today}})
		d.OverviewScroll.Y = 0
	})
	widgets.Row(c, 36).Gap(9).Children(func() {
		widgets.Action(c, "打开今日概览", openToday).Height(30).Gap(6).Children(func() {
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
			widgets.Action(c, "今日失败请求", d.fromTray(func() {
				failed := requests
				failed.Outcome = "failed"
				d.Requests(failed)
			})).Height(28).Gap(5).Children(func() {
				widgets.Label(c, widgets.Number(p.Sum.Errors)+" 次失败", 13, widgets.Body)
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
	widgets.Action(c, "今日请求列表", d.fromTray(func() {
		d.Requests(requests)
	})).FillWidth().Height(60).PaddingBottom(8).Gap(10).Children(func() {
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
				widgets.Label(c, item.value, 19, widgets.Ink).FontWeight(650).LetterSpacing(-.5).Tooltip(item.value)
				widgets.Label(c, item.title, 12, widgets.Body)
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
	widgets.Row(c, 39).Gap(5).Children(func() {
		widgets.Icon(c, "额度", 16, widgets.Ink)
		widgets.Heading(c, title)
		if pages > 1 {
			widgets.Quick(c, "prev", "上一页额度", func() { d.trayPage-- }).Disabled(d.trayPage == 0)
			widgets.Label(c, widgets.Number(d.trayPage+1)+" / "+widgets.Number(pages), 12, widgets.Body)
			widgets.Quick(c, "next", "下一页额度", func() { d.trayPage++ }).Disabled(d.trayPage+1 >= pages)
		}
		ui.Spacer(c)
		widgets.Action(c, "全部额度", d.fromTray(func() {
			d.QuotaQuery = ""
			d.SelectTab("额度")
		})).Height(32).Gap(7).Children(func() {
			widgets.Label(c, "全部 "+widgets.Number(len(all)), 13, widgets.Body)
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
		widgets.Action(c, "托盘额度 "+allowance.CardID(q), d.fromTray(func() { d.OpenCard(q) })).FillWidth().Height(32).Gap(10).Tooltip(tip).Children(func() {
			widgets.Flex(widgets.Label(c, d.CardName(q), 13, widgets.Body))
			if share >= 0 {
				ui.Column(c).Width(75).Children(func() { widgets.Meter(c, share/100, 5) })
			}
			widgets.Label(c, value, 14, widgets.Ink).FontWeight(600).MinWidth(56).MaxWidth(116).TextAlign(ui.End)
		})
	}
	ui.Box(c).Height(6)
}

func (d *desktop) trayGateway(c *ui.Context) {
	widgets.Row(c, 51).Gap(6).Children(func() {
		widgets.Flex(widgets.Action(c, "网关详情", d.fromTray(func() { d.Visit("Gateway", "") }))).Height(44).Gap(9).Children(func() {
			widgets.Icon(c, "Gateway", 17, widgets.Ink)
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Label(c, d.gatewayStatus(), 14, widgets.Ink).FontWeight(600).Tooltip(d.GatewayFailure)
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
