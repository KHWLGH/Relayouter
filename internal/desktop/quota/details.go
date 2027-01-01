package quota

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Dashboard) quotaDetails(q provider.SubscriptionQuota) {
	if v := d.QuotaPlot(q, time.Now()); v.Historical() {
		d.quotaEstimate(q, &v.history.QuotaHistory, v.Span)
		return
	}
	d.quotaEstimate(q, nil, curveRange{})
}

// Estimating may need the full gateway log. Run it only on a request
// for details, and never substitute a live reading for a past cycle.
func (d *Dashboard) quotaEstimate(q provider.SubscriptionQuota, h *provider.QuotaHistory, span curveRange) {
	title := d.CardName(q)
	target, canCap := d.capTargets[allowance.CardID(q)]
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		now := time.Now()
		cards := []provider.SubscriptionQuota{q}
		if h != nil {
			cards = usage.HistoricalWindowHolds(cards, []provider.QuotaHistory{*h}, span.From, span.To)
		} else if len(q.Windows) > 0 && q.User != "" && q.From == "" {
			cards = usage.WithWindowHolds(cards, now)
		}
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			if h != nil {
				widgets.Paragraph(c, "历史周期  "+span.From.Local().Format("01/02 15:04")+" – "+span.To.Local().Format("01/02 15:04"))
				if len(cards) == 0 {
					widgets.Paragraph(c, "这段历史缺少可估算的完整窗口读数。")
				}
			} else {
				if canCap {
					widgets.SheetLink(c, capTitle, "账号默认与各窗口上限", func() { d.openCaps(q, target) })
				}
				if canSetAutoReset(q, target) {
					widgets.SheetLink(c, automaticResetTitle, "Codex 用卡条件", func() { d.autoResetOptions(q, target) })
				}
				if p := d.Page; p != nil && q.User != "" {
					account := stats.AccountID(q.Provider, q.User)
					for _, g := range p.Accounts {
						if g.ID == account && g.Own.Calls > 0 {
							widgets.KeyValue(c, widgets.PeriodName(p.Query.Period)+" 网关自身调用", i18n.F("%s 次，%s Token，$%.4f", widgets.Number(g.Own.Calls), widgets.Number(g.Own.Tokens), g.Own.Cost))
						}
					}
				}
				if status := quotaStatus(q, now); status != "" {
					widgets.Paragraph(c, status)
				}
				if q.Balance != "" {
					widgets.KeyValue(c, "可用余额", balanceLabel(q.Balance))
				}
				if e := q.Estimate; e != nil {
					widgets.KeyValue(c, "手动余额起算时间", e.From.Local().Format("2006/01/02 15:04"))
					if !e.SpentUnknown {
						widgets.KeyValue(c, "本期已计费", fmt.Sprintf("$%.4f", e.Spent))
					}
					if e.Rate > 0 {
						widgets.KeyValue(c, "美元兑人民币", fmt.Sprintf("%.4f", e.Rate))
					}
					if e.Next != nil {
						widgets.KeyValue(c, "基础余额重置", e.Next.Local().Format("2006/01/02 15:04"))
					}
				}
				if q.CreditsPool != "" || q.SharedBalance != "" {
					widgets.KeyValue(c, "余额归属", "同一账号或工作区共享")
				}
				if q.MaybeShared {
					widgets.KeyValue(c, "余额归属", "可能与同供应商的其他密钥共享")
				}
				for _, part := range q.BalanceSplit {
					name := widgets.Fallback(part.Label, "余额组成")
					if part.Expires != nil {
						name = widgets.Fallback(part.Label, "赠款") + "  " + part.Expires.Local().Format("01/02 15:04") + " 到期"
					}
					widgets.KeyValue(c, name, part.Text)
				}
				for _, part := range q.BalanceParts {
					name := widgets.Fallback(part.Label, "余额")
					if part.Expires != nil {
						name += "  " + part.Expires.Local().Format("01/02") + " 到期"
					}
					widgets.KeyValue(c, name, part.Text)
				}
				if trend := q.BalanceTrend; trend != nil && trend.RunsOut != nil {
					widgets.KeyValue(c, "按当前用量预计耗尽", trend.RunsOut.Local().Format("01/02 15:04"))
				}
				if r := q.Resets; r != nil && r.Count > 0 {
					if r.ByWindow {
						widgets.KeyValue(c, "重置卡", fmt.Sprintf("5 小时 %d 张，每周 %d 张", r.FiveHour, r.Weekly))
					}
					if r.Until != nil {
						widgets.KeyValue(c, "最早到期", r.Until.Local().Format("2006/01/02 15:04"))
					}
					d.resetAction(c, q)
				}
			}
			for _, card := range cards {
				for _, w := range card.Windows {
					if w.ModelsOff {
						continue
					}
					d.windowDetails(c, w, card.ReadAt, h != nil)
				}
			}
			if h != nil {
				return
			}
			for _, daily := range append([]*provider.DailyCredits{q.Daily}, q.MoreDaily...) {
				if daily == nil || len(daily.Days) == 0 {
					continue
				}
				widgets.SectionLabel(c, widgets.Fallback(daily.Window, "每日消耗"))
				for _, v := range daily.Days {
					widgets.KeyValue(c, v.Day, fmt.Sprintf("%g %s", v.Used, daily.Unit))
				}
			}
			if len(q.ResetsUsed) > 0 {
				widgets.SectionLabel(c, "重置记录")
				for _, v := range q.ResetsUsed {
					widgets.KeyValue(c, v.At.Local().Format("01/02 15:04"), fmt.Sprintf("已重置 %d 个窗口", v.Windows))
				}
			}
			if r := q.Checkin; r != nil {
				widgets.SectionLabel(c, "签到记录")
				widgets.KeyValue(c, r.Day, checkinStatus(*r))
				for _, v := range r.Past {
					say := checkinStatus(provider.WorkBuddyCheckin{Outcome: v.Outcome})
					if v.Credit > 0 {
						say += fmt.Sprintf("  +%g", v.Credit)
					}
					widgets.KeyValue(c, v.Day, say)
				}
			}
		}}, ctx.Err()
	})
}

func (d *Dashboard) windowDetails(c *ui.Context, w provider.QuotaWindow, readAt *time.Time, past bool) {
	widgets.SectionLabel(c, windowCaption(w.LineName()))
	at := time.Now()
	if readAt != nil {
		if past {
			at = *readAt
		}
		widgets.KeyValue(c, "读数时间", readAt.Local().Format("01/02 15:04"))
	}
	value, _ := allowance.WindowReading(w, true, at)
	widgets.KeyValue(c, "已用", value)
	if w.ResetsAt != nil {
		widgets.KeyValue(c, "重置时间", w.ResetsAt.Local().Format("01/02 15:04"))
	}
	if len(w.ForModels) > 0 {
		widgets.KeyValue(c, "适用模型", strings.Join(w.ForModels, "、"))
	}
	if w.RunsOutAt != nil && !past {
		widgets.KeyValue(c, "预计耗尽", w.RunsOutAt.Local().Format("01/02 15:04"))
	}
	if h := w.Holds; h != nil {
		start := h.Since.Local().Format("01/02 15:04")
		if h.PrevAt != nil {
			start += "，上期估算"
		} else if h.AsOf != nil {
			start += "，截至 " + h.AsOf.Local().Format("01/02 15:04")
		}
		widgets.KeyValue(c, "计入起点", start)
		r := h.Routed
		included, whole := r.Tokens, h.Tokens
		if d.Options.WithCache && h.Used > 0 {
			cache := r.CacheRead + r.CacheWrite
			included += cache
			whole += int64(math.Round(float64(cache) * 100 / h.Used))
		}
		widgets.KeyValue(c, "经网关", i18n.F("%s 次，%s Token", widgets.Number(r.Calls), widgets.Number(int(included))))
		widgets.KeyValue(c, "缓存读写", widgets.Number(int(r.CacheRead+r.CacheWrite)))
		widgets.KeyValue(c, i18n.F("按已用 %.1f%% 估算整期", h.Used), widgets.Number(int(whole))+" Token")
		if h.Priced {
			widgets.KeyValue(c, "网关费用", fmt.Sprintf("$%.4f", r.Cost))
			widgets.KeyValue(c, "整期折合 API 价格", fmt.Sprintf("$%.2f", h.Cost))
			if h.BaseCost > 0 && h.BaseCost != h.Cost {
				widgets.KeyValue(c, "按基础费率", fmt.Sprintf("$%.2f", h.BaseCost))
			}
		}
	} else if s := w.Spend; s != nil {
		widgets.KeyValue(c, "整期折合 API 价格", fmt.Sprintf("$%.2f", s.Cost))
		if s.PerM > 0 {
			widgets.KeyValue(c, "每百万 Token", fmt.Sprintf("$%.2f", s.PerM))
		}
		widgets.KeyValue(c, "估算样本", fmt.Sprintf("%d 次读数，%d 次请求", s.Readings, s.Calls))
		widgets.KeyValue(c, "网关消耗", i18n.F("%.1f%%，其他来源 %.1f%%", s.Used, s.Outside))
		confidence := map[string]string{"measured": "实测", "high": "高", "medium": "中"}[s.Sure]
		widgets.KeyValue(c, "可信度", fmt.Sprintf("%s，R² %.3f", confidence, s.R2))
	} else if why := estimateReason(w); why != "" {
		widgets.KeyValue(c, "整期估算", why)
	}
}

func estimateReason(w provider.QuotaWindow) string {
	switch w.HoldsWhy {
	case provider.HoldsLow:
		return i18n.F("已用不足 %.0f%%", provider.HoldsFloor)
	case provider.HoldsNoClock:
		return "没有重置时间"
	case provider.HoldsNoSpan:
		return "周期长度未知"
	case provider.HoldsBeforeLog:
		return "周期开始早于账本记录"
	case provider.HoldsNoneRouted:
		return "周期内没有符合条件的网关请求"
	case provider.HoldsCredits, provider.HoldsBalance:
		return "额外积分或余额可能分担了消耗"
	}
	switch w.SpendWhy {
	case provider.SpendFew:
		return "历史读数不足"
	case provider.SpendStill:
		return "额度变化太小"
	case provider.SpendOutside:
		return "网关外消耗过多"
	case provider.SpendUnsteady:
		return "费用与读数变化不一致"
	case provider.SpendUnpriced:
		return "有请求缺少单价"
	}
	return ""
}
