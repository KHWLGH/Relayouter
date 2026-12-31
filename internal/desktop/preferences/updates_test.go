package preferences

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type updateTestHost struct {
	Host
	saves int
}

func (h *updateTestHost) SavePreferences() { h.saves++ }

func TestUpdateReminderAndSkip(t *testing.T) {
	widgets.LoadDesign()
	feed := appupdate.Feed
	t.Cleanup(func() { appupdate.Feed = feed })
	appupdate.Feed = "http://localhost/update-windows-amd64.json"
	host := &updateTestHost{}
	d := Editor{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 530, ContentHeight: 530}, Host: host}
	d.RestoreSettings(AboutGroup, "")
	offer := &mygo.Update{Version: "0.1.0-preview.3", Notes: "- 优化更新设置\n- 修复预览版升级"}
	d.Updates.offer = offer
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		d.settingsView(c, &Configuration{})
	}, 530, 530)
	tt.Frame()
	if !d.Updates.Badge() || !tt.HasText("新版本 "+offer.Version) {
		t.Fatal("missing update notice", tt.Texts())
	}
	for _, action := range []string{"24 小时后提醒", "跳过此版本"} {
		for _, label := range []string{"更新选项", action} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err, tt.Texts())
			}
		}
		if d.Updates.Badge() || d.Updates.offer != nil {
			t.Fatal("active update after", action)
		}
		if action == "24 小时后提醒" {
			if time.Until(time.Unix(d.Updates.Options.RemindAt, 0)) < 23*time.Hour || d.Updates.Options.Skipped != "" {
				t.Fatal("reminder did not postpone the notification")
			}
			d.Updates.Options.RemindAt = 0
			d.Updates.offer = offer
			tt.Frame()
		}
	}
	if host.saves != 2 || d.Updates.Options.Skipped != offer.Version {
		t.Fatal("skip did not persist the offered version")
	}
}
