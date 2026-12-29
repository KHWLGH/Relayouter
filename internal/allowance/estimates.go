package allowance

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Magpie persists vendor readings but keeps manual estimates only in
// memory after a full read. A cold start or single-provider refresh still
// needs those cards, without asking other vendors to populate the cache.
func withEstimates(cards []provider.SubscriptionQuota, providers []provider.Provider, now time.Time) []provider.SubscriptionQuota {
	for _, p := range providers {
		if p.Off || p.Hidden || len(p.KeyOwnBalances) == 0 || !p.TakesOwnBalance() {
			continue
		}
		keys := slices.DeleteFunc(p.KeyList(), func(k provider.KeyInfo) bool { return !k.On })
		for _, key := range keys {
			if _, ok := p.KeyOwnBalance(key.ID); !ok {
				continue
			}
			id, user := "", ""
			if len(keys) > 1 {
				id, user = key.ID, key.Shown()
			}
			i := slices.IndexFunc(cards, func(q provider.SubscriptionQuota) bool {
				return q.From == "" && q.Kind == "balance" && q.Provider == p.ID && q.Key == id
			})
			if i >= 0 && cards[i].Estimate == nil {
				// A relay can start reporting its own balance later.
				continue
			}
			e, ok := p.OwnBalanceEstimate(key.ID)
			if !ok {
				continue
			}
			q := provider.SubscriptionQuota{
				Kind: "balance", Provider: p.ID, Name: p.Shown(), Icon: p.Icon,
				Key: id, User: user, ReadAt: &now, Estimate: &e,
			}
			switch {
			case e.SpentUnknown:
				q.Error = "用量记录不完整，暂时无法估算余额"
			case e.Left == nil:
				q.Error = "等待美元兑人民币汇率"
			default:
				q.Balance = EstimateText(*e.Left, e.Currency)
				for _, grant := range e.Expiring {
					if grant.Left != nil && *grant.Left > 0 {
						q.BalanceSplit = append(q.BalanceSplit, provider.BalancePart{
							Text: EstimateText(*grant.Left, e.Currency), Expires: &grant.Ends,
						})
					}
				}
			}
			if i < 0 {
				cards = append(cards, q)
				continue
			}
			q.BalanceTrend = cards[i].BalanceTrend
			cards[i] = q
		}
	}
	return cards
}

func EstimateText(amount float64, currency string) string {
	prefix := "≈$"
	if currency == "cny" {
		prefix = "≈¥"
	}
	if math.Abs(amount) < 0.005 {
		amount = 0
	}
	return prefix + strconv.FormatFloat(amount, 'f', 2, 64)
}
