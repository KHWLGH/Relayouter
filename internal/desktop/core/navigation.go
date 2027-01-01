package core

import (
	"slices"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Only optional Magpie features own pages that can disappear. The Library
// plugin contributes both the resource collection and Artifacts.
type DisabledPages struct {
	Sessions, Library, Groups bool
}

func (p DisabledPages) Hides(section, sub string) bool {
	switch section {
	case "Sessions":
		return p.Sessions
	case "Library", "Artifacts":
		return p.Library
	case "03-Providers":
		return p.Groups && sub == "路由组"
	}
	return false
}

func (d *Runtime) SetDisabledPages(p DisabledPages) {
	if d.DisabledPages == p {
		return
	}
	d.DisabledPages = p
	hidden := func(loc Location) bool { return p.Hides(loc.Section, loc.Sub) }
	d.Previous = slices.DeleteFunc(d.Previous, hidden)
	d.Next = slices.DeleteFunc(d.Next, hidden)
}

// Only route metadata is kept in navigation history. A prompt body is
// requested separately, on opening one of its parts.
type ContextTarget struct {
	Agent, Key, Hash, Title, Model string
	First, Last, At                time.Time
	Route                          int64
	Input, Read, Write             int
	CacheView                      bool
}

func (f ContextTarget) Active() bool { return f.Route > 0 || f.Key != "" || f.Hash != "" }

// MaskTarget identifies a single record opened from a notification or trace.
// A regular visit to the log has neither identifier.
type MaskTarget struct {
	Key, Route int64
}

type Location struct {
	Section, Tab, Sub string
	SettingsGroup     string
	SettingsFilter    string
	MaskTarget        MaskTarget
	ResourceAgent     string
	ResourceQuery     string
	ResourceProject   string
	ResourceStatus    string
	ResourceCategory  string
	Query             stats.Query
	RequestJump       bool
	Selected          int
	RequestPeek       bool
	FirstRow, LastRow int
	RouteID           int64
	RouteContext      bool
	RouteDate         time.Time
	Live              bool
	RouteSearch       string
	RouteFilter       string
	Inspected         *stats.Request
	Focus             ContextTarget
	DetailY           float32
	InputOffset       int
}

func (d *Runtime) Tell(msg string) {
	d.Notice = msg
	d.NoticeIcon = ""
	d.Expires = time.Now().Add(max(3500*time.Millisecond, min(10*time.Second, time.Duration(utf8.RuneCountInString(msg))*100*time.Millisecond)))
}

func (d *Runtime) SavedNotice(msg string) {
	d.Tell(msg)
	d.NoticeIcon = "ok"
}

func (d *Runtime) ReportError(err error) {
	d.Tell(ErrorText(err))
	d.NoticeIcon = "alert"
	d.Expires = time.Now().Add(12 * time.Second)
}

func (d *Runtime) CopyText(s string) {
	if s == "" {
		return
	}
	mygo.Clipboard.WriteText(s)
	d.SavedNotice("已复制到剪贴板")
}
