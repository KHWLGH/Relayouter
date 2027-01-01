package resources

import (
	"context"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type backgroundReport struct {
	at      time.Time
	updated []string
	issues  []string
	review  *ResourceLibrary
	pending *sourceChanges
}

// Only publish the immutable source list and revision of a catalog the
// user has seen. The worker must never read UI-owned selection or form state.
func (d *Library) TrackResourceReview(panel bool) {
	active := d.Section == "Library"
	d.reviewing.Store(d.Saving || active && (panel || d.selection != nil || d.Shelf.Busy))
	if d.Shelf.Stale {
		d.observed.Store(nil)
	} else if active && !d.Shelf.Busy {
		d.observed.Store(d.Shelf.Data)
	}
}

func (d *Library) deferSync(ctx context.Context) bool {
	return ctx.Err() != nil || d.PauseResourceSync.Load() || d.reviewing.Load()
}

func (r *backgroundReport) record(task string, res *library.Result, err error) {
	if err != nil {
		r.issues = append(r.issues, task+"失败，"+core.ErrorText(err))
		return
	}
	if res == nil {
		return
	}
	r.updated = append(r.updated, task)
	if n := len(library.Failed(res.Problems)); n > 0 {
		r.issues = append(r.issues, i18n.F("%s（%d 项写入受阻），请核对同步分配", task, n))
	}
}

// WhileServing owns the lifetime of this loop, including gateway restarts,
// tray operation and the exclusive lock shared with other Magpie clients.
func (d *Library) KeepResourceSync(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	var lastIssue string
	for ctx.Err() == nil {
		report := d.syncDue(ctx, library.Woken)
		issue := strings.Join(report.issues, "\n")
		if ctx.Err() == nil && (report.pending != nil || len(report.updated) > 0 || issue != "" && issue != lastIssue) {
			d.Win.Update(func() {
				if ctx.Err() != nil || d.Ctx.Err() != nil {
					return
				}
				if report.pending != nil {
					if lib := report.review; lib != nil && d.Shelf.Data == lib && !d.Shelf.Busy && !d.Shelf.Stale {
						core.DiscardData(&lib.changes)
						lib.changes.Data = report.pending
					}
					return
				}
				d.lastBackground = report
				if len(report.updated) > 0 {
					d.Shelf.Stale = true
					if d.Foreground && d.Section == "Library" && !d.Saving && d.selection == nil && !d.reviewing.Load() {
						core.LoadData(d.Runtime, &d.Shelf, true, ReadLibrary)
					}
				}
			})
		}
		lastIssue = issue
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Skip a busy catalog instead of queuing a write behind a user's preview,
// import, or recycle operation. Woken already syncs every project on wake.
func (d *Library) syncDue(ctx context.Context, woken func() (*library.Result, error)) backgroundReport {
	var report backgroundReport
	if d.deferSync(ctx) || !trashMu.TryLock() {
		return report
	}
	defer trashMu.Unlock()
	report.at = time.Now()
	lib := d.observed.Load()
	dir := settings.Dir()
	data, err := libraryBytes()
	if err != nil {
		report.record("读取资源库", nil, err)
		return report
	}
	if lib != nil && (lib.dir != dir || sha256.Sum256(data) != lib.revision) {
		report.review, report.pending = lib, &sourceChanges{catalog: true}
		return report
	}
	catalog, err := decodeLibrary(data)
	if err != nil {
		report.record("读取资源库", nil, err)
		return report
	}
	// Even before the first visit to Library (or while its view is stale),
	// Woken, worktree sync and PublishMemory can all propagate local edits.
	check := ResourceLibrary{dir: dir}
	if err := check.watchSources(ctx, catalog, true); err != nil {
		report.record("核对资源文件", nil, err)
		return report
	}
	if len(check.changes.Data.files) > 0 {
		report.review, report.pending = lib, check.changes.Data
		return report
	}
	if d.observed.Load() != lib || settings.Dir() != dir {
		return report
	}
	var woke *library.Result
	if !settings.Ref().NoWSLAgents && !d.deferSync(ctx) {
		woke, err = woken()
		report.record("WSL 补同步", woke, err)
	}
	if woke == nil && err == nil && !d.deferSync(ctx) {
		changes, err := worktreeChanges(ctx, catalog.Projects)
		if err != nil {
			report.record("检查工作树", nil, err)
		} else if len(changes) > 0 && !d.deferSync(ctx) {
			res, err := library.Sync()
			report.record("Git 工作树", res, err)
		}
	}
	if !d.deferSync(ctx) && memoryMu.TryLock() {
		defer memoryMu.Unlock()
		res, err := library.PublishMemory(true)
		report.record("记忆摘要", res, err)
	}
	return report
}

func (d *Library) backgroundStatus(c *ui.Context) {
	status := "运行中"
	switch {
	case d.PauseResourceSync.Load():
		status = "已在设置中关闭"
	case d.Running == nil:
		status = "等待内置网关启动"
	case d.reviewing.Load():
		status = "操作期间暂缓"
	}
	widgets.KeyValue(c, "资源库后台同步", status)
	last := d.lastBackground
	if len(last.updated) > 0 {
		widgets.KeyValue(c, "上次同步 "+last.at.Format("01/02 15:04"), strings.Join(last.updated, "、"))
	}
	for _, issue := range last.issues {
		widgets.Paragraph(c, issue)
	}
}
