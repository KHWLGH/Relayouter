package history

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Host interface {
	core.DialogHost
	Back(forward bool)
	FetchSection(force bool)
	InvalidateSettings()
	InvalidateUsage()
	ModelPrice(model string)
	OpenSessionContext(s *sessionstats.LocalConversation)
	OpenSessionCache(hash, title string)
	PricePicker(c *ui.Context, anchor ui.Element, counts func() map[string]int)
	Refresh()
	Reload()
	Requests(q stats.Query)
	SavePreferences()
	SelectTab(tab string)
	TokenMenu(m *ui.Menu)
	Visit(section, sub string)
}

type Browser struct {
	*core.Runtime
	Host          Host
	SessionScroll ui.ScrollState
	SessionRows   ui.ListState
	activityView
	SessionWorking  bool
	LinkedSession   *sessions.Session
	SessionSub      string
	FocusBookSearch bool
	ReaderList      transcriptList
	readerPositions readerPositions
	findMessage     readerSearch
	bookNavigation
	sessionManagement
	Books            core.Dataset[Conversations]
	Reader           core.Dataset[Transcript]
	SessionMenu      core.Collection
	ReadingID        string
	RequestedSession string
}
