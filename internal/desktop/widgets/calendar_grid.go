package widgets

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Use quartiles of the non-empty days so a single large import doesn't
// turn the entire calendar the same shade. Small samples use equal steps.
func calendarLevels(values []float64) [4]float64 {
	positive := make([]float64, 0, len(values))
	for _, v := range values {
		if v > 0 {
			positive = append(positive, v)
		}
	}
	n := len(positive)
	if n == 0 {
		return [4]float64{}
	}
	slices.Sort(positive)
	top := positive[n-1]
	if n < 8 {
		return [4]float64{top / 4, top / 2, 3 * top / 4, top}
	}
	return [4]float64{positive[n/4], positive[n/2], positive[3*n/4], top}
}

func calendarColor(levels [4]float64, value float64) ui.Color {
	if value <= 0 {
		return Shade
	}
	if value < levels[3] {
		for i, cut := range levels[:3] {
			if value <= cut {
				return Ink.Alpha(.27 + .21*float32(i))
			}
		}
	}
	return Ink
}

type weekGrid struct {
	first             time.Time
	count, lead, cols int
	step, height      float32
}

const WeekdayWidth = 34

const monthHeight = 21

func NewWeekGrid(first time.Time, count int, w, h float32, pad bool) weekGrid {
	lead := (int(first.Weekday()) + 6) % 7
	cols := (count + lead + 6) / 7
	if pad {
		extra := max(0, min(53, int((w-WeekdayWidth)/18))-cols)
		lead += extra * 7
		cols += extra
	}
	step := max(1, (w-WeekdayWidth)/float32(max(1, cols)))
	return weekGrid{first, count, lead, cols, step, max(1, (h-monthHeight)/7)}
}

func (g weekGrid) Index(x, y float32) int {
	if x < WeekdayWidth || y < monthHeight {
		return -1
	}
	col, row := int((x-WeekdayWidth)/g.step), int((y-monthHeight)/g.height)
	i := col*7 + row - g.lead
	if row >= 7 || col >= g.cols || i < 0 || i >= g.count {
		return -1
	}
	return i
}

func shortMonth(month time.Month) string {
	switch i18n.Lang() {
	case "en":
		return month.String()[:3]
	case "de":
		return [...]string{"Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"}[month-1]
	case "ko":
		return fmt.Sprintf("%d월", month)
	}
	return fmt.Sprintf("%d月", month)
}

func (g weekGrid) Draw(p *ui.Painter, r ui.Rect, values []float64, hot, chosen int) {
	levels := calendarLevels(values)
	for i, day := range []string{"周一", "周三", "周五", "周日"} {
		p.Text(r.X, r.Y+monthHeight+(2*float32(i)+.5)*g.height-8, i18n.T(day), 12, Body)
	}
	lastX := r.X - 42
	start := g.first.AddDate(0, 0, -g.lead)
	gap := min(2, g.step*.2)
	for col := 0; col < g.cols; col++ {
		at := start.AddDate(0, 0, col*7)
		x := r.X + WeekdayWidth + float32(col)*g.step
		if (at.Day() <= 7 || col == 0 && at.Day() <= 14) && x >= lastX+35 && x < r.X+r.W-27 {
			p.Text(x, r.Y+1, shortMonth(at.Month()), 12, Body)
			lastX = x
		}
		for wd := 0; wd < 7; wd++ {
			i := col*7 + wd - g.lead
			if i >= len(values) {
				break
			}
			box := ui.Rect{X: x, Y: r.Y + monthHeight + float32(wd)*g.height, W: g.step - gap, H: g.height - 2}
			if i < 0 {
				if g.lead >= 7 {
					p.Fill(box, Shade.Alpha(.45), 1)
				}
				continue
			}
			color := calendarColor(levels, values[i])
			if i == hot || i == chosen {
				p.Fill(ui.Rect{X: box.X - 1, Y: box.Y - 1, W: box.W + 2, H: box.H + 2}, Ink, 2)
				p.Fill(box, Paper, 1)
				box.X += 1.5
				box.Y += 1.5
				box.W -= 3
				box.H -= 3
			}
			p.Fill(box, color, 1)
		}
	}
}
