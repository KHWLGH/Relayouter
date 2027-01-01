package desktop

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/assets"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/quota"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *desktop) loadTrayPreferences(s *clientprefs.Display) {
	old := d.TrayPrefs
	d.TrayPrefs = quota.ReadTrayPreferences(s)
	if old.Interval != d.TrayPrefs.Interval || (len(old.Picks) == 0) != (len(d.TrayPrefs.Picks) == 0) {
		d.scheduleTrayRefresh()
	}
	d.QuotaChanged()
}

func (d *desktop) FetchTrayCards() {
	if time.Since(d.QuotaReadAt) >= 30*time.Second {
		d.FetchQuota(false, nil)
	}
}

// A pinned reading continues to follow the local provider cache while the
// main window is hidden. Only an explicit refresh contacts all providers.
func (d *desktop) scheduleTrayRefresh() {
	if d.trayTimer != nil {
		d.trayTimer.Stop()
		d.trayTimer = nil
	}
	if d.tray == nil || d.quitting || d.Ctx.Err() != nil || d.TrayPrefs.Interval <= 0 ||
		d.trayPanel == nil && len(d.TrayPrefs.Picks) == 0 {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(d.TrayPrefs.Interval, func() {
		d.Win.Update(func() {
			if d.trayTimer != timer || d.Ctx.Err() != nil {
				return
			}
			d.FetchTrayCards()
			if d.trayPanel != nil {
				d.readTrayToday()
			}
			d.scheduleTrayRefresh()
		})
	})
	d.trayTimer = timer
}

func (d *desktop) trayReading(q provider.SubscriptionQuota) (string, float64, string) {
	q.Windows = allowance.SelectTrayWindows(q, allowance.TrayChoices(q), d.TrayPrefs.Windows[q.Provider])
	value, share, tip := d.QuotaReading(q)
	value = i18n.T(value)
	if d.TrayPrefs.Pace && share >= 0 && len(q.Windows) > 0 {
		now := time.Now()
		read := now
		if q.ReadAt != nil && q.ReadAt.Before(now) {
			read = *q.ReadAt
		}
		if pace, ok := q.Windows[0].Pace(read, now); ok {
			value += fmt.Sprintf("  %+.0f%%", pace)
			tip += "\n" + i18n.F("相对匀速消耗  %+.1f 个百分点", pace)
		}
	}
	return value, share, tip
}

func (d *desktop) QuotaChanged() {
	if d.tray == nil || d.quitting {
		return
	}
	if d.trayPanel != nil {
		d.trayPanel.Invalidate()
	}
	tip, number := "Relayouter  "+i18n.T(d.GatewayStatus()), ""
	if len(d.TrayPrefs.Picks) > 0 {
		cards := allowance.PickTrayCards(d.TrayCards(d.TrayPrefs.Hidden), d.TrayPrefs.Picks)
		scope := "剩余"
		if d.Options.QuotaUsed {
			scope = "已用"
		}
		for i, q := range cards[:min(len(cards), 3)] {
			value, share, _ := d.trayReading(q)
			if i == 0 && share >= 0 && !d.TrayPrefs.HideNumber {
				number = fmt.Sprint(int(math.Round(share)))
			}
			tip += "\n" + d.CardName(q) + "  " + i18n.T(scope) + " " + value
		}
	}
	if tip != d.trayTip {
		d.tray.SetToolTip(tip)
		d.trayTip = tip
	}
	if number != d.trayNumber {
		if err := d.tray.SetIcon(trayNumberIcon(number), false); err == nil {
			d.trayNumber = number
		}
	}
}

func trayNumberIcon(number string) []byte {
	if number == "" || len(number) > 3 {
		return assets.Icon
	}
	size := []float32{0, 54, 44, 31}[len(number)]
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#181819")).Center().Children(func() {
			ui.Text(c, number).Font("Inter").FontWeight(780).FontSize(size).LetterSpacing(-1).TextColor(ui.Hex("#FFFFFF")).SingleLine()
		})
	}, 64, 64, 1)
	var data bytes.Buffer
	if png.Encode(&data, img) != nil {
		return assets.Icon
	}
	return data.Bytes()
}
