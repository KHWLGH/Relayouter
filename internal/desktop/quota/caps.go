package quota

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type capSettings struct {
	provider.WindowCaps
	fallback, stop, careful bool
}

type capPanel struct {
	target allowance.CapTarget
	card   provider.SubscriptionQuota
	name   string
	saved  capSettings
}

func (p *capPanel) read() (capSettings, error) {
	vendor, ok := p.target.Current(p.card)
	if !ok {
		return capSettings{}, core.ErrChanged
	}
	return capSettings{
		WindowCaps: vendor.CapsOf(p.target.Ref),
		fallback:   len(vendor.Fallback) != 0, stop: vendor.CapStop, careful: vendor.CapCareful,
	}, nil
}

func (a capSettings) same(b capSettings) bool {
	return slices.Equal(a.Models, b.Models) && a.All == b.All && maps.Equal(a.Windows, b.Windows) && maps.Equal(a.Permille, b.Permille) &&
		maps.Equal(a.Amounts, b.Amounts) && maps.Equal(a.Paces, b.Paces) &&
		a.fallback == b.fallback && a.stop == b.stop && a.careful == b.careful
}

// An empty CapID is reserved for the account default. Window IDs come
// from WithCappedList and can include the pool, unlike the display name.
func (p *capPanel) windows() []provider.QuotaWindow {
	var windows []provider.QuotaWindow
	seen := make(map[string]bool)
	for _, w := range p.card.Windows {
		if !w.Capped || w.CapID == "" || w.Unlimited || w.Text || w.ModelsOff || w.Balance != nil || seen[w.CapID] {
			continue
		}
		if w.OwnCap && w.Limit <= 0 && p.saved.Window(w.CapID) == 0 && p.saved.Amounts[w.CapID] == 0 && !p.saved.Paced(w.CapID) {
			continue
		}
		seen[w.CapID] = true
		windows = append(windows, w)
	}
	return windows
}

const (
	followCap = "follow"
	noCap     = "none"
	shareCap  = "share"
	amountCap = "amount"
)

type capRule struct {
	mode string
	n    float64
}

func (s capSettings) rule(w provider.QuotaWindow) capRule {
	if w.CapID == "" {
		if s.All > 0 {
			return capRule{shareCap, s.All}
		}
		return capRule{mode: noCap}
	}
	if amount := s.Amounts[w.CapID]; amount > 0 {
		return capRule{amountCap, amount}
	}
	switch share := s.Window(w.CapID); {
	case share == 100:
		return capRule{mode: noCap}
	case share > 0:
		return capRule{shareCap, share}
	case w.OwnCap:
		return capRule{mode: noCap}
	}
	return capRule{mode: followCap}
}

func (r capRule) effective(w provider.QuotaWindow, account float64) float64 {
	switch r.mode {
	case shareCap:
		return r.n
	case noCap:
		return 0
	case amountCap:
		if w.Limit > 0 {
			return r.n / w.Limit * 100
		}
	}
	if w.OwnCap {
		return 0
	}
	return account
}

func (r capRule) reached(w provider.QuotaWindow, account float64, now time.Time) bool {
	if w.ResetsAt != nil && !w.ResetsAt.After(now) {
		return false
	}
	if r.mode == amountCap && w.Limit > 0 {
		return w.Amount >= r.n
	}
	share := r.effective(w, account)
	return share > 0 && w.Used >= share
}

func (r capRule) label(unit string) string {
	switch r.mode {
	case followCap:
		return "跟随账号"
	case shareCap:
		return provider.FormatCap(r.n) + "%"
	case amountCap:
		return strings.TrimSpace(capAmount(r.n) + " " + unit)
	}
	return "不限制"
}

func capAmount(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func parseCapRule(w provider.QuotaWindow, mode, share, amount string) (capRule, string) {
	switch mode {
	case noCap:
		return capRule{mode: mode}, ""
	case followCap:
		if w.CapID != "" && !w.OwnCap {
			return capRule{mode: mode}, ""
		}
	case shareCap:
		n, err := provider.ParseCap(share)
		if err != nil || !provider.CapOK(n) {
			return capRule{}, "请输入 0.1% 至 99.9% 的比例，最多一位小数。"
		}
		return capRule{mode, n}, ""
	case amountCap:
		if w.CapID == "" || w.Limit <= 0 || w.Unit == "" {
			return capRule{}, "缺少此窗口的总量或单位，请改用比例。"
		}
		text := strings.TrimSpace(amount)
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || strings.Trim(text, "0123456789.") != "" || n <= 0 || math.IsInf(n, 0) || math.IsNaN(n) {
			return capRule{}, "请输入大于 0 的数量，使用小数点，不加单位。"
		}
		return capRule{mode, n}, ""
	}
	return capRule{}, "请选择适用于此窗口的分流方式。"
}

// Use one Magpie setter per submission. Its window setters clear the
// mutually exclusive amount/share while preserving sibling rules and pace.
func (p *capPanel) save(ctx context.Context, w provider.QuotaWindow, next capRule) (capSettings, error) {
	before, err := p.read()
	if err != nil || !before.same(p.saved) {
		return capSettings{}, core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return capSettings{}, err
	}
	if before.rule(w) == next {
		return before, nil
	}
	id, ref := p.card.Provider, p.target.Ref
	switch {
	case w.CapID == "":
		err = provider.SetAccountCap(id, ref, next.n)
	case next.mode == amountCap:
		err = provider.SetWindowAmount(id, ref, []string{w.CapID}, next.n)
	default:
		share := next.n
		if next.mode == noCap && !w.OwnCap {
			share = 100
		}
		err = provider.SetWindowCap(id, ref, w.CapID, share)
	}
	if err != nil {
		// Provider errors may carry an account name or key label.
		return capSettings{}, errors.New("无法保存分流上限，请刷新额度后重新打开。")
	}
	return p.read()
}
