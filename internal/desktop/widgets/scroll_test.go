package widgets

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestScrollGutter(t *testing.T) {
	LoadDesign()
	for _, zoom := range []float32{.8, 1, 1.25, 1.5} {
		for _, list := range []bool{false, true} {
			t.Run(fmt.Sprintf("zoom%g/list%v", zoom, list), func(t *testing.T) {
				clicks := 0
				tt := ui.NewTester(func(c *ui.Context) {
					c.SetTheme(WindowTheme)
					c.SetZoom(zoom)
					ui.Column(c).Fill().PaddingX(12).Children(func() {
						Row(c, 32).Label("工具栏")
						row := func(i int) {
							Action(c, fmt.Sprint("行", i), func() { clicks++ }).FillWidth().Height(32).Shrink(0)
						}
						if list {
							List(c, nil, 40, row)
						} else {
							ScrollPage(c, "详情", func() {
								for i := range 40 {
									row(i)
								}
							})
						}
					})
				}, 560, 420)
				tt.SetScale(2)
				header, found := tt.Find("工具栏")
				row, ok := tt.Find("行0")
				if !found || !ok || row.X != header.X || row.W != header.W {
					t.Fatalf("toolbar and rows disagree: %+v, %+v", header, row)
				}
				edge := row.X + row.W
				tt.Move(edge-1, row.Y+row.H/2)
				tt.ClickAt(edge-1, row.Y+row.H/2)
				if clicks != 1 {
					t.Fatal("scrollbar intercepted the right edge of the row")
				}
				x := edge + ScrollGutter*zoom/2
				tt.Move(x, 365)
				tt.ClickAt(x, 365)
				if after, found := tt.Find("行0"); clicks != 1 || found && after.H > 0 {
					t.Fatal("scrollbar gutter failed to page down")
				}
			})
		}
	}
}
