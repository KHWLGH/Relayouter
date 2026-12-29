package core

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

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

type Location struct {
	Section, Tab, Sub string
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
	d.Expires = time.Now().Add(3500 * time.Millisecond)
}

func (d *Runtime) CopyText(s string) {
	if s == "" {
		return
	}
	mygo.Clipboard.WriteText(s)
	d.Tell("已复制到剪贴板")
}
