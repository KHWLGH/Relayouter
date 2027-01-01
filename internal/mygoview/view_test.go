package mygoview

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
	"github.com/egoist/mygo/internal/text"
)

type testContent struct {
	attached int
	released int
	changed  int
}

func TestSharedTextAfterHide(t *testing.T) {
	sys := text.Shared()
	main := text.Params{Text: "请求历史 01/02/2026", Width: 150}
	panel := text.Params{Text: "快捷面板 100%", Width: 110}
	before, other := sys.Layout(main), sys.Layout(panel)
	gen := sys.Generation()
	synctest.Test(t, func(t *testing.T) {
		queue := make(chan func(), 1)
		view := newView(&testContent{}, false, nil)
		view.AttachContent(&surface.Conn{Post: func(fn func()) { queue <- fn }})
		view.Hide()
		time.Sleep(releaseDelay)
		synctest.Wait()
		view.Show()
		(<-queue)()
		if sys.Generation() != gen || sys.Layout(panel) != other {
			t.Fatal("queued release cleared the shared cache after restore")
		}
		view.Hide()
		time.Sleep(releaseDelay)
		synctest.Wait()
		(<-queue)()
		if sys.Generation() == gen {
			t.Fatal("extended hide retained text layouts")
		}
		// Another window may redraw first, while this one stays hidden.
		if got := sys.Layout(panel); got == other || got.Width != other.Width || got.Height != other.Height {
			t.Fatal("quick panel did not rebuild an equivalent layout")
		}
		view.Show()
		if got := sys.Layout(main); got == before || got.Width != before.Width || got.Height != before.Height {
			t.Fatal("restored layout changed")
		}
	})
}

func (c *testContent) AttachContent(conn *surface.Conn) {
	c.attached++
	conn.Changed = func() { c.changed++ }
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
		view := newView(content, true, nil)
		trims := 0
		view.OnRelease = func() { trims++ }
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
		if content.released != 0 || trims != 0 {
			t.Fatal("stale callback released an active renderer")
		}
		time.Sleep(2 * releaseDelay)
		synctest.Wait()
		(<-queue)()
		view.Show()
		if content.attached != 1 || content.released != 1 || trims != 1 {
			t.Fatalf("window state was recreated or renderer not released: %+v", content)
		}
	})
}

func TestHiddenRedrawsCoalesce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		content := &testContent{}
		view := newView(content, true, nil)
		conn := &surface.Conn{}
		view.AttachContent(conn)
		conn.Changed()
		view.Hide()
		if content.attached != 0 || content.changed != 0 {
			t.Fatal("tray update initialized the renderer")
		}
		view.Show()
		conn.Changed()
		view.Hide()
		for range 100 {
			conn.Changed()
		}
		if content.changed != 1 {
			t.Fatal("hidden updates requested new frames")
		}
		view.Show()
		view.Show() // Restore and Show can arrive together.
		if content.attached != 1 || content.changed != 2 {
			t.Fatalf("hidden changes did not flush once: %+v", content)
		}
		conn.Changed()
		if content.changed != 3 {
			t.Fatal("visible frame requests are still suppressed")
		}
	})
}

func TestReleaseFollowsRecentSwitches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := make(chan func(), 4)
		content := &testContent{}
		view := newView(content, false, nil)
		view.AttachContent(&surface.Conn{Post: func(fn func()) { queue <- fn }})
		wantReleaseAfter := func(delay time.Duration) {
			t.Helper()
			view.Hide()
			time.Sleep(delay - time.Millisecond)
			synctest.Wait()
			if len(queue) != 0 {
				t.Fatalf("released before %v", delay)
			}
			view.Hide() // a second hide cannot reset the deadline
			time.Sleep(time.Millisecond)
			synctest.Wait()
			if len(queue) != 1 {
				t.Fatalf("did not release at %v", delay)
			}
			(<-queue)()
		}
		wantReleaseAfter(20 * time.Second)
		time.Sleep(10 * time.Second)
		view.Show() // returned after 30 seconds
		time.Sleep(10 * time.Second)
		wantReleaseAfter(40 * time.Second)
		time.Sleep(5 * time.Second)
		view.Show() // returned after 45 seconds, cap the next grace period
		wantReleaseAfter(time.Minute)
		view.Hide() // already released
		time.Sleep(time.Minute)
		view.Show()
		wantReleaseAfter(20 * time.Second)
		view.Show()
		time.Sleep(time.Minute) // an ordinary session consumes the extension
		wantReleaseAfter(20 * time.Second)
		view.Show()
		if content.attached != 1 || content.released != 5 {
			t.Fatalf("unexpected view lifecycle: %+v", content)
		}
	})
}
