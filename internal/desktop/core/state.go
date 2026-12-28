package core

import (
	"context"
	"net/url"
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func PublicEndpoint(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

type ProviderNames interface {
	ProviderName(id string) string
}

// Runtime holds state shared across pages of a single window. A feature's
// own filters, pending work and selection belong to its controller.
type Runtime struct {
	Ctx            context.Context
	Win            *mygo.Window
	Preview        map[usage.Period]*stats.Page
	Index          *stats.Index
	Page           *stats.Page
	Query          stats.Query
	CancelRead     context.CancelFunc
	Reading        bool
	Refreshing     bool
	ReadError      string
	RefreshError   string
	Quotas         []provider.SubscriptionQuota
	Section        string
	Tab            string
	Night          bool
	Foreground     bool
	ContentWidth   float32
	Sub            string
	Previous       []Location
	Next           []Location
	Notice         string
	Expires        time.Time
	Clients        usageClients
	Picker         widgets.UsagePicker
	Options        usagePreferences
	Saving         bool
	Running        *LocalGateway
	ProviderMenu   Collection
	GroupMenu      Collection
	ProviderTab    string
	Dialog         *Sheet
	SettingsFilter string
}
