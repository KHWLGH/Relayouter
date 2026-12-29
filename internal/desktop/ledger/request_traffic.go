package ledger

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type trafficSample struct {
	at time.Time
	gateway.Traffic
}

// Sample only while the request list is visible. The gateway counters also
// include streaming replies that have yet to reach the ledger.
type trafficMeter struct {
	server  *gateway.Server
	samples []trafficSample
	rate    gateway.Traffic
	active  bool
}

func (m *trafficMeter) record(now time.Time, total gateway.Traffic, inFlight int) {
	const span = 3 * time.Second
	if n := len(m.samples); n > 0 {
		last := m.samples[n-1]
		if !now.After(last.at) || now.Sub(last.at) > span || total.Up < last.Up || total.Down < last.Down {
			m.samples = m.samples[:0]
		}
	}
	m.samples = append(m.samples, trafficSample{now, total})
	for len(m.samples) > 2 && now.Sub(m.samples[1].at) >= span {
		m.samples = m.samples[1:]
	}
	start := m.samples[0]
	elapsed := now.Sub(start.at).Seconds()
	m.active = elapsed > 0 && (inFlight > 0 || start.Traffic != total)
	if m.active {
		m.rate.Up = int64(math.Round(float64(total.Up-start.Up) / elapsed))
		m.rate.Down = int64(math.Round(float64(total.Down-start.Down) / elapsed))
	}
}

func (d *Explorer) trafficStatus(c *ui.Context) {
	run := d.Running
	if !d.Foreground || run == nil || run.Server == nil {
		ui.Spacer(c)
		return
	}
	area := widgets.Flex(ui.Row(c.Key("网关实时流量"))).Height(28).Center()
	m := ui.Local(area, "traffic", func() trafficMeter { return trafficMeter{} })
	if m.server != run.Server {
		*m = trafficMeter{server: run.Server}
	}
	now := c.Now()
	if n := len(m.samples); n == 0 || now.Sub(m.samples[n-1].at) >= time.Second {
		m.record(now, run.Server.Traffic(), run.Server.InFlight())
	}
	c.After(time.Second - now.Sub(m.samples[len(m.samples)-1].at))
	if !m.active {
		return
	}
	up, down := widgets.ByteLabel(m.rate.Up), widgets.ByteLabel(m.rate.Down)
	tip := "内置网关全部请求的实时速率（约 3 秒平均）"
	label := "↑ " + up + "/s   ↓ " + down + "/s"
	if area.Bounds().W < 176 {
		label = "↑" + strings.ReplaceAll(up, " ", "") + "/s  ↓" + strings.ReplaceAll(down, " ", "") + "/s"
	}
	widgets.Tip(c, area, tip+"\n"+label).Children(func() {
		widgets.Label(c, label, 12, widgets.Body).MinWidth(0)
	})
}
