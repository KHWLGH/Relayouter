// Package mygoview manages the lifetime of a MyGo window's renderer.
package mygoview

import (
	"runtime/debug"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
	"github.com/egoist/mygo/internal/text"
)

const (
	releaseDelay = 20 * time.Second
	maxDelay     = 3 * releaseDelay
)

// View belongs to one window. All state changes run on its UI thread.
type View struct {
	// OnRelease runs on the UI thread, before reclaiming idle frame buffers.
	OnRelease       func()
	pending         surface.Content
	conn            *surface.Conn
	deferFirstFrame bool
	release         *time.Timer
	hiddenAt        time.Time
	warmUntil       time.Time
	dirty           bool
	acquire         acquireDevice
	preparing       chan struct{}
	rendered        bool
}

func New(content surface.Content, hidden bool) *View {
	return newView(content, hidden, hardwareDevice())
}

func newView(content surface.Content, hidden bool, acquire acquireDevice) *View {
	v := &View{pending: content, deferFirstFrame: hidden, acquire: acquire}
	if !hidden {
		v.Prepare()
	}
	return v
}

// AttachContent keeps the native host available for tray events. MyGo draws
// even a hidden window's first frame as soon as its content attaches.
func (v *View) AttachContent(conn *surface.Conn) {
	v.conn = conn
	if v.deferFirstFrame {
		// Without a Changed hook, Window.Update asks the native surface
		// for a hidden first frame on every background update.
		conn.Changed = func() {}
		return
	}
	v.Show()
}

func (v *View) Show() {
	v.Prepare()
	v.CancelRelease()
	if !v.hiddenAt.IsZero() {
		// Allow the next switch to take as long as the last one plus
		// the normal grace period. Time spent open consumes the extra
		// allowance, so an ordinary work session reverts to the default.
		now := time.Now()
		away := now.Sub(v.hiddenAt)
		v.warmUntil = time.Time{}
		if away >= releaseDelay && away < maxDelay {
			v.warmUntil = now.Add(min(away+releaseDelay, maxDelay))
		}
		v.hiddenAt = time.Time{}
	}
	if v.pending != nil {
		v.conn.Changed = nil
		v.pending.AttachContent(v.conn)
		v.pending = nil
		v.trackFrames()
		if changed := v.conn.Changed; changed != nil {
			v.conn.Changed = func() {
				// Keep the native hide/restore, focus and low-memory
				// events intact. Only coalesce app-driven redraws.
				if !v.hiddenAt.IsZero() {
					v.dirty = true
					return
				}
				changed()
			}
		}
	}
	if v.dirty {
		v.dirty = false
		v.conn.Changed()
	}
}

// Hide gives quick switches back to the window a grace period. MyGo's
// low-memory event drops GPU resources but keeps the widget tree, focus,
// scroll positions and edits. The next paint recreates the renderer.
func (v *View) Hide() {
	v.endPreparation()
	if v.pending != nil || !v.hiddenAt.IsZero() {
		return
	}
	v.hiddenAt = time.Now()
	delay := max(releaseDelay, v.warmUntil.Sub(v.hiddenAt))
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		v.conn.Post(func() {
			if v.release != timer {
				return // shown or hidden again while the callback was queued
			}
			v.release = nil
			v.rendered = false
			v.conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceLowMemory})
			// MyGo forwards low memory to the text system on touch
			// platforms only. Desktop windows share this cache. Forget
			// advances its generation so each window can lay out again
			// on the next frame without losing edit or selection state.
			text.Shared().Forget()
			if v.OnRelease != nil {
				v.OnRelease()
			}
			// Reclaim Go-side frame buffers off the UI thread once per
			// extended hide. An idle gateway may go minutes between GCs.
			go debug.FreeOSMemory()
		})
	})
	v.release = timer
}

func (v *View) Close() {
	v.endPreparation()
	v.CancelRelease()
}

func (v *View) CancelRelease() {
	if v.release != nil {
		v.release.Stop()
		v.release = nil
	}
}
