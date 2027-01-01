package mygoview

import (
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// The returned function drops just our temporary reference. The renderer
// acquires and releases its own reference through the same device pool.
type acquireDevice func() (release func())

// Prepare overlaps hardware device creation with native window creation
// (or restore), font loading and layout. Call only for an actual open.
// All window, drawing and presentation calls stay on MyGo's UI thread.
func (v *View) Prepare() {
	if v.acquire == nil || v.rendered || v.preparing != nil {
		return
	}
	done := make(chan struct{})
	v.preparing = done
	go func(acquire acquireDevice) {
		select {
		case <-done:
			return
		default:
		}
		release := acquire()
		if release == nil {
			return // leave normal device selection and recovery to MyGo
		}
		defer release()
		select {
		case <-done:
		case <-time.After(releaseDelay): // native show failed or never drew
		}
	}(v.acquire)
}

func (v *View) endPreparation() {
	if v.preparing != nil {
		close(v.preparing)
		v.preparing = nil
	}
}

func (v *View) trackFrames() {
	event := v.conn.Event
	if v.acquire == nil || event == nil {
		return
	}
	v.conn.Event = func(ev platform.SurfaceEvent) bool {
		if ev.Kind != platform.SurfaceFrame || v.preparing == nil {
			return event(ev)
		}
		// MyGo borrows the device inside its first paint. A synchronous
		// native callback during paint may have hidden or closed us.
		done := v.preparing
		handled := event(ev)
		if v.preparing == done {
			v.rendered = true
			v.endPreparation()
		}
		return handled
	}
}
