package connections

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Each provider has independent money and token budgets per period. A key
// has just one spend cap, even when the user changes its period.
type spendLimits struct {
	id, name, host string
	key, masked    string
	limits         []provider.SpendCap
}

func readSpendLimits(id, key string) (spendLimits, error) {
	p, err := provider.Find(id)
	if err != nil {
		return spendLimits{}, err
	}
	if p.ID != id || p.Account != nil || p.Hidden || p.Forgot {
		return spendLimits{}, core.ErrChanged
	}
	out := spendLimits{id: id, name: p.Shown(), host: p.Host(), key: key}
	if key == "" {
		out.limits = p.BudgetsOn()
		return out, nil
	}
	for _, k := range p.KeyList() {
		if k.ID == key {
			out.masked = k.Masked
			if limit, ok := p.KeySpendCap(k.ID); ok {
				out.limits = []provider.SpendCap{limit}
			}
			return out, nil
		}
	}
	return spendLimits{}, core.ErrChanged
}

func (s spendLimits) current(period string, tokens bool) *provider.SpendCap {
	for i := range s.limits {
		v := &s.limits[i]
		if s.key != "" || v.Period == period && v.IsTokens() == tokens {
			return v
		}
	}
	return nil
}

func (s spendLimits) save(ctx context.Context, period string, tokens bool, next *provider.SpendCap) error {
	if next != nil && next.CNY != nil {
		// A first launch in USD may have no exchange rate yet. Resolve it
		// before rechecking the editor, without using a display fallback.
		read, cancel := context.WithTimeout(ctx, 8*time.Second)
		rate := fx.Get(read)
		cancel()
		if rate.At.IsZero() {
			return errors.New("暂时没有美元兑人民币汇率，请稍后重试或使用美元")
		}
	}
	live, err := readSpendLimits(s.id, s.key)
	if err != nil {
		return err
	}
	// Changes to a different period or kind of budget are independent.
	if live.host != s.host || live.name != s.name || live.masked != s.masked ||
		!reflect.DeepEqual(live.current(period, tokens), s.current(period, tokens)) {
		return core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	switch {
	case s.key != "":
		return provider.SetKeySpendCap(s.id, s.key, next)
	case tokens:
		return provider.SetTokenBudget(s.id, period, next)
	default:
		return provider.SetBudget(s.id, period, next)
	}
}

type spendDraft struct {
	period, currency, amount string
	cacheReads, custom       bool
	day, clock, zone         string
}

func (s spendLimits) draft(period string, tokens bool) spendDraft {
	if period == "" {
		period = provider.SpendDay
		if len(s.limits) > 0 {
			period, tokens = s.limits[0].Period, s.limits[0].IsTokens()
		}
	}
	v := spendDraft{period: period, currency: "usd", day: "1", clock: "00:00"}
	if tokens {
		v.currency = "tokens"
	}
	if c := s.current(period, tokens); c != nil {
		v.period = c.Period
		if c.IsTokens() {
			v.amount, v.cacheReads = strconv.FormatInt(c.Tokens, 10), c.CacheReads
		} else {
			amount, currency := c.Amount()
			v.amount, v.currency = strconv.FormatFloat(amount, 'f', -1, 64), currency
		}
		if r := c.Monthly; r != nil {
			v.custom, v.day, v.zone = true, strconv.Itoa(r.Day), r.Zone
			v.clock = fmt.Sprintf("%02d:%02d", r.Hour, r.Minute)
		}
	}
	return v
}

func (v spendDraft) parse(key bool) (*provider.SpendCap, error) {
	if !key && v.currency == "tokens" {
		c, err := provider.ParseTokenBudget(v.period, v.amount, v.cacheReads)
		if err != nil || c == nil {
			return nil, errors.New("请输入有效的 Token 数量，例如 500K 或 1.5M")
		}
		return c, nil
	}
	if v.currency != "usd" && v.currency != "cny" {
		return nil, errors.New("请选择美元或人民币")
	}
	value := strings.TrimSpace(v.amount) + " " + v.currency
	var c *provider.SpendCap
	var err error
	if key {
		c, err = provider.ParseSpendCap(value, v.period)
	} else {
		c, err = provider.ParseBudget(v.period, value)
	}
	if err != nil || c == nil {
		return nil, fmt.Errorf("请输入大于 0 且不超过 %d 的金额", provider.MaxSpendCap)
	}
	if key && v.period == provider.SpendMonth && v.custom {
		day, err := strconv.Atoi(strings.TrimSpace(v.day))
		if err != nil || day < 1 || day > 31 {
			return nil, errors.New("每月重置日应为 1 至 31 之间的整数")
		}
		at, err := time.Parse("15:04", strings.TrimSpace(v.clock))
		if err != nil {
			return nil, errors.New("请用 24 小时制填写时间，例如 09:30")
		}
		c.Monthly = &provider.SpendMonthlyReset{Day: day, Hour: at.Hour(), Minute: at.Minute(), Zone: strings.TrimSpace(v.zone)}
		if err := c.Monthly.Check("密钥上限"); err != nil {
			return nil, errors.New("请填写有效时区，例如 Asia/Shanghai，或留空跟随设置")
		}
	}
	return c, nil
}
