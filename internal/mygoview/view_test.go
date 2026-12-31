package mygoview

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

type testContent struct {
	attached int
	released int
}

func (c *testContent) AttachContent(conn *surface.Conn) {
	c.attached++
	conn.Event = func(event platform.SurfaceEvent) bool {
		if event.Kind == platform.SurfaceLowMemory {
			c.released++
		}
		return false
	}
}

func TestTrayViewLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := make(chan func(), 4)
		content := &testContent{}
		view := New(content, true)
		view.AttachContent(&surface.Conn{Post: func(fn func()) { queue <- fn }})
		if content.attached != 0 {
			t.Fatal("rendered during tray startup")
		}
		view.Show()
		view.Hide()
		time.Sleep(time.Second)
		view.Show()
		view.Hide()
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if len(queue) != 1 {
			t.Fatal("quick restore did not cancel the first timer")
		}
		// Restore and hide again while the first release waits in the UI queue.
		view.Show()
		view.Hide()
		(<-queue)()
		if content.released != 0 {
			t.Fatal("stale callback released an active renderer")
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		(<-queue)()
		view.Show()
		if content.attached != 1 || content.released != 1 {
			t.Fatalf("window state was recreated or renderer not released: %+v", content)
		}
	})
}
