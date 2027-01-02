package preferences

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type backupTestHost struct {
	Host
	t           *testing.T
	sheet       *core.Sheet
	invalidated bool
	applied     int
}

func (h *backupTestHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	s, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.PromptSheet(s)
}

func (h *backupTestHost) PromptSheet(s *core.Sheet) {
	if h.sheet != nil && h.sheet.Dismiss != nil {
		h.sheet.Dismiss()
	}
	h.sheet = s
}

func (h *backupTestHost) InvalidateUsage() { h.invalidated = true }

func (h *backupTestHost) ApplyRestoredSettings() { h.applied++ }

func (h *backupTestHost) ChangeAfter(_ string, apply func() error, after func()) {
	if err := apply(); err != nil {
		h.t.Fatal(err)
	}
	after()
}

func backupTestPage(t *testing.T) (*backupPage, *backupTestHost) {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	for _, key := range agentenv.Vars {
		t.Setenv(key, "")
	}
	t.Setenv("PATH", root)
	t.Setenv("CODEX_HOME", filepath.Join(root, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, ".claude"))
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	widgets.LoadDesign()
	h := &backupTestHost{t: t}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Sub: "Magpie 设置", ContentWidth: 366}, Host: h}
	d.RestoreSettings("备份与恢复", "")
	return &backupPage{Editor: d, width: d.ContentWidth}, h
}

func TestBackupSettings(t *testing.T) {
	p, host := backupTestPage(t)
	p.ContentWidth = 536
	tt := ui.NewTester(func(c *ui.Context) { p.SettingView(c, &Configuration{}) }, 536, 303)
	if err := tt.Click("备份设置"); err != nil {
		t.Fatal(err)
	}
	form := host.sheet
	tt = ui.NewTester(form.Body, 458, 650)
	for _, label := range []string{"自动备份", "备份间隔 每 6 小时", "每类保留 14 份", "MCP 服务"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := backup.LoadAuto()
	if err != nil || !got.Off || got.Hours != 6 || got.Keep != 14 || !got.NoMCP || got.NoSkills || got.Passphrase != "" {
		t.Fatal("automatic settings did not round-trip", err)
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale settings were accepted", err)
	}
}

func scrollBackupField(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatal("missing input", label)
	}
	tt.Scroll(150, 120, 0, r.Y-36)
	tt.Frame()
}

func fillBackupField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	scrollBackupField(t, tt, label)
	// widgets.Input labels the caption and the field alike.
	r, _ := tt.Find(label)
	tt.ClickAt(r.X+16, r.Y+r.H+24)
	if !tt.Focused(label) {
		t.Fatal("input did not receive focus", label)
	}
	tt.Type(value)
	tt.Frame()
}

func TestBackupSettingsFirstLogin(t *testing.T) {
	p, host := backupTestPage(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	p.editAutoBackup()
	if !ui.NewTester(host.sheet.Body, 458, 950).HasText("MAGPIE_NO_ACCOUNTS 已关闭订阅账户发现") {
		t.Fatal("missing explanation when sign-ins are unavailable")
	}
	// Magpie refuses even an empty sign-in bundle with discovery off.
	// Only allow the isolated empty profile with system credentials disabled.
	empty := t.TempDir()
	t.Setenv("CODEX_HOME", empty)
	if appdir.CodexHome() != empty || !settings.KeychainOff() {
		t.Fatal("expected an isolated empty account store")
	}
	t.Setenv("MAGPIE_NO_ACCOUNTS", "0")
	p.editAutoBackup()
	form := host.sheet
	tt := backupViewport(form.Body, 458, 260, false, 1)
	if tt.HasText("快照口令") {
		t.Fatal("login backup enabled without consent")
	}
	scrollBackupField(t, tt, "备份登录状态")
	if err := tt.Click("备份登录状态"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := form.Apply(t.Context()); err == nil {
		t.Fatal("accepted an empty passphrase")
	}
	scrollBackupField(t, tt, "确认快照口令")
	backupScreenshot(t, tt, "backup-login")
	const pass = "  fixture backup  "
	fillBackupField(t, tt, "快照口令", pass)
	if _, err := form.Apply(t.Context()); err == nil || tt.HasText(strings.TrimSpace(pass)) {
		t.Fatal("accepted an unconfirmed passphrase or showed its value")
	}
	fillBackupField(t, tt, "确认快照口令", pass)
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	form.Dismiss()
	cfg, err := backup.LoadAuto()
	if err != nil || cfg.Passphrase != pass || !cfg.SignIns {
		t.Fatal("login backup setup did not round-trip")
	}
	if made, err := backup.AutoTick(time.Now(), "Relayouter"); err != nil || made == nil {
		t.Fatal("scheduled snapshot failed", err)
	}
	v := backup.AutoStatus()
	if len(v.Backups) != 1 || !v.Backups[0].SignIns {
		t.Fatal("missing sealed sign-ins")
	}
	data, err := readAutoFile(v.Dir, v.Backups[0])
	var file struct{ SignIns []byte }
	if err != nil || json.Unmarshal(data, &file) != nil || len(file.SignIns) == 0 || bytes.Contains(data, []byte(pass)) {
		t.Fatal("invalid snapshot or cleartext passphrase")
	}
	if _, err := backup.OpenData(file.SignIns, pass); err != nil {
		t.Fatal("snapshot login data could not be opened")
	}
	if _, err := backup.OpenData(file.SignIns, strings.TrimSpace(pass)); err == nil {
		t.Fatal("login data opened with the wrong passphrase")
	}
}

func TestBackupDisabledDiscovery(t *testing.T) {
	p, host := backupTestPage(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	p.exportBackup()
	export := ui.NewTester(host.sheet.Body, 458, 820)
	if !export.HasText("MAGPIE_NO_ACCOUNTS") {
		t.Fatal("export did not explain the disabled sign-in option")
	}
	b := backup.Bundle{Version: 1, SignIns: &provider.SignIns{}}
	open := p.backupImportSheet("test", b)
	tt := ui.NewTester(open.Body, 458, 560)
	if !tt.HasText("MAGPIE_NO_ACCOUNTS") {
		t.Fatal("import did not explain the disabled sign-in option")
	}
	tt.Click("登录状态")
	if _, err := open.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "至少选择") {
		t.Fatal("allowed login restore with account discovery disabled", err)
	}
	t.Setenv("MAGPIE_NO_ACCOUNTS", "0")
	open = p.backupImportSheet("test", b)
	tt = ui.NewTester(open.Body, 458, 560)
	if err := tt.Click("登录状态"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	if _, err := open.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "订阅账号发现") {
		t.Fatal("account discovery was disabled after selection", err)
	}
}

func TestBackupSettingsLegacyLogin(t *testing.T) {
	for _, tc := range []struct {
		name    string
		signIns bool
	}{
		{"enabled", true},
		{"passphrase only", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, host := backupTestPage(t)
			cfg := backup.AutoConfig{
				Dir: t.TempDir(), NoSkills: true, Hours: 1, Keep: 3,
				SignIns: tc.signIns, Passphrase: "  only-in-this-fixture  ",
			}
			if err := backup.SaveAuto(cfg); err != nil {
				t.Fatal(err)
			}
			p.editAutoBackup()
			tt := ui.NewTester(host.sheet.Body, 458, 730)
			if tt.HasText(strings.TrimSpace(cfg.Passphrase)) {
				t.Fatal("stored passphrase leaked into the form")
			}
			for _, label := range []string{"备份间隔 每 6 小时", "每类保留 14 份"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			if _, err := host.sheet.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			cfg.Hours, cfg.Keep = 6, 14
			if got, err := backup.LoadAuto(); err != nil || got != cfg {
				t.Fatal("schedule edit changed existing login or library settings")
			}

			p.editAutoBackup()
			tt = ui.NewTester(host.sheet.Body, 458, 730)
			if err := tt.Click("停用登录状态备份并移除旧口令"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, err := host.sheet.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			cfg.SignIns, cfg.Passphrase = false, ""
			if got, err := backup.LoadAuto(); err != nil || got != cfg {
				t.Fatal("explicit removal failed or changed unrelated settings")
			}
		})
	}
}

func TestBackupSettingsStalePassphrase(t *testing.T) {
	p, host := backupTestPage(t)
	const original, replacement = "fixture-one", "fixture-two"
	cfg := backup.AutoConfig{SignIns: true, Passphrase: original}
	if err := backup.SaveAuto(cfg); err != nil {
		t.Fatal(err)
	}
	p.editAutoBackup()
	tt := ui.NewTester(host.sheet.Body, 458, 730)
	if err := tt.Click("每类保留 14 份"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cfg.Passphrase = replacement
	if err := backup.SaveAuto(cfg); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"keep", "clear"} {
		if action == "clear" {
			if err := tt.Click("停用登录状态备份并移除旧口令"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		_, err := host.sheet.Apply(t.Context())
		if !errors.Is(err, core.ErrChanged) {
			t.Fatal(action, "did not detect a passphrase-only change")
		}
		for _, secret := range []string{original, replacement} {
			if tt.HasText(secret) || strings.Contains(err.Error(), secret) {
				t.Fatal(action, "passphrase leaked into the form or error")
			}
		}
		if got, err := backup.LoadAuto(); err != nil || got != cfg {
			t.Fatal(action, "stale edit overwrote the newer configuration")
		}
	}
}

func TestBackupTimer(t *testing.T) {
	backupTestPage(t)
	cfg := backup.AutoConfig{Dir: t.TempDir(), Hours: 1}
	if err := backup.SaveAuto(cfg); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{DayStart: 5}); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go RunAutoBackup(ctx)
		synctest.Wait()
		time.Sleep(time.Minute)
		if len(backup.AutoStatus().Backups) != 0 {
			t.Fatal("timer fired before startup delay")
		}
		// Advance beyond the tick as collection can sleep while retrying
		// missing files under the same mutex used by AutoStatus.
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		v := backup.AutoStatus()
		if len(v.Backups) != 1 || v.Backups[0].App != "Relayouter" || v.Backups[0].Reason != backup.ReasonAuto {
			t.Fatal("missing scheduled Relayouter backup")
		}
		if _, err := readAutoFile(v.Dir, v.Backups[0]); err != nil {
			t.Fatal("scheduled file incompatible with the restore preview", err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(backup.AutoStatus().Backups) != 1 {
			t.Fatal("duplicated an unchanged snapshot")
		}
		if err := settings.Save(settings.Settings{DayStart: 2}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(backup.AutoStatus().Backups) != 2 {
			t.Fatal("timer missed a later change")
		}
		cancel()
		synctest.Wait()
		if err := settings.Save(settings.Settings{DayStart: 5}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if len(backup.AutoStatus().Backups) != 2 {
			t.Fatal("scheduled a backup after gateway shutdown")
		}
	})
}

func TestBackupLocalRestoreAndStalePreview(t *testing.T) {
	p, host := backupTestPage(t)
	dir := t.TempDir()
	if err := backup.SaveAuto(backup.AutoConfig{Off: true, Dir: dir}); err != nil {
		t.Fatal(err)
	}
	setDayStart := func(hour int) {
		t.Helper()
		if err := settings.Save(settings.Settings{DayStart: hour}); err != nil {
			t.Fatal(err)
		}
	}
	setDayStart(2)
	p.backupNow()
	v := backup.AutoStatus()
	if len(v.Backups) != 1 || v.Dir != dir || v.On {
		t.Fatalf("manual backup with timer disabled: %d versions, %s", len(v.Backups), v.Error)
	}
	b := v.Backups[0]
	setDayStart(5)
	p.status.Data = &backupStatus{auto: v}
	tt := ui.NewTester(p.rows, 366, 520)
	if err := tt.Click("预览 " + b.Name); err != nil {
		t.Fatal(err, tt.Texts())
	}
	form := host.sheet
	if settings.Load().DayStart != 5 || form == nil || form.Submit != "恢复此快照" || host.applied != 0 {
		t.Fatal("preview applied changes or did not offer a restore")
	}
	report, err := form.Apply(t.Context())
	if err != nil || settings.Load().DayStart != 2 {
		t.Fatal("restore failed", err, report)
	}
	form.Success(report)
	v = backup.AutoStatus()
	if !host.invalidated || host.applied != 1 || len(v.Backups) != 2 || v.Backups[0].Reason != backup.ReasonRestore || !strings.Contains(report, v.Backups[0].Name) {
		t.Fatal("missing restore point, invalidation or status", report)
	}
	p.previewAuto(dir, v.Backups[0])
	if _, err := host.sheet.Apply(t.Context()); err != nil || settings.Load().DayStart != 5 {
		t.Fatal("restore point did not roll back", err)
	}
	p.previewAuto(dir, b)
	if err := os.WriteFile(filepath.Join(dir, b.Name), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); err == nil || settings.Load().DayStart != 5 {
		t.Fatal("changed file was restored")
	}
	if _, err := readAutoFile(dir, backup.AutoBackup{Name: "../settings.json"}); err == nil {
		t.Fatal("unlisted file was accepted")
	}
}

func TestBackupLocalRestoreRequiresCopy(t *testing.T) {
	p, host := backupTestPage(t)
	if err := settings.Save(settings.Settings{DayStart: 2}); err != nil {
		t.Fatal(err)
	}
	p.backupNow()
	v := backup.AutoStatus()
	if len(v.Backups) != 1 {
		t.Fatal("missing snapshot")
	}
	p.previewAuto(v.Dir, v.Backups[0])
	// A configuration Magpie cannot collect must stop the restore before
	// the first write, even if the selected snapshot itself is intact.
	if err := os.WriteFile(settings.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "恢复前副本") {
		t.Fatal("missing pre-restore guard", err)
	}
	if got, err := os.ReadFile(settings.Path()); err != nil || string(got) != "{" || host.applied != 0 || len(backup.AutoStatus().Backups) != 1 {
		t.Fatal("failed checkpoint allowed a restore")
	}
}

func TestBackupEncryptedContents(t *testing.T) {
	p, host := backupTestPage(t)
	if err := settings.Save(settings.Settings{DayStart: 2, Name: "local fixture"}); err != nil {
		t.Fatal(err)
	}
	b := backup.Bundle{Version: 1, Created: time.Now(), Settings: &settings.Settings{DayStart: 5}, Library: (&library.Bundle{}).Leaving(library.PartMCP)}
	sealed, err := backup.Seal(b, "sample-only")
	if err != nil {
		t.Fatal(err)
	}
	opened, err := backup.Open(sealed, "sample-only")
	if err != nil {
		t.Fatal(err)
	}
	form := p.backupImportSheet("fixture"+backup.Ext, opened)
	defer form.Dismiss()
	tt := ui.NewTester(form.Body, 458, 570)
	if _, err := form.Apply(t.Context()); err == nil {
		t.Fatal("import defaulted to writing data")
	}
	if err := tt.Click("资源库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Texts(), "技能") || slices.Contains(tt.Texts(), "MCP 服务") || slices.Contains(tt.Texts(), "用量历史") {
		t.Fatal("offered a missing part", tt.Texts())
	}
	if err := tt.Click("资源库"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("偏好设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, message := range []string{
		"同一客户端的模型显示方式以备份中的明确选择为准，未指定的保留本机设置。",
		"收藏和最近使用会与本机记录合并，最近使用按备份顺序排在前面。旧备份未包含的记录会保留。",
	} {
		if !tt.HasText(message) {
			t.Error("missing import guidance", message)
		}
	}
	report, err := form.Apply(t.Context())
	if err != nil || settings.Load().DayStart != 5 || settings.Load().Name != "local fixture" {
		t.Fatal("settings-only restore failed", err)
	}
	form.Success(report)
	if host.applied != 1 || !host.invalidated {
		t.Fatal("import did not refresh restored settings and usage")
	}
}

func TestBackupGatewayKeyScope(t *testing.T) {
	p, _ := backupTestPage(t)
	at := time.Date(2026, 12, 29, 12, 45, 0, 0, time.FixedZone("fixture", -7*3600))
	b := backup.Bundle{Version: 2, Created: at, Settings: &settings.Settings{}, SettingsKeys: new(true), GatewayKeys: &[]access.Key{{}, {}}}
	form := p.backupImportSheet("fixture"+backup.Ext, b)
	defer form.Dismiss()
	tt := ui.NewTester(form.Body, 458, 560)
	for _, want := range []string{"不含本机设置", "网关密钥", "2 个，随偏好设置恢复", at.Local().Format(time.DateTime)} {
		if !tt.HasText(want) {
			t.Fatal("missing import detail", want, tt.Texts())
		}
	}
	if err := tt.Click("偏好设置"); err != nil || !tt.HasText("保留本机独有的网关密钥和账户组") {
		t.Fatal("missing gateway key preservation option", err)
	}
}

func backupFixture() *backupStatus {
	v := backup.AutoView{On: true, Hours: 24, Keep: 7, Dir: filepath.Join("C:/Demo", "Magpie", "auto-backups")}
	for i, name := range []string{"a", "b", "c", "d"} {
		b := backup.AutoBackup{Name: name, Made: time.Date(2026, 11, 7-i, 12, 30, 0, 0, time.Local), Size: 46894, Providers: 5}
		if i == 1 {
			b.Reason = backup.ReasonRestore
		}
		v.Backups = append(v.Backups, b)
	}
	return &backupStatus{auto: v, sync: syncStatus{
		server: "WebDAV 127.0.0.1", mode: "双向同步", last: "2026-11-07 12:30:00",
		kind: "WebDAV", interval: "手动", scope: []string{"偏好设置", "记忆"}, restoreScope: []string{"偏好设置"},
	}}
}

func backupScreenshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	folder := os.Getenv("RELAYOUTER_PREVIEWS")
	if folder == "" {
		return
	}
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(filepath.Join(folder, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func backupViewport(body func(*ui.Context), width, height int, dark bool, scale float32) *ui.Tester {
	widgets.Theme(dark)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).Background(widgets.Paper).Font(widgets.Tokens.Font.En).
			TextColor(widgets.Ink).FontSize(widgets.Tokens.Type.Body).Children(func() {
			widgets.ScrollPage(c, "备份与恢复", func() { body(c) })
		})
	}, width+24, height)
	tt.SetDark(dark)
	tt.SetScale(scale)
	tt.Frame()
	return tt
}

func TestBackupCompactRows(t *testing.T) {
	p, _ := backupTestPage(t)
	p.status.Data = backupFixture()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Background(widgets.Paper).Children(func() { p.rows(c) })
	}, 366, 620)
	for _, key := range []string{"本机快照", "备份设置", "立即备份", "查看全部", "预览 a", "预览与恢复", "导出加密备份", "导入加密备份", "远端同步", "同步预览", "同步状态"} {
		if r, ok := tt.Find(key); !ok || r.X < 0 || r.X+r.W > 366 || r.W < 20 {
			t.Fatal("missing or clipped", key, r)
		}
	}
	if _, ok := tt.Find("预览 d"); ok {
		t.Fatal("initial list is not compact")
	}
	backupScreenshot(t, tt, "backup-compact")
	if err := tt.Click("查看全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("预览 d"); !ok {
		t.Fatal("missing expanded version")
	}
	for _, size := range [][2]int{{536, 303}, {626, 483}} {
		p.width = float32(size[0])
		tt := ui.NewTester(func(c *ui.Context) {
			widgets.ScrollPage(c, "备份", func() { p.rows(c) })
		}, size[0], size[1])
		tt.Scroll(240, 200, 0, 480)
		tt.Frame()
		if r, ok := tt.Find("同步预览"); !ok || r.Y < 0 || r.Y+r.H > float32(size[1]) || r.X+r.W > p.width {
			t.Fatal("sync preview unreachable after expanding all versions", size, r)
		}
	}
}

func TestBackupLayout(t *testing.T) {
	p, host := backupTestPage(t)
	defer widgets.Theme(false)
	// Available content after the window chrome, section heading and
	// settings navigation at 560x420, 660x600 and 1024x760.
	for _, size := range []struct {
		name          string
		width, height int
		dark          bool
		scale         float32
	}{
		{"backup-small", 393, 303, false, 1},
		{"backup-dark", 393, 303, true, 1.5},
		{"backup", 469, 483, false, 1},
		{"backup-wide", 642, 679, true, 2},
	} {
		t.Run(size.name, func(t *testing.T) {
			p.width = float32(size.width)
			p.status.Data = backupFixture()
			p.status.Data.auto.SignIns = size.dark
			p.status.Data.auto.Dir = filepath.Join("C:/Demo", strings.Repeat("long directory/", 6), "snapshots")
			tt := backupViewport(p.rows, size.width, size.height, size.dark, size.scale)
			visible := func(labels ...string) {
				t.Helper()
				for _, label := range labels {
					r, ok := tt.Find(label)
					if !ok || r.X < 12 || r.X+r.W > p.width+12 || r.Y < 0 || r.Y+r.H > float32(size.height) || r.W < 10 {
						t.Fatal("missing or clipped", label, r)
					}
				}
			}
			visible("备份设置", "立即备份", "打开备份目录", "预览与恢复", "恢复前副本")
			backupScreenshot(t, tt, size.name)
			tt.Scroll(160, 180, 0, 700)
			tt.Frame()
			visible("导出加密备份", "导入加密备份", "同步预览", "WebDAV 设置", "从远端恢复")
			for _, action := range []string{"导出加密备份", "导入加密备份", "从远端恢复"} {
				if err := tt.Click(action); err != nil || host.sheet == nil || host.sheet.Title != action {
					t.Fatal("wrong destination", action, err)
				}
				host.PromptSheet(nil)
			}
			if size.name == "backup-dark" {
				backupScreenshot(t, tt, "backup-remote")
			}
			p.status.Data = &backupStatus{auto: backup.AutoView{Hours: 24, Keep: 7, Dir: "C:/Demo"}}
			tt.Frame()
			visible("临时预览", "配置同步")
			if !tt.HasText("暂无快照") {
				t.Fatal("no empty state")
			}
			if size.name == "backup" {
				backupScreenshot(t, tt, "backup-empty")
			}
		})
	}
}
