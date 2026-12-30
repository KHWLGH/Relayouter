package ledger

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type rainClock struct {
	last    time.Time
	elapsed time.Duration
}

// Draw on the artwork's own clock. Painter.After repaints the visible
// drawing without rebuilding the overview or waking an off-screen banner.
func (d *Explorer) rainOverlay(c *ui.Context) {
	still := d.ReduceMotion || c.Preferences().ReduceMotion
	ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).IgnoreInput(true).Draw(func(p *ui.Painter, r ui.Rect) {
		if still {
			d.rain = rainClock{}
			drawRain(p, r, 0)
			return
		}
		if d.Foreground {
			now := p.Now()
			if dt := now.Sub(d.rain.last); dt > 0 && dt < 250*time.Millisecond {
				d.rain.elapsed = (d.rain.elapsed + dt) % (6 * time.Second)
			}
			d.rain.last = now
			p.After(time.Second / 30)
		} else {
			d.rain.last = time.Time{}
		}
		drawRain(p, r, float32(d.rain.elapsed.Seconds()))
	})
}

// Starting distance from the right edge, height and length in the original
// banner's coordinates. Shorter streaks sit farther back and fall slower.
type streak struct{ right, y, length float32 }

var showers = []struct {
	period, width, opacity float32
	drops                  []streak
}{
	{1.5, .8, .45, []streak{
		{536, 26, 10}, {432, 115, 12}, {308, 12, 14},
		{226, 184, 11}, {133, 109, 13}, {28, 142, 12},
	}},
	{1, 1, .6, []streak{
		{590, 93, 22}, {356, 78, 19}, {281, 188, 17},
		{210, 42, 22}, {95, 162, 21},
	}},
	{.75, 1.15, .76, []streak{
		{476, 32, 31}, {246, 91, 29}, {74, 54, 27},
	}},
}

func drawRain(p *ui.Painter, r ui.Rect, seconds float32) {
	height := widgets.Tokens.Sizes.HeroHeight
	scale := r.H / height
	slope := widgets.Tokens.Decoration.RainSlope
	for _, layer := range showers {
		var lines ui.Path
		for _, drop := range layer.drops {
			// Wrap only once both ends of a streak are outside the clip.
			travel := height + drop.length
			phase := (drop.y+drop.length)/travel + seconds/layer.period
			y := (phase-float32(int(phase)))*travel - drop.length
			x := r.X + r.W - (drop.right+(y-drop.y)*slope)*scale
			top, length := r.Y+y*scale, drop.length*scale
			lines.MoveTo(x, top).LineTo(x-slope*length, top+length)
		}
		p.StrokePath(&lines, layer.width, widgets.Dim.Alpha(layer.opacity))
	}
	// The image is fitted to 3:1 against the right edge. These two low
	// points on its cables stay attached at every window size and DPI.
	for i, anchor := range [][2]float32{{.645, .54}, {.805, .719}} {
		phase := seconds/3 + float32(i)*.47
		phase -= float32(int(phase))
		if phase < .52 {
			continue
		}
		size := min(1, (phase-.52)/.31) * max(1.2, r.H*.009)
		fall := max(0, (phase-.83)/.17)
		x := r.X + r.W - (1-anchor[0])*3*r.H - fall*r.H*.045
		y := r.Y + (anchor[1]+fall*fall*.5)*r.H + size
		p.Fill(ui.Rect{X: x - size, Y: y - size, W: 2 * size, H: 2 * size}, widgets.Dim.Alpha(.88), size)
	}
}
