package widgets

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

func Echo(c *ui.Context, number, unit string, x, y, size float32) {
	for _, offset := range []float32{Tokens.Decoration.EchoOffset[0], 0} {
		color := SkyInk
		if offset > 0 {
			color = ui.Hex("#F6F6F6")
		}
		ui.Row(c).Absolute().Left(x + offset).Top(y + offset).Gap(10).AlignItems(ui.End).Children(func() {
			Label(c, number, size, color).FontWeight(730).LetterSpacing(-size * .056)
			if unit != "" {
				Label(c, unit, size*.43, color).FontWeight(700).LetterSpacing(-2).MarginBottom(size * .113)
			}
		})
	}
}

var DownIcon = Symbol("M5 9L12 16L19 9")

func ByteLabel(n int64) string {
	value := float64(n)
	for _, u := range []string{"B", "KiB", "MiB", "GiB", "TiB"} {
		if value < 1024 || u == "TiB" {
			if u == "B" {
				return fmt.Sprintf("%d B", n)
			}
			return fmt.Sprintf("%.1f %s", value, u)
		}
		value /= 1024
	}
	return ""
}

func TrendLabel(metric string, value float64) string {
	switch metric {
	case "预估费用":
		return Money(value, "", -1)
	case "缓存命中率":
		return Pct(value)
	case "平均首字耗时":
		return fmt.Sprintf("%.2fs", value)
	case "输出速度":
		return fmt.Sprintf("%.1f t/s", value)
	case "上行流量", "下行流量":
		return ByteLabel(int64(value))
	default:
		return ShortNum(int(math.Round(value)))
	}
}

// Draw only the hatch segments below the curve. Clipping the whole
// chart to a new path allocates a full-resolution mask per shape.
func HatchSegment(path *ui.Path, origin, base, x0, y0, x1, y1 float32) {
	const step = 6
	slope := Tokens.Decoration.RainSlope
	if slope <= 0 || x1 <= x0 {
		return
	}
	// u is the x intercept of each diagonal on the baseline.
	u0, u1 := x0-slope*(base-y0), x1-slope*(base-y1)
	first := origin + step*float32(math.Ceil(float64((min(u0, u1)-origin)/step)))
	for u := first; u < x1; u += step {
		left, right := max(x0, u), x1
		if u < max(u0, u1) && u0 != u1 {
			at := x0 + (x1-x0)*(u-u0)/(u1-u0)
			if u0 < u1 {
				right = min(right, at)
			} else {
				left = max(left, at)
			}
		}
		if right > left {
			path.MoveTo(left, base-(left-u)/slope).LineTo(right, base-(right-u)/slope)
		}
	}
}
