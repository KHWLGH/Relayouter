package ledger

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type usageGroupList struct {
	name  string
	items []stats.Group
}

// The page and its group slices are immutable. Keep one order per list,
// including the next time a small client becomes idle enough to fold.
type overviewOrder struct {
	first                *stats.Group
	length, total        int
	by                   string
	cache, reveal        bool
	hiddenIDs            []string
	accounts, nextFold   time.Time
	providers            core.ProviderNames
	keys                 *[]widgets.NamedValue
	shown, other, hidden []stats.Group
}

func overviewGroups(p *stats.Page) []usageGroupList {
	models := p.ModelsAt
	if len(models) == 0 {
		models = p.Models
	}
	return []usageGroupList{
		{"Agent", p.Agents}, {"模型", models}, {"订阅账号", p.Accounts}, {"网关密钥", p.Callers}, {"供应商", p.Providers},
	}
}

func (d *Explorer) overviewLinks(c *ui.Context, p *stats.Page) {
	// Keep the rankings in one scrollable page. Jumping expands only
	// the destination and leaves the user's other collapsed lists alone.
	widgets.Row(c, 54).Gap(12).Children(func() {
		for _, list := range overviewGroups(p) {
			if len(list.items) > 0 {
				d.overviewLink(c, list.name)
			}
		}
		ui.Spacer(c)
		d.overviewLink(c, "最近请求")
	})
	widgets.Rule(c)
}

func (d *Explorer) breakdown(c *ui.Context, p *stats.Page) {
	for _, list := range overviewGroups(p) {
		d.groupList(c, list.name, list.items, p.Sum)
	}
}

func (d *Explorer) overviewLink(c *ui.Context, title string) {
	widgets.Action(c, "前往"+title, func() {
		d.OverviewJump = title
		delete(d.Options.Folded, title)
	}).Height(33).PaddingX(7).Children(func() {
		widgets.Label(c, title, 14, widgets.Ink)
	})
}

func (d *Explorer) overviewHeading(c *ui.Context, title string, height float32) ui.Element {
	head := widgets.Row(c, height)
	if d.OverviewJump == title {
		head.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.OverviewJump = ""
	}
	return head
}

// The overview combines a model's usage across providers. The detailed
// ranking below still keeps each model, provider and answer separate.
func (d *Explorer) usageShare(c *ui.Context, p *stats.Page, height float32) {
	lists := overviewGroups(p)
	kind, entries := "模型", p.Models
	for _, list := range lists {
		if list.name == d.Options.ShareKind && list.name != "模型" && len(list.items) > 0 {
			kind, entries = list.name, list.items
		}
	}
	metric := widgets.Fallback(d.Options.ShareMetric, "Token")
	widgets.Row(c, trendHeaderHeight).Children(func() {
		overviewButton(c, "占比维度", 34).Gap(4).PopoverMenuButton(func(m *ui.Menu) {
			for _, list := range lists {
				if len(list.items) > 0 && m.Item(i18n.T(list.name+"占比")).Radio(list.name == kind).Chosen() {
					d.Options.ShareKind = list.name
					d.Host.SavePreferences()
				}
			}
		}).Children(func() {
			widgets.Heading(c, kind+"占比")
			ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
		})
		ui.Spacer(c)
		overviewButton(c, "占比指标", 34).Gap(3).PopoverMenuButton(func(m *ui.Menu) {
			for _, name := range []string{"Token", "费用", "请求"} {
				if m.Item(i18n.T("按 " + name)).Radio(name == metric).Chosen() {
					d.Options.ShareMetric = name
					d.Host.SavePreferences()
				}
			}
		}).Children(func() {
			widgets.Label(c, "按 "+metric, 13, widgets.Body)
			ui.Icon(c, widgets.DownIcon).Size(13, 13).TextColor(widgets.Body)
		})
	})
	value := func(m stats.Metrics) float64 {
		switch metric {
		case "费用":
			return m.Cost
		case "请求":
			return float64(m.Calls)
		default:
			return float64(d.CountTokens(m.Tokens, m.Input, m.Output))
		}
	}
	total := value(p.Sum)
	if total <= 0 {
		widgets.Label(c, i18n.F("当前时段暂无%s占比", i18n.T(metric)), 14, widgets.Body).MarginTop(16)
		return
	}
	// Only the leading four entries are visible. Keep a small ordered
	// selection instead of copying and sorting the whole history per frame.
	type ranked struct {
		group  *stats.Group
		amount float64
	}
	var top [4]ranked
	sum, n := 0., 0
	for i := range entries {
		g := &entries[i]
		amount := value(g.Metrics)
		if amount <= 0 || kind == "Agent" && slices.Contains(d.Options.HiddenAgents, g.ID) {
			continue
		}
		n++
		sum += amount
		for j := range top {
			if amount > top[j].amount {
				copy(top[j+1:], top[j:])
				top[j] = ranked{g, amount}
				break
			}
		}
	}
	if n == 0 {
		widgets.Label(c, "没有可显示的"+kind, 14, widgets.Body).MarginTop(16)
		return
	}
	limit := len(top)
	if height < 156 {
		limit = 3
	}
	rowHeight := height / float32(limit)
	// Keep at least 3 DIP above the label and below the bar on short windows.
	gap := min(7, rowHeight-20-6-2*3)
	for i, r := range top[:min(limit, n)] {
		g, amount := r.group, r.amount
		title := d.groupName(kind, *g)
		open := func() { d.GroupRequests(kind, *g) }
		if i == limit-1 && n > limit {
			title = i18n.F("其他%s", i18n.T(kind))
			amount = sum
			open = func() {
				d.OverviewJump = kind
				delete(d.Options.Folded, kind)
			}
		}
		sum -= amount
		portion := amount / total
		tip := widgets.Number(int(amount)) + " Token"
		switch metric {
		case "费用":
			tip = widgets.TrendLabel("预估费用", amount)
			if p.Sum.Unpriced > 0 {
				tip += "\n占已计价费用的比例，另有 " + widgets.Number(p.Sum.Unpriced) + " 次请求未计价"
			}
		case "请求":
			tip = widgets.Number(int(amount)) + " 次请求"
		}
		widgets.Tip(c, widgets.TextAction(c, i18n.T(kind+"占比")+" "+title, open).Height(rowHeight).FillWidth(), title+"  "+tip).Children(func() {
			ui.Column(c).FillWidth().Gap(gap).Children(func() {
				widgets.Row(c, 20).Gap(8).Children(func() {
					name := widgets.Flex(widgets.Label(c, title, 14, widgets.Ink))
					if i == 0 {
						name.FontWeight(650)
					}
					widgets.Label(c, widgets.Pct(portion), 14, widgets.Body)
				})
				shareBar(c, portion, i)
			})
		})
	}
}

func shareBar(c *ui.Context, portion float64, style int) {
	ui.Box(c).FillWidth().Height(6).Background(widgets.Line.Alpha(.42)).Draw(func(p *ui.Painter, r ui.Rect) {
		r.W = min(r.W, max(1, r.W*float32(portion)))
		switch style {
		case 1:
			var stripes ui.Path
			for x := r.X; x < r.X+r.W; x += 4 {
				stripes.MoveTo(x, r.Y+r.H).LineTo(min(x+2.5, r.X+r.W), r.Y)
			}
			p.StrokePath(&stripes, 1.5, widgets.Ink)
		case 2:
			p.Fill(r, widgets.Dim, 0)
		case 3:
			for x := r.X; x < r.X+r.W; x += 4 {
				p.Fill(ui.Rect{X: x, Y: r.Y + 2, W: 2, H: 2}, widgets.Ink, 1)
			}
		default:
			p.Fill(r, widgets.Ink, 0)
		}
	})
}

func (d *Explorer) overviewOrder(kind, by string, groups []stats.Group, total int, now time.Time) overviewOrder {
	previous := d.Rankings[kind]
	if previous.first == &groups[0] && previous.length == len(groups) && previous.total == total &&
		previous.by == by && previous.cache == d.Options.WithCache &&
		(previous.nextFold.IsZero() || now.Before(previous.nextFold)) &&
		(kind != "Agent" || slices.Equal(previous.hiddenIDs, d.Options.HiddenAgents)) &&
		(by != "名称" || previous.reveal == d.Options.RevealAccounts && previous.accounts == d.Host.QuotaUpdated() &&
			previous.providers == d.Host.CurrentProviders() && previous.keys == d.KeyChoices.Data) {
		return previous
	}
	order := overviewOrder{first: &groups[0], length: len(groups), total: total, by: by, cache: d.Options.WithCache, reveal: d.Options.RevealAccounts,
		accounts: d.Host.QuotaUpdated(), providers: d.Host.CurrentProviders(), keys: d.KeyChoices.Data}
	shown := slices.Clone(groups)
	if kind == "Agent" && len(d.Options.HiddenAgents) > 0 {
		order.hiddenIDs = slices.Clone(d.Options.HiddenAgents)
		shown = slices.DeleteFunc(shown, func(g stats.Group) bool {
			if !slices.Contains(order.hiddenIDs, g.ID) {
				return false
			}
			order.hidden = append(order.hidden, g)
			return true
		})
	}
	value := func(g stats.Group) int { return d.CountTokens(g.Tokens, g.Input, g.Output) }
	cost := func(g stats.Group) float64 {
		if g.Cost == 0 && g.Unpriced > 0 {
			return -1
		}
		return g.Cost
	}
	slices.SortStableFunc(shown, func(a, b stats.Group) int {
		var order int
		switch by {
		case "名称":
			order = cmp.Compare(strings.ToLower(d.groupName(kind, a)), strings.ToLower(d.groupName(kind, b)))
		case "费用":
			order = cmp.Compare(cost(b), cost(a))
		case "请求次数":
			order = cmp.Compare(b.Calls, a.Calls)
		case "首字耗时":
			order = cmp.Compare(b.TTFT, a.TTFT)
		case "输出速度":
			order = cmp.Compare(b.TPS, a.TPS)
		case "流量":
			order = cmp.Compare(b.UpBytes+b.DownBytes, a.UpBytes+a.DownBytes)
		}
		return cmp.Or(order, cmp.Compare(value(b), value(a)), cmp.Compare(b.Calls, a.Calls))
	})
	order.shown = shown
	if kind == "Agent" && len(shown) >= 7 {
		for _, g := range shown {
			at := g.Last.Add(72 * time.Hour)
			if at.After(now) && (order.nextFold.IsZero() || at.Before(order.nextFold)) {
				order.nextFold = at
			}
		}
		order.shown, order.other = d.SplitClients(shown, total, now)
	}
	if d.Rankings == nil {
		d.Rankings = make(map[string]overviewOrder)
	}
	d.Rankings[kind] = order
	return order
}

const (
	groupInset        = 8
	groupIconSize     = 22
	groupGap          = 10
	groupActionWidth  = 34
	groupValueHeight  = 22
	groupDetailHeight = 18
	groupLineGap      = 5
	groupTextHeight   = groupValueHeight + groupLineGap + groupDetailHeight
	groupRowHeight    = 62
)

func (d *Explorer) groupList(c *ui.Context, kind string, groups []stats.Group, total stats.Metrics) {
	if len(groups) == 0 {
		return
	}
	by := widgets.Fallback(d.Options.Sorts[kind], "Token")
	folded := d.Options.Folded[kind]
	tokens := max(1, d.CountTokens(total.Tokens, total.Input, total.Output))
	order := d.overviewOrder(kind, by, groups, tokens, time.Now())
	shown, hidden, other := order.shown, order.hidden, order.other
	head := d.overviewHeading(c, kind, 62).Gap(10)
	head.Children(func() {
		widgets.Action(c, "展开或折叠 "+kind, func() {
			if d.Options.Folded == nil {
				d.Options.Folded = map[string]bool{}
			}
			d.Options.Folded[kind] = !folded
			d.Host.SavePreferences()
		}).Height(38).PaddingX(groupInset).Gap(groupGap).Children(func() {
			ui.Box(c).Size(groupIconSize, groupIconSize).Center().Children(func() {
				if folded {
					widgets.Icon(c, "next", 15, widgets.Body)
				} else {
					ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
				}
			})
			widgets.Heading(c, kind)
			widgets.Label(c, widgets.Number(len(shown)+len(other)), 14, widgets.Body)
		})
		ui.Spacer(c)
		if len(hidden) > 0 {
			title := fmt.Sprintf("显示已隐藏的 %d 项", len(hidden))
			if d.showHiddenAgents {
				title = "收起已隐藏"
			}
			widgets.Button(c, title, false, func() {
				d.showHiddenAgents = !d.showHiddenAgents
				if d.showHiddenAgents {
					delete(d.Options.Folded, kind)
				}
			})
		}
		if !folded {
			widgets.Label(c, "排序", 13, widgets.Body)
			order := []string{"Token", "费用", "请求次数", "首字耗时", "输出速度", "流量", "名称"}
			widgets.SelectValue(c, kind+"排序", by, widgets.Values(order), func(choice string) {
				if d.Options.Sorts == nil {
					d.Options.Sorts = map[string]string{}
				}
				d.Options.Sorts[kind] = choice
				d.Host.SavePreferences()
			}).Width(116)
		}
	})
	if folded {
		return
	}
	value := func(g stats.Group) int { return d.CountTokens(g.Tokens, g.Input, g.Output) }
	limit := max(6, d.overviewLimit[kind])
	for i, g := range shown[:min(limit, len(shown))] {
		if i > 0 {
			widgets.Rule(c)
		}
		d.groupRow(c, kind, g, float64(value(g))/float64(tokens))
	}
	if len(shown) > limit {
		widgets.Button(c, fmt.Sprintf("再显示 %d 项", min(30, len(shown)-limit)), false, func() {
			if d.overviewLimit == nil {
				d.overviewLimit = map[string]int{}
			}
			d.overviewLimit[kind] = limit + 30
		}).MarginY(10)
	}
	if len(other) > 0 {
		d.otherClients(c, other, tokens)
	}
	if d.showHiddenAgents && len(hidden) > 0 {
		widgets.Rule(c)
		widgets.Row(c, 42).Children(func() { widgets.Label(c, "已隐藏的项目仍计入总用量", 13, widgets.Body) })
		for _, g := range hidden {
			d.groupRow(c, kind, g, float64(value(g))/float64(tokens))
		}
	}
	ui.Box(c).Height(14)
}

func (d *Explorer) groupName(kind string, g stats.Group) string {
	switch kind {
	case "模型":
		if g.Answer != "" && g.Answer != g.ID {
			return g.ID + " → " + g.Answer
		}
	case "Agent":
		return widgets.Fallback(d.Clients.Names[g.ID], widgets.Display(g.ID))
	case "供应商":
		if cat := d.Host.CurrentProviders(); cat != nil {
			return widgets.Fallback(cat.ProviderName(g.ID), widgets.Display(g.ID))
		}
	case "订阅账号":
		if name := d.Host.AccountName(g.ID); name != "" {
			return name
		}
		return g.Provider + "  " + widgets.OpaqueName(g.ID)
	case "网关密钥":
		if keys := d.KeyChoices.Data; keys != nil {
			if title := widgets.NameOf(*keys, g.ID); title != "" && title != g.ID {
				return title
			}
		}
		return widgets.OpaqueName(g.ID)
	}
	return widgets.Display(g.ID)
}

func (d *Explorer) GroupRequests(kind string, g stats.Group) {
	d.Host.Requests(d.groupQuery(kind, g))
}

func (d *Explorer) groupQuery(kind string, g stats.Group) stats.Query {
	q := d.Base()
	q.Through = d.Options.Through
	switch kind {
	case "Agent":
		q.Agent = g.ID
	case "模型":
		q.Model, q.Provider, q.Answer = g.ID, g.Provider, g.Answer
	case "订阅账号":
		q.Account, q.Provider = g.ID, g.Provider
	case "网关密钥":
		q.Caller = g.ID
	case "供应商":
		q.Provider = g.ID
	}
	return q
}

func (d *Explorer) groupRow(c *ui.Context, kind string, g stats.Group, portion float64) {
	name := d.groupName(kind, g)
	w, _ := c.Size()
	order := d.Options.Sorts[kind]
	vendor := g.Provider
	if kind == "供应商" {
		vendor = g.ID
	}
	key := kind + " " + g.ID
	if g.Provider != "" {
		key += " " + g.Provider
	}
	if g.Answer != "" {
		key += " " + g.Answer
	}
	open := func() { d.GroupRequests(kind, g) }
	menu := func(m *ui.Menu) {
		if m.Item(i18n.T("查看请求")).Chosen() {
			open()
		}
		switch kind {
		case "模型":
			price, clear := "设置价格…", "清空此模型用量…"
			if g.Answer != "" {
				price, clear = "设置 "+g.ID+" 的价格…", "清空 "+g.ID+" 的全部用量…"
			}
			if m.Item(i18n.T(price)).Chosen() {
				d.ModelPrice(g.ID)
			}
			if m.Item(i18n.T(clear)).Chosen() {
				d.clearUsage(g.Provider, g.ID)
			}
		case "Agent":
			d.clientMenu(m, g.ID)
			label := "从此列表隐藏"
			hidden := slices.Index(d.Options.HiddenAgents, g.ID)
			if hidden >= 0 {
				label = "取消隐藏"
			}
			if m.Item(i18n.T(label)).Chosen() {
				if hidden >= 0 {
					d.Options.HiddenAgents = slices.Delete(d.Options.HiddenAgents, hidden, hidden+1)
				} else {
					d.Options.HiddenAgents = append(d.Options.HiddenAgents, g.ID)
				}
				d.Host.SaveLayout()
			}
		}
		if g.Own.Calls > 0 {
			m.Separator()
			if m.Item(i18n.T("查看 网关自身调用")).Chosen() {
				q := d.groupQuery(kind, g)
				var agents []string
				for _, agent := range d.Page.Agents {
					if (usage.Record{Agent: agent.ID}).ByMagpie() {
						agents = append(agents, agent.ID)
					}
				}
				q.Agent = widgets.Fallback(strings.Join(agents, usage.PickSep), "magpie")
				d.Host.Requests(q)
			}
		}
	}
	costWidth := min(118, max(85, d.ContentWidth*.156))
	// Reserve the same icon and action widths before dividing the remaining
	// space between name, share and tokens in every ranking.
	showPerformance := w >= 1210
	ui.Row(c).FillWidth().PaddingY(6).Shrink(0).AlignItems(ui.Start).Gap(2).Children(func() {
		// Extra Agent details wrap below the two lines shared by all columns.
		const insetY = (groupRowHeight - groupTextHeight) / 2.0
		row := widgets.Flex(widgets.Action(c, key, open)).Padding(insetY, groupInset).Gap(groupGap).AlignItems(ui.Start)
		row.PopoverMenu(menu).Children(func() {
			ui.Box(c).Size(groupIconSize, groupTextHeight).Shrink(0).Center().Children(func() {
				switch kind {
				case "Agent":
					widgets.Brand(c, g.ID, d.Clients.Icons[g.ID], groupIconSize)
				case "供应商":
					widgets.Brand(c, vendor, d.ProviderIcons[vendor], groupIconSize)
				case "模型":
					widgets.Icon(c, "model", groupIconSize, widgets.Body)
				case "订阅账号":
					widgets.Icon(c, "额度", groupIconSize, widgets.Body)
				case "网关密钥":
					widgets.Icon(c, "网关密钥", groupIconSize, widgets.Body)
				}
			})
			ui.Column(c).Grow(1.65).Basis(0).MinWidth(0).Gap(groupLineGap).Children(func() {
				details := []string{widgets.Number(g.Calls) + " 次请求"}
				if kind == "Agent" && g.ID == "magpie" {
					details = append(details, "网关自身调用")
				} else if g.Own.Calls > 0 {
					details = append(details, "自身调用 "+widgets.Number(g.Own.Calls)+" 次")
				}
				if kind == "Agent" && len(d.Clients.Counted[g.ID]) > 0 {
					details = append(details, "含 "+strings.Join(d.Clients.Counted[g.ID], "、"))
				}
				if kind == "模型" && g.Provider != "" {
					details[0] = g.Provider + "  " + details[0]
				}
				if g.Errors > 0 {
					details = append(details, widgets.Number(g.Errors)+" 次失败")
				}
				if g.Loops > 0 {
					details = append(details, widgets.Number(g.Loops)+" 次循环中止")
				}
				if g.Retried > 0 {
					details = append(details, widgets.Number(g.Retried)+" 次重试")
				}
				sub := strings.Join(details, "，")
				tip := sub
				if g.Own.Calls > 0 {
					tip += i18n.F("\n网关自身调用 %s，%s Token，%s", widgets.Pct(float64(g.Own.Calls)/float64(max(1, g.Calls))), widgets.Number(g.Own.Tokens), widgets.Money(g.Own.Cost, vendor, 4))
				}
				if g.Credited > 0 {
					tip += i18n.F("\n%g 积分，%d 次有读数", g.Credits, g.Credited)
				}
				if g.TTFT > 0 {
					tip += "\n平均首字 " + widgets.Seconds(g.TTFT)
				}
				if g.P95 > 0 {
					tip += "，P95 " + widgets.Seconds(g.P95)
				}
				tip += performanceTip(g.Metrics)
				if kind != "Agent" {
					widgets.Tip(c, widgets.Label(c, name, 15, widgets.Ink).FontWeight(650).FixedLineHeight(groupValueHeight), name)
					widgets.Tip(c, widgets.Label(c, sub, 13, widgets.Body).FixedLineHeight(groupDetailHeight), tip)
					return
				}
				// Wrap between metrics so a count stays with its meaning.
				widgets.Tip(c, ui.Text(c, name).Font(c.Theme().Font).FontSize(15).TextColor(widgets.Ink).FontWeight(650).FixedLineHeight(groupValueHeight), name)
				widgets.Tip(c, ui.Row(c).FillWidth().Wrap().GapX(9), tip).Children(func() {
					for _, detail := range details {
						ui.Text(c, i18n.T(detail)).Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).FixedLineHeight(groupDetailHeight)
					}
				})
			})
			widgets.Flex(ui.Column(c)).Gap(groupLineGap).Children(func() {
				value := widgets.Pct(portion)
				switch {
				case !showPerformance && order == "首字耗时":
					value = widgets.Seconds(g.TTFT)
				case !showPerformance && order == "输出速度":
					value = "—"
					if g.TPS > 0 {
						value = fmt.Sprintf("%.1f Token/s", g.TPS)
					}
				case order == "流量":
					value = widgets.ByteLabel(g.UpBytes + g.DownBytes)
				}
				widgets.Tip(c, widgets.Label(c, value, 14, widgets.Body).FixedLineHeight(groupValueHeight), "Token 占比 "+widgets.Pct(portion)+performanceTip(g.Metrics))
				widgets.Row(c, groupDetailHeight).Children(func() { widgets.Meter(c, portion, 5) })
			})
			if showPerformance {
				ui.Column(c).Width(118).Gap(groupLineGap).AlignItems(ui.End).Children(func() {
					speed := "—"
					if g.TPS > 0 {
						speed = fmt.Sprintf("%.1f Token/s", g.TPS)
					} else if g.FloorTPS > 0 {
						speed = fmt.Sprintf("≥ %.1f Token/s", g.FloorTPS)
					}
					widgets.Tip(c, widgets.Label(c, speed, 14, widgets.Ink).FixedLineHeight(groupValueHeight), performanceTip(g.Metrics))
					widgets.Label(c, "首字 "+widgets.Seconds(g.TTFT), 13, widgets.Body).FixedLineHeight(groupDetailHeight)
				})
			}
			ui.Column(c).Grow(1.3).MinWidth(0).Basis(0).Gap(groupLineGap).AlignItems(ui.End).Children(func() {
				widgets.Label(c, widgets.ShortNum(d.CountTokens(g.Tokens, g.Input, g.Output)), 16, widgets.Ink).FontWeight(650).FixedLineHeight(groupValueHeight)
				note := i18n.F("入 %s，出 %s", widgets.ShortNum(g.Input), widgets.ShortNum(g.Output))
				if d.ContentWidth < 660 {
					note = widgets.ShortNum(g.Input) + " / " + widgets.ShortNum(g.Output)
				}
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body).FixedLineHeight(groupDetailHeight), i18n.F("输入 %s  输出 %s  缓存读取 %s  写入 %s", widgets.Number(g.Input), widgets.Number(g.Output), widgets.Number(g.Read), widgets.Number(g.Write)))
			})
			ui.Column(c).Width(costWidth).Gap(groupLineGap).AlignItems(ui.End).Children(func() {
				amount := widgets.Money(g.Cost, vendor, -1)
				if g.Unpriced > 0 && g.Cost == 0 {
					amount = "—"
				} else if g.Unpriced > 0 {
					amount += "*"
				}
				widgets.Tip(c, widgets.Label(c, amount, 15, widgets.Ink).FixedLineHeight(groupValueHeight), widgets.CostDetails(g.Cost, vendor))
				note := ""
				if g.TTFT > 0 {
					note = "平均首字 " + widgets.Seconds(g.TTFT)
				}
				if g.HasCache {
					note = "命中 " + usage.HitPct(g.HitRate)
				}
				if g.Unpriced > 0 {
					note = widgets.Number(g.Unpriced) + " 次未计价"
				}
				tip := "平均首字 " + widgets.Seconds(g.TTFT)
				if g.TPS > 0 {
					tip += i18n.F("，速度 %.1f Tokens/s", g.TPS)
				}
				value := widgets.Label(c, note, 13, widgets.Body).FixedLineHeight(groupDetailHeight)
				if g.LowHit {
					tip = "缓存命中率 " + usage.HitPct(g.HitRate) + "，低于 50%\n" + tip
					if g.Unpriced == 0 {
						value.FontWeight(650).TextColor(ui.Hex("#a53828"))
						if d.Night {
							value.TextColor(ui.Hex("#ffa393"))
						}
					}
				}
				widgets.Tip(c, value, tip)
			})
		})
		ui.Box(c).Size(groupActionWidth, groupRowHeight).Shrink(0).Center().Children(func() {
			if kind == "Agent" && d.showHiddenAgents && slices.Contains(d.Options.HiddenAgents, g.ID) {
				widgets.Tip(c, widgets.IconAction(c, "reveal", "取消隐藏 "+g.ID, func() {
					d.Options.HiddenAgents = slices.DeleteFunc(d.Options.HiddenAgents, func(id string) bool { return id == g.ID })
					d.Host.SaveLayout()
				}).Size(groupActionWidth, 32), "取消隐藏 "+name)
			} else if kind == "Agent" || kind == "模型" {
				widgets.MoreMenu(c, key+" 操作", menu)
			}
		})
	})
}

func (d *Explorer) clearUsage(provider, model string) {
	title := "清空全部用量"
	if model != "" {
		title = "清空 " + provider + " / " + model + " 的用量"
	}
	d.Host.PromptSheet(&core.Sheet{Title: title, Submit: "确认清空", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "这会在 Magpie 和 Relayouter 中同时重设统计起点，范围包含此前所有日期。原始日志、密钥限额和账号额度继续按原记录计算。")
	}, Apply: func(ctx context.Context) (string, error) {
		return "", magpieapi.Local.Call(ctx, "usage/clear", nil, map[string]string{"provider": provider, "model": model}, nil)
	}, Success: func(string) { d.Host.InvalidateUsage() }})
}

type PriceReference struct {
	Model, Name string
	Price       *catalog.Price
}

type ModelPricing struct {
	Price, Maker *catalog.Price
	Like, Likely *PriceReference
}

type rateFields [5]string

func RateValues(price *catalog.Price) (out rateFields) {
	if price != nil {
		for i, amount := range []float64{price.Input, price.Output, price.CacheRead, price.CacheWrite, price.CacheWrite1h} {
			out[i] = strconv.FormatFloat(amount, 'f', -1, 64)
		}
	}
	return out
}

func (values rateFields) price(hints rateFields) (catalog.Price, error) {
	var price catalog.Price
	for i, ptr := range []*float64{&price.Input, &price.Output, &price.CacheRead, &price.CacheWrite, &price.CacheWrite1h} {
		v := strings.TrimSpace(values[i])
		if v == "" {
			v = hints[i]
		}
		if v == "" && i >= 2 {
			v = "0"
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return catalog.Price{}, errors.New("价格需为非负数字。缺少参考价时请填写输入与输出单价。")
		}
		*ptr = n
	}
	return price, nil
}

func (d *Explorer) ModelPrice(model string) {
	d.Host.Prepare("设置价格", func(ctx context.Context) (*core.Sheet, error) {
		var now ModelPricing
		if err := magpieapi.Local.Call(ctx, "model-price", url.Values{"model": {model}}, nil, &now); err != nil {
			return nil, err
		}
		var known []PriceReference
		if now.Price == nil && now.Maker == nil {
			if err := magpieapi.Local.Call(ctx, "model-price/models", nil, nil, &known); err != nil {
				return nil, err
			}
		}
		return d.PriceEditor(model, now, known), nil
	})
}

func (d *Explorer) PriceEditor(model string, now ModelPricing, known []PriceReference) *core.Sheet {
	values := RateValues(now.Price)
	original := values
	reference := ""
	if now.Like != nil {
		reference = now.Like.Model
	}
	like := reference
	restore := false
	const manual = "手动填写价格"
	choices := []string{manual}
	prices := map[string]*catalog.Price{}
	if now.Like != nil {
		prices[reference] = now.Like.Price
	}
	for _, m := range known {
		if !strings.EqualFold(m.Model, model) {
			choices = append(choices, m.Model)
			prices[m.Model] = m.Price
		}
	}
	hints := func() rateFields {
		if now.Maker != nil {
			return RateValues(now.Maker)
		}
		return RateValues(prices[like])
	}
	s := &core.Sheet{Title: "设置模型价格", Submit: "保存", Transient: true}
	s.Body = func(c *ui.Context) {
		widgets.Tip(c, widgets.Heading(c, model), model)
		widgets.Paragraph(c, "每百万 Token 的美元价格。修改会重算历史费用，供应商单独设置的价格优先。")
		if now.Price != nil || now.Like != nil {
			widgets.Checked(c, "恢复默认价格", &restore)
			if restore {
				return
			}
		}
		if len(known) > 0 {
			widgets.Row(c, 52).Gap(12).Children(func() {
				widgets.Label(c, "参照模型", 14, widgets.Body)
				shown := widgets.Fallback(like, manual)
				widgets.Flex(widgets.SelectValue(c, "参照模型", shown, widgets.Values(choices), func(shown string) {
					if shown == manual {
						shown = ""
					}
					like = shown
				}))
			})
			if m := now.Likely; m != nil && like == "" {
				widgets.Tip(c, widgets.Button(c, "使用 "+m.Model+" 的价格", false, func() { like = m.Model }), m.Name)
			}
		}
		if like != "" || now.Maker != nil && len(now.Maker.Tiers) > 0 {
			widgets.Paragraph(c, "保留参考价可跟随模型的阶梯价格。手动定价会按固定单价计算。")
		}
		defaults := hints()
		for i, title := range []string{"输入", "输出", "缓存读取", "缓存写入", "缓存写入（1 小时）"} {
			widgets.Row(c, 54).Gap(12).Children(func() {
				widgets.Label(c, title, 14, widgets.Body).Width(150)
				widgets.Flex(widgets.SearchField(c, title+"单价", &values[i], defaults[i])).Disabled(like != "")
			})
		}
	}
	s.Apply = func(ctx context.Context) (string, error) {
		payload := map[string]any{"model": model}
		switch {
		case restore:
			payload["price"] = nil
		case like != reference && (like != "" || values == original):
			payload["like"] = like
		case values == original:
			return "", nil
		case values == (rateFields{}):
			payload["price"] = nil
		default:
			price, err := values.price(hints())
			if err != nil {
				return "", err
			}
			payload["price"] = price
		}
		return "changed", magpieapi.Local.Call(ctx, "model-price", nil, payload, nil)
	}
	s.Success = func(changed string) {
		if changed == "" {
			return
		}
		d.Tell("价格已保存，正在重算用量")
		d.Host.RepriceUsage()
	}
	return s
}

func (d *Explorer) showRecap(year int) {
	d.Host.Prepare("年度回顾", func(ctx context.Context) (*core.Sheet, error) {
		var recap usageapi.Recap
		if err := magpieapi.Local.Call(ctx, "usage/recap", url.Values{"year": {strconv.Itoa(year)}}, nil, &recap); err != nil {
			return nil, err
		}
		return &core.Sheet{Title: "年度回顾", Body: func(c *ui.Context) {
			widgets.Row(c, 44).Gap(8).Children(func() {
				for _, y := range recap.Years {
					widgets.Button(c, strconv.Itoa(y), y == recap.Year, func() { d.showRecap(y) })
				}
			})
			if recap.Days == 0 {
				widgets.Empty(c, "这一年没有请求记录")
				return
			}
			widgets.KeyValue(c, "活跃天数", widgets.Number(recap.Days))
			widgets.KeyValue(c, "总请求", widgets.Number(recap.Calls))
			widgets.KeyValue(c, "Token", widgets.Number(d.CountTokens(recap.AllTokens(), recap.Input, recap.Output)))
			widgets.KeyValue(c, "估算费用", widgets.TrendLabel("预估费用", recap.Cost))
			if v := recap.Busiest; v != nil {
				widgets.KeyValue(c, "请求最多的一天", v.Date+"  "+widgets.Number(v.Calls)+" 次")
			}
			lists := recap.RecapLists
			if d.Options.WithCache {
				lists = recap.WithCache
			}
			for _, v := range []struct {
				title string
				top   []usageapi.Share
			}{{"模型", lists.Models}, {"Agent", lists.Agents}, {"供应商", lists.Providers}} {
				widgets.SectionLabel(c, v.title)
				for _, g := range v.top {
					widgets.KeyValue(c, widgets.Fallback(g.Name, g.ID), widgets.ShortNum(d.CountTokens(g.AllTokens(), g.Input, g.Output)))
				}
			}
		}}, nil
	})
}
