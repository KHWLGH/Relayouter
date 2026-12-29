package preferences

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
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

func TestDedicatedSettingsSearch(t *testing.T) {
	widgets.LoadDesign()
	d := Editor{Runtime: &core.Runtime{ContentWidth: 530}}
	for _, title := range []string{"来源地址限制", "局域网共享", "会话读取权限", "自定义规则", "界面缩放", "登录系统时启动 Relayouter", "请求归档", "测试脱敏"} {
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
