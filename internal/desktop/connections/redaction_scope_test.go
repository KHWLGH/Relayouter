package connections

import (
	"errors"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestGroupRedactionStatus(t *testing.T) {
	groupRedactionFixture(t)
	p, err := provider.Find("first")
	if err != nil {
		t.Fatal(err)
	}
	p.Unredacted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	s := settings.Defaults()
	s.RedactPersonal = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	check := func(g provider.Group, want string) {
		t.Helper()
		status, err := readGroupRedaction(t.Context(), g)
		if err != nil || *status != want {
			t.Fatalf("%s expected %s, got %v, %v", g.Ref(), want, status, err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "direct", Members: []string{"first/first-model"}},
		{ID: "mixed", Members: []string{"first/first-model", "second/second-model"}},
		{ID: "force", Redact: provider.RedactOn, Members: []string{"first/first-model"}},
		{ID: "nested", Redact: provider.RedactOff, Members: []string{"group/force", "second/second-model"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	check(storedRouteGroup(t, "direct"), "全组允许原文")
	check(storedRouteGroup(t, "mixed"), "全局默认开启")
	check(storedRouteGroup(t, "nested"), "全局默认开启")
	s.MaskingOff = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	g := storedRouteGroup(t, "force")
	check(g, "全局默认关闭")
	g.Redact = ""
	if _, err := readGroupRedaction(t.Context(), g); !errors.Is(err, core.ErrChanged) {
		t.Fatal("a stale group was presented as current")
	}
}

func TestRedactionScopeChoices(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	if err := access.Restore([]access.Key{
		{ID: "one", Name: "One", Secret: "synthetic-key-0001", Group: "team"},
		{ID: "two", Name: "Two", Secret: "synthetic-key-0002", Group: "team"},
	}); err != nil {
		t.Fatal(err)
	}
	h := &agentPageHost{}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	for _, off := range []bool{false, true} {
		s := settings.Defaults()
		s.RedactWords, s.MaskingOff = []string{"synthetic-word"}, off
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		f := agentRedactionSetting("demo#work", settings.Ref())
		on, err := readGatewayRedaction(t.Context())
		if err != nil || *on == off {
			t.Fatal("gateway default out of sync", err)
		}
		mode := "开启"
		if off {
			mode = "关闭"
		}
		if f.value != "" || widgets.NameOf(f.options, "") != "跟随全局（"+mode+"）" {
			t.Fatal("agent follow label ignored the saved word-only policy")
		}
		if err := f.write(access.RedactOn); err != nil || access.AgentRedact("demo") != access.RedactOn {
			t.Fatal("agent override did not apply to the owning profile", err)
		}
		if err := f.write(access.RedactOff); !errors.Is(err, core.ErrChanged) {
			t.Fatal("stale agent override accepted")
		}
		if err := agentRedactionSetting("demo", settings.Ref()).write(""); err != nil || access.AgentRedact("demo") != "" {
			t.Fatal("could not restore agent follow", err)
		}
		for _, value := range []string{access.RedactOff, ""} {
			k := gatewayKeyRow(t, "one")
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).FillWidth().Children(func() { d.gatewayRedactionChoice(c, k, on) })
			}, 345, 285)
			if k.Redact == "" && !tt.HasText("跟随网关（"+mode+"）") {
				t.Fatal("gateway follow did not show the current default")
			}
			if err := tt.Click(widgets.NameOf(redactionOptions("跟随网关", on), k.Redact)); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("选择请求脱敏 " + value); err != nil || h.err != nil {
				t.Fatal("could not update gateway redaction", err, h.err)
			}
			for _, id := range []string{"one", "two"} {
				if gatewayKeyRow(t, id).Redact != value {
					t.Fatal("gateway redaction change did not reach every key in the group")
				}
			}
		}
	}
	if err := os.WriteFile(settings.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if on, err := readGatewayRedaction(t.Context()); err == nil || on != nil {
		t.Fatal("unreadable defaults presented as a known setting")
	}
	d.Gate.Issue = "synthetic read failure"
	k := gatewayKeyRow(t, "one")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Children(func() { d.gatewayRequestSettings(c, k) })
	}, 345, 560)
	if !tt.HasText("网关设置读取失败") || tt.HasText("跟随网关") {
		t.Fatal("read failure left a stale gateway default visible")
	}
}

func TestRedactionScopeLayout(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Gate.Data = &GatewayView{Callers: map[string]Caller{
		"parent": {Key: access.Key{ID: "parent", Redact: access.RedactOn}},
	}}
	k := Caller{Key: access.Key{ID: "child", Issuer: "parent"}}
	f := agentRedactionSetting("demo", settings.Ref())
	on := false
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		for _, dark := range []bool{false, true} {
			widgets.Theme(dark)
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().PaddingLeft(200).PaddingRight(14).Background(widgets.Paper).Children(func() {
					ui.Column(c).FillWidth().Children(func() { d.agentSetting(c, AgentInfo{}, f) })
					ui.Column(c).FillWidth().Children(func() { d.gatewayRedactionChoice(c, k, &on) })
				})
			}, size.w, size.h)
			tt.SetDark(dark)
			tt.SetScale(size.scale)
			tt.Frame()
			for _, label := range []string{"跟随全局（关闭）", "跟随（签发方开启）"} {
				r, ok := tt.Find(label)
				if !ok || r.W < float32(len([]rune(label)))*13 || r.X < 200 || r.X+r.W > float32(size.w)-13 || r.Y+r.H > float32(size.h) {
					t.Fatalf("%dx%d dark=%t clipped %q %v", size.w, size.h, dark, label, r)
				}
			}
			if !tt.HasText("本机直连") || !tt.HasText("签发密钥已开启脱敏") {
				t.Fatal("missing local-only or issuer constraints")
			}
		}
	}
}
