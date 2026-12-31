package preferences

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestSyncEditorKeepsDraftsSeparate(t *testing.T) {
	p, host := backupTestPage(t)
	p.configureSync(syncStatus{}, false)
	form := host.sheet
	tt := ui.NewTester(form.Body, 458, 1700)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	click("同步服务 GitHub")
	click("高级设置")
	fillBackupField(t, tt, "私有仓库与目录", "test/isolated")
	fillBackupField(t, tt, "访问令牌", "token-for-repo")
	fillBackupField(t, tt, "同步口令", "repository-pass")
	fillBackupField(t, tt, "确认同步口令", "repository-pass")
	click("确认保存在本机")
	form.Issue = "先前错误"
	click("同步服务 WebDAV")
	if form.Issue != "" || !form.Dirty() || tt.HasText("test/isolated") {
		t.Fatal("service switch mixed drafts or cleared pending changes")
	}
	fillBackupField(t, tt, "WebDAV 地址", "https://example.invalid")
	if _, err := form.Apply(t.Context()); err == nil {
		t.Fatal("other service's confirmation or password was reused")
	}
	click("同步服务 GitHub")
	if !tt.HasText("提交者姓名") {
		t.Fatal("advanced fields collapsed")
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg, ok := davsync.Load()
	if !ok || cfg.URL != "github://test/isolated" || cfg.Password != "token-for-repo" || cfg.Passphrase != "repository-pass" {
		t.Fatal("active draft was lost")
	}
	host.PromptSheet(nil)
}

func TestSyncEditorDestinationChange(t *testing.T) {
	p, host := backupTestPage(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "0")
	cfg := davsync.Config{URL: "https://example.invalid/first", Passphrase: "initial", Keys: true, Usage: true, SessionTitles: true, SignIns: true, AutoEvery: davsync.Manual}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	p.configureSync(localSyncStatus(), false)
	form := host.sheet
	tt := ui.NewTester(form.Body, 458, 1700)
	if err := tt.Click("确认保存在本机"); err != nil {
		t.Fatal(err)
	}
	field, _ := tt.Find("WebDAV 地址")
	tt.ClickAt(field.X+380, field.Y+field.H+24)
	tt.Type("/other")
	tt.Frame()
	fillBackupField(t, tt, "同步口令", "replacement")
	fillBackupField(t, tt, "确认同步口令", "replacement")
	if !tt.HasText("同步目标已更改") {
		t.Fatal("the form did not recognize a different destination")
	}
	if _, err := form.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "请先确认") {
		t.Fatal("change of server retained consent", err)
	}
	if err := tt.Click("确认保存在本机"); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved, ok := davsync.Load()
	if !ok || saved.URL == cfg.URL || !saved.Usage || saved.Keys || saved.SignIns || saved.SessionTitles {
		t.Fatal("sensitive selections crossed destinations or ordinary scopes were lost")
	}
}

func TestSyncWebDAVSettingsAndRemoteRestore(t *testing.T) {
	p, host := backupTestPage(t)
	const user, password, pass = "test-user", "sample secret", "  separate fixture  "
	remote, err := backup.Seal(backup.Bundle{Version: 1, Settings: &settings.Settings{DayStart: 5, Name: "remote"}}, pass)
	if err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, pw, ok := r.BasicAuth()
		if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/private/") || !ok || u != user || pw != password {
			t.Error("unexpected method, target or credentials on loopback")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reads.Add(1)
		w.Write(remote)
	}))
	defer server.Close()
	if err := settings.Save(settings.Settings{DayStart: 2, Name: "local"}); err != nil {
		t.Fatal(err)
	}
	p.status.Data = &backupStatus{auto: backup.AutoStatus()}
	tt := ui.NewTester(p.rows, 366, 670)
	if err := tt.Click("配置同步"); err != nil {
		t.Fatal(err)
	}
	form := host.sheet
	tt = backupViewport(form.Body, 458, 260, false, 1.5)
	if !tt.HasText("手动双向同步") || form.Submit != "仅保存配置" || !form.Transient {
		t.Fatal("first setup did not disclose how synchronization starts")
	}
	backupScreenshot(t, tt, "backup-webdav")
	fillBackupField(t, tt, "WebDAV 地址", server.URL+"/private")
	fillBackupField(t, tt, "用户名", user)
	fillBackupField(t, tt, "服务密码", password)
	fillBackupField(t, tt, "同步口令", pass)
	fillBackupField(t, tt, "确认同步口令", pass)
	for _, name := range []string{"供应商与路由组", "配置方案", "资源库"} {
		scrollBackupField(t, tt, name)
		if name == "供应商与路由组" && !tt.HasText("不含本机设置") {
			t.Fatal("missing local settings exclusion")
		}
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := form.Apply(t.Context()); err == nil {
		t.Fatal("saved a configuration without consent")
	}
	if _, ok := davsync.Load(); ok || reads.Load() != 0 {
		t.Fatal("setup wrote or contacted webdav without confirmation")
	}
	scrollBackupField(t, tt, "确认保存在本机")
	backupScreenshot(t, tt, "backup-webdav-confirm")
	if err := tt.Click("确认保存在本机"); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	host.PromptSheet(nil)
	form.Success("")
	cfg, ok := davsync.Load()
	if !ok || cfg.URL != server.URL+"/private" || cfg.User != user || cfg.Password != password || cfg.Passphrase != pass || cfg.AutoEvery != davsync.Manual ||
		cfg.Keys || cfg.SignIns || !slices.Equal(cfg.Synced(), []string{"settings", "memory"}) || reads.Load() != 0 || host.applied != 0 {
		t.Fatal("save did not preserve scope, credentials or manual-only behavior")
	}

	s := localSyncStatus()
	p.status.Data.sync = s
	tt = ui.NewTester(p.rows, 366, 675)
	if err := tt.Click("从远端恢复"); err != nil {
		t.Fatal(err)
	}
	form = host.sheet
	tt = backupViewport(form.Body, 458, 260, false, 1.5)
	if !tt.HasText("不含本机设置") || tt.HasText("记忆") || tt.HasText("private") || tt.HasText(user) || tt.HasText(password) || tt.HasText(pass) {
		t.Fatal("remote restore scope or credential redaction is wrong")
	}
	if _, err := form.Apply(t.Context()); err == nil || reads.Load() != 0 || settings.Load().DayStart != 2 {
		t.Fatal("unconfirmed restore wrote or made a request")
	}
	scrollBackupField(t, tt, "确认用远端最新版本覆盖本机配置")
	if err := tt.Click("确认用远端最新版本覆盖本机配置"); err != nil {
		t.Fatal(err)
	}
	report, err := form.Apply(t.Context())
	if err != nil || !strings.Contains(report, "偏好设置") || settings.Load().DayStart != 5 || settings.Load().Name != "local" || reads.Load() != 1 {
		t.Fatal("remote settings restore failed", report, err)
	}
	form.Success(report)
	history := localSyncStatus()
	if !history.undo || history.notice == nil || !history.notice.Restored || host.applied != 1 || !host.invalidated {
		t.Fatal("missing pre-restore copy, notice or refresh")
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || reads.Load() != 1 {
		t.Fatal("stale restore ran twice")
	}

	p.status.Data.sync = history
	tt = ui.NewTester(p.rows, 366, 750)
	if err := tt.Click("撤销远端恢复"); err != nil {
		t.Fatal(err)
	}
	form = host.sheet
	report, err = form.Apply(t.Context())
	if err != nil || report != "偏好设置" || settings.Load().DayStart != 2 || localSyncStatus().undo || reads.Load() != 1 {
		t.Fatal("local restore undo failed", err)
	}
	form.Success(report)
	if host.applied != 2 {
		t.Fatal("undo did not refresh restored settings")
	}
}

func TestSyncWebDAVSaveGuards(t *testing.T) {
	p, host := backupTestPage(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("configuration contacted the server")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	c := davsync.Config{URL: server.URL, User: "fixture", Password: "password", Passphrase: "separate", AutoEvery: davsync.Manual}
	newForm := func() syncForm {
		f := newSyncForm(c, "WebDAV")
		f.password, f.passphrase, f.repeat, f.confirmed = c.Password, c.Passphrase, c.Passphrase, true
		return f
	}
	for _, mutate := range []func(*syncForm){
		func(f *syncForm) { f.address += "?secret=fixture" },
		func(f *syncForm) { f.address = "http://fixture:password@127.0.0.1/" },
		func(f *syncForm) { f.address = "s3://fixture" },
		func(f *syncForm) { f.repeat = "different" },
		func(f *syncForm) { f.password = f.passphrase },
		func(f *syncForm) {
			f.providers, f.preferences, f.profiles, f.library, f.memory = false, false, false, false, false
		},
	} {
		f := newForm()
		mutate(&f)
		if err := f.save(syncStatus{}); err == nil || strings.Contains(err.Error(), "fixture") {
			t.Fatal("invalid form accepted or sensitive input exposed")
		}
	}
	if _, ok := davsync.Load(); ok {
		t.Fatal("invalid form saved a configuration")
	}
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(settings.Dir(), "sync.json")
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := newForm().save(syncStatus{}); err == nil {
		t.Fatal("replaced an unreadable existing configuration")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "invalid" {
		t.Fatal("unreadable setup was modified")
	}
	c.AutoEvery, c.Usage, c.FollowServer = 30, true, true
	if err := davsync.Configure(c); err != nil {
		t.Fatal(err)
	}
	if err := newForm().save(syncStatus{}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("first setup overwrote an existing target")
	}
	s := localSyncStatus()
	p.configureSync(s, false)
	tt := ui.NewTester(host.sheet.Body, 458, 1200)
	if tt.HasText(c.Password) || tt.HasText(c.Passphrase) || !tt.HasText("每 30 分钟") {
		t.Fatal("saved credentials visible or schedule omitted")
	}
	for _, label := range []string{"Agent 配置", "确认保存在本机"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, ok := davsync.Load()
	if !ok || got.Password != c.Password || got.Passphrase != c.Passphrase || got.AutoEvery != 30 || !got.Usage || !got.FollowServer || !got.Agents {
		t.Fatal("editing changed the credentials or existing advanced options")
	}
	if _, err := host.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale editor overwrote another change")
	}
	s = localSyncStatus()
	change := newSyncForm(got, "WebDAV")
	change.confirmed = true
	change.address += "/other"
	if err := change.save(s); err == nil {
		t.Fatal("reused credentials for a different target")
	}
	p.restoreRemote(s)
	tt = ui.NewTester(host.sheet.Body, 458, 680)
	if err := tt.Click("确认用远端最新版本覆盖本机配置"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "插件") {
		t.Fatal("remote provider restore did not require plugin approval")
	}
	if err := tt.Click("允许安装远端配置中本机缺少的插件"); err != nil {
		t.Fatal(err)
	}
	if err := davsync.SetAuto(davsync.Manual); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("restore accepted another configuration")
	}
}

func TestSyncWebDAVPrivateAddress(t *testing.T) {
	p, host := backupTestPage(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("editing the saved address contacted the server")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	privateURL := strings.Replace(server.URL, "://", "://private-user:private-login@", 1) + "/private-path?token=private-sig%2B&x=1&x=2#private-fragment"
	cfg := davsync.Config{
		URL: privateURL, User: "fixture", Password: "private-password", Passphrase: "private-passphrase",
		AutoEvery: 30, FollowServer: true, Usage: true,
	}
	if err := davsync.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	s := localSyncStatus()
	if strings.Contains(s.server, "private-") || newSyncForm(cfg, "WebDAV").address != "" {
		t.Fatal("saved private URL reached the summary or draft")
	}
	p.configureSync(s, false)
	form := host.sheet
	tt := ui.NewTester(form.Body, 458, 1300)
	if tt.HasText("private-") || !tt.HasText("特殊参数") || form.Dirty() {
		t.Fatal("expected a hidden unchanged address")
	}
	for _, label := range []string{"更换 WebDAV 地址", "撤销更换地址", "Agent 配置", "确认保存在本机"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
		if label == "更换 WebDAV 地址" {
			fillBackupField(t, tt, "WebDAV 地址", server.URL+"/discard")
			fillBackupField(t, tt, "服务密码", "discarded-login")
		}
		if tt.HasText("private-") {
			t.Fatal("saved private value reached the editor")
		}
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, ok := davsync.Load()
	if !ok || got.URL != privateURL || got.Password != cfg.Password || got.Passphrase != cfg.Passphrase ||
		!got.Agents || !got.FollowServer || !got.Usage || got.AutoEvery != 30 {
		t.Fatal("scope edit lost saved URL, credentials or schedule")
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale form reused the private URL")
	}
	p.configureSync(localSyncStatus(), false)
	form = host.sheet
	tt = backupViewport(form.Body, 458, 1300, false, 1)
	if err := tt.Click("更换 WebDAV 地址"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	fillBackupField(t, tt, "WebDAV 地址", server.URL+"/new")
	scrollBackupField(t, tt, "确认保存在本机")
	if err := tt.Click("确认保存在本机"); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"服务密码", "同步口令", "确认同步口令"} {
		if _, err := form.Apply(t.Context()); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("changed target accepted missing credentials or disclosed saved data")
		}
		value := "replacement-key"
		if field == "服务密码" {
			value = "replacement-login"
		}
		fillBackupField(t, tt, field, value)
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, ok = davsync.Load()
	if !ok || got.URL != server.URL+"/new" || got.Password != "replacement-login" || got.Passphrase != "replacement-key" || got.AutoEvery != 30 {
		t.Fatal("new address or credentials not saved independently")
	}
}

func TestSyncFirstUpload(t *testing.T) {
	p, host := backupTestPage(t)
	var uploaded atomic.Value
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := uploaded.Load().([]byte)
		switch r.Method {
		case http.MethodGet:
			reads.Add(1)
			if data == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write(data)
		case http.MethodPut:
			if data != nil {
				t.Error("unexpected second upload")
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			uploaded.Store(body)
			w.WriteHeader(http.StatusCreated)
		case http.MethodHead:
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		default:
			t.Error("unexpected DAV method", r.Method)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	if err := settings.Save(settings.Settings{DayStart: 5}); err != nil {
		t.Fatal(err)
	}
	const pass = "fixture-upload"
	f := syncForm{kind: "WebDAV", address: server.URL, preferences: true, passphrase: pass, repeat: pass, confirmed: true}
	if err := f.save(syncStatus{}); err != nil || reads.Load() != 0 || uploaded.Load() != nil {
		t.Fatal("save should be local only", err)
	}
	p.previewSync(localSyncStatus())
	form := host.sheet
	if form.Apply == nil || reads.Load() == 0 || uploaded.Load() != nil {
		t.Fatal("preview failed or uploaded content")
	}
	if _, err := form.Apply(t.Context()); err == nil || uploaded.Load() != nil {
		t.Fatal("uploaded without confirmation")
	}
	tt := ui.NewTester(form.Body, 458, 560)
	if err := tt.Click("确认首次上传本机配置"); err != nil {
		t.Fatal(err)
	}
	result, err := form.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	form.Success(result)
	data, _ := uploaded.Load().([]byte)
	b, err := backup.Open(data, pass)
	if err != nil || b.Settings == nil || b.Settings.DayStart != 5 || b.Keys || b.SignIns != nil || b.Library != nil || b.Plugins != nil || host.applied != 1 {
		t.Fatal("wrong encrypted upload scope or missing refresh", err)
	}
}

func TestSyncPreviewedAppliesSettings(t *testing.T) {
	p, host := backupTestPage(t)
	const pass = "fixture-sync"
	remote, err := backup.Seal(backup.Bundle{Version: 1, Settings: &settings.Settings{DayStart: 5}}, pass)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("server-following sync attempted a write")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write(remote)
	}))
	defer server.Close()
	if err := settings.Save(settings.Settings{DayStart: 2}); err != nil {
		t.Fatal(err)
	}
	if err := davsync.Configure(davsync.Config{
		URL: server.URL, Passphrase: pass, AutoEvery: davsync.Manual, FollowServer: true,
		Providers: new(false), Profiles: new(false), Library: new(false), Memory: new(false),
	}); err != nil {
		t.Fatal(err)
	}
	p.previewSync(localSyncStatus())
	form := host.sheet
	if form.Apply == nil || form.Submit != "按预览同步" || settings.Load().DayStart != 2 || host.applied != 0 {
		t.Fatal("preview must be read-only and require explicit synchronization")
	}
	tt := ui.NewTester(form.Body, 458, 680)
	if tt.HasText("确认按上列方向替换冲突项") {
		if err := tt.Click("确认按上列方向替换冲突项"); err != nil {
			t.Fatal(err)
		}
	}
	report, err := form.Apply(t.Context())
	if err != nil || settings.Load().DayStart != 5 {
		t.Fatal("approved settings sync failed", err)
	}
	form.Success(report)
	if host.applied != 1 || !host.invalidated {
		t.Fatal("sync did not apply restored settings")
	}
}
