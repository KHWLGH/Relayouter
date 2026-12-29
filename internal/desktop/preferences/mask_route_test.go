package preferences

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func maskRouteFixture(t *testing.T, target string) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	s := settings.Defaults()
	s.RedactPersonal, s.RedactRouteTo = true, target
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"private", "shared", "fallback"} {
		p := provider.Provider{
			ID: id, Name: "Demo " + id, Chat: "https://" + id + ".invalid/v1",
			Key: "synthetic-" + id, Models: []string{id + "-chat"}, NoBalanceProbe: true, Unredacted: id != "shared",
		}
		if id == "fallback" {
			p.Fallback = []string{"shared/shared-chat"}
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{
		ID: "plain", Name: "原文组", Members: []string{"shared/shared-chat"}, Redact: provider.RedactOff,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMaskRouteTargets(t *testing.T) {
	maskRouteFixture(t, "private/previous")
	ctx := t.Context()
	v, err := readMaskRoute(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if v.invalid || !v.unlisted || !gateway.MaskRoute(v.target) || !strings.Contains(v.summary(), "目录外") {
		t.Fatal("a legacy ID the gateway still accepts must not be marked invalid")
	}
	if len(v.providers) != 2 || v.providers[0].ID != "private" || v.providers[1].ID != "fallback" {
		t.Fatal("provider opt-ins must include the provider with an ineligible fallback")
	}
	for id, want := range map[string]bool{
		"private/private-chat": true, "shared/shared-chat": false, "group/plain": true, "fallback/fallback-chat": false,
	} {
		listed := slices.ContainsFunc(v.models, func(m widgets.NamedValue) bool { return m.Value == id })
		if gateway.MaskRoute(id) != want || listed != want {
			t.Fatalf("wrong eligibility for %q, listed=%v", id, listed)
		}
	}
	if err := saveMaskRoute(ctx, v.target, "group/plain"); err != nil {
		t.Fatal(err)
	}
	if err := saveMaskRoute(ctx, v.target, ""); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale clear was accepted", err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.MaskingOff = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("private")
	if err != nil {
		t.Fatal(err)
	}
	p.Fallback = []string{"shared/shared-chat"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := saveMaskRoute(ctx, "group/plain", "private/private-chat"); err == nil {
		t.Fatal("new fallback was not rechecked")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := saveMaskRoute(cancelled, "group/plain", ""); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled edit was accepted", err)
	}
	if got := settings.Load(); got.RedactRouteTo != "group/plain" || !got.MaskingOff || !got.RedactPersonal {
		t.Fatal("failed writes changed the target or unrelated settings")
	}
	v, err = readMaskRoute(ctx, false)
	if err != nil || v.defaultOn || v.invalid || v.unlisted || v.summary() != "group/plain" {
		t.Fatal("turning off the default should preserve a usable override", err)
	}
	if err := provider.SwitchGroup("plain", false); err != nil {
		t.Fatal(err)
	}
	v, err = readMaskRoute(ctx, true)
	if err != nil || !v.invalid || !strings.Contains(v.summary(), "已失效") {
		t.Fatal("disabled group still shown as active", err)
	}
	if err := saveMaskRoute(ctx, v.target, ""); err != nil || settings.Load().RedactRouteTo != "" {
		t.Fatal("clearing a disabled group failed", err)
	}
}

func TestMaskRouteReadFailures(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	ctx := t.Context()
	s := settings.Defaults()
	s.RedactRouteTo = "previous/chat"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := readMaskRoute(ctx, true)
	if err != nil || !v.catalogIssue || v.invalid || v.target != s.RedactRouteTo || len(v.models) != 0 {
		t.Fatal("provider read failure must keep the saved target visible and unverified", err)
	}
	if err := saveMaskRoute(ctx, v.target, "other/chat"); err == nil {
		t.Fatal("target changed with an unreadable catalog")
	}
	if err := saveMaskRoute(ctx, v.target, ""); err != nil || settings.Load().RedactRouteTo != "" {
		t.Fatal("clear must work despite a broken provider catalog", err)
	}
	if err := os.WriteFile(settings.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readMaskRoute(ctx, false); !errors.Is(err, errMaskRouteSettings) {
		t.Fatal("broken settings shown as no target", err)
	}
	if err := saveMaskRoute(ctx, "", ""); !errors.Is(err, errMaskRouteSettings) {
		t.Fatal("broken settings accepted", err)
	}
	if b, err := os.ReadFile(settings.Path()); err != nil || string(b) != "{" {
		t.Fatal("invalid settings were overwritten")
	}
	for _, path := range []string{settings.Path(), provider.Path()} {
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if fresh, err := readMaskRoute(ctx, false); err != nil || fresh.catalogIssue || fresh.summary() != "关闭" {
		t.Fatal("refresh did not recover after the files were repaired", err)
	}
}

type maskRouteHost struct {
	maskFormHost
	selected string
}

func (h *maskRouteHost) PromptSheet(sheet *core.Sheet) { h.form = sheet }
func (h *maskRouteHost) OpenProvider(id string)        { h.selected = id }

func TestMaskRoutePage(t *testing.T) {
	maskRouteFixture(t, "private/private-chat")
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	h := &maskRouteHost{maskFormHost: maskFormHost{t: t}}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Sub: "脱敏规则"}, Host: h}
	d.Settings.Data = &Configuration{Fields: SettingsFields(settings.Load())}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		d.ContentWidth = float32(size.w) - 24
		for _, dark := range []bool{false, true} {
			widgets.Theme(dark)
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().PaddingX(12).Background(widgets.Paper).Children(func() {
					ui.Box(c).Height(116)
					d.MaskSettings(c, d.Settings.Data)
				})
			}, size.w, size.h)
			tt.SetDark(dark)
			tt.SetScale(size.scale)
			tt.Scroll(160, 220, 0, 2000)
			tt.Advance(250 * time.Millisecond)
			for _, label := range []string{maskRouteTitle, maskProvidersTitle} {
				if err := tt.Click(label); err != nil || h.form == nil || h.form.Title != label {
					t.Fatalf("%dx%d dark=%t could not open %s: %v", size.w, size.h, dark, label, err)
				}
				h.PromptSheet(nil)
			}
			d.Settings.Issue = "synthetic read failure"
			tt.Frame()
			if _, ok := tt.Find(maskProvidersTitle); ok || !tt.HasText("设置读取失败") {
				t.Fatal("stale provider controls shown after a failed settings refresh")
			}
			d.Settings.Issue = ""
			d.Settings.Data = &Configuration{Fields: d.Settings.Data.Fields}
			tt.Frame()
			if err := tt.Click(maskRouteTitle); err != nil {
				t.Fatal("target editor inaccessible after settings refresh", err)
			}
		}
	}
}

func TestMaskRouteEditor(t *testing.T) {
	maskRouteFixture(t, "gone/missing")
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	h := &maskRouteHost{maskFormHost: maskFormHost{t: t}}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	d.Settings.Data = &Configuration{}
	row := ui.NewTester(func(c *ui.Context) { d.maskRouteRow(c) }, 380, 190)
	if err := row.Click(maskRouteTitle); err != nil {
		t.Fatal(err)
	}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		for _, dark := range []bool{false, true} {
			widgets.Theme(dark)
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Width(510).FillHeight().PaddingX(26).Background(widgets.Paper).Children(func() {
					ui.Box(c).Height(66)
					widgets.ScrollPage(c, "form", func() {
						ui.Box(c).Height(20)
						h.form.Body(c)
					})
					ui.Box(c).Height(66)
				})
			}, size.w, size.h)
			tt.SetDark(dark)
			tt.SetScale(size.scale)
			tt.Frame()
			if !tt.HasText("已失效") || !tt.HasText("gone/missing") || tt.HasText("synthetic-") {
				t.Fatal("missing or unsafe target information")
			}
			for _, label := range []string{"改发目标", "清除目标"} {
				r, ok := tt.Find(label)
				if !ok || r.X < 25 || r.X+r.W > 485 || r.Y < 66 || r.Y+r.H > float32(size.h)-66 {
					t.Fatalf("%dx%d dark=%t %s clipped: %v", size.w, size.h, dark, label, r)
				}
			}
		}
	}
	tt := ui.NewTester(h.form.Body, 458, 480)
	if err := tt.Click("清除目标"); err != nil || tt.HasText("gone/missing") {
		t.Fatal("failed to clear draft", err)
	}
	if settings.Load().RedactRouteTo != "gone/missing" {
		t.Fatal("draft changed the saved route before submit")
	}
	if _, err := h.form.Apply(t.Context()); err != nil || settings.Load().RedactRouteTo != "" {
		t.Fatal("could not clear invalid route", err)
	}
	d.editMaskRoute()
	tt = ui.NewTester(h.form.Body, 458, 480)
	for _, label := range []string{"改发目标", "选择改发目标 private/private-chat"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	if _, err := h.form.Apply(t.Context()); err != nil || settings.Load().RedactRouteTo != "private/private-chat" {
		t.Fatal("failed to save the selected model", err)
	}
	if err := row.Click(maskProvidersTitle); err != nil {
		t.Fatal(err)
	}
	list := ui.NewTester(h.form.Body, 458, 360)
	if list.HasText("Demo shared") || list.HasText("synthetic-") {
		t.Fatal("provider summary exposed unrelated data")
	}
	if err := list.Click("Demo fallback"); err != nil || h.selected != "fallback" || h.form != nil {
		t.Fatal("provider jump did not retire the sheet and select the provider", err)
	}
}
