package core

type Prefs struct {
	Updates                    UpdatePrefs
	Network                    NetworkPrefs
	Night, Compact             bool
	QuitOnClose, ManualGateway bool
	GatewayMigrated            bool
	AllowCodexRestart          bool
	PauseResourceSync          bool
	ExpandRail                 bool `json:",omitempty"` // Legacy wide sidebar preference.
	Width, Height, Zoom        int
	Usage                      usagePreferences
}

type NetworkPrefs struct {
	Prices, Region, DisableFX bool
}

type UpdatePrefs struct {
	Manual, AutoInstall bool
	Channel, Skipped    string
	LastCheck, RemindAt int64
}

// These are presentation choices. Session names, paths, filters and
// request content stay in memory and are never part of window.json.
type usagePreferences struct {
	LastTab, RefreshEvery, SessionChart     string
	RequestChart, RequestMetric             string
	RequestSplit, TrendMetric               string
	ShareKind, ShareMetric                  string
	TrendLines                              bool
	QuotaModeChosen, QuotaBasisChosen       bool
	WithCache, Through, Lines               bool
	SaidOnly, TypedOnly, GroupByFolder      bool
	PinnedRanges                            []string
	LastRange                               string
	Sorts                                   map[string]string
	Folded                                  map[string]bool
	QuotaRange                              string
	QuotaTable, QuotaUsed, RevealAccounts   bool
	HiddenCards, HiddenAgents, CardOrder    []string
	LayoutChosen                            bool
	HiddenWindows                           []string
	Bound                                   map[string]string
	TableOpen                               map[string]bool
	FoldCards                               bool
	CardFolds                               map[string]bool
	FoldProviders                           map[string]bool
	ExpandQuota                             bool
	ContextMap                              bool
	SessionRange, ContextRange              string
	SessionList                             bool
	SessionMetric, SessionTop, SessionShape string
}
