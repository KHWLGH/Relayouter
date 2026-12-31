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
			d.LoadPluginPages(false)
			d.monitors = backend.StartMonitors(d.Ctx, d)
			if pluginErr != nil {
				d.gatewayError(pluginErr)
			} else {
				d.runGateway(allowed && !d.manualGateway)
			}
			d.Refreshing = false
			d.updatedStart.Confirm()
			d.updatedStart = nil
			if len(d.TrayPrefs.Picks) > 0 {
				d.FetchTrayCards()
			}
			force := d.refreshPending
			d.refreshPending = false
			d.startRefresh(force)
		})
	}()
}

func (d *desktop) StartGateway() {
	if !d.Saving {
		d.runGateway(true)
	}
}

func (d *desktop) StopGateway() {
	if d.Saving || d.GatewayBusy {
		return
	}
	if d.Running == nil {
		d.GatewayRetrying = false
		d.updateTray()
		return
	}
	d.GatewayBusy = true
	d.Running.Stop()
	d.updateTray()
}

func (d *desktop) gatewayError(err error) {
	msg := core.ErrorText(backend.GatewayError(err))
	if d.GatewayFailure != msg {
		d.Tell("网关启动失败，" + msg)
	}
	d.GatewayFailure = msg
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
	if start && !d.GatewayRetrying {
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
				d.GatewayRetrying, d.GatewayFailure = false, ""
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
			d.GatewayRetrying = backend.PortConflict(err) && !d.manualGateway
			if err != nil && !errors.Is(err, context.Canceled) {
				d.gatewayError(err)
			} else {
				d.GatewayFailure = ""
			}
			d.gatewayChanged()
			if external || d.GatewayRetrying {
				d.checkGatewayLater(done)
			}
		})
	}()
}

// A check belongs only to its originating attempt. Manual start, stop and
// port edits replace or cancel it before the timer can take the port.
func (d *desktop) checkGatewayLater(done chan struct{}) {
	time.AfterFunc(15*time.Second, func() {
		if d.Ctx.Err() != nil {
			return
		}
		allowed := backend.AutoStartAllowed()
		d.Win.Update(func() {
			if d.gatewayDone != done || d.Ctx.Err() != nil || !d.externalGateway && !d.GatewayRetrying {
				return
			}
			if d.Saving {
				d.checkGatewayLater(done)
				return
			}
			start := allowed && !d.manualGateway
			if !start && d.GatewayRetrying {
				d.GatewayRetrying = false
				d.updateTray()
				return
			}
			d.runGateway(start)
		})
	})
}
