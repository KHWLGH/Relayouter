package desktop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type startupServices struct {
	cache     *stats.Cache
	pluginErr error
}

// Overlap disk I/O with MyGo startup. No listener or query runs before the
// cache paths have settled, and only the window thread installs monitors.
func prepareServices() <-chan startupServices {
	ready := make(chan startupServices, 1)
	go func() {
		var services startupServices
		if cache, err := stats.Open(); err == nil {
			services.cache = &cache
		}
		services.pluginErr = backend.LoadPlugins()
		ready <- services
	}()
	return ready
}

func (d *desktop) boot(ready <-chan startupServices) {
	d.GatewayBusy = true
	d.Refreshing = true
	d.refreshStage = "正在打开本机数据…"
	select {
	case services := <-ready:
		d.startServices(services)
	default:
		// Slow storage must not block the first frame or tray commands.
		done := make(chan struct{})
		d.workerDone = done
		go func() {
			defer close(done)
			services := <-ready
			d.Win.Update(func() { d.startServices(services) })
		}()
	}
}

func (d *desktop) startServices(services startupServices) {
	if d.Ctx.Err() != nil {
		return
	}
	d.cache = services.cache
	d.updatePriceTask()
	d.GatewayBusy = false
	d.LoadPluginPages(false)
	d.monitors = backend.StartMonitors(d.Ctx, d)
	if services.pluginErr != nil {
		d.gatewayError(services.pluginErr)
	} else {
		d.runGateway(!d.manualGateway)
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
}

func (d *desktop) StartGateway() {
	if !d.Saving {
		d.runGateway(true)
	}
}

func (d *desktop) StopGateway() {
	if d.Saving || d.GatewayBusy || d.checkingStop {
		return
	}
	if d.Running == nil {
		d.GatewayRetrying = false
		d.updateTray()
		return
	}
	if d.Dialog != nil {
		d.fromTray(nil)()
		return
	}
	// A tray action may arrive before the Agents screen has ever loaded.
	// Check the current connections off the window thread, including hidden ones.
	run := d.Running
	d.checkingStop = true
	go func() {
		catalog, err := connections.ReadAgents(d.Ctx)
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			d.checkingStop = false
			if err != nil {
				d.Tell(core.ErrorText(err))
				return
			}
			d.reviewGatewayStop(run, catalog)
		})
	}()
}

func (d *desktop) reviewGatewayStop(run *core.LocalGateway, catalog *connections.AgentCatalog) {
	if d.quitting || d.Saving || d.Dialog != nil || d.GatewayBusy || d.Running != run {
		return
	}
	connected := false
	for _, a := range catalog.Agents {
		if a.Connected {
			connected = true
			break
		}
	}
	busy := run.Server.Busy()
	if !connected && !busy.Any() {
		d.stopListener()
		return
	}
	d.revealWindow()
	d.commands = false
	s := &core.Sheet{Title: "停止本机网关", Submit: "停止网关"}
	s.Body = func(c *ui.Context) {
		busy = run.Server.Busy()
		if busy.Any() {
			widgets.Paragraph(c, fmt.Sprintf("正在处理 %d 个请求，%d 个会话在等待工具结果。现在停止可能中断这些任务。", busy.Requests, busy.Tools))
			c.After(time.Second)
		}
		widgets.Paragraph(c, "停止后，使用本机网关的客户端要等网关重新启动才能继续请求。")
		if connected {
			widgets.Paragraph(c, "如需恢复客户端原配置，可逐个预览并确认断开。断开也会影响共用该配置的其他程序。")
			d.ConnectedAgents(c, catalog)
		}
	}
	s.SubmitLocal = func() {
		if d.Dialog != s || d.Saving || d.GatewayBusy || d.Running != run {
			s.Issue = "网关状态已变化，请重新检查"
			return
		}
		if !busy.Any() && run.Server.Busy().Any() {
			s.Issue = "有新请求进入网关，请确认是否停止"
			return
		}
		d.PromptSheet(nil)
		d.stopListener()
	}
	d.PromptSheet(s)
}

func (d *desktop) stopListener() {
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
		d.Win.Update(func() {
			if d.gatewayDone != done || d.Ctx.Err() != nil || !d.externalGateway && !d.GatewayRetrying {
				return
			}
			if d.Saving {
				d.checkGatewayLater(done)
				return
			}
			start := !d.manualGateway
			if !start && d.GatewayRetrying {
				d.GatewayRetrying = false
				d.updateTray()
				return
			}
			d.runGateway(start)
		})
	})
}
