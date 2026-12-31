package preferences

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestSyncFailureBelongsToTarget(t *testing.T) {
	backupTestPage(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	cfg := davsync.Config{URL: server.URL, Passphrase: "fixture", AutoEvery: davsync.Manual}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if davsync.SyncNow(t.Context()) == nil || len(localSyncStatus().issues) == 0 {
		t.Fatal("first failure missing from local status")
	}
	cfg.URL += "/new"
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if len(localSyncStatus().issues) != 0 {
		t.Fatal("old failure shown on a new target")
	}
}

func syncRestoreFixture(t *testing.T) (*backupPage, *backupTestHost, davsync.Config) {
	t.Helper()
	p, host := backupTestPage(t)
	const pass = "restore-fixture"
	remote := settings.Defaults()
	remote.DayStart = 5
	data, err := backup.Seal(backup.Bundle{Version: 1, Settings: &remote}, pass)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(data)
	}))
	t.Cleanup(server.Close)
	cfg := davsync.Config{URL: server.URL, Passphrase: pass, AutoEvery: davsync.Manual,
		Providers: new(false), Profiles: new(false), Library: new(false)}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{DayStart: 2}); err != nil {
		t.Fatal(err)
	}
	return p, host, cfg
}

func TestSyncRestoreMissingHistory(t *testing.T) {
	p, host, _ := syncRestoreFixture(t)
	// The backup can be applied even when the state file cannot be saved.
	if err := os.Mkdir(filepath.Join(settings.Dir(), "sync-state.json"), 0700); err != nil {
		t.Fatal(err)
	}
	p.restoreRemote(localSyncStatus())
	tt := ui.NewTester(host.sheet.Body, 458, 680)
	if err := tt.Click("确认用远端最新版本覆盖本机配置"); err != nil {
		t.Fatal(err)
	}
	report, err := host.sheet.Apply(t.Context())
	if err != nil || settings.Load().DayStart != 5 || localSyncStatus().undo || !strings.Contains(report, "副本") || strings.Contains(report, "可在") {
		t.Fatal("reported an unavailable undo after restore", report, err)
	}
}

func TestSyncRestoreHistory(t *testing.T) {
	p, host, cfg := syncRestoreFixture(t)
	if _, err := davsync.Restore(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := localSyncStatus()
	if !s.undo || s.notice == nil {
		t.Fatal("missing restore record")
	}
	p.syncNotice(s)
	if host.sheet.Title != "远端恢复记录" {
		t.Fatal("restore was presented as a sync conflict")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := host.sheet.Apply(cancelled); !errors.Is(err, context.Canceled) || !localSyncStatus().undo {
		t.Fatal("cancelled dismissal removed the restore record", err)
	}
	// Even a restore with no differences updates the last successful operation.
	if parts, err := davsync.Restore(t.Context()); err != nil || len(parts) != 0 {
		t.Fatal("expected identical settings", parts, err)
	}
	if _, err := host.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale dismissal accepted", err)
	}
	cfg.Settings = new(false)
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	p.undoRestore(localSyncStatus())
	if _, err := host.sheet.Apply(t.Context()); err == nil || !localSyncStatus().undo {
		t.Fatal("scope change consumed the restore record without restoring the settings")
	}
	cfg.Settings = new(true)
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	p.undoRestore(localSyncStatus())
	if result, err := host.sheet.Apply(t.Context()); err != nil || settings.Load().DayStart != 2 {
		t.Fatal("could not undo after restoring the scope", result, err, settings.Load().DayStart)
	}
}

func TestSyncBusyActions(t *testing.T) {
	p, host := backupTestPage(t)
	if err := davsync.Configure(davsync.Config{URL: "https://dav.invalid", Passphrase: "fixture"}); err != nil {
		t.Fatal(err)
	}
	p.status.Data = &backupStatus{sync: localSyncStatus()}
	tt := ui.NewTester(p.rows, 400, 880)
	for _, saving := range []bool{false, true} {
		p.status.Busy, p.Saving = !saving, saving
		tt.Frame()
		for _, label := range []string{"同步状态", "WebDAV 设置", "从远端恢复"} {
			if _, ok := tt.Find(label); !ok {
				t.Fatal("missing action", label)
			}
			tt.Click(label)
			if host.sheet != nil {
				t.Fatal("opened a stale action while busy", label)
			}
		}
	}
	p.Saving = false
	tt.Frame()
	if err := tt.Click("同步状态"); err != nil || host.sheet == nil {
		t.Fatal("status remained disabled", err)
	}
	details := ui.NewTester(host.sheet.Body, 458, 680)
	if err := details.Click("刷新本机状态"); err != nil || host.sheet != nil {
		t.Fatal("could not leave the stale status sheet to refresh", err)
	}
}
