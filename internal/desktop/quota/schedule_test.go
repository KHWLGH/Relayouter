package quota

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestQuotaScheduleRoundTrip(t *testing.T) {
	testenv.IsolateAccounts(t)
	s := settings.Defaults()
	s.CodexWarmAts = []string{"08:00", "20:00"}
	s.ClaudeWarmAts = []string{"10:00"}
	s.CheckinAt = "12:00"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, target := range []scheduleTarget{{"codex", "UserA", true}, {"claude", "UserB", true}, {"workbuddy", "", false}, {"relay", "relay:sample", false}} {
		before := target.read(settings.Load())
		if before.at != "" || before.defaultAt == "" {
			t.Fatal(before)
		}
		if err := target.save(before, "18:20", "Pacific/Kiritimati"); err != nil {
			t.Fatal(err)
		}
		effective := target.read(settings.Load())
		if effective.at != "18:20" || effective.defaultAt != before.defaultAt {
			t.Fatal(effective)
		}
		if err := target.save(before, "", ""); !errors.Is(err, core.ErrChanged) {
			t.Fatal("overwrote external change")
		}
		if target.warm {
			if err := target.save(effective, "off", ""); err != nil {
				t.Fatal(err)
			}
			effective = target.read(settings.Load())
			if effective.at != "off" || effective.zone != "" {
				t.Fatal(effective)
			}
		}
		if err := target.save(effective, "", ""); err != nil {
			t.Fatal(err)
		}
		if after := target.read(settings.Load()); after != before {
			t.Fatal("did not restore", after)
		}
	}
}

func TestQuotaScheduleForm(t *testing.T) {
	widgets.LoadDesign()
	d := Dashboard{warmAccounts: map[string][]string{"claude": {"user"}}}
	q := provider.SubscriptionQuota{Provider: "claude", User: "USER"}
	if !d.canScheduleWarm(q) {
		t.Fatal("local account missing")
	}
	q.From = "remote"
	if d.canScheduleWarm(q) {
		t.Fatal("remote account offered local schedule")
	}
	var at, zone string
	s := scheduleSheet("账号预热时间", "测试账号", scheduleValue{defaultAt: "06:00", defaultZone: "Asia/Tokyo"}, true, false, func(a, z string) error { at, zone = a, z; return nil })
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Width(322).Font(widgets.Tokens.Font.En).Children(func() { s.Body(c) })
	}, 322, 720)
	tt.Frame()
	if s.Dirty() || !tt.HasText("06:00") {
		t.Fatal(tt.Texts())
	}
	for _, tc := range []struct{ label, want string }{{"单独设置", "09:00"}, {"取消定时", "off"}} {
		if err := tt.Click("定时方式 " + tc.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, err := s.Apply(t.Context()); err != nil || at != tc.want || !s.Dirty() {
			t.Fatal(err, at, zone)
		}
		if at == "09:00" && zone != "Asia/Tokyo" || at == "off" && zone != "" {
			t.Fatal(zone)
		}
	}
}
