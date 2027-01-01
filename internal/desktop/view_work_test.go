package desktop

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestRestoreRechecksScopeWithoutPendingWork(t *testing.T) {
	testenv.IsolateAccounts(t)
	d := newDesktop()
	d.Ctx = t.Context()
	d.Options.RefreshEvery = "0"
	d.viewWork.hidden = true
	d.Query.Period = usage.Today
	d.Page = &stats.Page{Query: d.Query} // earlier scope or local day
	d.Preview = map[usage.Period]*stats.Page{usage.Today: d.Page}
	d.Inspected = &stats.Request{Model: "no longer visible"}
	d.SearchTimer = time.NewTimer(time.Hour)
	defer d.SearchTimer.Stop()
	d.resumeView()
	if d.Page != nil || d.Preview != nil || d.Inspected != nil || d.SearchTimer != nil {
		t.Fatal("restore exposed stale requests with automatic refresh disabled")
	}
}

func TestHiddenIndexReadWaitsForRestore(t *testing.T) {
	d := newDesktop()
	d.Ctx = t.Context()
	d.viewWork.hidden = true
	d.Section = "02-Requests"
	d.Index = &stats.Index{} // no database may be accessed while hidden
	d.Page = &stats.Page{}
	d.Query.Search = "saved search"
	d.Selected = 7
	dialog := &core.Sheet{}
	d.Dialog = dialog
	old, cancel := context.WithCancel(d.Ctx)
	defer cancel()
	d.CancelRead, d.Reading = cancel, true
	d.finishRefresh("")
	d.finishRefresh("")
	if old.Err() == nil || d.CancelRead != nil || d.Reading ||
		d.viewWork != (viewWork{hidden: true, read: true}) {
		t.Fatalf("tray refresh did not supersede the old read: %+v", d.viewWork)
	}

	// The read path stops its search timer before checking for an index.
	// Use that to observe dispatch without starting a database worker.
	d.Index = nil
	d.SearchTimer = time.NewTimer(time.Hour)
	defer d.SearchTimer.Stop()
	d.resumeView()
	if d.SearchTimer != nil || d.Page != nil || d.viewWork != (viewWork{}) {
		t.Fatal("restore did not consume the pending read or discarded the wrong page")
	}
	d.SearchTimer = time.NewTimer(time.Hour)
	defer d.SearchTimer.Stop()
	d.resumeView()
	if d.SearchTimer == nil || d.Selected != 7 || d.Query.Search != "saved search" || d.Dialog != dialog {
		t.Fatal("repeat restore reloaded the page or lost the active edit")
	}
}

func TestHiddenQuotaUpdatesKeepTrayLive(t *testing.T) {
	d := newDesktop()
	d.Ctx = t.Context()
	d.Section, d.Tab = "01-Usage", "概览"
	d.viewWork.hidden = true
	d.QuotaReadAt = time.Now()
	d.quotaCacheChanged()
	d.quotaCacheChanged()
	if !d.viewWork.quota || !d.QuotaReadAt.IsZero() || !d.QuotaHistory.Stale {
		t.Fatal("background quota change was lost")
	}
	d.trayPanel = &mygo.Window{}
	d.quotaCacheChanged()
	if d.viewWork.quota {
		t.Fatal("open tray panel waited for the main window")
	}
	d.trayPanel = nil
	d.quotaCacheChanged()
	d.TrayPrefs.Picks = []string{"account"}
	d.quotaCacheChanged()
	if d.viewWork.quota {
		t.Fatal("tray indicator waited for the main window")
	}
	d.TrayPrefs.Picks = nil
	d.quotaCacheChanged()
	d.resumeView()
	if d.viewWork != (viewWork{}) {
		t.Fatal("pending quota refresh survived restore")
	}
}
