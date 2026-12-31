package preferences

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type UpdateState struct {
	Options         core.UpdatePrefs
	Worker          string
	Installing      bool
	offer           *mygo.Update
	installed       bool
	checking        bool
	waiting         bool
	status          string
	issue           string
	received, total int64
	cancel          context.CancelFunc
	timer           *time.Timer
	done            chan struct{}
}

func (u *UpdateState) Badge() bool {
	return u.offer != nil && (u.installed || u.offer.Version != u.Options.Skipped)
}

func (u *UpdateState) channel() string {
	if u.Options.Channel != "" {
		return u.Options.Channel
	}
	if strings.Contains(clientVersion, "-") {
		return "preview"
	}
	return "stable"
}

func (d *Editor) StartUpdates() {
	if appupdate.Feed == "" {
		return
	}
	u := &d.Updates
	delay := 10 * time.Second
	if u.Options.RemindAt > 0 {
		when := time.Unix(u.Options.RemindAt, 0)
		delay = min(24*time.Hour, max(delay, time.Until(when)))
		u.status = "将在 " + when.Format("01-02 15:04") + " 重新检查更新"
	} else if u.Options.Skipped != "" && u.status == "" {
		u.status = skippedUpdate(u.Options.Skipped)
	}
	// Offers belong to this process. Recheck after startup to restore
	// the notification even if the previous session checked recently.
	d.scheduleUpdate(delay)
}

func (d *Editor) scheduleUpdate(delay time.Duration) {
	u := &d.Updates
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	if d.Win == nil || appupdate.Feed == "" || u.installed || u.Options.Manual || d.Ctx.Err() != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		d.Win.Update(func() {
			if timer == u.timer && d.Ctx.Err() == nil {
				d.checkUpdate(false)
			}
		})
	})
	u.timer = timer
}

func (u *UpdateState) Stop() {
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	if u.cancel != nil {
		u.cancel()
	}
}

func (u *UpdateState) Wait() {
	if u.done != nil {
		<-u.done
	}
}

func (d *Editor) checkUpdate(manual bool) {
	u := &d.Updates
	if u.checking || u.Installing || u.installed || d.Win == nil || appupdate.Feed == "" || d.Ctx.Err() != nil {
		return
	}
	u.Stop()
	u.checking, u.issue = true, ""
	if manual {
		u.offer = nil
	}
	preview := u.channel() == "preview"
	ctx, cancel := context.WithTimeout(d.Ctx, 90*time.Second)
	u.cancel = cancel
	done := make(chan struct{})
	u.done = done
	go func() {
		defer close(done)
		defer cancel()
		offer, err := appupdate.Check(ctx, preview)
		d.Win.Update(func() {
			if d.Ctx.Err() != nil {
				return
			}
			u.checking, u.cancel = false, nil
			if err != nil {
				u.issue = err.Error()
				d.scheduleUpdate(time.Hour)
				return
			}
			u.status = ""
			reminder := u.Options.RemindAt != 0
			u.Options.RemindAt = 0
			u.Options.LastCheck = time.Now().Unix()
			u.offer = offer
			if offer == nil {
				u.status = "当前通道暂无新版本"
			} else if !manual && offer.Version == u.Options.Skipped {
				u.offer = nil
				u.status = skippedUpdate(offer.Version)
			}
			d.Host.SavePreferences()
			if !manual && !reminder && !u.Options.Manual && u.Options.AutoInstall && u.offer != nil && !d.Saving {
				d.installUpdate()
				return
			}
			d.scheduleUpdate(24 * time.Hour)
		})
	}()
}

func (d *Editor) installUpdate() {
	u := &d.Updates
	if u.offer == nil || u.checking || u.Installing || u.installed || d.Saving || d.Win == nil || d.Ctx.Err() != nil {
		return
	}
	u.Stop()
	u.Installing, u.issue = true, ""
	u.received, u.total = 0, 0
	ctx, cancel := context.WithCancel(d.Ctx)
	u.cancel = cancel
	done := make(chan struct{})
	u.done = done
	offer := u.offer
	// startRefresh defers new work while Installing. Let a refresh that
	// already captured the old executable path finish before replacing it.
	index := d.Host.IndexWorkerDone()
	u.waiting = index != nil
	go func() {
		defer close(done)
		defer cancel()
		if index != nil {
			select {
			case <-index:
			case <-ctx.Done():
			}
			d.Win.Update(func() { u.waiting = false })
		}
		worker, err := appupdate.Install(ctx, offer, func(n, total int64) {
			d.Win.Update(func() {
				if u.done == done && u.Installing {
					u.received, u.total = n, total
				}
			})
		})
		canceled := ctx.Err() != nil && worker == ""
		d.Win.Update(func() {
			if d.Ctx.Err() != nil {
				return
			}
			u.Installing, u.cancel = false, nil
			u.Worker = worker
			if err == nil {
				u.installed = true
				u.Options.Skipped = ""
				d.Host.SavePreferences()
			} else {
				if !canceled {
					u.issue = err.Error()
				}
				d.scheduleUpdate(24 * time.Hour)
			}
			d.Host.UpdateFinished()
		})
	}()
}

func (d *Editor) remindLater() {
	u := &d.Updates
	if u.offer == nil || u.Options.Manual || u.Installing || u.installed || u.checking {
		return
	}
	u.Options.RemindAt = time.Now().Add(24 * time.Hour).Unix()
	u.Options.Skipped = ""
	u.offer, u.issue = nil, ""
	d.Host.SavePreferences()
	d.StartUpdates()
}

func (d *Editor) skipUpdate() {
	u := &d.Updates
	if u.offer == nil || u.Installing || u.installed || u.checking {
		return
	}
	u.Options.Skipped = u.offer.Version
	u.status = skippedUpdate(u.offer.Version)
	u.offer, u.issue = nil, ""
	d.Host.SavePreferences()
}

func skippedUpdate(version string) string {
	return "已跳过 " + version + "，手动检查可再次查看。"
}

func (d *Editor) chooseChannel(channel string) {
	u := &d.Updates
	if u.checking || u.Installing || u.installed || u.channel() == channel {
		return
	}
	u.Options.Channel = channel
	u.Options.LastCheck, u.Options.RemindAt = 0, 0
	u.offer, u.status, u.issue = nil, "", ""
	d.Host.SavePreferences()
	d.checkUpdate(true)
}
