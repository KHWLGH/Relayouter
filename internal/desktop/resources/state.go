package resources

import (
	"context"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type Host interface {
	core.DialogHost
	PrepareWithProgress(title string, progress func(*ui.Context), read func(context.Context) (*core.Sheet, error))
	Change(message string, apply func() error)
	ChangeAfter(message string, apply func() error, after func())
	Confirm(title, explanation, verb string, apply func() error)
	EditText(title, field, value string, private bool, save func(string) error)
	Visit(section, sub string)
	OpenMCPStats(server string)
}

type Library struct {
	*core.Runtime
	Host              Host
	Shelf             core.Dataset[ResourceLibrary]
	Works             core.Dataset[ArtCollection]
	artMenu           core.Collection
	artFolder         string
	ResourceMenu      core.Collection
	ResourceQuery     string
	AgentFilter       string
	projectFilter     string
	resourceFilter    string
	skillOrder        string
	selection         *resourceSelection
	trashSelection    resourceTrash
	trashOrder        string
	memoryScope       string
	PauseResourceSync atomic.Bool
	reviewing         atomic.Bool
	observed          atomic.Pointer[ResourceLibrary]
	lastBackground    backgroundReport
	skillChecks       []skillCheck
	FocusResource     bool
	ArtifactTab       string
}

// SetAgentFilter selects an exact Agent ID across categories. An empty ID
// returns to the whole library, including unassigned items.
func (d *Library) SetAgentFilter(agentID string) {
	d.selection = nil
	d.ResetResourceTrash()
	d.AgentFilter = agentID
	d.projectFilter, d.resourceFilter, d.ResourceQuery, d.memoryScope = "", "", "", ""
}
