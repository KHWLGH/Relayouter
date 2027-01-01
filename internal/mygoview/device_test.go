package mygoview

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

type frameContent func(*surface.Conn)

func (attach frameContent) AttachContent(conn *surface.Conn) { attach(conn) }

func TestDevicePreparationOnOpenAndRestore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var acquired, released, frames int
		queue := make(chan func(), 1)
		conn := &surface.Conn{Post: func(fn func()) { queue <- fn }}
		content := frameContent(func(c *surface.Conn) {
			c.Event = func(ev platform.SurfaceEvent) bool {
				if ev.Kind != platform.SurfaceFrame {
					return false
				}
				synctest.Wait()
				if acquired != released+1 {
					t.Fatal("device not held through first paint")
				}
				frames++
				return true
			}
		})
		view := newView(content, true, func() func() {
			acquired++
			return func() { released++ }
		})
		view.AttachContent(conn)
		synctest.Wait()
		if acquired != 0 {
			t.Fatal("cold tray acquired a device")
		}
		view.Prepare() // user requested Show, before native window events
		synctest.Wait()
		if acquired != 1 || conn.Event != nil {
			t.Fatal("device preparation did not overlap the native show")
		}
		view.Show()
		view.Prepare()
		conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceResize})
		if !conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceFrame}) {
			t.Fatal("frame handler result was lost")
		}
		synctest.Wait()
		if acquired != 1 || released != 1 {
			t.Fatal("duplicate preparation or leaked device reference")
		}

		view.Hide()
		time.Sleep(time.Second)
		view.Prepare()
		view.Show()
		synctest.Wait()
		if acquired != 1 {
			t.Fatal("warm reopen borrowed an unnecessary device")
		}
		view.Hide()
		time.Sleep(releaseDelay)
		(<-queue)()
		synctest.Wait()
		if acquired != 1 {
			t.Fatal("low memory event reacquired a device while hidden")
		}
		view.Show() // native restore can arrive without a tray command
		conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceFrame})
		synctest.Wait()
		if acquired != 2 || released != 2 || frames != 2 {
			t.Fatal("cold restore did not hand the device to the existing view")
		}
	})
}

func TestDevicePreparationAbandoned(t *testing.T) {
	for _, action := range []string{"hide", "close", "no frame"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := make(chan struct{})
				unblock := make(chan struct{})
				released := 0
				view := newView(&testContent{}, false, func() func() {
					close(started)
					<-unblock
					return func() { released++ }
				})
				<-started // visible launch starts before native attachment
				view.AttachContent(&surface.Conn{})
				switch action {
				case "hide":
					view.Hide()
				case "close":
					view.Close()
				}
				close(unblock)
				if action == "no frame" {
					time.Sleep(releaseDelay)
				}
				synctest.Wait()
				if released != 1 {
					t.Fatal("abandoned preparation retained a device")
				}
				view.Close()
			})
		})
	}
}

func TestDeviceFailureStillDeliversFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		view := newView(frameContent(func(c *surface.Conn) {
			c.Event = func(ev platform.SurfaceEvent) bool { return ev.Kind == platform.SurfaceFrame }
		}), false, func() func() { return nil })
		synctest.Wait()
		conn := &surface.Conn{}
		view.AttachContent(conn)
		if !conn.Event(platform.SurfaceEvent{Kind: platform.SurfaceFrame}) || view.preparing != nil {
			t.Fatal("failed preparation interfered with MyGo's normal frame")
		}
	})
}
