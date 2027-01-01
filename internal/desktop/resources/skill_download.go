package resources

import (
	"context"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type skillDownload struct {
	id atomic.Pointer[string]
}

// Each retry gets its own ID. A late click on an earlier attempt must
// never cancel the next download.
func (job *skillDownload) start(ctx context.Context) (context.Context, func()) {
	id := rand.Text()
	run, done := library.WithDownload(ctx, id)
	job.id.Store(&id)
	return run, func() {
		job.id.CompareAndSwap(&id, nil)
		done()
	}
}

func (job *skillDownload) view(c *ui.Context) {
	c.After(250 * time.Millisecond)
	id := job.id.Load()
	if id == nil {
		widgets.Empty(c, "正在准备…")
		return
	}
	state, ok := library.Download(*id)
	if !ok {
		widgets.Empty(c, "正在准备…")
		return
	}
	if state.Phase == "install" {
		widgets.Empty(c, "正在写入资源库…")
		return
	}
	label := "正在连接来源…"
	if state.Phase == "download" {
		label = "正在下载…"
		if state.Total > 0 {
			label = i18n.F("正在下载   %.0f%%  %.1f / %.1f MB", 100*float64(state.Got)/float64(state.Total), float64(state.Got)/1e6, float64(state.Total)/1e6)
		} else if state.Got > 0 {
			label = i18n.F("已下载 %.1f MB", float64(state.Got)/1e6)
		}
	}
	widgets.Paragraph(c, label)
	widgets.Button(c, "取消下载", false, func() { library.CancelDownload(*id) })
}

func downloadError(ctx context.Context, err error) error {
	if errors.Is(err, library.ErrCancelled) || errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("下载已取消，可以重新尝试")
	}
	return err
}

func (d *Library) prepareSkillDownload(title string, read func(context.Context) (*core.Sheet, error)) {
	var job skillDownload
	d.Host.PrepareWithProgress(title, job.view, func(ctx context.Context) (*core.Sheet, error) {
		run, done := job.start(ctx)
		defer done()
		form, err := read(run)
		return form, downloadError(run, err)
	})
}

// The library owns the cancellation boundary. It atomically switches from
// download to install before touching any files.
func trackSkillDownload(form *core.Sheet) {
	var job skillDownload
	apply := form.Apply
	form.Progress = job.view
	form.Apply = func(ctx context.Context) (string, error) {
		run, done := job.start(ctx)
		defer done()
		message, err := apply(run)
		if err != nil {
			return "", downloadError(run, err)
		}
		return message, nil
	}
}
