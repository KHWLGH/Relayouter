package preferences

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type Host interface {
	core.DialogHost
	ChangeAfter(message string, apply func() error, after func())
	ChangeDisplay(key, message string, apply func() error)
	ClearContext()
	EditGatewayLAN()
	EditGlobalFallbacks()
	TraySettings(c *ui.Context)
	TrayCloseControl(c *ui.Context)
	FetchTrayCards()
	InvalidateUsage()
	Refresh()
	Toggle(c *ui.Context, title string, on bool, apply func() error)
	Visit(section, sub string)
}

type Editor struct {
	*core.Runtime
	Host           Host
	Settings       core.Dataset[Configuration]
	PluginPages    core.Dataset[[]magpieapi.PluginPage]
	pluginViews    map[string]*pluginView
	pluginActive   *pluginView
	pluginHidden   bool
	pluginFilter   string
	ThemeMode      string
	LegacyNight    bool
	sample         string
	masked         string
	settingsGroup  string
	settingsFilter string
	previewBusy    bool
}
