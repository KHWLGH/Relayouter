package main

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"

	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Only the presentation layer uses these choices. Budgets, prices, index
// records and CSV amounts retain their own units. Background readers may
// format a label while the window adopts updated preferences.
type displayUnits struct {
	chinese, totalCNY, byProvider bool
	yuan                          map[string]bool
	rate                          fx.Rate
}

var usageUnits atomic.Pointer[displayUnits]

func readUnits(s *settings.Settings) *displayUnits {
	u := &displayUnits{chinese: s.ChineseUnits, totalCNY: s.TotalCostIn() == "cny", byProvider: s.Currency == settings.CurrencyByProvider}
	if u.byProvider {
		u.yuan = provider.YuanPricedSet()
	}
	if u.totalCNY || len(u.yuan) > 0 {
		u.rate = fx.Soon()
	}
	return u
}

func (d *desktop) applyUnits(u *displayUnits) {
	usageUnits.Store(u)
	if u.rate.CNYPerUSD == 0 || !u.rate.Stale() || d.win == nil {
		return
	}
	// Soon has already started the fetch. Redraw on a new observation
	// without waiting for the next quota refresh or changing newer settings.
	go func() {
		fx.Settle()
		if d.ctx.Err() != nil || usageUnits.Load() != u {
			return
		}
		updated := *u
		updated.rate = fx.Soon()
		if updated.rate.At.After(u.rate.At) && usageUnits.CompareAndSwap(u, &updated) {
			d.win.Invalidate()
		}
	}()
}

func (u *displayUnits) convert(usd float64, vendor string) (string, float64) {
	if u == nil {
		return "$", usd
	}
	yuan := u.totalCNY
	if u.byProvider && vendor != "" && !strings.Contains(vendor, usage.PickSep) {
		yuan = u.yuan[vendor]
	}
	if yuan && u.rate.CNYPerUSD > 0 {
		return "¥", usd * u.rate.CNYPerUSD
	}
	return "$", usd
}

func money(usd float64, vendor string, decimals int) string {
	units := usageUnits.Load()
	sign, value := units.convert(usd, vendor)
	if decimals < 0 {
		decimals = 2
		if value >= 10000 || value >= 1000 && (units == nil || !units.chinese) {
			return sign + shortNum(int(math.Round(value)))
		}
		if value > 0 && value < .01 {
			decimals = 4
		}
	}
	return fmt.Sprintf("%s%.*f", sign, decimals, value)
}

func rankedVendor(provider string, key stats.RankPick) string {
	switch key.By {
	case "modelAt":
		return key.Provider
	case "provider":
		return key.ID
	}
	return provider
}

func estimatedCost(cost float64, unpriced bool, vendor string) string {
	if unpriced && cost == 0 {
		return "—"
	}
	value := money(cost, vendor, -1)
	if unpriced {
		value += "+"
	}
	return value
}

func costDetails(usd float64, vendor string) string {
	u := usageUnits.Load()
	sign, value := u.convert(usd, vendor)
	if sign == "$" {
		return fmt.Sprintf("已计价 $%.5f", usd)
	}
	source := "离线参考汇率"
	if !u.rate.At.IsZero() {
		source = u.rate.At.Local().Format("01/02 15:04")
		if u.rate.Stale() {
			source += " 缓存"
		}
	}
	return fmt.Sprintf("已计价 ¥%.5f · $%.5f\n1 USD ≈ %.4f CNY · %s", value, usd, u.rate.CNYPerUSD, source)
}
