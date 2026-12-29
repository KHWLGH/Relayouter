package widgets

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTipReusedRowInDialog(t *testing.T) {
	LoadDesign()
	for _, zoom := range []float32{.8, 1, 1.25, 1.5} {
		open, clicked := true, false
		description := "first value"
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(WindowTheme)
			c.SetZoom(zoom)
			ui.DialogBase(c, &open, func(back, panel ui.Element) {
				panel.Absolute().Right(12).Bottom(12).Width(250).Padding(8)
				Action(c, "row", func() { clicked = true }).FillWidth().Height(38).Children(func() {
					Tip(c, Label(c, "inside", 13, Ink).FillWidth().TextAlign(ui.End), description)
				})
			})
		}, 810, 510)
		tt.SetScale(1.5)
		r, found := tt.Find("inside")
		if !found {
			t.Fatal("missing dialog row")
		}
		x, y := r.X+r.W-8, r.Y+r.H/2
		tt.Move(x, y)
		tt.Advance(TipDelay + time.Millisecond)
		bubble, found := tt.Find(description)
		if !found || bubble.Y >= y || bubble.X+bubble.W > 810 || bubble.X < x-150 {
			t.Fatalf("zoom %g, pointer %v,%v, bubble %v, text %v", zoom, x, y, bubble, tt.Texts())
		}
		description = "another value"
		tt.Frame()
		tt.Advance(TipDelay - time.Millisecond)
		if tt.HasText(description) || tt.HasText("first value") {
			t.Fatal("row replacement reused an old tooltip")
		}
		tt.Advance(2 * time.Millisecond)
		if !tt.HasText(description) {
			t.Fatal("missing updated tooltip")
		}
		tt.ClickAt(x, y)
		if !clicked {
			t.Fatal("nested tooltip intercepted the row action")
		}
	}
}

func TestTipAfterMovingWithinChart(t *testing.T) {
	LoadDesign()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		chart := ui.Box(c.Key("chart")).Size(240, 100)
		if _, _, over := ChartPointer(c, chart); over {
			Tip(c, chart, "chart details")
		}
	}, 400, 300)
	tt.Move(70, 50)
	tt.Advance(time.Second)
	if !tt.HasText("chart details") {
		t.Fatal("missing chart tooltip")
	}
	tt.Move(120, 40)
	if tt.HasText("chart details") {
		t.Fatal("moving across the chart should restart the delay")
	}
	tt.Advance(time.Second)
	tt.Move(300, 200)
	tt.Move(120, 40)
	tt.Advance(TipDelay - time.Millisecond)
	if tt.HasText("chart details") {
		t.Fatal("reentering the chart should restart the delay")
	}
	tt.Advance(2 * time.Millisecond)
	if !tt.HasText("chart details") {
		t.Fatal("reentering the chart lost its tooltip")
	}
}

func TestTipFollowsScrolledTarget(t *testing.T) {
	LoadDesign()
	for _, zoom := range []float32{.8, 1, 1.25, 1.5} {
		var list ui.ListState
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(WindowTheme)
			c.SetZoom(zoom)
			ui.List(c, &list, 35, func(i int) {
				Tip(c, Action(c, fmt.Sprint("row", i), func() {}).FillWidth().Height(38), fmt.Sprint("tip", i))
			}).Fill()
		}, 840, 500)
		tt.SetScale(1.5)
		list.ScrollTo(10, ui.Start)
		tt.Frame()
		for _, i := range []int{11, 12, 11} {
			r, ok := tt.Find(fmt.Sprint("row", i))
			if !ok {
				t.Fatalf("missing row %d", i)
			}
			x, y := r.X+30, r.Y+r.H/2
			tt.Move(x, y)
			tt.Advance(TipDelay - 10*time.Millisecond)
			name := fmt.Sprint("tip", i)
			if tt.HasText(name) {
				t.Fatalf("%g: instant tip %v", zoom, tt.Texts())
			}
			tt.Advance(25 * time.Millisecond)
			tip, ok := tt.Find(name)
			if !ok || tip.X < x-2 || tip.X > x+30 || tip.Y < y || tip.Y > y+55 {
				t.Fatalf("%g: pointer %.1f %.1f tip %v: %v", zoom, x, y, tip, tt.Texts())
			}
		}
		tt.Move(832, 490)
		tt.Advance(time.Second)
		for _, text := range tt.Texts() {
			if len(text) > 3 && text[:3] == "tip" {
				r, _ := tt.Find(text)
				if r.X+r.W > 840 || r.Y+r.H > 500 || r.Y > 490 {
					t.Fatalf("off screen %v", r)
				}
			}
		}
	}
}
