package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
)

type sessionSpeeds struct {
	server *gateway.Server
	next   time.Time
	values map[sessionRef]*gateway.Speed
	open   string
}

// Only the gateway serving this process owns a live meter. A read copies
// its short in-memory curves and requires no network or history scans.
func (d *desktop) updateSessionSpeeds(c *ui.Context) {
	rates := &d.sessionRates
	if d.running == nil || d.running.server != rates.server {
		*rates = sessionSpeeds{}
	}
	if d.running == nil || !d.foreground {
		return
	}
	now := time.Now()
	if !now.Before(rates.next) {
		rates.server = d.running.server
		rates.update(rates.server.Speeds())
		delay := time.Second
		if len(rates.values) == 0 {
			delay = 5 * time.Second
		}
		rates.next = now.Add(delay)
	}
	c.After(rates.next.Sub(now))
}

func (r *sessionSpeeds) update(readings []gateway.Speed) {
	if r.values == nil && len(readings) > 0 {
		r.values = make(map[sessionRef]*gateway.Speed, len(readings))
	}
	clear(r.values)
	for i := range readings {
		s := &readings[i]
		if s.Live || s.Rated && s.Avg > 0 || slices.ContainsFunc(s.Curve, func(v *float64) bool { return v != nil }) {
			r.values[sessionRef{s.Agent, s.Session}] = s
		}
	}
	if len(r.values) == 0 {
		r.open = ""
	}
}

func (r *sessionSpeeds) forSession(s *sessions.Session) *gateway.Speed {
	if len(r.values) == 0 {
		return nil
	}
	var best *gateway.Speed
	sessions.EachGatewayKey(s, func(agent, id string) bool {
		v := r.values[sessionRef{agent, id}]
		if v != nil && (best == nil || v.Live && !best.Live || v.Live == best.Live && v.Idle < best.Idle) {
			best = v
		}
		return true
	})
	return best
}

func (r *sessionSpeeds) button(c *ui.Context, id string, v *gateway.Speed) {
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
	b := action(c, "会话输出速度 "+id, func() {
		if r.open == id {
			r.open = ""
		} else {
			r.open = id
		}
	}).Height(32).FillWidth().PaddingX(9).Gap(10).Tooltip("本轮输出速度")
	b.Children(func() {
		flex(ui.Box(c)).Height(22).Draw(func(p *ui.Painter, box ui.Rect) {
			drawSessionSpeed(p, box, v, false)
		})
		label(c, value, 13, ink).FontWeight(610)
	})
	if r.open != id {
		return
	}
	open := true
	ui.PopoverBase(c, b, &open, func(panel ui.Element) {
		panel.Width(350).Padding(16, 19).Border(1, line).Radius(5).Background(paper).Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .16))
		row(c, 38).Children(func() {
			heading(c, "输出速度")
			ui.Spacer(c)
			label(c, value, 18, ink).FontWeight(680)
		})
		ui.Box(c).FillWidth().Height(88).MarginY(12).Draw(func(p *ui.Painter, box ui.Rect) {
			drawSessionSpeed(p, box, v, true)
		})
		rule(c)
		output := "—"
		if v.Rated {
			output = number(int(v.Output))
		}
		row(c, 66).Gap(12).Children(func() {
			for _, stat := range []namedValue{{speed(v.Avg), "本轮平均"}, {speed(v.Peak), "峰值"}, {output, "输出 Token"}} {
				flex(ui.Column(c)).Gap(7).Children(func() {
					label(c, stat.name, 13, body)
					label(c, stat.value, 14, ink).FontWeight(620).Tooltip(stat.value)
				})
			}
		})
	})
	if !open {
		r.open = ""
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
			p.Line(px, py, x, y, 1.7, ink)
		} else {
			p.Fill(ui.Rect{X: x - 1, Y: y - 1, W: 2, H: 2}, ink, 1)
			if last >= 0 {
				for start := px; start < x; start += 6 {
					p.Line(start, base, min(start+3, x), base, 1, dim)
				}
				if detailed && x-px > 54 && i-last > 3 {
					p.Text(px+3, base-20, fmt.Sprintf("间隔 %ds", i-last-1), 12, body)
				}
			}
		}
		px, py, last = x, y, i
	}
	if v.Live && last >= 0 && last == len(v.Curve)-1 {
		p.Fill(ui.Rect{X: px - 3, Y: py - 3, W: 6, H: 6}, ink, 3)
	}
}
