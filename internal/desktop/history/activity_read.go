package history

import (
	"context"
	"time"

	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

const ActivityInterval = 15 * time.Second

func (d *Browser) LoadActivity(force bool) {
	d.ActivityFilter.Days = d.SessionDays()
	f, prev := d.ActivityFilter, d.Activity.Data
	refresh := force || d.Activity.Stale || prev != nil && time.Since(d.ActivityChecked) >= ActivityInterval
	if d.Win == nil || d.Activity.Busy && f == d.activityPending && !force {
		return
	}
	if !refresh && prev != nil && prev.Filter == f {
		if d.Activity.Busy {
			d.Activity.Stop()
			d.Activity.Busy = false
		}
		d.Activity.Issue = ""
		return
	}
	d.activityPending = f
	if refresh || prev == nil {
		d.ActivityChecked = time.Now()
	}
	core.LoadData(d.Runtime, &d.Activity, true, func(ctx context.Context) (*sessionstats.SessionActivity, error) {
		return sessionstats.ReadActivity(ctx, f, prev, refresh)
	})
}
