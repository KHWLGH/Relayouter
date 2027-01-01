package desktop

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestQuitBeforeStartupIndexAttached(t *testing.T) {
	testenv.IsolateAccounts(t)
	d := newDesktop()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d.Ctx = ctx
	// No executable or native window is needed. Let the worker open a
	// real index and enqueue its callbacks before the UI becomes ready.
	d.Updates.Worker = filepath.Join(t.TempDir(), "absent-worker.exe")
	updates := make(chan func(), 4)
	d.runRefresh(false, updates)
	task := d.indexTask
	<-d.IndexWorkerDone()
	if task.index == nil || d.Index != nil || len(updates) < 2 {
		t.Fatal("expected a queued, unattached index")
	}
	cancel()
	d.waitAndCloseIndex()
	for update := range updates {
		update()
	}
	if d.Index != nil || d.indexTask != nil || d.monitors != nil {
		t.Fatal("startup work was applied after quit")
	}
	_, err := task.index.Read(t.Context(), stats.Query{Period: usage.All})
	if err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("unclaimed index was left open: %v", err)
	}
}

// Registration, index attachment, provisional views and completion must
// stay in order regardless of which side finishes initialization first.
func TestStartupUpdatesStayOrdered(t *testing.T) {
	for _, count := range []int{0, 1, 3, 4} {
		updates := make(chan func(), 4)
		posted := make(chan func(), 4)
		var applied []int
		send := func(i int) {
			updates <- func() { applied = append(applied, i) }
		}
		for i := range count {
			send(i)
		}
		if count == 4 {
			close(updates)
		}
		attachStartup(updates, func(task func()) { posted <- task })
		if len(applied) != count {
			t.Fatalf("only %d of %d ready updates applied at startup", len(applied), count)
		}
		if count < 4 {
			for i := count; i < 4; i++ {
				send(i)
			}
			close(updates)
			for range 4 - count {
				select {
				case task := <-posted:
					task()
				case <-t.Context().Done():
					t.Fatal("blocked startup")
				}
			}
		}
		if !slices.Equal(applied, []int{0, 1, 2, 3}) {
			t.Fatalf("startup order with %d queued: %v", count, applied)
		}
	}
}
