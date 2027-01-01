package desktop

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *desktop) usageTab() string {
	if d.Section == "02-Requests" && d.Sub == "" {
		return "请求"
	}
	return d.Tab
}

func (d *desktop) usageHeader(c *ui.Context, width float32) {
	current := d.usageTab()
	secondRow := wideLabels() && width < 745
	if (current == "概览" || current == "请求") && d.Inspected == nil {
		secondRow = d.WrapPeriodBar(width)
	}
	tabGap := min(10, max(2, (width-520)/10))
	actions := func() {
		switch current {
		case "额度":
			d.QuotaActions(c)
		case "会话":
			d.analysisRange(c, true)
		case "上下文":
			if d.Focus.Active() {
				if v := d.ContextDetail.Data; v != nil && v.Prompt != nil {
					d.PromptActions(c, v.Point)
				}
				widgets.Tip(c, widgets.Button(c, "返回", false, d.CloseContextDetail), "返回上一页   Esc")
			} else {
				d.analysisRange(c, false)
			}
		default:
			if d.Inspected != nil {
				widgets.Button(c, "返回请求列表", false, d.LeaveRequest)
				return
			}
			d.ledgerRange(c, width)
		}
	}
	widgets.Row(c, widgets.UsageHeaderHeight).Children(func() {
		if width >= 875 {
			widgets.Label(c, "用量", widgets.Tokens.Type.Title, widgets.Ink).FontWeight(720).MarginRight(26)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(tabGap).Children(func() {
			for _, tab := range []string{"概览", "额度", "请求", "会话", "上下文"} {
				title := tab
				if tab == "会话" {
					title = "会话分析"
				}
				b := widgets.TabControl(c, "用量 "+tab, title, current == tab, func() {
					d.openEntry(entry{id: "01-Usage", sub: tab})
				})
				if i18n.Lang() != "zh" {
					b.Label(i18n.T(title))
				}
			}
		})
		ui.Spacer(c)
		if current == "概览" {
			d.PluginActions(c, "usage", "", "")
		}
		if !secondRow {
			actions()
		}
	})
	if secondRow {
		widgets.Row(c, widgets.PeriodRowHeight).PaddingBottom(4).Children(func() {
			ui.Spacer(c)
			actions()
		})
	}
}

func (d *desktop) analysisRange(c *ui.Context, sessions bool) {
	days := []int{1, 7, 30}
	selected := d.ContextDays()
	if sessions {
		days = []int{1, 7, 30, 90, 0}
		selected = d.SessionDays()
	}
	ui.Row(c).Gap(2).Children(func() {
		for _, n := range days {
			name := strconv.Itoa(n) + " 天"
			switch n {
			case 1:
				name = "今天"
			case 0:
				name = "全部"
			}
			b := widgets.Segment(c, "统计 "+name, name, n == selected, func() {
				if sessions {
					d.Options.SessionRange = strconv.Itoa(n)
					d.UpdateActivity(d.ActivityFilter)
				} else {
					d.Options.ContextRange = strconv.Itoa(n)
					d.ContextScroll.Y = 0
					d.LoadContext(false)
				}
				d.SavePreferences()
			})
			if i18n.Lang() != "zh" {
				b.Label(i18n.T(name))
			}
		}
	})
}

func (d *desktop) refreshAnalysis(revision int64) {
	if revision == 0 || d.analysisRevision == revision {
		return
	}
	first := d.analysisRevision == 0
	d.analysisRevision = revision
	if first {
		return
	}
	d.Activity.Stale = true
	d.Budgets.Stale = true
	d.ContextReport.Stale = true
	core.DiscardData(&d.ContextInputs)
	d.Tuning.Stale = true
	if d.Section == "01-Usage" {
		d.LoadAnalysis(false)
	}
}

func (d *desktop) LoadAnalysis(force bool) {
	switch d.Tab {
	case "概览", "额度":
		d.ReadQuota(force)
	case "会话":
		d.LoadActivity(force)
	case "上下文":
		d.LoadContext(force)
	}
}

func (d *desktop) clearAnalysis() {
	d.Rankings = nil
	core.DiscardData(&d.Plot)
	d.AlternatePlot = nil
	d.Ranking = ledger.PlotRanking{}
	d.ClearActivity()
	d.ClearContext()
	d.analysisRevision = 0
}

func (d *desktop) usagePage(c *ui.Context, width float32) {
	tab := d.usageTab()
	ledger := tab == "请求" || tab == "概览"
	if ledger {
		msg := widgets.Fallback(d.ReadError, d.RefreshError)
		if msg != "" {
			widgets.Action(c, "重试读取账本", d.retryLedger).Height(38).PaddingX(12).Gap(12).FillWidth().Background(widgets.Shade).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, msg, 14, widgets.Ink)), msg)
				if width >= 690 && d.Page != nil && d.Page.Query == d.Query {
					widgets.Label(c, "上次成功读取于 "+d.Page.Updated.Local().Format("01/02 15:04"), 13, widgets.Body)
				}
				widgets.Icon(c, "refresh", 16, widgets.Body)
			})
		}
		if d.Refreshing && (d.Page == nil || d.Preview != nil) {
			widgets.Row(c, 42).Gap(12).Children(func() {
				widgets.Flex(widgets.Label(c, d.refreshStage, 14, widgets.Body))
				widgets.Button(c, "取消更新", false, d.cancelIndex).Disabled(d.cancelRefresh == nil)
			})
		}
		if tab == "请求" && d.Page != nil && d.Page.Query.Period == d.Query.Period {
			d.Records(c, width)
			return
		}
		if tab == "请求" && (d.Page == nil || d.Page.Query != d.Query) {
			if msg == "" && !d.Refreshing {
				widgets.Empty(c, "正在读取本机账本…")
			}
			return
		}
	}
	if tab == "会话" {
		d.Sessions(c, width)
		return
	}
	state := &d.OverviewScroll
	switch tab {
	case "额度":
		d.QuotaToolbar(c)
		state = &d.QuotaScroll
	case "上下文":
		d.ContextToolbar(c)
		state = &d.ContextScroll
	}
	key := "用量 " + tab
	if tab == "上下文" && d.Focus.Active() {
		state = &d.DetailScroll
		key = "窗口详情"
		if v := d.ContextDetail.Data; d.DetailRestoreY > 0 && (v != nil && v.Prompt != nil || d.ContextInputs.Data != nil || d.ContextInputs.Issue != "") {
			state.Y = d.DetailRestoreY
			d.DetailRestoreY = 0
		}
	}
	scroll := widgets.Scroll(c.Key(key)).TrackScroll(state)
	scroll.Children(func() {
		ui.Column(c).FillWidth().Shrink(0).PaddingBottom(28).Children(func() {
			switch tab {
			case "额度":
				d.Quota(c, width)
			case "上下文":
				d.ContextView(c, width)
			default:
				if d.Page == nil || d.Page.Query != d.Query {
					d.Banner(c, nil)
					d.OverviewQuota(c, width)
					if d.ReadError == "" && d.RefreshError == "" && !d.Refreshing {
						widgets.Empty(c, "正在读取本机账本…")
					}
					return
				}
				d.Overview(c, width)
			}
		})
	})
}
