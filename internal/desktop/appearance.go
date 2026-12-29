package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type appearance struct {
	contrast, family, mono string
	onTop                  bool
}

// A restore can change the theme, display units, reminders and pinned
// accounts in one operation while the settings window stays focused.
func (d *desktop) ApplyRestoredSettings() {
	d.InvalidateSettings()
	s, err := settings.RefChecked()
	if err != nil {
		d.Tell("无法重新读取恢复后的配置")
		return
	}
	d.loadAppearance(s)
	d.loadTrayPreferences(s)
	d.ApplyUnits(widgets.ReadUnits(s))
	if d.trayPanel != nil {
		d.trayPanel.Invalidate()
	}
}

func (d *desktop) loadAppearance(s *settings.Settings) {
	if d.monitors != nil {
		d.monitors.SettingsChanged(s)
	}
	old := d.appearance
	d.ReduceMotion = s.ReduceMotion
	d.ThemeMode = s.Theme
	d.appearance = appearance{contrast: s.Contrast, onTop: s.OnTop}
	if s.UIFont != nil {
		d.appearance.family = s.UIFont.Family
	}
	if s.CodeFont != nil {
		d.appearance.mono = s.CodeFont.Family
	}
	// Earlier versions had a local night switch. Keep it until the first
	// explicit theme choice, without writing to Magpie during startup.
	if s.Theme != "system" {
		d.LegacyNight = false
	}
	source := mygo.ThemeSource(d.SelectedTheme())
	if d.Win != nil && d.appearance == old && mygo.Theme.Source() == source {
		return
	}
	if mygo.Theme.Source() != source {
		mygo.Theme.SetSource(source)
	}
	if d.Win != nil && old.onTop != d.appearance.onTop {
		d.Win.SetAlwaysOnTop(d.appearance.onTop)
	}
	d.applyAppearance()
}

func (d *desktop) applyAppearance() {
	a := d.appearance
	d.Night = mygo.Theme.IsDark()
	more := a.contrast == settings.ContrastMore || a.contrast == "" && mygo.Theme.Preferences().HighContrast
	widgets.ApplyAppearance(d.Night, more, a.family, a.mono)
	if d.Win != nil {
		_ = d.Win.SetBackgroundColor(d.paperColor())
		d.Win.Invalidate()
	}
	if d.trayPanel != nil {
		_ = d.trayPanel.SetBackgroundColor(d.paperColor())
		d.trayPanel.Invalidate()
	}
}

// Display choices do not invalidate accounts, session readers or query caches.
func (d *desktop) ChangeDisplay(key, message string, apply func() error) {
	var units *widgets.DisplayUnits
	d.writeChange(message, func() error {
		err := apply()
		switch key {
		case "currency", "totalCurrency", "chineseUnits", "trayCurrency":
			units = widgets.ReadUnits(settings.Ref())
		}
		return err
	}, func(ok bool) {
		if ok && key == "theme" && d.LegacyNight {
			d.LegacyNight = false
			d.SavePreferences()
		}
		if units != nil {
			d.ApplyUnits(units)
		}
		s := settings.Ref()
		d.loadAppearance(s)
		d.loadTrayPreferences(s)
		if ok && !d.Settings.Busy && d.Settings.Data != nil {
			d.UpdateDisplayField(s, key)
			return
		}
		d.Settings.Stale = true
		if d.Section == "Advanced" || d.maskingPage() {
			d.FetchSection(true)
		}
	})
}

func (d *desktop) pinButton(c *ui.Context) {
	on := d.appearance.onTop
	title, color := "置顶窗口", widgets.Body
	if on {
		title, color = "取消窗口置顶", widgets.Reverse
	}
	button := widgets.Tip(c, widgets.Action(c, title, func() {
		d.ChangeDisplay("onTop", "已"+title, func() error { return settings.SetOnTop(!on) })
	}).Size(27, 25), title).Disabled(d.Saving)
	if on {
		button.Background(widgets.Ink)
	}
	button.Children(func() { widgets.Icon(c, "pin", 15, color) })
}
