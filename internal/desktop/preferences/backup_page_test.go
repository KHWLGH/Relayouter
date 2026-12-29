package preferences

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/library"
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
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Sub: "备份", ContentWidth: 366}, Host: h}
	return &backupPage{Editor: d}, h
}

func TestBackupSettings(t *testing.T) {
	p, host := backupTestPage(t)
	tt := ui.NewTester(func(c *ui.Context) { p.SettingView(c, &Configuration{}) }, 366, 303)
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

func TestBackupLocalRestoreAndStalePreview(t *testing.T) {
	p, host := backupTestPage(t)
	dir := t.TempDir()
	if err := backup.SaveAuto(backup.AutoConfig{Off: true, Dir: dir}); err != nil {
		t.Fatal(err)
	}
	setTheme := func(theme string) {
		t.Helper()
		if err := settings.Save(settings.Settings{Theme: theme}); err != nil {
			t.Fatal(err)
		}
	}
	setTheme("light")
	p.backupNow()
	v := backup.AutoStatus()
	if len(v.Backups) != 1 || v.Dir != dir || v.On {
		t.Fatalf("manual backup with timer disabled: %d versions, %s", len(v.Backups), v.Error)
	}
	b := v.Backups[0]
	setTheme("dark")
	p.status.Data = &backupStatus{auto: v}
	tt := ui.NewTester(p.rows, 366, 520)
	if err := tt.Click("预览 " + b.Name); err != nil {
		t.Fatal(err, tt.Texts())
	}
	form := host.sheet
	if settings.Load().Theme != "dark" || form == nil || form.Submit != "恢复此备份" {
		t.Fatal("preview applied changes or did not offer a restore")
	}
	report, err := form.Apply(t.Context())
	if err != nil || settings.Load().Theme != "light" {
		t.Fatal("restore failed", err, report)
	}
	form.Success(report)
	v = backup.AutoStatus()
	if !host.invalidated || len(v.Backups) != 2 || v.Backups[0].Reason != backup.ReasonRestore || !strings.Contains(report, v.Backups[0].Name) {
		t.Fatal("missing restore point, invalidation or status", report)
	}
	p.previewAuto(dir, v.Backups[0])
	if _, err := host.sheet.Apply(t.Context()); err != nil || settings.Load().Theme != "dark" {
		t.Fatal("restore point did not roll back", err)
	}
	p.previewAuto(dir, b)
	if err := os.WriteFile(filepath.Join(dir, b.Name), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); err == nil || settings.Load().Theme != "dark" {
		t.Fatal("changed file was restored")
	}
	if _, err := readAutoFile(dir, backup.AutoBackup{Name: "../settings.json"}); err == nil {
		t.Fatal("unlisted file was accepted")
	}
}

func TestBackupEncryptedContents(t *testing.T) {
	p, _ := backupTestPage(t)
	b := backup.Bundle{Version: 1, Created: time.Now(), Settings: &settings.Settings{Theme: "dark"}, Library: (&library.Bundle{}).Leaving(library.PartMCP)}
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
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().Theme != "dark" {
		t.Fatal("settings-only restore failed", err)
	}
}

func TestBackupCompactRows(t *testing.T) {
	p, _ := backupTestPage(t)
	v := backup.AutoView{On: true, Hours: 24, Keep: 7, Dir: filepath.Join("C:/Demo", "Magpie", "auto-backups")}
	for i, name := range []string{"a", "b", "c", "d"} {
		b := backup.AutoBackup{Name: name, Made: time.Date(2026, 11, 7-i, 12, 30, 0, 0, time.Local), Size: 46894, Providers: 5}
		if i == 1 {
			b.Reason = backup.ReasonRestore
		}
		v.Backups = append(v.Backups, b)
	}
	p.status.Data = &backupStatus{auto: v, sync: syncStatus{server: "WebDAV · 127.0.0.1", mode: "双向同步", last: "2026-11-07 12:30:00"}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Background(widgets.Paper).Children(func() { p.rows(c) })
	}, 366, 540)
	for _, key := range []string{"备份设置", "立即备份", "查看全部", "预览 a", "创建加密备份", "从本机备份恢复", "同步预览", "同步状态"} {
		if r, ok := tt.Find(key); !ok || r.X < 0 || r.X+r.W > 366 || r.W < 20 {
			t.Fatal("missing or clipped", key, r)
		}
	}
	if _, ok := tt.Find("预览 d"); ok {
		t.Fatal("initial list is not compact")
	}
	if folder := os.Getenv("RELAYOUTER_PREVIEWS"); folder != "" {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		out, err := os.Create(filepath.Join(folder, "backup-compact.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("查看全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("预览 d"); !ok {
		t.Fatal("missing expanded version")
	}
	for _, size := range [][2]int{{536, 303}, {626, 483}} {
		p.ContentWidth = float32(size[0])
		tt := ui.NewTester(func(c *ui.Context) {
			widgets.ScrollPage(c, "备份", func() { p.rows(c) })
		}, size[0], size[1])
		tt.Scroll(240, 200, 0, 480)
		tt.Frame()
		if r, ok := tt.Find("同步预览"); !ok || r.Y < 0 || r.Y+r.H > float32(size[1]) || r.X+r.W > p.ContentWidth {
			t.Fatal("sync preview unreachable after expanding all versions", size, r)
		}
	}
}
