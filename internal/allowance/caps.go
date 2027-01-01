package allowance

import (
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// CapTarget keeps a stable login ID or key fingerprint from the card
// snapshot, never the provider's credentials or a key's display name.
type CapTarget struct {
	ID, Ref string
	Key     bool
}

// Match Magpie's quota_pin.go. Anonymous cards can only be associated
// with a single account. A key label alone isn't a unique identifier.
func capTarget(q provider.SubscriptionQuota, refs []provider.AccountRef) (CapTarget, bool) {
	if q.From != "" || q.GatewayKey != nil || q.Provider == "" {
		return CapTarget{}, false
	}
	var match CapTarget
	for _, r := range refs {
		if r.ID == "" {
			continue
		}
		ref := r.User
		switch {
		case q.Key != "":
			if !r.Key || q.Key != r.ID {
				continue
			}
		case strings.TrimSpace(q.User) != "":
			if r.Key || !strings.EqualFold(strings.TrimSpace(q.User), r.User) {
				continue
			}
		case len(refs) != 1:
			return CapTarget{}, false
		}
		if match.ID != "" {
			return CapTarget{}, false
		}
		if r.Key {
			ref = r.ID
		}
		match = CapTarget{ID: r.ID, Ref: ref, Key: r.Key}
	}
	return match, match.ID != "" && match.Ref != ""
}

func capTargets(cards []provider.SubscriptionQuota, providers []provider.Provider) map[string]CapTarget {
	eligible := make(map[string]*provider.Provider)
	for i := range providers {
		p := &providers[i]
		if !p.Forgot && p.TakesUsageCap() {
			eligible[p.ID] = p
		}
	}
	refs := make(map[string][]provider.AccountRef)
	out := make(map[string]CapTarget)
	for _, q := range cards {
		p := eligible[q.Provider]
		if p == nil || q.From != "" || q.GatewayKey != nil {
			continue
		}
		if _, found := refs[p.ID]; !found {
			refs[p.ID] = p.AccountIDs()
		}
		if target, ok := capTarget(q, refs[p.ID]); ok {
			out[CardID(q)] = target
		}
	}
	return out
}

// Current rechecks the association before opening a form and writing it.
// Replacing even a sole unnamed key must invalidate the old card.
func (t CapTarget) Current(q provider.SubscriptionQuota) (*provider.Provider, bool) {
	p, err := provider.Find(q.Provider)
	if err != nil || provider.FileError() != nil || p.ID != q.Provider || p.Forgot || !p.TakesUsageCap() {
		return nil, false
	}
	target, ok := capTarget(q, p.AccountIDs())
	if !ok || target != t {
		return nil, false
	}
	return p, true
}
