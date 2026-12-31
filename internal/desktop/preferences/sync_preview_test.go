package preferences

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
)

func TestSyncTemporaryPreview(t *testing.T) {
	p, host := backupTestPage(t)
	var gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected DAV method %s", r.Method)
		}
		gets.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	p.status.Data = &backupStatus{auto: backup.AutoStatus(), sync: localSyncStatus()}
	tt := ui.NewTester(p.rows, 366, 560)
	if err := tt.Click("临时预览"); err != nil || host.sheet == nil || gets.Load() != 0 {
		t.Fatal("opening the form should stay local", err)
	}
	cfg := syncForm{kind: "WebDAV", address: server.URL + "/dav", user: "fixture-user", password: "fixture-password", passphrase: "fixture-pass", preferences: true}
	plan, err := temporaryPlan(t.Context(), cfg)
	if err != nil || !plan.Empty || gets.Load() == 0 {
		t.Fatal("failed to preview a new server", err)
	}
	if _, err := os.Stat(filepath.Join(settings.Dir(), "sync.json")); !os.IsNotExist(err) {
		t.Fatal("temporary preview created a persistent configuration")
	}
	form := p.syncPlanSheet(syncStatus{}, plan)
	if form.Apply != nil || form.SubmitLocal != nil {
		t.Fatal("temporary preview offered a write")
	}
	n := gets.Load()
	cfg.address += "?token=example"
	if _, err := temporaryPlan(t.Context(), cfg); err == nil || gets.Load() != n {
		t.Fatal("credentials in URL accepted")
	}
}

func TestSyncSavedPreviewConflict(t *testing.T) {
	p, host := backupTestPage(t)
	const pass = "fixture-decryption"
	remote, err := backup.Seal(backup.Bundle{Version: 1, Settings: &settings.Settings{DayStart: 5}}, pass)
	if err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int32
	var removed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected DAV method %s", r.Method)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		reads.Add(1)
		if removed.Load() {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(remote)
	}))
	defer server.Close()
	cfg := davsync.Config{URL: server.URL + "/private-folder", User: "fixture-user", Password: "fixture-password", Passphrase: pass, AutoEvery: davsync.Manual}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{DayStart: 2}); err != nil {
		t.Fatal(err)
	}
	s := localSyncStatus()
	p.status.Data = &backupStatus{auto: backup.AutoStatus(), sync: s}
	tt := ui.NewTester(p.rows, 366, 540)
	if err := tt.Click("同步状态"); err != nil {
		t.Fatal(err)
	}
	details := ui.NewTester(host.sheet.Body, 458, 550)
	if reads.Load() != 0 || !details.HasText("手动") {
		t.Fatal("local status caused I/O or missed the interval")
	}
	for _, secret := range []string{cfg.User, cfg.Password, cfg.Passphrase, "private-folder"} {
		if details.HasText(secret) || tt.HasText(secret) {
			t.Fatal("sensitive configuration visible in status")
		}
	}
	if err := details.Click("同步预览"); err != nil {
		t.Fatal(err)
	}
	form := host.sheet
	if reads.Load() == 0 || form.Apply == nil || settings.Load().DayStart != 2 {
		t.Fatal("preview did not compare the synthetic server safely")
	}
	tt = ui.NewTester(form.Body, 458, 800)
	if !tt.HasText("冲突  服务器 → 本机") || !tt.HasText("dayStart") {
		t.Fatal("replacement details missing", tt.Texts())
	}
	n := reads.Load()
	if _, err := form.Apply(t.Context()); err == nil || reads.Load() != n {
		t.Fatal("conflict sent without confirmation")
	}
	if err := tt.Click("确认按上列方向替换冲突项"); err != nil {
		t.Fatal(err)
	}
	// A different plan must stop in SyncPreviewed's read-only token check.
	removed.Store(true)
	if _, err := form.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "重新预览") || reads.Load() == n || settings.Load().DayStart != 2 {
		t.Fatal("stale server plan accepted", err)
	}
	tt.Frame()
	if err := tt.Click("重新预览"); err != nil || host.sheet == form || host.sheet.Apply == nil {
		t.Fatal("expired plan could not be refreshed", err)
	}
	form = host.sheet
	n = reads.Load()
	cfg.URL += "/new"
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); err == nil || reads.Load() != n {
		t.Fatal("changed target was contacted", err)
	}
}

func TestSyncPlanDetails(t *testing.T) {
	p, _ := backupTestPage(t)
	items := make([]davsync.Item, 9)
	for i := range items {
		items[i] = davsync.Item{Kind: "provider", Change: "changed", Name: fmt.Sprintf("fixture-%d", i)}
	}
	items[0] = davsync.Item{Kind: "plugin", Change: "added", Name: "https://fixture-user:fixture-password@localhost/repo?token=fixture-query"}
	plan := davsync.Plan{
		Parts:  []davsync.PartPlan{{Part: "providers", Do: "up", Replaces: true, Items: items}},
		Memory: &davsync.MemoryPlan{In: 2, Up: 1}, SignIns: 1, PluginsGone: []string{"old-plugin"},
	}
	form := p.syncPlanSheet(syncStatus{server: "WebDAV"}, plan)
	tt := ui.NewTester(form.Body, 458, 770)
	if form.Apply != nil || tt.HasText("fixture-password") || tt.HasText("fixture-query") || tt.HasText("fixture-8") {
		t.Fatal("missing token, redaction or collapsed list guard")
	}
	if err := tt.Click("再显示 1 项"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"fixture-8", "冲突  本机 → 服务器", "带入本机 2 条", "上传 1 条", "old-plugin"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %s", want)
		}
	}
}

func TestSyncPreviewOutgoingSignIns(t *testing.T) {
	p, host := backupTestPage(t)
	const pass = "fixture-pass"
	data, err := backup.Seal(backup.Bundle{Version: 1}, pass)
	if err != nil {
		t.Fatal(err)
	}
	var file atomic.Value
	file.Store(data)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Write(file.Load().([]byte))
		case http.MethodPut:
			b, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			file.Store(b)
			w.WriteHeader(http.StatusCreated)
		case http.MethodHead:
			w.Header().Set("Content-Length", strconv.Itoa(len(file.Load().([]byte))))
		default:
			t.Error("unexpected request", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	cfg := davsync.Config{URL: server.URL, Passphrase: pass, SignIns: true, AutoEvery: davsync.Manual,
		Providers: new(false), Profiles: new(false), Settings: new(false), Library: new(false), Memory: new(false)}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	login := `[{"agent":"gemini","user":"fixture@example.invalid","auth":{"access_token":"fixture-token"}}]`
	if err := os.WriteFile(filepath.Join(settings.Dir(), "logins.json"), []byte(login), 0600); err != nil {
		t.Fatal(err)
	}
	p.previewSync(localSyncStatus())
	form := host.sheet
	if form.Apply == nil || !bytes.Equal(file.Load().([]byte), data) {
		t.Fatal("outgoing sign-ins need a read-only preview with an explicit sync action")
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	b, err := backup.Open(file.Load().([]byte), pass)
	if err != nil || b.SignIns == nil || len(b.SignIns.Logins) != 1 {
		t.Fatal("local sign-in missing from uploaded backup", err)
	}
	if p.syncPlanSheet(localSyncStatus(), davsync.Plan{Follow: true, Token: "fixture"}).Apply != nil {
		t.Fatal("a follow-only preview offered to upload sign-ins")
	}
}

func TestSyncUndoChangedLocally(t *testing.T) {
	p, host := backupTestPage(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("undo contacted the server with %s", r.Method)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	cfg := davsync.Config{URL: server.URL, Passphrase: "fixture-only"}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{DayStart: 5}); err != nil {
		t.Fatal(err)
	}
	saved, err := backup.Seal(backup.Bundle{Version: 1, Settings: &settings.Settings{DayStart: 2}}, cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(settings.Dir(), "before"+backup.Ext)
	if err := os.WriteFile(path, saved, 0600); err != nil {
		t.Fatal(err)
	}
	// Model a prior sync and a later local edit without running a sync.
	key := sha256.Sum256([]byte(cfg.URL + "\x00" + cfg.User + "\x00" + cfg.Passphrase))
	now := time.Now()
	state, err := json.Marshal(map[string]any{
		"key":     fmt.Sprintf("%x", key),
		"notice":  davsync.Notice{At: now, Here: []string{"settings"}, Saved: "private-folder"},
		"applied": map[string]any{"at": now, "parts": []string{"settings"}, "file": path, "after": map[string]string{"settings": "previous"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "sync-state.json"), state, 0600); err != nil {
		t.Fatal(err)
	}
	s := localSyncStatus()
	if s.applied == nil || s.notice == nil || s.notice.Saved != "" {
		t.Fatal("local history missing or exposed its raw path")
	}
	withoutSettings := cfg
	withoutSettings.Settings = new(false)
	if err := davsync.Configure(withoutSettings); err != nil {
		t.Fatal(err)
	}
	p.undoSync(localSyncStatus())
	if _, err := host.sheet.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "偏好设置") || localSyncStatus().applied == nil {
		t.Fatal("disabled part lost its undo record or asked to overwrite", err)
	}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	p.undoSync(s)
	form := host.sheet
	if _, err := form.Apply(t.Context()); err == nil || settings.Load().DayStart != 5 {
		t.Fatal("post-sync changes lost")
	}
	tt := ui.NewTester(form.Body, 458, 460)
	if err := tt.Click("确认覆盖这些本机改动"); err != nil {
		t.Fatal(err)
	}
	report, err := form.Apply(t.Context())
	if err != nil || report != "偏好设置" || settings.Load().DayStart != 2 {
		t.Fatal("confirmed local undo failed", err)
	}
	form.Success(report)
	if host.applied != 1 || !host.invalidated {
		t.Fatal("undo did not apply restored settings")
	}
	if _, err := form.Apply(t.Context()); err == nil {
		t.Fatal("stale undo still actionable")
	}
}
