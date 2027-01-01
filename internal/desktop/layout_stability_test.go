package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Move the same window between displays and cross the navigation breakpoint
// in both directions. Check actual hit boxes in window coordinates after zoom.
func TestLayoutAcrossDisplays(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	for _, v := range []struct {
		w, h, zoom int
		scale      float32
		top        bool
	}{
		{560, 420, 100, 1, false},
		{612, 420, 100, 1.25, false},
		{660, 600, 100, 1.5, true},
		{870, 630, 150, 2, false},
		{918, 630, 150, 2, false},
		{611, 429, 125, 1.5, false},
		{560, 420, 80, 1.25, false},
	} {
		d.zoomPercent, d.preferTopNav = v.zoom, v.top
		tt.SetScale(v.scale)
		tt.SetSize(v.w, v.h)
		var search ui.Rect
		for _, page := range navigation {
			d.Section, d.Sub = page.id, page.sub
			tt.Frame()
			bounds := func(name string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(name)
				if !ok || r.W < 16 || r.H < 16 || r.X < -1 || r.Y < -1 || r.X+r.W > float32(v.w)+1 || r.Y+r.H > float32(v.h)+1 {
					t.Fatalf("%+v %s: %q outside viewport or too small: %v", v, page.name, name, r)
				}
				return r
			}
			var previous ui.Rect
			for _, name := range []string{"切换侧栏", "刷新本机账本", "快速查找", "最小化", "最大化", "关闭窗口"} {
				r := bounds(name)
				if r.X+1 < previous.X+previous.W {
					t.Fatalf("%+v %s: %s overlaps previous control %v %v", v, page.name, name, previous, r)
				}
				if name == "快速查找" {
					if search.W != 0 && search != r {
						t.Fatalf("%+v %s: search moved %v to %v", v, page.name, search, r)
					}
					search = r
				}
				previous = r
			}
			previous = ui.Rect{}
			for _, tab := range navigation {
				r := bounds(tab.name)
				if previous.W > 0 && r.X+1 < previous.X+previous.W && r.Y+1 < previous.Y+previous.H {
					t.Fatalf("%+v %s: %s overlaps previous tab %v %v", v, page.name, tab.name, previous, r)
				}
				previous = r
			}
		}
	}
}
