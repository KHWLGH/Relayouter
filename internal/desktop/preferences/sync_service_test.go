package preferences

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestSyncObjectStoreRoundTrip(t *testing.T) {
	for _, kind := range []string{"S3", "Azure"} {
		t.Run(kind, func(t *testing.T) {
			p, host := backupTestPage(t)
			const pass = "separate-phrase"
			const sas = "sv=fixture&sig=test-signature"
			var reads, writes atomic.Int32
			var object atomic.Value
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := "/bucket/private/magpie/magpie.magpie-backup"
				auth := strings.Contains(r.Header.Get("Authorization"), "Credential=fixture-id/")
				if kind == "Azure" {
					path = "/devstoreaccount1" + path
					auth = r.URL.Query().Get("sig") == "test-signature"
				}
				if !auth || r.URL.Path != path {
					t.Error("wrong object path or authorization")
					w.WriteHeader(http.StatusForbidden)
					return
				}
				data, _ := object.Load().([]byte)
				switch r.Method {
				case http.MethodGet:
					reads.Add(1)
					if data == nil {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					w.Header().Set("ETag", `"fixture"`)
					w.Write(data)
				case http.MethodPut:
					if data != nil || r.Header.Get("If-None-Match") != "*" {
						t.Error("unexpected overwrite")
						w.WriteHeader(http.StatusPreconditionFailed)
						return
					}
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					writes.Add(1)
					object.Store(body)
					w.Header().Set("ETag", `"fixture"`)
					w.WriteHeader(http.StatusCreated)
				default:
					t.Error("unexpected method", r.Method)
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer server.Close()
			if err := settings.Save(settings.Settings{DayStart: 5}); err != nil {
				t.Fatal(err)
			}
			preview := syncForm{kind: kind, preferences: true, passphrase: pass}
			if kind == "S3" {
				preview.address, preview.endpoint = "bucket/private", server.URL
				preview.user, preview.password = "fixture-id", "fixture-secret"
			} else {
				preview.address, preview.password = server.URL+"/devstoreaccount1/bucket/private", sas
			}
			plan, err := temporaryPlan(t.Context(), preview)
			if err != nil || !plan.Empty || reads.Load() == 0 || writes.Load() != 0 {
				t.Fatal("temporary preview must read without writing", err)
			}
			if _, ok := davsync.Load(); ok {
				t.Fatal("temporary preview created a saved configuration")
			}
			reads.Store(0)
			p.status.Data = &backupStatus{auto: backup.AutoStatus()}
			tt := ui.NewTester(p.rows, 366, 680)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(label, err)
				}
				tt.Frame()
			}
			click("配置同步")
			form := host.sheet
			tt = backupViewport(form.Body, 366, 300, false, 1.5)
			if kind == "S3" {
				click("同步服务 S3")
				backupScreenshot(t, tt, "backup-s3")
				fillBackupField(t, tt, "存储桶与目录", "bucket/private")
				fillBackupField(t, tt, "服务端点", server.URL)
				fillBackupField(t, tt, "访问密钥 ID", "fixture-id")
				fillBackupField(t, tt, "访问密钥", "fixture-secret")
			} else {
				click("同步服务 Azure Blob")
				backupScreenshot(t, tt, "backup-azure")
				fillBackupField(t, tt, "SAS 或账户密钥", server.URL+"/devstoreaccount1/bucket/private?"+sas)
			}
			fillBackupField(t, tt, "同步口令", pass)
			fillBackupField(t, tt, "确认同步口令", pass)
			for _, label := range []string{"供应商与路由组", "配置方案", "资源库", "记忆", "确认保存在本机"} {
				scrollBackupField(t, tt, label)
				click(label)
			}
			if _, err := form.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			s := localSyncStatus()
			cfg, ok := davsync.Load()
			if !ok || s.kind != kind || cfg.AutoEvery != davsync.Manual || reads.Load() != 0 || writes.Load() != 0 {
				t.Fatal("configuration was not local, manual or persisted")
			}
			if a, err := readArchiveSettings(); err != nil || a.remote {
				t.Fatal("backup bucket changed the local gateway's request archive")
			}
			p.configureSync(s, false)
			tt = ui.NewTester(host.sheet.Body, 400, 1600)
			if tt.HasText("test-signature") || tt.HasText("fixture-secret") || tt.HasText(pass) || host.sheet.Dirty() {
				t.Fatal("service credentials reached the editor")
			}

			p.status.Data.sync = s
			tt = ui.NewTester(p.rows, 366, 680)
			click("同步预览")
			form = host.sheet
			if form.Apply == nil || reads.Load() == 0 || writes.Load() != 0 {
				t.Fatal("preview should only read")
			}
			tt = ui.NewTester(form.Body, 400, 660)
			click("确认首次上传本机配置")
			if _, err := form.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			data, _ := object.Load().([]byte)
			bundle, err := backup.Open(data, pass)
			if err != nil || bundle.Settings == nil || bundle.Settings.DayStart != 5 || bundle.Keys || bundle.SignIns != nil {
				t.Fatal("wrong encrypted backup", err)
			}
			if err := settings.Save(settings.Settings{DayStart: 2}); err != nil {
				t.Fatal(err)
			}
			p.status.Data.sync = localSyncStatus()
			tt = ui.NewTester(p.rows, 366, 680)
			click("从远端恢复")
			form = host.sheet
			tt = ui.NewTester(form.Body, 400, 660)
			click("确认用远端最新版本覆盖本机配置")
			if _, err := form.Apply(t.Context()); err != nil || settings.Load().DayStart != 5 {
				t.Fatal("remote restore failed", err)
			}
			restored := localSyncStatus()
			if restored.notice == nil || !restored.undo {
				t.Fatal("missing restore history")
			}
			other := syncForm{kind: "GitHub", address: "fixture/other", password: "other-token",
				passphrase: "other-phrase", repeat: "other-phrase", preferences: true, confirmed: true}
			if err := other.save(restored); err != nil {
				t.Fatal(err)
			}
			switched := localSyncStatus()
			if switched.notice != nil || switched.undo || switched.applied != nil {
				t.Fatal("restore history followed the user to another service")
			}
			current, _ := davsync.Load()
			back := newSyncForm(current, kind)
			back.confirmed, back.passphrase, back.repeat = true, pass, pass
			if err := back.save(switched); err != nil {
				t.Fatal(err)
			}
			p.status.Data.sync = localSyncStatus()
			tt = ui.NewTester(p.rows, 366, 800)
			click("撤销远端恢复")
			if _, err := host.sheet.Apply(t.Context()); err != nil || settings.Load().DayStart != 2 || writes.Load() != 1 {
				t.Fatal("local undo failed or changed remote data", err)
			}
		})
	}
}

func TestSyncSwitchService(t *testing.T) {
	p, host := backupTestPage(t)
	p.configureSync(syncStatus{}, false)
	form := host.sheet
	tt := backupViewport(form.Body, 366, 280, false, 2)
	if err := tt.Click("同步服务 GitHub"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	backupScreenshot(t, tt, "backup-github")
	const pass = "repository-pass"
	fillBackupField(t, tt, "私有仓库与目录", "fixture/private/backups")
	fillBackupField(t, tt, "分支", "backups")
	fillBackupField(t, tt, "访问令牌", "fixture-token")
	fillBackupField(t, tt, "同步口令", pass)
	fillBackupField(t, tt, "确认同步口令", pass)
	for _, label := range []string{"Agent 自有设置文件", "用量历史", "包含脱敏后的会话标题", "作品页面及历史版本", "上传时包含密钥", "确认保存在本机"} {
		scrollBackupField(t, tt, label)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	gh, ok := davsync.Load()
	if !ok || gh.URL != "github://fixture/private/backups" || gh.Branch != "backups" || gh.Password != "fixture-token" ||
		!gh.Usage || !gh.SessionTitles || !gh.Pages || !gh.AgentFiles || !gh.Keys {
		t.Fatal("GitHub or scope settings missing")
	}
	s := localSyncStatus()
	change := newSyncForm(gh, "GitHub")
	change.confirmed, change.branch = true, "other"
	if err := change.save(s); err == nil {
		t.Fatal("reused saved credentials on another branch")
	}
	next := newSyncForm(gh, "S3")
	if next.keys || next.titles || next.address != "" || next.password != "" || next.branch != "" || next.passphrase != "" {
		t.Fatal("leaked GitHub settings into S3")
	}
	next.address, next.user, next.password = "s3://bucket/path", "access-id", "access-secret"
	next.endpoint, next.region, next.pathStyle = "http://127.0.0.1:1", "auto", true
	next.confirmed = true
	if err := next.save(s); err == nil {
		t.Fatal("reused the active passphrase for another service")
	}
	next.passphrase, next.repeat = "bucket-pass", "bucket-pass"
	if err := next.save(s); err != nil {
		t.Fatal(err)
	}
	if err := change.save(s); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale editor overwrote service")
	}
	bucket, ok := davsync.Load()
	if !ok || bucket.Endpoint != next.endpoint || !bucket.PathStyle || bucket.Region != "auto" {
		t.Fatal("S3 options missing")
	}
	edit := newSyncForm(bucket, "S3")
	edit.confirmed, edit.endpoint = true, "https://other.invalid"
	if err := edit.save(localSyncStatus()); err == nil {
		t.Fatal("reused S3 secrets at a different endpoint")
	}
	back := newSyncForm(bucket, "GitHub")
	if back.address != gh.URL || back.branch != gh.Branch || back.password != "" || back.passphrase != "" {
		t.Fatal("retained service did not restore only non-secret fields")
	}
	back.confirmed, back.passphrase, back.repeat = true, pass, pass
	if err := back.save(localSyncStatus()); err != nil {
		t.Fatal(err)
	}
	current, _ := davsync.Load()
	kept, ok := current.Kept("S3")
	if current.Password != gh.Password || current.Passphrase != pass || !ok || kept.Password != next.password {
		t.Fatal("service credentials crossed or were lost")
	}
}

func TestSyncRejectInvalidService(t *testing.T) {
	backupTestPage(t)
	for _, f := range []syncForm{
		{kind: "S3", address: "s3://bucket?token=private", user: "access"},
		{kind: "S3", address: "https://private.invalid/bucket", user: "access"},
		{kind: "S3", address: "s3://bucket", user: "access", endpoint: "https://user:private@host.invalid"},
		{kind: "GitHub", address: "owner/repo/../private"},
		{kind: "Azure", address: "https://account.blob.core.windows.net/container?sig=private"},
		{kind: "Azure", address: "https://account.blob.core.windows.net/container", password: "https://other.blob.core.windows.net/container?sig=private"},
	} {
		f.preferences, f.confirmed, f.passphrase, f.repeat = true, true, "separate", "separate"
		if f.password == "" {
			f.password = "sig=private"
		}
		if err := f.save(syncStatus{}); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("invalid service saved or disclosed", f.kind)
		}
	}
}

func TestSyncWebDAVCredentialChanges(t *testing.T) {
	backupTestPage(t)
	cfg := davsync.Config{URL: "https://dav.invalid/private", User: "fixture", Passphrase: "original", AutoEvery: 30}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	// Older clients allowed a username with an empty password.
	f := newSyncForm(cfg, "WebDAV")
	f.confirmed, f.agents = true, true
	if err := f.save(localSyncStatus()); err != nil {
		t.Error("scope edit rejected an unchanged login", err)
	}
	f.password = "fixture-password"
	if err := f.save(localSyncStatus()); err != nil {
		t.Fatal(err)
	}
	s := localSyncStatus()
	f.address, f.password, f.passphrase, f.repeat = "https://dav.invalid/public", "", "new-phrase", "new-phrase"
	if err := f.save(s); err == nil {
		t.Fatal("changed path reused a saved password")
	}
	f.user = ""
	if err := f.save(s); err != nil {
		t.Fatal("could not switch to anonymous access", err)
	}
	got, ok := davsync.Load()
	if !ok || got.User != "" || got.Password != "" || got.Passphrase != f.passphrase || !got.Agents || got.AutoEvery != 30 {
		t.Fatal("anonymous setup kept credentials or lost settings")
	}
}

func TestSyncAzureRetainedDestination(t *testing.T) {
	backupTestPage(t)
	// Legacy setups retained one inactive connection in Other, without Servers.
	azure := davsync.Server{URL: "azure://account/container/reports", Endpoint: "storage.invalid", Password: "sv=fixture&sig=original"}
	legacy := davsync.Config{URL: "https://dav.invalid", Password: "dav-password", Passphrase: "dav-phrase", Other: &azure}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "sync.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	f := newSyncForm(legacy, "Azure")
	f.confirmed, f.agents, f.passphrase, f.repeat = true, true, "container-phrase", "container-phrase"
	if err := f.save(localSyncStatus()); err != nil {
		t.Fatal("switching back reparsed the custom endpoint", err)
	}
	got, _ := davsync.Load()
	kept, ok := got.Kept("WebDAV")
	if got.Endpoint != azure.Endpoint || got.URL != azure.URL || got.Password != azure.Password || !got.Agents || !ok || kept.Password != legacy.Password {
		t.Fatal("custom Azure destination or previous service did not round-trip")
	}
	got.Endpoint = "https://private-login@storage.invalid"
	if err := davsync.Configure(got); err != nil {
		t.Fatal(err)
	}
	f = newSyncForm(got, "Azure")
	f.password, f.confirmed = "https://other.blob.core.windows.net/container?sv=fixture&sig=wrong", true
	if !f.keepAddress || f.save(localSyncStatus()) == nil {
		t.Fatal("a hidden destination accepted another container's SAS link")
	}
	const endpoint = "https://account.blob.core.windows.net:8443"
	f = syncForm{kind: "Azure", address: endpoint + "/container", password: "sig=fixture",
		confirmed: true, preferences: true, passphrase: "new-phrase", repeat: "new-phrase"}
	if err := f.save(localSyncStatus()); err != nil {
		t.Fatal(err)
	}
	got, _ = davsync.Load()
	if got.Endpoint != endpoint {
		t.Fatal("explicit Azure endpoint port was dropped")
	}
}

func TestSyncSignInsStayWithTargetWhenDiscoveryOff(t *testing.T) {
	backupTestPage(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	cfg := davsync.Config{URL: "https://dav.invalid/old", Passphrase: "fixture", SignIns: true,
		SignInsExcept: []string{"excluded"}, ProviderSettingsHere: true, UsageDays: 30}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	f := newSyncForm(cfg, "WebDAV")
	f.confirmed, f.agents = true, true
	if err := f.save(localSyncStatus()); err != nil {
		t.Fatal("unchanged target lost its existing sign-in setting", err)
	}
	got, _ := davsync.Load()
	if !got.SignIns || len(got.SignInsExcept) != 1 || got.SignInsExcept[0] != "excluded" || !got.ProviderSettingsHere || got.UsageDays != 30 {
		t.Fatal("lost settings during an unrelated edit")
	}
	f.address, f.passphrase, f.repeat = "https://dav.invalid/new", "replacement", "replacement"
	if err := f.save(localSyncStatus()); err == nil || !strings.Contains(err.Error(), "发现订阅账号") {
		t.Fatal("a different target inherited sign-in synchronization", err)
	}
}
