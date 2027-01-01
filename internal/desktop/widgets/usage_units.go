package widgets

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Only the presentation layer uses these choices. Budgets, prices, index
// records and CSV amounts retain their own units. Background readers may
// format a label while the window adopts updated preferences.
type DisplayUnits struct {
	Chinese, totalCNY, trayCNY, ByProvider bool
	Yuan                                   map[string]bool
	Rate                                   fx.Rate
	zone                                   *time.Location
}

var UsageUnits atomic.Pointer[DisplayUnits]

// A shifted reporting day changes buckets only. Clock labels always show
// the time in the configured zone, including each date's DST offset.
func DisplayZone() *time.Location {
	if u := UsageUnits.Load(); u != nil && u.zone != nil {
		return u.zone
	}
	return time.Local
}

func ReadUnits(s *settings.Settings) *DisplayUnits {
	u := &DisplayUnits{Chinese: s.ChineseUnits, totalCNY: s.TotalCostIn() == "cny", ByProvider: s.Currency == settings.CurrencyByProvider, zone: s.Location()}
	if u.ByProvider {
		u.Yuan = provider.YuanPricedSet()
	}
	u.trayCNY = u.totalCNY
	if u.totalCNY || len(u.Yuan) > 0 {
		u.Rate = fx.Soon()
	}
	return u
}

// Apply the current local override just before publishing a background
// reader's result. The empty choice follows the shared total currency.
func (u *DisplayUnits) SetTrayCurrency(currency string) {
	u.trayCNY = currency == "cny" || currency == "" && u.totalCNY
	if u.trayCNY && u.Rate.CNYPerUSD == 0 {
		u.Rate = fx.Soon()
	}
}

func (u *DisplayUnits) convert(usd float64, vendor string) (string, float64) {
	if u == nil {
		return "$", usd
	}
	yuan := u.totalCNY
	if u.ByProvider && vendor != "" && !strings.Contains(vendor, usage.PickSep) {
		yuan = u.Yuan[vendor]
	}
	if yuan && u.Rate.CNYPerUSD > 0 {
		return "¥", usd * u.Rate.CNYPerUSD
	}
	return "$", usd
}

func Money(usd float64, vendor string, decimals int) string {
	units := UsageUnits.Load()
	sign, value := units.convert(usd, vendor)
	return formatMoney(units, sign, value, decimals)
}

func formatMoney(units *DisplayUnits, sign string, value float64, decimals int) string {
	if decimals < 0 {
		decimals = 2
		if value >= 10000 || value >= 1000 && (units == nil || !units.Chinese) {
			return sign + ShortNum(int(math.Round(value)))
		}
		if value > 0 && value < .01 {
			decimals = 4
		}
	}
	return fmt.Sprintf("%s%.*f", sign, decimals, value)
}

func RankedVendor(provider string, key stats.RankPick) string {
	switch key.By {
	case "modelAt":
		return key.Provider
	case "provider":
		return key.ID
	}
	return provider
}

func EstimatedCost(cost float64, unpriced bool, vendor string) string {
	return estimate(cost, unpriced, Money(cost, vendor, -1))
}

func TrayCost(cost float64, unpriced bool) string {
	u := UsageUnits.Load()
	sign, value := "$", cost
	if u != nil && u.trayCNY && u.Rate.CNYPerUSD > 0 {
		sign, value = "¥", cost*u.Rate.CNYPerUSD
	}
	return estimate(cost, unpriced, formatMoney(u, sign, value, -1))
}

func estimate(cost float64, unpriced bool, value string) string {
	if unpriced && cost == 0 {
		return "—"
	}
	if unpriced {
		value += "+"
	}
	return value
}

func CostDetails(usd float64, vendor string) string {
	u := UsageUnits.Load()
	sign, value := u.convert(usd, vendor)
	if sign == "$" {
		return i18n.F("已计价 $%.5f", usd)
	}
	source := "离线参考汇率"
	if !u.Rate.At.IsZero() {
		source = u.Rate.At.Local().Format("01/02 15:04")
		if u.Rate.Stale() {
			source += " 缓存"
		}
	}
	return i18n.F("已计价 ¥%.5f（$%.5f）\n1 USD ≈ %.4f CNY  %s", value, usd, u.Rate.CNYPerUSD, i18n.T(source))
}
