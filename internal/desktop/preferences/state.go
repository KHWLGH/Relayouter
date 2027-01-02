package preferences

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type Host interface {
	core.DialogHost
	AccountDiscoveryChanged()
	ApplyRestoredSettings()
	ChangeAfter(message string, apply func() error, after func())
	ChangeDisplay(key, message string, apply func() error)
	ClearContext()
	EditGlobalFallbacks()
	ManageProxies()
	OpenMCPPrivacy()
	GatewayRecording()
	GatewayStatus() string
	SetAccountVisibility(reveal bool)
	LocalSetting(c *ui.Context, f Preference, width float32)
	SavePreferences()
	RestartUpdated()
	EditUpdateProxy()
	IndexWorkerDone() <-chan struct{}
	UpdateFinished()
	TraySettings(c *ui.Context, width float32)
	FetchTrayCards()
	InvalidateUsage()
	Refresh()
	Toggle(c *ui.Context, title string, on bool, apply func() error)
	Navigate(to core.Location)
	Visit(section, sub string)
}

type Editor struct {
	*core.Runtime
	Host           Host
	Settings       core.Dataset[Configuration]
	Updates        UpdateState
	maskReaders    core.Dataset[maskReaders]
	Plugins        core.Dataset[Configuration]
	PluginPages    core.Dataset[[]magpieapi.PluginPage]
	pluginViews    map[string]*pluginView
	pluginActive   *pluginView
	pluginHidden   bool
	pluginFilter   string
	pluginScope    string
	Display        *clientprefs.Display
	LegacyNight    bool
	settingsGroup  string
	settingsFilter string

	pluginOptionOwners map[string]string
}
