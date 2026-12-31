package desktop

import (
	"context"
	"os"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *desktop) networkSwitch(c *ui.Context, title string, value bool, set func(bool)) {
	widgets.SwitchRow(c, title, value, false, func(on bool) {
		set(on)
		d.SavePreferences()
	})
}

// These flags are process-local. The engine reads them on each refresh,
// including after a switch is changed while the gateway is running.
func (d *desktop) applyNetwork() {
	flag := func(key string, on bool) {
		if on {
			os.Setenv(key, "1")
		} else {
			os.Setenv(key, "0")
		}
	}
	flag("RELAYOUTER_FX_OFF", d.network.DisableFX)
	flag("RELAYOUTER_EGRESS", d.network.Region)
}

// Only refresh once Open has selected Relayouter's own price cache.
// Cancellation covers both the timer and a fetch already in progress.
func (d *desktop) updatePriceTask() {
	if d.stopPrices != nil {
		d.stopPrices()
		d.stopPrices = nil
	}
	if !d.network.Prices || d.cache == nil {
		return
	}
	ctx, stop := context.WithCancel(d.Ctx)
	d.stopPrices = stop
	go func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if catalog.Stale() {
				read, cancel := context.WithTimeout(ctx, time.Minute)
				err := catalog.Sync(read)
				cancel()
				if err == nil && ctx.Err() == nil {
					d.Win.Update(func() {
						if ctx.Err() == nil {
							d.InvalidateUsage()
						}
					})
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}
