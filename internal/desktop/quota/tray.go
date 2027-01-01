package quota

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// The dashboard holds the display choices used to draw and refresh cards.
type TrayPreferences struct {
	Picks, Hidden              []string
	Windows                    map[string][]string
	HideCost, HideNumber, Pace bool
	Interval                   time.Duration
}

func ReadTrayPreferences(s *clientprefs.Display) TrayPreferences {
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
			names = append(names, windowCaption(w.LineName()))
		}
	}
	if len(names) > 0 {
		title = strings.Join(names, "，")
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
	widgets.Tip(c, ui.ButtonBase(c.Key(key)).Label(i18n.T(key)).Cursor(ui.CursorPointer).Height(28).Width(148).Radius(6).Background(widgets.Soft).Gap(6).PaddingX(8).
		Disabled(d.Saving), "同一供应商的账号共用时间窗口  "+title).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(i18n.T("自动选择")).Checked(len(names) == 0).Chosen() {
			set(nil)
		}
		m.Separator()
		for _, w := range choices {
			i := allowance.TrayWindowIndex(w, current)
			if m.Item(windowCaption(w.LineName())).Checked(i >= 0).Chosen() {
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

func (d *Dashboard) trayProviders() *core.Sheet {
	return &core.Sheet{Title: "托盘显示", Body: func(c *ui.Context) {
		var ids []string
		names := make(map[string]string)
		shown := make(map[string]bool)
		for _, q := range d.TrayCards(nil) {
			if q.From != "" {
				continue
			}
			if _, ok := names[q.Provider]; !ok {
				ids = append(ids, q.Provider)
				names[q.Provider] = widgets.Fallback(q.Name, q.Provider)
			}
			shown[allowance.TrayID(q, d.TrayPrefs.Picks)] = true
		}
		for _, id := range d.TrayPrefs.Hidden {
			if _, ok := names[id]; !ok {
				ids = append(ids, id)
				names[id] = id
			}
		}
		if len(ids) > 0 {
			widgets.SectionLabel(c, "在快速面板显示")
		}
		for _, id := range ids {
			hidden := d.TrayPrefs.Hidden
			widgets.SheetSwitch(c.Key(id), names[id], !slices.Contains(hidden, id), d.Saving, func(on bool) {
				d.Host.SaveTray("panelUsageHidden", hidden, traySelection(hidden, id, !on))
			})
			widgets.Rule(c)
		}
		if len(ids) > 0 {
			widgets.SectionLabel(c, "跟随最近使用的账号")
		}
		picks := d.TrayPrefs.Picks
		for _, id := range ids {
			ref := id + "|*"
			shown[ref] = true
			on := slices.Contains(picks, ref)
			widgets.SheetSwitch(c.Key(ref), "跟随 "+names[id], on, d.Saving || !on && slices.Contains(d.TrayPrefs.Hidden, id), func(next bool) {
				d.Host.SaveTray("trayUsages", picks, traySelection(picks, ref, next))
			})
			widgets.Rule(c)
		}
		for i, ref := range picks {
			if shown[ref] {
				continue
			}
			id, _, _ := strings.Cut(ref, "|")
			// A missing pin can include the raw login after the separator.
			widgets.Row(c.Key(ref), 44).Gap(8).Children(func() {
				widgets.Flex(widgets.Label(c, i18n.F("%s  第 %d 项暂不可用", id, i+1), 13, widgets.Body))
				widgets.Button(c, "取消固定", false, func() {
					d.Host.SaveTray("trayUsages", picks, traySelection(picks, ref, false))
				}).Disabled(d.Saving)
			})
		}
	}}
}

func traySelection(current []string, id string, on bool) []string {
	next := slices.Clone(current)
	if on && !slices.Contains(next, id) {
		return append(next, id)
	}
	if !on {
		return slices.DeleteFunc(next, func(item string) bool { return item == id })
	}
	return next
}

func (d *Dashboard) TraySettings(c *ui.Context, width float32) {
	cards := d.TrayCards(d.TrayPrefs.Hidden)
	widgets.Row(c, 49).PaddingX(widgets.SettingInset).Gap(7).Children(func() {
		widgets.Icon(c, "额度", 17, widgets.Ink)
		widgets.Heading(c, "快速面板额度")
		ui.Spacer(c)
		if len(cards)+len(d.TrayPrefs.Hidden)+len(d.TrayPrefs.Picks) > 0 {
			widgets.Button(c, "托盘显示", false, func() { d.Host.PromptSheet(d.trayProviders()) })
		}
		widgets.IconButton(c, "up", "全部额度", false, d.OpenAllQuotas)
	})
	if len(cards) == 0 {
		label := "暂无可固定的额度"
		if d.QuotaLoading {
			label = "正在读取账号额度…"
		}
		widgets.Label(c, label, 14, widgets.Body).MarginLeft(widgets.SettingInset)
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
	if len(d.TrayPrefs.Picks) == 0 {
		widgets.Label(c, "默认显示前三个账号，固定后只显示所选账号。", 13, widgets.Body).MarginLeft(widgets.SettingInset).MarginBottom(6)
	} else if pinned < len(d.TrayPrefs.Picks) {
		widgets.Label(c, "可在「托盘显示」管理跟随账号和暂不可用的固定项。", 13, widgets.Body).MarginLeft(widgets.SettingInset).MarginBottom(6)
	}
	columns := 1
	if width >= 840 {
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

// Keep the account suffix at the end so middle truncation preserves it
// even when several keys share a balance.
func (d *Dashboard) TrayCardName(q provider.SubscriptionQuota) string {
	title := widgets.Fallback(q.Name, q.Provider)
	account, shared := d.accountParts(q)
	if shared != "" {
		title += "  " + shared
	}
	return accountTitle(title, account)
}

func (d *Dashboard) trayCardRow(c *ui.Context, q provider.SubscriptionQuota, index, pinned int) {
	key := allowance.CardID(q)
	c = c.Key(key)
	widgets.Row(c, 43).PaddingLeft(4).PaddingRight(widgets.SettingInset).Gap(4).Children(func() {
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
		name := d.TrayCardName(q)
		widgets.Tip(c, widgets.Flex(widgets.Action(c, "查看额度 "+key, func() { d.OpenCard(q) })).Height(32).PaddingX(8).Justify(ui.Start), name).Children(func() {
			widgets.Flex(widgets.Label(c, name, 14, widgets.Ink)).TruncateMiddle()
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
