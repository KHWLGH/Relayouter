package connections

import (
	"context"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var budgetPeriods = []widgets.NamedValue{
	{Value: provider.SpendDay, Name: "每日"}, {Value: provider.SpendWeek, Name: "每周"}, {Value: provider.SpendMonth, Name: "每月"},
}

var keyPeriods = []widgets.NamedValue{
	{Value: provider.SpendDay, Name: "每日"}, {Value: provider.SpendMonth, Name: "每月"}, {Value: provider.SpendTotal, Name: "累计"},
}

func limitLabel(c provider.SpendCap) string {
	period := widgets.NameOf(budgetPeriods, c.Period)
	if c.Period == provider.SpendTotal {
		period = "累计"
	}
	if c.IsTokens() {
		return period + " " + provider.TokensText(c.Tokens) + " Token"
	}
	value, currency := c.Amount()
	sign := "$"
	if currency == "cny" {
		sign = "¥"
	}
	return period + " " + sign + strconv.FormatFloat(value, 'f', -1, 64)
}

func (d *Manager) EditSpendLimit(id, key, period string, tokens bool) {
	title := "供应商预算"
	if key != "" {
		title = "密钥消费上限"
	}
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		target, err := readSpendLimits(id, key)
		if err != nil {
			return nil, err
		}
		return d.spendSheet(title, target, period, tokens), ctx.Err()
	})
}

func (d *Manager) spendSheet(title string, target spendLimits, period string, tokens bool) *core.Sheet {
	key := target.key != ""
	v := target.draft(period, tokens)
	s := &core.Sheet{Title: title, Submit: "保存当前预算", Success: d.Tell, Back: key}
	periods := budgetPeriods
	if key {
		periods, s.Submit = keyPeriods, "保存上限"
	}
	s.Apply = func(ctx context.Context) (string, error) {
		limit, err := v.parse(key)
		if err != nil {
			return "", err
		}
		return "已保存" + title + "，" + limitLabel(*limit), target.save(ctx, v.period, limit.IsTokens(), limit)
	}
	s.Body = func(c *ui.Context) {
		widgets.Row(c, 36).Gap(10).Children(func() {
			widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, target.name, 14, widgets.Body)), target.name)
			site := widgets.Fallback(target.masked, target.host)
			widgets.Tip(c, widgets.Label(c, site, 14, widgets.Ink).MaxWidth(255), site)
		})
		widgets.Rule(c)
		widgets.Row(c, 46).Children(func() {
			widgets.Flex(widgets.Label(c, "统计周期", 14, widgets.Body))
			widgets.SheetChoices(c, "统计周期", v.period, periods, func(period string) {
				s.Issue = ""
				if key {
					v.period = period
				} else {
					v = target.draft(period, v.currency == "tokens")
				}
			})
		})
		if !key {
			mode := "金额"
			if v.currency == "tokens" {
				mode = "Token"
			}
			widgets.Row(c, 46).Children(func() {
				widgets.Flex(widgets.Label(c, "预算类型", 14, widgets.Body))
				widgets.SheetChoices(c, "预算类型", mode, widgets.Values([]string{"金额", "Token"}), func(mode string) {
					s.Issue = ""
					v = target.draft(v.period, mode == "Token")
				})
			})
		}
		c = c.Key(v.period)
		if v.currency == "tokens" {
			widgets.Row(c, 54).Gap(14).Children(func() {
				widgets.Label(c, "Token 上限", 14, widgets.Body)
				widgets.Flex(widgets.SearchField(c, "Token 上限", &v.amount, "例如 500K 或 1.5M")).Label(i18n.T("输入 Token 上限")).Height(36).PaddingX(10)
			})
			widgets.SheetSwitch(c, "计入缓存读取", v.cacheReads, false, func(on bool) { v.cacheReads = on })
			widgets.Rule(c)
			widgets.Paragraph(c, "默认统计普通输入、输出和缓存写入。用完后跳过该供应商。")
		} else {
			v.moneyFields(c, key)
		}
		if !key {
			widgets.Paragraph(c, "各周期的金额和 Token 预算同时生效。周预算每周一重置。")
		}
		if old := target.current(v.period, v.currency == "tokens"); old != nil {
			remove := "移除当前预算"
			if key {
				remove = "移除消费上限"
			}
			widgets.Rule(c)
			widgets.SheetLink(c, remove, limitLabel(*old), func() {
				name := target.name
				if key {
					name += " " + target.masked
				}
				d.Host.Confirm(remove, "移除 "+name+" 的"+limitLabel(*old)+" 限制。", "移除", func() error {
					return target.save(d.Ctx, old.Period, old.IsTokens(), nil)
				})
			})
		}
	}
	return s
}

func (v *spendDraft) moneyFields(c *ui.Context, key bool) {
	widgets.Row(c, 54).Gap(14).Children(func() {
		widgets.Label(c, "金额上限", 14, widgets.Body)
		widgets.Flex(widgets.SearchField(c, "金额上限", &v.amount, "例如 25.50")).Label(i18n.T("输入金额上限")).Height(36).PaddingX(10)
		widgets.ChoiceBar(c, "币种", v.currency, []widgets.NamedValue{{Value: "usd", Name: "美元"}, {Value: "cny", Name: "人民币"}}, false, func(unit string) { v.currency = unit }).PaddingX(0)
	})
	if v.currency == "cny" {
		widgets.Paragraph(c, "网关按保存时的汇率换算为美元。")
	}
	if key && v.period == provider.SpendMonth {
		widgets.SheetSwitch(c, "自定义每月重置时间", v.custom, false, func(on bool) { v.custom = on })
		widgets.Rule(c)
		if v.custom {
			widgets.Row(c, 90).Gap(12).Children(func() {
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "重置日", "1 – 31", &v.day) })
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "时间", "09:30", &v.clock) })
				ui.Column(c).Width(226).Children(func() { widgets.Input(c, "时区", "留空跟随设置", &v.zone) })
			})
		}
	}
	if key && v.period == provider.SpendTotal {
		widgets.Paragraph(c, "累计上限从首次设置时起算，调整金额会保留起算时间。")
	}
	scope := "该供应商"
	if key {
		scope = "这把密钥"
	}
	widgets.Paragraph(c, "网关按本机记录和已知模型价格估算费用。达到上限后跳过"+scope+"，已开始的请求仍会完成。")
}
