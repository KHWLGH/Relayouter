package preferences

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func prepareSessionReads(t *testing.T, r *settings.SessionReads) string {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	t.Setenv("MAGPIE_NO_STATS", "1")
	if sessions.ClaudeDir() != root {
		t.Fatal("unisolated Claude directory")
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads { return r }); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSessionPermissionsRestoredDirectory(t *testing.T) {
	root := prepareSessionReads(t, &settings.SessionReads{Asked: true, All: true, Agents: map[string]bool{"claude": true}})
	load := func() sessionPermissions {
		t.Helper()
		v, err := ReadSettings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return v.reads
	}
	p := load()
	if !slices.Contains(p.missing, "claude") || !p.reads.Reads("claude") {
		t.Fatal("saved permission vanished with its directory", p)
	}
	if err := p.setAgent("claude", false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0700); err != nil {
		t.Fatal(err)
	}
	p = load()
	if !slices.Contains(p.found, "claude") || len(p.missing) > 0 || sessions.Reads("claude") || !p.reads.Kept["claude"] {
		t.Fatal("directory restored the revoked grant", p)
	}
	if _, pending := p.state("claude", false); pending {
		t.Fatal("individually disabled agent was marked new")
	}
	if !sessions.Reads("other") {
		t.Fatal("individual revocation changed the default")
	}
}

func TestSessionPermissionsFutureAndConflicts(t *testing.T) {
	root := prepareSessionReads(t, &settings.SessionReads{Asked: true, Agents: map[string]bool{"saved": true, "disabled": false}, Kept: map[string]bool{"disabled": true}})
	load := func() sessionPermissions {
		return sessionPermissionList(settings.Load().SessionReads, sessions.Found())
	}
	p := load()
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.setFuture(true); !errors.Is(err, core.ErrChanged) || sessions.Reads("claude") {
		t.Fatal("stale agent list allowed an unreviewed directory", err)
	}
	p = load()
	if _, pending := p.state("claude", false); !pending {
		t.Fatal("newly detected agent not offered a choice")
	}
	if err := p.setFuture(true); err != nil {
		t.Fatal(err)
	}
	if sessions.Reads("claude") || !sessions.Reads("new-agent") || !sessions.Reads("saved") || sessions.Reads("disabled") {
		t.Fatal("default changed an existing switch")
	}
	if err := p.setAgent("saved", false); !errors.Is(err, core.ErrChanged) || !sessions.Reads("saved") {
		t.Fatal("stale permission was accepted", err)
	}
	if err := p.disableAll(); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale bulk request was accepted", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	p = load()
	if !slices.Contains(p.found, "codex") || !sessions.Reads("codex") {
		t.Fatal("new agent did not inherit the default", p)
	}
	if err := p.setFuture(false); err != nil {
		t.Fatal(err)
	}
	if !sessions.Reads("codex") || !sessions.Reads("saved") || sessions.Reads("new-agent") || !settings.Load().SessionReads.Kept["disabled"] {
		t.Fatal("turning the default off revoked existing grants")
	}
}

func TestSessionPermissionsFirstChoice(t *testing.T) {
	prepareSessionReads(t, &settings.SessionReads{All: true, Agents: map[string]bool{"unapproved": true}})
	p := sessionPermissionList(settings.Load().SessionReads, []string{"codex"})
	if p.future() || p.allowed(p.missing) != 0 {
		t.Fatal("permission before consent")
	}
	if err := p.setAgent("codex", true); err != nil {
		t.Fatal(err)
	}
	if !sessions.Reads("codex") || sessions.Reads("unapproved") || sessions.Reads("other") {
		t.Fatal("first decision activated other agents")
	}
}

type sessionPermissionHost struct {
	pluginProbeHost
	invalidated int
}

func (h *sessionPermissionHost) InvalidateUsage() { h.invalidated++ }

func TestSessionPermissionsPage(t *testing.T) {
	prepareSessionReads(t, &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true, "gemini": true, "agy": false}, Kept: map[string]bool{"agy": true}})
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	h := &sessionPermissionHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Section: "Advanced", Sub: "会话权限"}, Host: h, settingsGroup: "隐私与安全"}
	d.Clients.Names = map[string]string{"agy": "Antigravity CLI", "gemini": "Gemini CLI"}
	page := func(w, h int, dark bool, scale float32) *ui.Tester {
		d.ContentWidth, d.ContentHeight = float32(w)-24, float32(h)
		d.Settings.Data = &Configuration{reads: sessionPermissionList(settings.Load().SessionReads, []string{"codex", "claude", "agy"})}
		widgets.Theme(dark)
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().PaddingX(12).Background(widgets.Paper).Children(func() { d.SettingView(c, d.Settings.Data) })
		}, w, h)
		tt.SetDark(dark)
		tt.SetScale(scale)
		tt.Frame()
		return tt
	}
	for _, size := range []struct {
		w, h  int
		dark  bool
		scale float32
		name  string
	}{
		{560, 620, true, 1.5, "session-permissions-narrow"},
		{880, 680, false, 1, "session-permissions"},
	} {
		tt := page(size.w, size.h, size.dark, size.scale)
		for _, label := range []string{"允许读取 以后发现的 Agent", "允许读取 claude", "保持关闭", "允许读取 codex", "允许读取 gemini", "全部关闭", "重新检测会话目录"} {
			r, ok := tt.Find(label)
			if !ok || r.X < 0 || r.X+r.W > float32(size.w) || r.Y+r.H > float32(size.h) || r.W < 20 {
				t.Fatal(label, r, tt.Texts())
			}
		}
		pluginScreenshot(t, tt, size.name)
	}
	tt := page(880, 680, false, 1)
	searchClick(t, tt, "保持关闭")
	if !settings.Load().SessionReads.Kept["codex"] || h.invalidated != 1 {
		t.Fatal("keep off wasn't persisted")
	}
	tt = page(880, 680, false, 1)
	if _, ok := tt.Find("保持关闭"); ok {
		t.Fatal("kept agent still pending")
	}
	searchClick(t, tt, "切换会话读取 codex")
	if !sessions.Reads("codex") || settings.Load().SessionReads.Kept["codex"] || h.invalidated != 2 {
		t.Fatal("row click did not enable the agent")
	}
	tt = page(880, 680, false, 1)
	searchClick(t, tt, "允许读取 gemini")
	if sessions.Reads("gemini") || h.invalidated != 3 {
		t.Fatal("missing agent could not be revoked")
	}
	tt = page(880, 680, false, 1)
	searchClick(t, tt, "允许读取 gemini")
	// Use the actual directory list for the default, whose write checks
	// whether another agent was discovered since the page opened.
	d.Settings.Data.reads = sessionPermissionList(settings.Load().SessionReads, sessions.Found())
	tt.Frame()
	searchClick(t, tt, "允许读取 以后发现的 Agent")
	if !sessions.Reads("future") || h.invalidated != 5 {
		t.Fatal("default switch was not applied")
	}
	tt = page(880, 680, false, 1)
	searchClick(t, tt, "全部关闭")
	if h.sheet == nil || h.sheet.Apply == nil || !sessions.Reads("claude") || !sessions.Reads("gemini") {
		t.Fatal("missing bulk confirmation or changed before confirmation")
	}
	note, err := h.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.sheet.Success(note)
	if sessions.Reads("gemini") || sessions.Reads("claude") || sessions.Reads("codex") || sessions.Reads("future") || h.invalidated != 6 || d.Notice == "" {
		t.Fatal("bulk revocation did not cover all permissions")
	}
}

func TestSessionPermissionsReadOnly(t *testing.T) {
	prepareSessionReads(t, &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true}})
	widgets.LoadDesign()
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Section: "Advanced", Sub: "会话权限", ContentWidth: 560, ContentHeight: 460}, Host: &sessionPermissionHost{}}
	p := sessionPermissionList(settings.Load().SessionReads, nil)
	d.Settings.Data = &Configuration{reads: p}
	d.RestoreSettings("隐私与安全", "")
	if !d.Settings.Stale || p.summary() != "暂未发现的 Agent 中有 1 个已授权" {
		t.Fatal("entry did not request a fresh list or indicate missing grants")
	}
	off := func() bool { return true }
	previous := sessions.OwnOff.Swap(&off)
	defer sessions.OwnOff.Store(previous)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.SettingView(c, d.Settings.Data) })
	}, 560, 460)
	if _, ok := tt.Find("允许读取 claude"); ok || !tt.HasText("网关模式下不读取本机 Agent 的会话文件。已保存的权限会保留。") {
		t.Fatal("gateway mode offered file access", tt.Texts())
	}
	if err := p.setAgent("claude", false); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale switch accepted after entering gateway mode", err)
	}
	sessions.OwnOff.Store(previous)
	d.Settings.Issue = "read failure"
	tt.Frame()
	if _, ok := tt.Find("允许读取 claude"); ok || !tt.HasText("会话读取权限") || !settings.Load().SessionReads.Reads("claude") {
		t.Fatal("failed read left stale controls active or lost permission page", tt.Texts())
	}
}
