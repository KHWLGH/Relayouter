package connections

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type keyBalance struct {
	info      ProviderInfo
	key       provider.KeyInfo
	before    provider.OwnBalance
	estimate  provider.BalanceEstimate
	exists    bool
	available bool
}

// A relay can acquire a balance endpoint after just one key was calibrated.
// Keep that key's saved estimate accessible for removal.
func (p ProviderInfo) showKeyBalance(id string) bool {
	_, saved := p.savedBalances[strings.ToLower(id)]
	return p.OwnBalance || saved
}

func readKeyBalance(p ProviderInfo, key provider.KeyInfo) (*keyBalance, error) {
	live, err := currentKey(p, key)
	if err != nil {
		return nil, err
	}
	b := &keyBalance{info: p, key: key, available: live.TakesOwnBalance()}
	b.before, b.exists = live.KeyOwnBalance(key.ID)
	if !b.available && !b.exists {
		return nil, errors.New("此密钥使用供应商的余额接口")
	}
	if b.exists {
		b.estimate, _ = live.OwnBalanceEstimate(key.ID)
	}
	return b, nil
}

// Each action uses one Magpie write. A schedule change never restarts the
// amount's clock, and calibrating the amount preserves same-currency grants.
func (b *keyBalance) update(ctx context.Context, edit func(id, key string) error) (string, error) {
	live, err := currentKey(b.info, b.key)
	if err != nil {
		return "", err
	}
	was, ok := live.KeyOwnBalance(b.key.ID)
	if ok != b.exists || !reflect.DeepEqual(was, b.before) || live.TakesOwnBalance() != b.available {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := edit(b.info.ID, b.key.ID); err != nil {
		return "", err
	}
	return "已更新手动余额", nil
}

type balanceEdit struct {
	tab, amount, currency string
	every, weekday, day   string
	grant                 string
	until                 time.Time
}

func (b *keyBalance) draft() balanceEdit {
	_, currency := b.before.Amount()
	v := balanceEdit{tab: "校准金额", currency: currency, day: "1", weekday: "1", until: time.Now().AddDate(0, 0, 30)}
	if r := b.before.Refill; r != nil {
		v.every = r.Every
		if r.Every == provider.RefillMonth {
			v.day = strconv.Itoa(r.Day)
		} else if r.Every == provider.RefillWeek {
			v.weekday = strconv.Itoa(r.Day)
		}
	}
	return v
}

func (v balanceEdit) refill() (*provider.Refill, error) {
	switch v.every {
	case "":
		return nil, nil
	case provider.RefillDay:
		return provider.ParseRefill("daily")
	case provider.RefillWeek:
		return provider.ParseRefill("weekly:" + v.weekday)
	case provider.RefillMonth:
		if day := strings.TrimSpace(v.day); day != "" {
			if r, err := provider.ParseRefill("monthly:" + day); err == nil {
				return r, nil
			}
		}
	}
	return nil, errors.New("请填写 1 至 31 之间的重置日")
}

func (v balanceEdit) save(ctx context.Context, b *keyBalance) (string, error) {
	if !b.available {
		return "", core.ErrChanged
	}
	return b.update(ctx, func(id, key string) error {
		switch v.tab {
		case "重置周期":
			r, err := v.refill()
			if err != nil {
				return err
			}
			return provider.SetKeyBalanceRefill(id, key, r)
		case "限时赠款":
			x, err := provider.ParseExpiring(v.grant + "@" + v.until.Format(time.DateOnly))
			if err != nil || x == nil {
				return fmt.Errorf("赠款金额应大于 0，最多 %d", provider.MaxOwnBalance)
			}
			if ends, ok := x.End(time.Local); !ok || !ends.After(time.Now()) {
				return errors.New("赠款的最后使用日应为今天或之后的日期")
			}
			return provider.AddKeyExpiring(id, key, *x)
		case "校准金额":
			amount, err := provider.ParseOwnBalance(strings.TrimSpace(v.amount) + " " + v.currency)
			if err != nil || amount == nil {
				return fmt.Errorf("请输入有效金额，绝对值最多 %d", provider.MaxOwnBalance)
			}
			if !b.exists {
				amount.Refill, err = v.refill()
				if err != nil {
					return err
				}
			}
			return provider.SetKeyOwnBalance(id, key, amount)
		default:
			return core.ErrChanged
		}
	})
}

func (d *Manager) editKeyBalance(p ProviderInfo, key provider.KeyInfo) {
	d.Host.Prepare("手动余额", func(ctx context.Context) (*core.Sheet, error) {
		b, err := readKeyBalance(p, key)
		if err != nil {
			return nil, err
		}
		return d.keyBalanceSheet(b), ctx.Err()
	})
}

func (d *Manager) keyBalanceSheet(b *keyBalance) *core.Sheet {
	v := b.draft()
	s := &core.Sheet{Title: "手动余额", Submit: "保存", Transient: true, Back: true}
	s.Success = d.balanceSaved(b.info.ID, false)
	if b.available {
		s.Apply = func(ctx context.Context) (string, error) { return v.save(ctx, b) }
	}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, b.info.Name, widgets.Fallback(b.key.Name, b.key.Masked))
		widgets.Rule(c)
		if b.exists {
			b.reading(c)
		}
		if !b.available {
			widgets.Paragraph(c, "当前使用供应商的余额读数，已录入的金额留作备用。")
		} else {
			if b.exists {
				widgets.Row(c, 48).Children(func() {
					widgets.ChoiceBar(c, "余额操作", v.tab, widgets.Values([]string{"校准金额", "重置周期", "限时赠款"}), false, func(tab string) {
						v.tab, s.Issue = tab, ""
					})
				})
			}
			switch v.tab {
			case "校准金额":
				widgets.Row(c, 46).Gap(8).Children(func() {
					widgets.Flex(widgets.Label(c, "余额币种", 14, widgets.Body))
					widgets.SheetChoices(c, "余额币种", v.currency, []widgets.NamedValue{{Value: "usd", Name: "美元"}, {Value: "cny", Name: "人民币"}}, func(currency string) { v.currency = currency })
				})
				widgets.Input(c, "基础余额", "不含限时赠款", &v.amount).Label(i18n.T("输入基础余额")).MarginBottom(8)
				if !b.exists {
					v.schedule(c)
				}
				if _, old := b.before.Amount(); len(b.before.Expiring) > 0 && old != v.currency {
					widgets.Paragraph(c, "切换币种会清除原币种的限时赠款。")
				}
				widgets.Paragraph(c, "保存后按这把密钥的用量和模型价格估算支出。能读取供应商余额时优先使用该读数。")
			case "重置周期":
				v.schedule(c)
				widgets.Paragraph(c, "按本机时间在当天零点恢复基础余额。月份较短时，月末重置。")
			case "限时赠款":
				d.grants(c, b, &v)
			}
		}
		if b.exists {
			widgets.SheetLink(c, "移除手动余额", "同时移除重置周期与赠款", func() {
				d.removeBalance(b, nil)
			})
		}
	}
	return s
}

func (b *keyBalance) reading(c *ui.Context) {
	e := b.estimate
	sign := "$"
	if b.before.CNY != nil {
		sign = "¥"
	}
	left := "等待汇率"
	if e.SpentUnknown {
		left = "用量记录不完整"
	} else if e.Left != nil {
		left = allowance.EstimateText(*e.Left, e.Currency)
	}
	widgets.KeyValue(c, "当前估算", left)
	if e.SpentUnknown {
		widgets.KeyValue(c, "基础余额", fmt.Sprintf("%s%.2f", sign, e.Set))
	} else {
		widgets.KeyValue(c, "基础余额 / 已消费", fmt.Sprintf("%s%.2f   /   $%.4f", sign, e.Set, e.Spent))
	}
	widgets.KeyValue(c, "起算时间", e.From.Local().Format("2006/01/02 15:04"))
	if e.Next != nil {
		widgets.KeyValue(c, "下次重置", e.Next.Local().Format("2006/01/02 15:04"))
	}
	widgets.Rule(c)
}

func (v *balanceEdit) schedule(c *ui.Context) {
	options := []widgets.NamedValue{{Name: "不重置"}, {Value: provider.RefillDay, Name: "每天"}, {Value: provider.RefillWeek, Name: "每周"}, {Value: provider.RefillMonth, Name: "每月"}}
	widgets.Row(c, 46).Gap(7).Children(func() {
		widgets.Flex(widgets.Label(c, "自动重置", 14, widgets.Body))
		widgets.SheetChoices(c, "自动重置", v.every, options, func(every string) { v.every = every })
	})
	switch v.every {
	case provider.RefillMonth:
		widgets.Input(c, "每月重置日", "1 – 31", &v.day).Label(i18n.T("每月重置日")).MarginBottom(10)
	case provider.RefillWeek:
		var days []widgets.NamedValue
		for i, name := range []string{"一", "二", "三", "四", "五", "六", "日"} {
			days = append(days, widgets.NamedValue{Value: strconv.Itoa(i + 1), Name: name})
		}
		widgets.Row(c, 46).Gap(7).Children(func() {
			widgets.Flex(widgets.Label(c, "每周重置日", 14, widgets.Body))
			widgets.SheetChoices(c, "每周重置日", v.weekday, days, func(day string) { v.weekday = day })
		})
	}
}

func (d *Manager) grants(c *ui.Context, b *keyBalance, v *balanceEdit) {
	widgets.Input(c, "添加赠款", "与基础余额同币种", &v.grant).Label(i18n.T("添加赠款"))
	widgets.Row(c, 52).Gap(8).Children(func() {
		widgets.Flex(widgets.Label(c, "最后使用日", 14, widgets.Body))
		ui.DateInput(c.Key("赠款到期"), &v.until).Label(i18n.T("最后使用日")).Width(164).Height(33)
	})
	widgets.Paragraph(c, "优先抵扣先到期的赠款，剩余部分再从基础余额扣除。")
	for i, grant := range b.before.Expiring {
		widgets.Row(c.Key(strconv.Itoa(i)), 38).Gap(8).Children(func() {
			widgets.Label(c, grant.Until, 13, widgets.Body)
			ui.Spacer(c)
			widgets.Label(c, i18n.F("赠款 %.2f", grant.Amount), 14, widgets.Ink)
			widgets.Button(c, "移除", false, func() { d.removeBalance(b, &grant) })
		})
	}
}

func (d *Manager) removeBalance(b *keyBalance, grant *provider.Expiring) {
	title, note := "移除手动余额", "移除该密钥的手动余额、自动重置周期和全部限时赠款。"
	if grant != nil {
		title, note = "移除赠款", i18n.F("移除 %s 到期的 %.2f 赠款。", grant.Until, grant.Amount)
	}
	d.Host.PromptSheet(&core.Sheet{Title: title, Submit: "移除", Transient: true,
		Body: func(c *ui.Context) { widgets.Paragraph(c, note) },
		Apply: func(ctx context.Context) (string, error) {
			return b.update(ctx, func(id, key string) error {
				if grant != nil {
					return provider.RemoveKeyExpiring(id, key, *grant)
				}
				return provider.SetKeyOwnBalance(id, key, nil)
			})
		}, Success: d.balanceSaved(b.info.ID, false)})
}
