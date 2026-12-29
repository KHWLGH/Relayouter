package preferences

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPairedSettings(t *testing.T) {
	testenv.IsolateAccounts(t)
	read := func(key string) Preference {
		t.Helper()
		var result Preference
		for _, f := range SettingsFields(settings.Load()) {
			if f.Key == "hideRequestText" || f.Key == "keepAwakeDisplay" {
				t.Fatal("contradictory secondary switch still visible")
			}
			if f.Key == key {
				result = f
			}
		}
		if result.Key == "" {
			t.Fatal("missing setting", key)
		}
		return result
	}
	show := read("showRequestText")
	if show.Inline != !gateway.HidesRequestText() {
		t.Fatal("request visibility does not match gateway")
	}
	if err := savePairedSetting(show, "false"); err != nil || !gateway.HidesRequestText() {
		t.Fatal("privacy switch failed", err)
	}
	if err := savePairedSetting(show, "true"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale privacy setting accepted")
	}
	if err := savePairedSetting(read("showRequestText"), "true"); err != nil || gateway.HidesRequestText() {
		t.Fatal("privacy switch did not turn back on", err)
	}
	for _, v := range []string{"screen", "awake", "off"} {
		if err := savePairedSetting(read("keepAwake"), v); err != nil {
			t.Fatal(err)
		}
		s := settings.Load()
		if s.KeepAwake != (v != "off") || s.KeepAwakeDisplay != (v == "screen") {
			t.Fatal("wrong sleep policy", v)
		}
	}
	config, err := readArchiveSettings()
	if err != nil || config.remote || config.enabled {
		t.Fatal("expected an isolated local archive", err)
	}
	if err := config.save(true); err != nil || !settings.Load().RequestArchiveLocal || settings.Load().RequestArchive {
		t.Fatal("local archive toggle", err)
	}
	if err := config.save(false); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale archive settings accepted")
	}
}

func TestSettingsLegacyChoices(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "")
	s := settings.Defaults()
	s.NoWhatsNew = true
	s.WhatsNew = ""
	s.SearcherThen = []string{"example/old"}
	s.AgentSuffix = map[string]string{"claude": provider.SuffixID}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, f := range SettingsFields(settings.Load()) {
		if f.Key == "noWhatsNew" || f.Key == "whatsNew" && f.Inline != settings.WhatsNewOff {
			t.Fatal("legacy release notes switch", f.Key, f.Inline)
		}
	}
	if err := saveSetting("whatsNew", settings.WhatsNewOff, []byte(`"after"`)); err != nil || settings.Load().WhatsNewWhen() != settings.WhatsNewAfter || settings.Load().NoWhatsNew {
		t.Fatal("release notes preference did not round-trip", err)
	}
	if err := saveSetting("modelNameFormat", provider.SuffixMode(), []byte(`"first"`)); err != nil || provider.SuffixMode() != provider.SuffixFirst || provider.SuffixModeFor("claude") != provider.SuffixID {
		t.Fatal("model name preference or override lost", err)
	}
	if err := setAccountDiscovery(true, false); err != nil || !settings.AccountDiscoveryOff() {
		t.Fatal("failed to turn off account discovery", err)
	}
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	if err := setAccountDiscovery(false, true); !errors.Is(err, core.ErrChanged) || !settings.Load().NoAccountDiscovery {
		t.Fatal("environment override was ignored", err)
	}
	t.Setenv("MAGPIE_NO_ACCOUNTS", "0")
	if err := setAccountDiscovery(false, true); err != nil || settings.AccountDiscoveryOff() {
		t.Fatal("failed to restore account discovery", err)
	}
	widgets.LoadDesign()
	host := &maskFormHost{t: t}
	d := Editor{Host: host, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editPreference(Preference{Key: "searcherThen", Title: "备用搜索模型"})
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { host.form.Body(c) }) }, 458, 450)
	label, ok := tt.Find("每行一项")
	if !ok {
		t.Fatal("missing search fallback editor")
	}
	tt.ClickAt(label.X+12, label.Y+label.H+28)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if _, err := host.form.Apply(t.Context()); err != nil || len(settings.Load().SearcherThen) > 0 {
		t.Fatal("cleared search fallbacks returned after save", err)
	}
}

func TestDedicatedSettingsSearch(t *testing.T) {
	widgets.LoadDesign()
	d := Editor{Runtime: &core.Runtime{ContentWidth: 530}}
	for _, title := range []string{"来源地址限制", "局域网共享", "会话读取权限", "自定义规则", "请求归档", "测试脱敏", "脱敏记录"} {
		d.settingsFilter = title
		tt := ui.NewTester(func(c *ui.Context) { d.magpieSettings(c, &Configuration{}) }, 530, 330)
		if _, ok := tt.Find(title); !ok {
			t.Errorf("search missed %s", title)
		}
		if _, ok := tt.Find("暂无匹配的设置"); ok {
			t.Errorf("unexpected no-match text for %s", title)
		}
	}
}

func TestWarmupScheduleCompatibility(t *testing.T) {
	testenv.IsolateMagpie(t)
	for _, key := range []string{settings.ClockCodexWarm, settings.ClockClaudeWarm} {
		t.Run(key, func(t *testing.T) {
			s := settings.Defaults()
			first, _ := warmupTimes(key, &s)
			*first = "06:00"
			s.SetClockZone(key, "Pacific/Kiritimati")
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, f := range SettingsFields(settings.Load()) {
				if f.Key == key[:len(key)-1] {
					t.Fatal("duplicate legacy time field")
				}
				if f.Key == key && f.Value == "06:00" {
					n++
				}
			}
			if n != 1 {
				t.Fatal("legacy time missing from schedule")
			}
			previous := []string{"06:00"}
			if err := saveWarmupTimes(key, previous, "18:00\n9:00,09:00"); err != nil {
				t.Fatal(err)
			}
			s = settings.Load()
			at, list := warmupTimes(key, &s)
			if *at != "09:00" || !slices.Equal(*list, []string{"09:00", "18:00"}) || s.ClockZones[key] != "" {
				t.Fatal("legacy and current schedules diverged", *at, *list, s.ClockZones)
			}
			if err := saveWarmupTimes(key, previous, ""); !errors.Is(err, core.ErrChanged) {
				t.Fatal("accepted stale legacy schedule", err)
			}
			if err := saveWarmupTimes(key, *list, "25:00"); err == nil {
				t.Fatal("accepted an invalid clock")
			}
			if err := saveWarmupTimes(key, *list, ""); err != nil {
				t.Fatal(err)
			}
			s = settings.Load()
			if *at != "" || len(*list) != 0 {
				t.Fatal("cleared time returned after reload", *at, *list)
			}
		})
	}
}
