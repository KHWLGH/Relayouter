package inspector

import (
	"context"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type traceSource func(context.Context, int64, time.Duration) (gateway.TraceState, bool)

// A disconnected owner can return with a different set of request IDs.
// Start each connection with a full read, then long poll for deltas.
func watchTrace(ctx context.Context, read traceSource, publish func(*TraceView, string)) {
	var previous *TraceView
	var seq int64
	var pid int
	delay := 2 * time.Second
	for ctx.Err() == nil {
		var wait time.Duration
		if previous != nil {
			wait = 25 * time.Second
		}
		start := time.Now()
		state, ok := read(ctx, seq, wait)
		if ctx.Err() != nil {
			return
		}
		if !ok {
			if delay == 2*time.Second {
				publish(nil, "实时路由连接中断，正在自动重连")
			}
			previous, seq, pid = nil, 0, 0
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			delay = min(15*time.Second, delay*2)
			continue
		}
		delay = 2 * time.Second
		if state.By != nil {
			if pid != 0 && state.By.Pid != pid {
				// The new process may already have passed our last sequence.
				previous, seq, pid = nil, 0, 0
				continue
			}
			pid = state.By.Pid
		}
		if state.Seq < seq {
			previous = nil
		}
		if previous != nil && state.Seq == seq && len(state.Routes) == 0 && len(state.IDs) == len(previous.items) && state.Totals == previous.totals {
			// Some older gateways return immediately on an idle long poll.
			if remaining := time.Second - time.Since(start); remaining > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(remaining):
				}
			}
			continue
		}
		view := MergeTrace(previous, state)
		previous, seq = view, state.Seq
		publish(view, "")
	}
}

func (d *Inspector) followTrace(ctx context.Context, run *core.LocalGateway) {
	read := gateway.OwnerTrace
	if run != nil {
		read = func(ctx context.Context, after int64, wait time.Duration) (gateway.TraceState, bool) {
			return run.Server.Trace(ctx, after, wait), true
		}
	}
	watchTrace(ctx, read, func(view *TraceView, issue string) {
		d.Win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			d.Trace.Busy = false
			d.Trace.Issue = issue
			if view != nil {
				d.Trace.Data = view
			}
		})
	})
}

func (d *Inspector) stopTraceUpdates() {
	if d.Trace.Stop != nil {
		d.Trace.Stop()
		d.Trace.Stop = nil
	}
	d.Trace.Busy = false
}

func (d *Inspector) SetTraceHidden(hidden bool) {
	d.traceHidden = hidden
	if d.Sub != "请求路由" || !d.Live || d.TracePaused {
		return
	}
	if hidden {
		d.stopTraceUpdates()
	} else {
		d.LoadTrace(false)
	}
}

func (d *Inspector) SetTracePaused(paused bool) {
	d.TracePaused = paused
	if paused {
		d.stopTraceUpdates()
		d.Trace.Issue = ""
	} else {
		d.LoadTrace(true)
	}
}

func (d *Inspector) SetTraceMode(live bool) {
	d.Live = live
	d.RouteID = 0
	d.RouteMenu = core.Collection{}
	d.RouteFilter = ""
	d.TracePaused = false
	core.DiscardData(&d.Trace)
	d.LoadTrace(true)
}
