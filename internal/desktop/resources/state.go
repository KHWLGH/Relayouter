package resources

import (
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type Host interface {
	core.DialogHost
	Change(message string, apply func() error)
	ChangeAfter(message string, apply func() error, after func())
	Confirm(title, explanation, verb string, apply func() error)
	EditText(title, field, value string, private bool, save func(string) error)
	Visit(section, sub string)
}

type Library struct {
	*core.Runtime
	Host           Host
	Shelf          core.Dataset[ResourceLibrary]
	Works          core.Dataset[ArtCollection]
	artMenu        core.Collection
	ResourceMenu   core.Collection
	ResourceQuery  string
	resourceFilter string
	FocusResource  bool
	ArtifactTab    string
}
