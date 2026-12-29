package quota

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Hold only presentation fields from Magpie's immutable settings snapshot.
type TrayPreferences struct {
	Picks, Hidden              []string
	Windows                    map[string][]string
	HideCost, HideNumber, Pace bool
	Interval                   time.Duration
}

func ReadTrayPreferences(s *settings.Settings) TrayPreferences {
	return TrayPreferences{
		Picks: s.TrayUsages, Hidden: s.PanelUsageHidden, Windows: s.TrayWindows,
		HideCost: s.TrayNoCost, HideNumber: s.TrayNoNumber, Pace: s.TrayPace,
		Interval: time.Duration(s.TrayUsageEvery) * time.Minute,
	}
}

func (d *Dashboard) pinIndex(q provider.SubscriptionQuota) int {
	return slices.Index(d.TrayPrefs.Picks, allowance.TrayID(q, d.TrayPrefs.Picks))
}

func (d *Dashboard) togglePin(q provider.SubscriptionQuota) {
	picks := d.TrayPrefs.Picks
	next := slices.Clone(picks)
	if i := d.pinIndex(q); i >= 0 {
		next = slices.Delete(next, i, i+1)
	} else {
		next = append(next, provider.QuotaCardID(q))
	}
	d.Host.SaveTray("trayUsages", picks, next)
}

func (d *Dashboard) pinFirst(q provider.SubscriptionQuota) {
	i := d.pinIndex(q)
	if i <= 0 {
		return
	}
	picks := d.TrayPrefs.Picks
	next := slices.Clone(picks)
	copy(next[1:], picks[:i])
	next[0] = picks[i]
	d.Host.SaveTray("trayUsages", picks, next)
}

func (d *Dashboard) trayWindowPicker(c *ui.Context, q provider.SubscriptionQuota, choices []provider.QuotaWindow) {
	if len(choices) < 2 {
		return
	}
	current := d.TrayPrefs.Windows[q.Provider]
	title := "自动"
	var names []string
	for _, w := range choices {
		if allowance.TrayWindowIndex(w, current) >= 0 {
			names = append(names, w.LineName())
		}
	}
	if len(names) > 0 {
		title = strings.Join(names, " · ")
	}
	set := func(kinds []string) {
		windows := maps.Clone(d.TrayPrefs.Windows)
		if windows == nil {
			windows = map[string][]string{}
		}
		if len(kinds) == 0 {
			delete(windows, q.Provider)
		} else {
			windows[q.Provider] = kinds
		}
		d.Host.SaveTray("trayWindows", d.TrayPrefs.Windows, windows)
	}
	key := "托盘时间窗口 " + allowance.CardID(q)
	widgets.Tip(c, ui.ButtonBase(c.Key(key)).Label(key).Cursor(ui.CursorPointer).Height(28).Width(148).Radius(6).Background(widgets.Soft).Gap(6).PaddingX(8).
		Disabled(d.Saving), "同一供应商的账号共用时间窗口  ·  "+title).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("自动选择").Checked(len(names) == 0).Chosen() {
			set(nil)
		}
		m.Separator()
		for _, w := range choices {
			i := allowance.TrayWindowIndex(w, current)
			if m.Item(w.LineName()).Checked(i >= 0).Chosen() {
				next := slices.Clone(current)
				if i >= 0 {
					next = slices.Delete(next, i, i+1)
				} else {
					next = append(next, w.TrayKind)
				}
				set(next)
			}
		}
	}).Children(func() {
		widgets.Icon(c, "clock", 15, widgets.Body)
		widgets.Flex(widgets.Label(c, title, 13, widgets.Ink))
	})
}

func (d *Dashboard) TraySettings(c *ui.Context) {
	cards := d.TrayCards(d.TrayPrefs.Hidden)
	widgets.Row(c, 49).Gap(7).Children(func() {
		widgets.Icon(c, "额度", 17, widgets.Ink)
		widgets.Heading(c, "快速面板额度")
		ui.Spacer(c)
		widgets.IconButton(c, "up", "全部额度", false, func() { d.Host.SelectTab("额度") })
	})
	if len(cards) == 0 {
		label := "暂无可固定的额度"
		if d.QuotaLoading {
			label = "正在读取账号额度…"
		}
		widgets.Label(c, label, 14, widgets.Body)
		return
	}
	var ordered []provider.SubscriptionQuota
	for _, q := range cards {
		if q.From == "" && d.pinIndex(q) >= 0 {
			ordered = append(ordered, q)
		}
	}
	slices.SortStableFunc(ordered, func(a, b provider.SubscriptionQuota) int { return d.pinIndex(a) - d.pinIndex(b) })
	pinned := len(ordered)
	for _, q := range cards {
		if q.From == "" && d.pinIndex(q) < 0 {
			ordered = append(ordered, q)
		}
	}
	if pinned == 0 {
		widgets.Label(c, "默认显示前三个账号，固定后只显示所选账号。", 13, widgets.Body).MarginBottom(6)
	}
	columns := 1
	if d.ContentWidth >= 990 {
		columns = 2
	}
	for i := 0; i < len(ordered); i += columns {
		widgets.Row(c, 44).Gap(30).Children(func() {
			for j := 0; j < columns; j++ {
				widgets.Flex(ui.Column(c)).Children(func() {
					if i+j < len(ordered) {
						d.trayCardRow(c, ordered[i+j], i+j, pinned)
					}
				})
			}
		})
	}
}

func (d *Dashboard) trayCardRow(c *ui.Context, q provider.SubscriptionQuota, index, pinned int) {
	key := allowance.CardID(q)
	c = c.Key(key)
	widgets.Row(c, 43).PaddingX(4).Gap(8).Children(func() {
		title := "固定到托盘"
		if index < pinned {
			title = "取消固定"
		}
		pin := widgets.Tip(c, widgets.Action(c, title+" "+key, func() { d.togglePin(q) }), title).Size(28, 28).Disabled(d.Saving)
		color := widgets.Body
		if index < pinned {
			pin.Background(widgets.Ink)
			color = widgets.Reverse
		}
		pin.Children(func() { widgets.Icon(c, "pin", 15, color) })
		name := d.CardName(q)
		widgets.Tip(c, widgets.Flex(widgets.Action(c, "查看额度 "+key, func() { d.OpenCard(q) })).Height(32).Justify(ui.Start), name).Children(func() {
			widgets.Flex(widgets.Label(c, name, 14, widgets.Ink))
		})
		if index > 0 && index < pinned {
			widgets.Quick(c, "up", "移到首位", func() { d.pinFirst(q) }).Disabled(d.Saving)
		}
		choices := allowance.TrayChoices(q)
		d.trayWindowPicker(c, q, choices)
		q.Windows = allowance.SelectTrayWindows(q, choices, d.TrayPrefs.Windows[q.Provider])
		value, _, tip := d.QuotaReading(q)
		widgets.Tip(c, widgets.Label(c, value, 13, widgets.Body).Width(76).TextAlign(ui.End), tip)
	})
	widgets.Rule(c)
}
