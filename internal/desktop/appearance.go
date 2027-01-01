package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type appearance struct {
	contrast, family, mono string
	onTop                  bool
}

// The first directory chooser and the uninstall review run before the
// normal display migration. Do not create a profile just to read its language.
func startupLanguage() string {
	if p, err := clientprefs.Load(); err == nil {
		return p.Lang
	}
	return "system"
}

func loadStartupLanguage() {
	pref := startupLanguage()
	i18n.Set(pref)
	// Magpie's list starts with "system", followed by the BCP 47 tags
	// with English as the fallback for an unsupported system language.
	mygo.App.SetLanguages(settings.Langs[1:]...)
	mygo.App.WhenReady(func() { setNativeLanguage(pref) })
}

// MyGo owns native edit menus, calendar controls and the text engine.
// Clear its override when following the system and avoid rewriting the
// framework's locale file on each focus or unrelated display change.
func setNativeLanguage(pref string) {
	if pref == "system" {
		pref = ""
	}
	if mygo.App.ChosenLocale() != pref {
		mygo.App.SetLocale(pref)
	}
}

// A restore can change display units and reminders while the settings
// window stays focused.
func (d *desktop) ApplyRestoredSettings() {
	d.InvalidateSettings()
	s, err := settings.RefChecked()
	if err != nil {
		d.Tell("无法重新读取恢复后的配置")
		return
	}
	d.refreshDisplay(s)
	d.ApplyUnits(widgets.ReadUnits(s))
	if d.trayPanel != nil {
		d.trayPanel.Invalidate()
	}
}

func (d *desktop) readDisplay() *clientprefs.Display {
	previous := d.Display
	var p *clientprefs.Display
	var err error
	if previous == nil {
		p, err = clientprefs.LoadOrMigrate(d.LegacyNight)
	} else {
		// Once loaded, a missing file during an external edit is a read
		// failure, not permission to import another client's settings.
		p, err = clientprefs.Load()
	}
	if err != nil {
		d.Tell("无法读取或保存外观和托盘偏好，请检查配置文件后重试")
		if previous != nil {
			return previous
		}
		if p != nil {
			// The legacy choices were readable but could not be persisted.
			return p
		}
		defaults := settings.Defaults()
		if d.LegacyNight {
			defaults.Theme = "dark"
		}
		return clientprefs.FromSettings(&defaults)
	}
	d.LegacyNight = false
	d.SetDisplay(p)
	if previous == nil || previous.TrayCurrency != p.TrayCurrency {
		if units := widgets.UsageUnits.Load(); units != nil {
			updated := *units
			d.ApplyUnits(&updated)
		}
	}
	return p
}

func (d *desktop) refreshDisplay(s *settings.Settings) *clientprefs.Display {
	if d.monitors != nil && s != nil {
		d.monitors.SettingsChanged(s)
	}
	p := d.readDisplay()
	d.loadAppearance(p)
	d.loadTrayPreferences(p)
	return p
}

func (d *desktop) loadAppearance(s *clientprefs.Display) {
	before := i18n.Lang()
	// Resolve "system" again when the window or tray regains focus.
	i18n.Set(s.Lang)
	if mygo.App.IsReady() {
		setNativeLanguage(s.Lang)
	}
	changed := i18n.Lang() != before
	if changed {
		d.Agents.Stale, d.Providers.Stale = true, true
		if d.Win != nil && (d.Section == "Agents" || d.Section == "03-Providers") {
			d.FetchSection(true)
		}
		d.UpdatePluginLanguage()
		d.updateTray()
	}
	old := d.appearance
	d.ReduceMotion = s.ReduceMotion
	d.appearance = appearance{contrast: s.Contrast, onTop: s.OnTop}
	if s.UIFont != nil {
		d.appearance.family = s.UIFont.Family
	}
	if s.CodeFont != nil {
		d.appearance.mono = s.CodeFont.Family
	}
	source := mygo.ThemeSource(s.Theme)
	if d.Win != nil && !changed && d.appearance == old && mygo.Theme.Source() == source {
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
		case "currency", "totalCurrency", "chineseUnits":
			units = widgets.ReadUnits(settings.Ref())
		}
		return err
	}, func(ok bool) {
		s := settings.RefWhole()
		d.refreshDisplay(s)
		if units != nil {
			d.ApplyUnits(units)
		}
		if ok && s != nil && !d.Settings.Busy && d.Settings.Data != nil {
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
		d.TogglePin(on, "已"+title)
	}).Size(27, 25), title).Disabled(d.Saving)
	if on {
		button.Background(widgets.Ink)
	}
	button.Children(func() { widgets.Icon(c, "pin", 15, color) })
}
