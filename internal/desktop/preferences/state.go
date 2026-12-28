package preferences

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type Host interface {
	core.DialogHost
	ChangeAfter(message string, apply func() error, after func())
	InvalidateUsage()
	Refresh()
	Toggle(c *ui.Context, title string, on bool, apply func() error)
	Visit(section, sub string)
}

type Editor struct {
	*core.Runtime
	Host           Host
	Settings       core.Dataset[Configuration]
	sample         string
	masked         string
	settingsGroup  string
	settingsFilter string
	previewBusy    bool
}
