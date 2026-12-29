package history

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type SessionSpeeds struct {
	Server *gateway.Server
	Next   time.Time
	Values map[sessionRef]*gateway.Speed
	Open   string
}

// Only the gateway serving this process owns a live meter. A read copies
// its short in-memory curves and requires no network or history scans.
func (d *Browser) updateSessionSpeeds(c *ui.Context) {
	rates := &d.SessionRates
	if d.Running == nil || d.Running.Server != rates.Server {
		*rates = SessionSpeeds{}
	}
	if d.Running == nil || !d.Foreground {
		return
	}
	now := time.Now()
	if !now.Before(rates.Next) {
		rates.Server = d.Running.Server
		rates.Update(rates.Server.Speeds())
		delay := time.Second
		if len(rates.Values) == 0 {
			delay = 5 * time.Second
		}
		rates.Next = now.Add(delay)
	}
	c.After(rates.Next.Sub(now))
}

func (r *SessionSpeeds) Update(readings []gateway.Speed) {
	if r.Values == nil && len(readings) > 0 {
		r.Values = make(map[sessionRef]*gateway.Speed, len(readings))
	}
	clear(r.Values)
	for i := range readings {
		s := &readings[i]
		if s.Live || s.Rated && s.Avg > 0 || slices.ContainsFunc(s.Curve, func(v *float64) bool { return v != nil }) {
			r.Values[sessionRef{s.Agent, s.Session}] = s
		}
	}
	if len(r.Values) == 0 {
		r.Open = ""
	}
}

func (r *SessionSpeeds) forSession(s *sessions.Session) *gateway.Speed {
	if len(r.Values) == 0 {
		return nil
	}
	var best *gateway.Speed
	sessions.EachGatewayKey(s, func(agent, id string) bool {
		v := r.Values[sessionRef{agent, id}]
		if v != nil && (best == nil || v.Live && !best.Live || v.Live == best.Live && v.Idle < best.Idle) {
			best = v
		}
		return true
	})
	return best
}

func (r *SessionSpeeds) button(c *ui.Context, id string, v *gateway.Speed) {
	speed := func(n float64) string {
		if !v.Rated {
			return "—"
		}
		return fmt.Sprintf("%.0f tok/s", n)
	}
	value := "平均 " + speed(v.Avg)
	if v.Live {
		value = speed(v.Now)
	}
	b := widgets.Tip(c, widgets.Action(c, "会话输出速度 "+id, func() {
		if r.Open == id {
			r.Open = ""
		} else {
			r.Open = id
		}
	}).Height(32).FillWidth().PaddingX(9).Gap(10), "本轮输出速度")
	b.Children(func() {
		widgets.Flex(ui.Box(c)).Height(22).Draw(func(p *ui.Painter, box ui.Rect) {
			drawSessionSpeed(p, box, v, false)
		})
		widgets.Label(c, value, 13, widgets.Ink).FontWeight(610)
	})
	if r.Open != id {
		return
	}
	open := true
	ui.PopoverBase(c, b, &open, func(panel ui.Element) {
		panel.Width(350).Padding(16, 19).Border(1, widgets.Line).Radius(5).Background(widgets.Paper).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .16))
		widgets.Row(c, 38).Children(func() {
			widgets.Heading(c, "输出速度")
			ui.Spacer(c)
			widgets.Label(c, value, 18, widgets.Ink).FontWeight(680)
		})
		ui.Box(c).FillWidth().Height(88).MarginY(12).Draw(func(p *ui.Painter, box ui.Rect) {
			drawSessionSpeed(p, box, v, true)
		})
		widgets.Rule(c)
		output := "—"
		if v.Rated {
			output = widgets.Number(int(v.Output))
		}
		widgets.Row(c, 66).Gap(12).Children(func() {
			for _, stat := range []widgets.NamedValue{{Value: speed(v.Avg), Name: "本轮平均"}, {Value: speed(v.Peak), Name: "峰值"}, {Value: output, Name: "输出 Token"}} {
				widgets.Flex(ui.Column(c)).Gap(7).Children(func() {
					widgets.Label(c, stat.Name, 13, widgets.Body)
					widgets.Tip(c, widgets.Label(c, stat.Value, 14, widgets.Ink).FontWeight(620), stat.Value)
				})
			}
		})
	})
	if !open {
		r.Open = ""
	}
}

// A nil sample is an interval between requests, distinct from a measured
// zero while a request is running. Never join across such intervals.
func drawSessionSpeed(p *ui.Painter, box ui.Rect, v *gateway.Speed, detailed bool) {
	peak := 1.0
	for _, n := range v.Curve {
		if n != nil {
			peak = max(peak, *n)
		}
	}
	base := box.Y + box.H - 3
	step := box.W / float32(max(1, len(v.Curve)-1))
	last := -1
	var px, py float32
	for i, n := range v.Curve {
		if n == nil {
			continue
		}
		x, y := box.X+float32(i)*step, base-float32(*n/peak)*(box.H-7)
		if last >= 0 && last == i-1 {
			p.Line(px, py, x, y, 1.7, widgets.Ink)
		} else {
			p.Fill(ui.Rect{X: x - 1, Y: y - 1, W: 2, H: 2}, widgets.Ink, 1)
			if last >= 0 {
				for start := px; start < x; start += 6 {
					p.Line(start, base, min(start+3, x), base, 1, widgets.Dim)
				}
				if detailed && x-px > 54 && i-last > 3 {
					p.Text(px+3, base-20, fmt.Sprintf("间隔 %ds", i-last-1), 12, widgets.Body)
				}
			}
		}
		px, py, last = x, y, i
	}
	if v.Live && last >= 0 && last == len(v.Curve)-1 {
		p.Fill(ui.Rect{X: px - 3, Y: py - 3, W: 6, H: 6}, widgets.Ink, 3)
	}
}
