// Package mygoview manages the lifetime of a MyGo window's renderer.
package mygoview

import (
	"runtime/debug"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

// View belongs to one window. All state changes run on its UI thread.
type View struct {
	pending         surface.Content
	conn            *surface.Conn
	deferFirstFrame bool
	release         *time.Timer
}

func New(content surface.Content, hidden bool) *View {
	return &View{pending: content, deferFirstFrame: hidden}
}

// AttachContent keeps the native host available for tray events. MyGo draws
// even a hidden window's first frame as soon as its content attaches.
func (v *View) AttachContent(conn *surface.Conn) {
	v.conn = conn
	if !v.deferFirstFrame {
		v.Show()
	}
}

func (v *View) Show() {
	v.CancelRelease()
	if v.pending != nil {
		v.pending.AttachContent(v.conn)
		v.pending = nil
	}
}

// Hide gives quick switches back to the window a grace period. MyGo's
// low-memory event drops GPU resources but keeps the widget tree, focus,
// scroll positions and edits. The next paint recreates the renderer.
func (v *View) Hide() {
	if v.pending != nil || v.release != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(20*time.Second, func() {
		v.conn.Post(func() {
			if v.release != timer {
				return // shown or hidden again while the callback was queued
			}
			v.release = nil
			v.conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceLowMemory})
			// Reclaim Go-side frame buffers off the UI thread once per
			// extended hide. An idle gateway may go minutes between GCs.
			go debug.FreeOSMemory()
		})
	})
	v.release = timer
}

func (v *View) CancelRelease() {
	if v.release != nil {
		v.release.Stop()
		v.release = nil
	}
}
