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
	ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Draw(func(p *ui.Painter, r ui.Rect) {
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
	{1.5, .65, .36, []streak{
		{673, 87, 13}, {590, 14, 8}, {432, 115, 12}, {385, 64, 11},
		{308, 11, 14}, {264, 125, 8}, {226, 184, 14}, {172, 55, 10},
		{133, 109, 13}, {76, 25, 9}, {28, 142, 12},
	}},
	{1, .8, .55, []streak{
		{714, 89, 23}, {609, 73, 29}, {529, 110, 21}, {475, 162, 26},
		{347, 86, 22}, {281, 188, 26}, {210, 42, 22}, {95, 162, 25}, {30, 61, 18},
	}},
	{.75, 1, .72, []streak{
		{666, 5, 46}, {628, 171, 44}, {478, 27, 42}, {375, 152, 33},
		{246, 91, 35}, {155, 15, 32}, {65, 181, 38},
	}},
}

func drawRain(p *ui.Painter, r ui.Rect, seconds float32) {
	height := widgets.Tokens.Sizes.HeroHeight
	scale := r.H / height
	slope := widgets.Tokens.Decoration.RainSlope
	white := ui.Hex("#FFFFFF")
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
		p.StrokePath(&lines, layer.width, white.Alpha(layer.opacity))
	}
	// The image is fitted to 3:1 against the right edge. These two low
	// points on its cables stay attached at every window size and DPI.
	for i, anchor := range [][2]float32{{.643, .56}, {.779, .628}} {
		phase := seconds/3 + float32(i)*.47
		phase -= float32(int(phase))
		if phase < .52 {
			continue
		}
		size := min(1, (phase-.52)/.31) * max(1.2, r.H*.009)
		fall := max(0, (phase-.83)/.17)
		x := r.X + r.W - (1-anchor[0])*3*r.H - fall*r.H*.045
		y := r.Y + (anchor[1]+fall*fall*.5)*r.H + size
		p.Fill(ui.Rect{X: x - size, Y: y - size, W: 2 * size, H: 2 * size}, white.Alpha(.88), size)
	}
}
