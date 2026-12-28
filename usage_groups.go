package main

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
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func moreMenu(c *ui.Context, key string, menu func(*ui.Menu)) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(key).Tooltip(key).Size(34, 32).Radius(4).Cursor(ui.CursorPointer).PopoverMenuButton(menu)
	if b.Hovered() {
		b.Background(shade)
	}
	return b.Children(func() { label(c, "•••", 13, body) })
}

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
	providers            *providerCatalog
	keys                 *[]namedValue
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

func (d *desktop) overviewLinks(c *ui.Context, p *stats.Page) {
	// Keep the rankings in one scrollable page. Jumping expands only
	// the destination and leaves the user's other collapsed lists alone.
	row(c, 54).Gap(12).Children(func() {
		for _, list := range overviewGroups(p) {
			if len(list.items) > 0 {
				d.overviewLink(c, list.name)
			}
		}
		ui.Spacer(c)
		d.overviewLink(c, "最近请求")
	})
	rule(c)
}

func (d *desktop) breakdown(c *ui.Context, p *stats.Page) {
	for _, list := range overviewGroups(p) {
		d.groupList(c, list.name, list.items, p.Sum)
	}
}

func (d *desktop) overviewLink(c *ui.Context, title string) {
	action(c, "前往"+title, func() {
		d.overviewJump = title
		delete(d.options.Folded, title)
	}).Height(33).PaddingX(7).Children(func() {
		label(c, title, 14, ink)
	})
}

func (d *desktop) overviewHeading(c *ui.Context, title string, height float32) ui.Element {
	head := row(c, height)
	if d.overviewJump == title {
		head.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.overviewJump = ""
	}
	return head
}

// The overview combines a model's usage across providers. The detailed
// ranking below still keeps each model, provider and answer separate.
func (d *desktop) usageShare(c *ui.Context, p *stats.Page, height float32) {
	lists := overviewGroups(p)
	kind, entries := "模型", p.Models
	for _, list := range lists {
		if list.name == d.options.ShareKind && list.name != "模型" && len(list.items) > 0 {
			kind, entries = list.name, list.items
		}
	}
	metric := fallback(d.options.ShareMetric, "Token")
	row(c, trendHeaderHeight).Children(func() {
		ui.ButtonBase(c.Key("占比维度")).Label("占比维度").Height(34).Gap(4).Cursor(ui.CursorPointer).PopoverMenuButton(func(m *ui.Menu) {
			for _, list := range lists {
				if len(list.items) > 0 && m.Item(list.name+"占比").Radio(list.name == kind).Chosen() {
					d.options.ShareKind = list.name
					d.savePreferences()
				}
			}
		}).Children(func() {
			heading(c, kind+"占比")
			ui.Icon(c, downIcon).Size(14, 14).TextColor(body)
		})
		ui.Spacer(c)
		ui.ButtonBase(c.Key("占比指标")).Label("占比指标").Height(34).Gap(3).Cursor(ui.CursorPointer).PopoverMenuButton(func(m *ui.Menu) {
			for _, name := range []string{"Token", "费用", "请求"} {
				if m.Item("按 " + name).Radio(name == metric).Chosen() {
					d.options.ShareMetric = name
					d.savePreferences()
				}
			}
		}).Children(func() {
			label(c, "按 "+metric, 13, body)
			ui.Icon(c, downIcon).Size(13, 13).TextColor(body)
		})
	})
	value := func(m stats.Metrics) float64 {
		switch metric {
		case "费用":
			return m.Cost
		case "请求":
			return float64(m.Calls)
		default:
			return float64(d.countTokens(m.Tokens, m.Input, m.Output))
		}
	}
	total := value(p.Sum)
	if total <= 0 {
		label(c, "当前时段暂无"+metric+"占比", 14, body).MarginTop(16)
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
		if amount <= 0 || kind == "Agent" && slices.Contains(d.options.HiddenAgents, g.ID) {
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
		label(c, "没有可显示的"+kind, 14, body).MarginTop(16)
		return
	}
	limit := len(top)
	if height < 156 {
		limit = 3
	}
	for i, r := range top[:min(limit, n)] {
		g, amount := r.group, r.amount
		title := d.groupName(kind, *g)
		open := func() { d.groupRequests(kind, *g) }
		if i == limit-1 && n > limit {
			title = "其他" + kind
			amount = sum
			open = func() {
				d.overviewJump = kind
				delete(d.options.Folded, kind)
			}
		}
		sum -= amount
		portion := amount / total
		tip := number(int(amount)) + " Token"
		switch metric {
		case "费用":
			tip = trendLabel("预估费用", amount)
			if p.Sum.Unpriced > 0 {
				tip += "\n占已计价费用的比例，另有 " + number(p.Sum.Unpriced) + " 次请求未计价"
			}
		case "请求":
			tip = number(int(amount)) + " 次请求"
		}
		action(c, kind+"占比 "+title, open).Height(height / float32(limit)).FillWidth().Tooltip(title + "   ·   " + tip).Children(func() {
			ui.Column(c).FillWidth().Gap(7).Children(func() {
				row(c, 20).Gap(8).Children(func() {
					name := flex(label(c, title, 14, ink))
					if i == 0 {
						name.FontWeight(650)
					}
					label(c, pct(portion), 14, body)
				})
				shareBar(c, portion, i)
			})
		})
	}
}

func shareBar(c *ui.Context, portion float64, style int) {
	ui.Box(c).FillWidth().Height(6).Background(line.Alpha(.42)).Draw(func(p *ui.Painter, r ui.Rect) {
		r.W = min(r.W, max(1, r.W*float32(portion)))
		switch style {
		case 1:
			var stripes ui.Path
			for x := r.X; x < r.X+r.W; x += 4 {
				stripes.MoveTo(x, r.Y+r.H).LineTo(min(x+2.5, r.X+r.W), r.Y)
			}
			p.StrokePath(&stripes, 1.5, ink)
		case 2:
			p.Fill(r, dim, 0)
		case 3:
			for x := r.X; x < r.X+r.W; x += 4 {
				p.Fill(ui.Rect{X: x, Y: r.Y + 2, W: 2, H: 2}, ink, 1)
			}
		default:
			p.Fill(r, ink, 0)
		}
	})
}

func (d *desktop) overviewOrder(kind, by string, groups []stats.Group, total int, now time.Time) overviewOrder {
	previous := d.rankings[kind]
	if previous.first == &groups[0] && previous.length == len(groups) && previous.total == total &&
		previous.by == by && previous.cache == d.options.WithCache &&
		(previous.nextFold.IsZero() || now.Before(previous.nextFold)) &&
		(kind != "Agent" || slices.Equal(previous.hiddenIDs, d.options.HiddenAgents)) &&
		(by != "名称" || previous.reveal == d.options.RevealAccounts && previous.accounts == d.quotaReadAt &&
			previous.providers == d.providers.data && previous.keys == d.keyChoices.data) {
		return previous
	}
	order := overviewOrder{first: &groups[0], length: len(groups), total: total, by: by, cache: d.options.WithCache, reveal: d.options.RevealAccounts,
		accounts: d.quotaReadAt, providers: d.providers.data, keys: d.keyChoices.data}
	shown := slices.Clone(groups)
	if kind == "Agent" && len(d.options.HiddenAgents) > 0 {
		order.hiddenIDs = slices.Clone(d.options.HiddenAgents)
		shown = slices.DeleteFunc(shown, func(g stats.Group) bool {
			if !slices.Contains(order.hiddenIDs, g.ID) {
				return false
			}
			order.hidden = append(order.hidden, g)
			return true
		})
	}
	value := func(g stats.Group) int { return d.countTokens(g.Tokens, g.Input, g.Output) }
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
		order.shown, order.other = d.splitClients(shown, total, now)
	}
	if d.rankings == nil {
		d.rankings = make(map[string]overviewOrder)
	}
	d.rankings[kind] = order
	return order
}

func (d *desktop) groupList(c *ui.Context, kind string, groups []stats.Group, total stats.Metrics) {
	if len(groups) == 0 {
		return
	}
	by := fallback(d.options.Sorts[kind], "Token")
	folded := d.options.Folded[kind]
	tokens := max(1, d.countTokens(total.Tokens, total.Input, total.Output))
	order := d.overviewOrder(kind, by, groups, tokens, time.Now())
	shown, hidden, other := order.shown, order.hidden, order.other
	head := d.overviewHeading(c, kind, 62).Gap(10)
	head.Children(func() {
		action(c, "展开或折叠 "+kind, func() {
			if d.options.Folded == nil {
				d.options.Folded = map[string]bool{}
			}
			d.options.Folded[kind] = !folded
			d.savePreferences()
		}).Height(38).Gap(8).Children(func() {
			if folded {
				icon(c, "next", 15, body)
			} else {
				ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
			}
			heading(c, kind)
			label(c, number(len(shown)+len(other)), 14, body)
		})
		ui.Spacer(c)
		if len(hidden) > 0 {
			title := fmt.Sprintf("显示已隐藏的 %d 项", len(hidden))
			if d.showHiddenAgents {
				title = "收起已隐藏"
			}
			button(c, title, false, func() {
				d.showHiddenAgents = !d.showHiddenAgents
				if d.showHiddenAgents {
					delete(d.options.Folded, kind)
				}
			})
		}
		if !folded {
			label(c, "排序", 13, body)
			choice := by
			ui.Select(c.Key(kind+"排序"), &choice, []string{"Token", "费用", "请求次数", "首字耗时", "输出速度", "流量", "名称"}).Width(116).Height(32).FontSize(14).Background(soft).Border(1, line).OnChange(func() {
				if d.options.Sorts == nil {
					d.options.Sorts = map[string]string{}
				}
				d.options.Sorts[kind] = choice
				d.savePreferences()
			})
		}
	})
	if folded {
		return
	}
	value := func(g stats.Group) int { return d.countTokens(g.Tokens, g.Input, g.Output) }
	limit := max(6, d.overviewLimit[kind])
	for i, g := range shown[:min(limit, len(shown))] {
		if i > 0 {
			rule(c)
		}
		d.groupRow(c, kind, g, float64(value(g))/float64(tokens))
	}
	if len(shown) > limit {
		button(c, fmt.Sprintf("再显示 %d 项", min(30, len(shown)-limit)), false, func() {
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
		rule(c)
		row(c, 42).Children(func() { label(c, "已隐藏 · 用量仍计入总数", 13, body) })
		for _, g := range hidden {
			d.groupRow(c, kind, g, float64(value(g))/float64(tokens))
		}
	}
	ui.Box(c).Height(14)
}

func (d *desktop) groupName(kind string, g stats.Group) string {
	switch kind {
	case "模型":
		if g.Answer != "" && g.Answer != g.ID {
			return g.ID + " → " + g.Answer
		}
	case "Agent":
		return fallback(d.clients.names[g.ID], display(g.ID))
	case "供应商":
		if cat := d.providers.data; cat != nil {
			return fallback(cat.sources[g.ID].name, display(g.ID))
		}
	case "订阅账号":
		for _, card := range d.quotas {
			if stats.AccountID(card.Provider, card.User) == g.ID {
				return d.cardName(card)
			}
		}
		return g.Provider + " · " + opaqueName(g.ID)
	case "网关密钥":
		if keys := d.keyChoices.data; keys != nil {
			if title := nameOf(*keys, g.ID); title != "" && title != g.ID {
				return title
			}
		}
		return opaqueName(g.ID)
	}
	return display(g.ID)
}
func opaqueName(id string) string {
	return "••• " + id[max(0, len(id)-5):]
}

func (d *desktop) groupRequests(kind string, g stats.Group) {
	d.requests(d.groupQuery(kind, g))
}

func (d *desktop) groupQuery(kind string, g stats.Group) stats.Query {
	q := d.base()
	q.Through = d.options.Through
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

func (d *desktop) groupRow(c *ui.Context, kind string, g stats.Group, portion float64) {
	name := d.groupName(kind, g)
	w, _ := c.Size()
	order := d.options.Sorts[kind]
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
	open := func() { d.groupRequests(kind, g) }
	menu := func(m *ui.Menu) {
		if m.Item("查看请求").Chosen() {
			open()
		}
		switch kind {
		case "模型":
			price, clear := "设置价格…", "清空此模型用量…"
			if g.Answer != "" {
				price, clear = "设置 "+g.ID+" 的价格…", "清空 "+g.ID+" 的全部用量…"
			}
			if m.Item(price).Chosen() {
				d.modelPrice(g.ID)
			}
			if m.Item(clear).Chosen() {
				d.clearUsage(g.Provider, g.ID)
			}
		case "Agent":
			d.clientMenu(m, g.ID)
			label := "从此列表隐藏"
			hidden := slices.Index(d.options.HiddenAgents, g.ID)
			if hidden >= 0 {
				label = "取消隐藏"
			}
			if m.Item(label).Chosen() {
				if hidden >= 0 {
					d.options.HiddenAgents = slices.Delete(d.options.HiddenAgents, hidden, hidden+1)
				} else {
					d.options.HiddenAgents = append(d.options.HiddenAgents, g.ID)
				}
				d.saveLayout()
			}
		}
		if g.Own.Calls > 0 {
			m.Separator()
			if m.Item("查看 Magpie 自身调用").Chosen() {
				q := d.groupQuery(kind, g)
				var agents []string
				for _, agent := range d.page.Agents {
					if (usage.Record{Agent: agent.ID}).ByMagpie() {
						agents = append(agents, agent.ID)
					}
				}
				q.Agent = fallback(strings.Join(agents, usage.PickSep), "magpie")
				d.requests(q)
			}
		}
	}
	costWidth := min(118, max(85, d.contentWidth*.156))
	row(c, 74).Gap(9).Children(func() {
		flex(action(c, key, open)).Height(62).Gap(15).PopoverMenu(menu).Children(func() {
			ui.Column(c).Grow(1.65).Basis(0).MinWidth(0).Gap(5).Children(func() {
				label(c, name, 15, ink).FontWeight(650).Tooltip(name)
				sub := number(g.Calls) + " 次请求"
				if kind == "Agent" && g.ID == "magpie" {
					sub += " · Magpie 自身调用"
				} else if g.Own.Calls > 0 {
					sub += " · 自身调用 " + number(g.Own.Calls) + " 次"
				}
				if kind == "Agent" && len(d.clients.counted[g.ID]) > 0 {
					sub += " · 含 " + strings.Join(d.clients.counted[g.ID], "、")
				}
				if kind == "模型" && g.Provider != "" {
					sub = g.Provider + " · " + sub
				}
				if g.Errors > 0 {
					sub += " · " + number(g.Errors) + " 次失败"
				}
				if g.Loops > 0 {
					sub += " · " + number(g.Loops) + " 次循环中止"
				}
				if g.Retried > 0 {
					sub += " · " + number(g.Retried) + " 次重试"
				}
				tip := sub
				if g.Own.Calls > 0 {
					tip += fmt.Sprintf("\nMagpie 自身调用 %s  ·  %s Token  ·  %s", pct(float64(g.Own.Calls)/float64(max(1, g.Calls))), number(g.Own.Tokens), money(g.Own.Cost, vendor, 4))
				}
				if g.Credited > 0 {
					tip += fmt.Sprintf("\n%g 积分 · %d 次有读数", g.Credits, g.Credited)
				}
				if g.TTFT > 0 {
					tip += "\n平均首字 " + seconds(g.TTFT)
				}
				if g.P95 > 0 {
					tip += " · P95 " + seconds(g.P95)
				}
				tip += performanceTip(g.Metrics)
				label(c, sub, 13, body).Tooltip(tip)
			})
			flex(ui.Column(c)).Gap(7).Children(func() {
				value := pct(portion)
				switch order {
				case "首字耗时":
					value = seconds(g.TTFT)
				case "输出速度":
					value = "—"
					if g.TPS > 0 {
						value = fmt.Sprintf("%.1f Token/s", g.TPS)
					}
				case "流量":
					value = byteLabel(g.UpBytes + g.DownBytes)
				}
				label(c, value, 14, body).Tooltip("Token 占比 " + pct(portion) + performanceTip(g.Metrics))
				meter(c, portion, 5)
			})
			if w >= 1210 && order != "首字耗时" && order != "输出速度" {
				ui.Column(c).Width(118).Gap(5).AlignItems(ui.End).Children(func() {
					speed := "—"
					if g.TPS > 0 {
						speed = fmt.Sprintf("%.1f Token/s", g.TPS)
					} else if g.FloorTPS > 0 {
						speed = fmt.Sprintf("≥ %.1f Token/s", g.FloorTPS)
					}
					label(c, speed, 14, ink).Tooltip(performanceTip(g.Metrics))
					label(c, "首字 "+seconds(g.TTFT), 13, body)
				})
			}
			ui.Column(c).Grow(1.3).MinWidth(0).Basis(0).Gap(5).AlignItems(ui.End).Children(func() {
				label(c, shortNum(d.countTokens(g.Tokens, g.Input, g.Output)), 16, ink).FontWeight(650)
				note := "入 " + shortNum(g.Input) + " · 出 " + shortNum(g.Output)
				if d.contentWidth < 660 {
					note = shortNum(g.Input) + " / " + shortNum(g.Output)
				}
				label(c, note, 13, body).Tooltip(fmt.Sprintf("输入 %s · 输出 %s · 缓存读取 %s · 写入 %s", number(g.Input), number(g.Output), number(g.Read), number(g.Write)))
			})
			ui.Column(c).Width(costWidth).Gap(5).AlignItems(ui.End).Children(func() {
				amount := money(g.Cost, vendor, -1)
				if g.Unpriced > 0 && g.Cost == 0 {
					amount = "—"
				} else if g.Unpriced > 0 {
					amount += "*"
				}
				label(c, amount, 15, ink).Tooltip(costDetails(g.Cost, vendor))
				note := ""
				if g.TTFT > 0 {
					note = "平均首字 " + seconds(g.TTFT)
				}
				if g.HasCache {
					note = "命中 " + usage.HitPct(g.HitRate)
				}
				if g.Unpriced > 0 {
					note = number(g.Unpriced) + " 次未计价"
				}
				tip := "平均首字 " + seconds(g.TTFT)
				if g.TPS > 0 {
					tip += fmt.Sprintf(" · 速度 %.1f Tokens/s", g.TPS)
				}
				value := label(c, note, 13, body)
				if g.LowHit {
					tip = "缓存命中率 " + usage.HitPct(g.HitRate) + "，低于 50%\n" + tip
					if g.Unpriced == 0 {
						value.FontWeight(650).TextColor(ui.Hex("#a53828"))
						if d.night {
							value.TextColor(ui.Hex("#ffa393"))
						}
					}
				}
				value.Tooltip(tip)
			})
		})
		if kind == "Agent" && d.showHiddenAgents && slices.Contains(d.options.HiddenAgents, g.ID) {
			action(c, "取消隐藏 "+g.ID, func() {
				d.options.HiddenAgents = slices.DeleteFunc(d.options.HiddenAgents, func(id string) bool { return id == g.ID })
				d.saveLayout()
			}).Height(32).PaddingX(6).Children(func() { label(c, "取消隐藏", 13, ink) })
		} else if kind == "Agent" || kind == "模型" {
			moreMenu(c, key+" 操作", menu)
		}
	})
}

func meter(c *ui.Context, ratio float64, h float32) {
	ui.Box(c).FillWidth().Height(h).Background(shade).Draw(func(p *ui.Painter, r ui.Rect) {
		r.W *= max(0, min(1, float32(ratio)))
		if r.W > 0 {
			p.Fill(r, ink, 0)
		}
	})
}

func (d *desktop) clearUsage(provider, model string) {
	title := "清空全部用量"
	if model != "" {
		title = "清空 " + provider + " / " + model + " 的用量"
	}
	d.promptSheet(&sheet{title: title, submit: "确认清空", transient: true, body: func(c *ui.Context) {
		paragraph(c, "这会在 Magpie 和 Relayouter 中同时重设统计起点，范围包含此前所有日期。原始日志、密钥限额和账号额度继续按原记录计算。")
	}, apply: func(ctx context.Context) (string, error) {
		return "", management.Call(ctx, "usage/clear", nil, map[string]string{"provider": provider, "model": model}, nil)
	}, success: func(string) { d.invalidateUsage() }})
}

type priceReference struct {
	Model, Name string
	Price       *catalog.Price
}

type modelPricing struct {
	Price, Maker *catalog.Price
	Like, Likely *priceReference
}

type rateFields [5]string

func rateValues(price *catalog.Price) (out rateFields) {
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

func (d *desktop) modelPrice(model string) {
	d.prepare("设置价格", func(ctx context.Context) (*sheet, error) {
		var now modelPricing
		if err := management.Call(ctx, "model-price", url.Values{"model": {model}}, nil, &now); err != nil {
			return nil, err
		}
		var known []priceReference
		if now.Price == nil && now.Maker == nil {
			if err := management.Call(ctx, "model-price/models", nil, nil, &known); err != nil {
				return nil, err
			}
		}
		return d.priceEditor(model, now, known), nil
	})
}

func (d *desktop) priceEditor(model string, now modelPricing, known []priceReference) *sheet {
	values := rateValues(now.Price)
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
			return rateValues(now.Maker)
		}
		return rateValues(prices[like])
	}
	s := &sheet{title: "设置模型价格", submit: "保存", transient: true}
	s.body = func(c *ui.Context) {
		heading(c, model).Tooltip(model)
		paragraph(c, "每百万 Token 的美元价格。修改会重算历史费用，供应商单独设置的价格优先。")
		if now.Price != nil || now.Like != nil {
			checked(c, "恢复默认价格", &restore)
			if restore {
				return
			}
		}
		if len(known) > 0 {
			row(c, 52).Gap(12).Children(func() {
				label(c, "参照模型", 14, body)
				shown := fallback(like, manual)
				flex(ui.Combobox(c.Key("参照模型"), &shown, choices)).Label("参照模型").Height(36).FontSize(14).Border(1, line).Background(soft).OnChange(func() {
					if shown == manual {
						shown = ""
					}
					like = shown
				})
			})
			if m := now.Likely; m != nil && like == "" {
				button(c, "使用 "+m.Model+" 的价格", false, func() { like = m.Model }).Tooltip(m.Name)
			}
		}
		if like != "" || now.Maker != nil && len(now.Maker.Tiers) > 0 {
			paragraph(c, "保留参考价可跟随模型的阶梯价格。手动定价会按固定单价计算。")
		}
		defaults := hints()
		for i, title := range []string{"输入", "输出", "缓存读取", "缓存写入", "缓存写入（1 小时）"} {
			row(c, 54).Gap(12).Children(func() {
				label(c, title, 14, body).Width(150)
				flex(searchField(c, title+"单价", &values[i], defaults[i])).Disabled(like != "")
			})
		}
	}
	s.apply = func(ctx context.Context) (string, error) {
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
		return "changed", management.Call(ctx, "model-price", nil, payload, nil)
	}
	s.success = func(changed string) {
		if changed == "" {
			return
		}
		d.tell("价格已保存，正在重算用量")
		if d.cancelRead != nil {
			d.cancelRead()
		}
		d.page, d.preview, d.reading = nil, nil, false
		d.activity.stale = true
		d.loadAnalysis(true)
		d.refresh()
	}
	return s
}

func (d *desktop) showRecap(year int) {
	d.prepare("年度回顾", func(ctx context.Context) (*sheet, error) {
		var recap usageapi.Recap
		if err := management.Call(ctx, "usage/recap", url.Values{"year": {strconv.Itoa(year)}}, nil, &recap); err != nil {
			return nil, err
		}
		return &sheet{title: "年度回顾", body: func(c *ui.Context) {
			row(c, 44).Gap(8).Children(func() {
				for _, y := range recap.Years {
					button(c, strconv.Itoa(y), y == recap.Year, func() { d.showRecap(y) })
				}
			})
			if recap.Days == 0 {
				empty(c, "这一年没有请求记录")
				return
			}
			keyValue(c, "活跃天数", number(recap.Days))
			keyValue(c, "总请求", number(recap.Calls))
			keyValue(c, "Token", number(d.countTokens(recap.AllTokens(), recap.Input, recap.Output)))
			keyValue(c, "估算费用", trendLabel("预估费用", recap.Cost))
			if v := recap.Busiest; v != nil {
				keyValue(c, "请求最多的一天", v.Date+" · "+number(v.Calls)+" 次")
			}
			lists := recap.RecapLists
			if d.options.WithCache {
				lists = recap.WithCache
			}
			for _, v := range []struct {
				title string
				top   []usageapi.Share
			}{{"模型", lists.Models}, {"Agent", lists.Agents}, {"供应商", lists.Providers}} {
				sectionLabel(c, v.title)
				for _, g := range v.top {
					keyValue(c, fallback(g.Name, g.ID), shortNum(d.countTokens(g.AllTokens(), g.Input, g.Output)))
				}
			}
		}}, nil
	})
}
