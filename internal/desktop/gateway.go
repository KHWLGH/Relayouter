package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Establish Magpie's cache paths once before the listener or the first
// query can start. The window and tray are already available during I/O.
func (d *desktop) boot() {
	d.GatewayBusy = true
	d.Refreshing = true
	d.refreshStage = "正在打开本机数据…"
	done := make(chan struct{})
	d.workerDone = done
	go func() {
		defer close(done)
		cache, err := stats.Open()
		pluginErr := backend.LoadPlugins()
		allowed := backend.AutoStartAllowed()
		d.Win.Update(func() {
			if d.Ctx.Err() != nil {
				return
			}
			if err == nil {
				d.cache = &cache
			}
			d.GatewayBusy = false
			d.monitors = backend.StartMonitors(d.Ctx, d)
			if pluginErr != nil {
				d.gatewayError(pluginErr)
			} else {
				d.runGateway(allowed && !d.manualGateway)
			}
			d.Refreshing = false
			if len(d.TrayPrefs.Picks) > 0 {
				d.FetchTrayCards()
			}
			force := d.refreshPending
			d.refreshPending = false
			d.startRefresh(force)
		})
	}()
}

func (d *desktop) StartGateway() { d.runGateway(true) }

func (d *desktop) StopGateway() {
	if d.Running == nil || d.GatewayBusy {
		return
	}
	d.GatewayBusy = true
	d.Running.Stop()
	d.updateTray()
}

func (d *desktop) gatewayError(err error) {
	d.GatewayFailure = core.ErrorText(err)
	d.Tell("网关启动失败   ·   " + d.GatewayFailure)
	d.updateTray()
}

func (d *desktop) gatewayChanged() {
	d.GatewayBusy = false
	d.Gate.Stale = true
	if d.Section == "Gateway" {
		d.FetchSection(true)
	}
	if d.Sub == "请求路由" && d.Live && (d.Running != nil || !d.externalGateway || d.Trace.Issue != "") {
		d.LoadTrace(true)
	}
	d.updateTray()
}

func (d *desktop) runGateway(start bool) {
	if d.GatewayBusy || d.Running != nil || d.Ctx.Err() != nil {
		return
	}
	d.GatewayBusy = true
	if start {
		d.GatewayFailure = ""
		d.updateTray()
	}
	ctx, stop := context.WithCancel(d.Ctx)
	done := make(chan struct{})
	d.gatewayDone = done
	go func() {
		defer close(done)
		defer stop()
		external, err := backend.Serve(ctx, start, func(server *gateway.Server) {
			d.Win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				d.externalGateway = false
				d.Running = &core.LocalGateway{Server: server, Stop: stop}
				d.gatewayChanged()
			})
		})
		d.Win.Update(func() {
			if d.Ctx.Err() != nil {
				return
			}
			d.externalGateway = external
			d.Running = nil
			d.gatewayChanged()
			if external {
				// Only watch while another process owns the port. As in
				// Magpie, recheck after 15s and honor a pause or manual stop.
				time.AfterFunc(15*time.Second, func() {
					if d.Ctx.Err() != nil {
						return
					}
					allowed := backend.AutoStartAllowed()
					d.Win.Update(func() {
						if d.gatewayDone == done {
							d.runGateway(allowed && !d.manualGateway)
						}
					})
				})
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				d.gatewayError(err)
			}
		})
	}()
}
