package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) loadPreferences() {
	d.Options.Lines = true
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	d.prefFile = filepath.Join(dir, "Relayouter", "window.json")
	data, err := os.ReadFile(d.prefFile)
	var p core.Prefs
	// Earlier versions always persisted QuotaUsed. Keep that choice on upgrade.
	p.Usage.QuotaBasisChosen = true
	if err == nil && json.Unmarshal(data, &p) == nil {
		d.Night = p.Night
		d.Options = p.Usage
		d.ActivityListMode = d.Options.SessionList
		if p.Usage.QuotaTable {
			d.Options.QuotaModeChosen = true
		}
		d.compact, d.expandRail = p.Compact, p.ExpandRail && !p.Compact
		d.zoomPercent = validZoom(p.Zoom)
		d.savedWidth, d.savedHeight = p.Width, p.Height
		widgets.Theme(d.Night)
	}
}

func (d *desktop) SavePreferences() {
	if d.prefFile == "" {
		return
	}
	data, err := json.Marshal(core.Prefs{Night: d.Night, Compact: d.compact, ExpandRail: d.expandRail, Zoom: d.zoomPercent, Width: d.savedWidth, Height: d.savedHeight, Usage: d.Options})
	dir := filepath.Dir(d.prefFile)
	if err == nil {
		err = os.MkdirAll(dir, 0700)
	}
	if err == nil {
		var f *os.File
		f, err = os.CreateTemp(dir, ".window-*")
		if err == nil {
			defer os.Remove(f.Name())
			_, err = f.Write(data)
			if e := f.Close(); err == nil {
				err = e
			}
			if err == nil {
				err = os.Rename(f.Name(), d.prefFile)
			}
		}
	}
	d.prefError = ""
	if err != nil {
		d.prefError = "无法保存窗口偏好"
	}
}

func (d *desktop) paperColor() string {
	if d.Night {
		return widgets.Tokens.Color.Night.Paper
	}
	return widgets.Tokens.Color.Day.Paper
}

func (d *desktop) here() core.Location {
	first, last := d.RequestList.Visible()
	if d.Inspected != nil {
		first, last = d.InspectFirst, d.InspectLast
	}
	return core.Location{Section: d.Section, Tab: d.Tab, Sub: d.Sub, Query: d.Query, RequestJump: d.RequestJump, Selected: d.Selected, FirstRow: first, LastRow: last, Inspected: d.Inspected, Focus: d.Focus,
		RouteID: d.RouteID, RouteDate: d.TraceDate, Live: d.Live, RouteContext: d.RouteContext, DetailY: max(d.DetailScroll.Y, d.DetailRestoreY), InputOffset: d.ContextInputOffset}
}

func (d *desktop) rememberRequests(cur core.Location) {
	if cur.Section == "02-Requests" && cur.Sub == "" && !cur.RequestJump {
		if cur.Query.Pick.Active() || cur.Query.Rank.By != "" {
			cur.Query.Pick = stats.Span{}
			cur.Query.Rank = stats.RankPick{}
			cur.Query.Offset, cur.FirstRow, cur.LastRow, cur.Selected = 0, 0, 0, 0
		}
		d.LastRequests = cur
		d.LastRequests.Inspected = nil
	}
}

func (d *desktop) Navigate(to core.Location) {
	cur := d.here()
	d.rememberRequests(cur)
	if cur.Section != to.Section || cur.Tab != to.Tab || cur.Sub != to.Sub || cur.Query != to.Query || cur.Focus != to.Focus ||
		to.Sub == "请求路由" && (cur.Live != to.Live || cur.RouteID != to.RouteID || cur.RouteContext != to.RouteContext || !cur.RouteDate.Equal(to.RouteDate)) {
		d.Previous = append(d.Previous, cur)
		if len(d.Previous) > 60 {
			d.Previous = d.Previous[len(d.Previous)-60:]
		}
		d.Next = nil
	}
	d.Arrive(to)
}

func (d *desktop) Arrive(to core.Location) {
	wasWatchingContext := d.watchingContext()
	if to.Section != "Sessions" || to.Sub != "" {
		d.SessionRates = history.SessionSpeeds{}
	}
	d.MenuPointKey = ""
	d.Picker, d.FocusLedgerSearch = widgets.UsagePicker{}, false
	d.TokenDetailsOpen = false
	traceChanged := to.Sub == "请求路由" && (d.Sub != to.Sub || d.Live != to.Live || d.RouteID != to.RouteID || d.RouteContext != to.RouteContext || !d.TraceDate.Equal(to.RouteDate))
	d.RouteContext = to.Sub == "请求路由" && to.RouteContext
	d.ShowFilters = false
	d.commands = false
	if d.Focus != to.Focus {
		d.ResetContextFocus()
		d.DetailRestoreY = to.DetailY
		d.ContextInputOffset = to.InputOffset
	}
	d.Section, d.Tab, d.Sub = to.Section, to.Tab, to.Sub
	d.RequestJump = to.RequestJump
	d.Selected = to.Selected
	d.Inspected = to.Inspected
	d.Focus = to.Focus
	if d.Section == "02-Requests" && d.Sub == "" {
		d.InspectFirst, d.InspectLast = to.FirstRow, to.LastRow
		d.RequestList = ui.ListState{}
		d.RequestList.ScrollTo(max(to.FirstRow, 0), ui.Start)
	}
	if d.Sub == "请求路由" {
		d.Live, d.TraceDate, d.RouteID = to.Live, to.RouteDate, to.RouteID
		if traceChanged {
			d.RouteMenu = core.Collection{}
			if d.RouteID != 0 {
				d.RouteMenu.Selected = inspector.RouteKey(d.RouteID)
			}
		}
	}
	if d.Query != to.Query {
		d.Query = to.Query
		d.SelectedOnRead = to.Selected
		d.Read()
	}
	d.FetchSection(traceChanged)
	if wasWatchingContext != d.watchingContext() {
		d.startMonitor(false)
	}
}

func (d *desktop) Visit(section, sub string) {
	d.Navigate(core.Location{Section: section, Sub: sub, Tab: "概览", Query: d.Base(), Live: sub == "请求路由"})
}

func (d *desktop) Back(forward bool) {
	if !forward && d.Inspected != nil {
		d.LeaveRequest()
		return
	}
	from, to := &d.Previous, &d.Next
	if forward {
		from, to = to, from
	}
	n := len(*from)
	if n == 0 {
		return
	}
	loc := (*from)[n-1]
	*from = (*from)[:n-1]
	cur := d.here()
	d.rememberRequests(cur)
	*to = append(*to, cur)
	d.Arrive(loc)
}

var restoreIcon = widgets.Symbol("M5 8H16V19H5Z M8 8V5H19V16H16")

var maximizeIcon = widgets.Symbol("M5 5H19V19H5Z")

var minimizeIcon = widgets.Symbol("M4 12H20")

func (d *desktop) historyControls(c *ui.Context) {
	for i, name := range []string{"后退", "前进"} {
		enabled := len(d.Previous) > 0 || d.Inspected != nil
		if i == 1 {
			enabled = len(d.Next) > 0
		}
		widgets.Action(c, name, func() { d.Back(i == 1) }).Size(28, 26).Disabled(!enabled).Tooltip(name).Children(func() {
			widgets.Icon(c, []string{"prev", "next"}[i], 16, widgets.Body)
		})
	}
}

func (d *desktop) caption(c *ui.Context, sidebar float32) {
	w, _ := c.Size()
	// Leave the gutters and the space between controls to native hit testing.
	widgets.Row(c, widgets.CaptionHeight).Children(func() {
		left := ui.Row(c).FillHeight().AlignItems(ui.Center).PaddingX(6)
		if sidebar > 0 {
			left.Width(sidebar).Background(widgets.Rail)
		}
		left.Children(func() {
			widgets.Action(c, "切换侧栏", func() { d.toggleRail(w) }).Size(30, 26).Tooltip("切换侧栏   Ctrl + B").Children(func() { widgets.Icon(c, "collapse", 17, widgets.Body) })
			d.historyControls(c)
			if sidebar > 0 {
				widgets.Flex(ui.Box(c)).FillHeight().DragWindow()
				ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(1).Background(widgets.Line)
				return
			}
			refresh, tip, glyph := d.ledgerAction()
			widgets.Action(c, "刷新本机账本", refresh).Size(26, 26).Tooltip(tip).PopoverMenu(d.refreshMenu).Children(func() {
				if glyph == "" {
					ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body)
				} else {
					ui.Box(c).Size(12, 12).Border(1, widgets.Dim).Radius(6).Center().Children(func() { ui.Box(c).Size(6, 6).Radius(3).Background(widgets.Ink) })
				}
			})
		})
		widgets.Flex(ui.Box(c)).FillHeight().DragWindow()
		widgets.Action(c, "快速查找", d.openCommands).Gap(6).Size(min(245, max(104, (w-sidebar)*.23)), 25).PaddingX(9).Radius(6).Background(widgets.Soft).Tooltip("快速查找   Ctrl + K").Children(func() {
			ui.Icon(c, widgets.SearchIcon).Size(14, 14).TextColor(widgets.Body)
			widgets.Label(c, "查找", 12, widgets.Body)
			ui.Spacer(c)
			widgets.Label(c, "Ctrl K", 11, widgets.Body).Font(widgets.Tokens.Font.Mo)
		})
		widgets.Flex(ui.Box(c)).FillHeight().DragWindow()
		if d.Section == "01-Usage" || d.Section == "02-Requests" && d.Sub == "" {
			d.refreshControls(c)
		}
		ui.ButtonBase(c.Key("界面缩放")).Label("界面缩放").Size(48, 26).Cursor(ui.CursorPointer).Tooltip("缩放与窗口大小   Ctrl + / − / 0").PopoverMenuButton(d.zoomMenu).Children(func() {
			widgets.Label(c, fmt.Sprintf("%d%%", d.zoomPercent), 12, widgets.Body)
		})
		ui.Box(c).Size(8, widgets.CaptionHeight).DragWindow()
		maxed := d.Win != nil && d.Win.IsMaximized()
		controls := []struct {
			label string
			icon  *ui.SVG
			run   func()
		}{
			{"最小化", minimizeIcon, func() { d.Win.Minimize() }},
			{"最大化", maximizeIcon, func() { d.Win.ToggleMaximize() }},
			{"关闭窗口", widgets.CloseIcon, func() { d.Win.Close() }},
		}
		if maxed {
			controls[1].label = "还原窗口"
			controls[1].icon = restoreIcon
		}
		for i, item := range controls {
			b := widgets.Action(c, item.label, item.run).Size(39, widgets.CaptionHeight).Radius(0)
			if i == 1 {
				b.MaximizeButton()
			}
			color := widgets.Ink
			if b.Hovered() && i == 2 {
				b.Background(ui.Hex("#BD3434"))
				color = ui.Hex("#FFFFFF")
			}
			b.Children(func() { ui.Icon(c, item.icon).Size(16, 16).TextColor(color) })
		}
	})
}

func (d *desktop) openCommands() {
	d.commands = true
	d.focusSearch = true
	d.find = ""
}

func (d *desktop) shortcuts(c *ui.Context) {
	if d.ShowFilters || d.Dialog != nil || d.commands || d.Picker.Open || d.TokenDetailsOpen {
		return
	}
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyMinus):
		d.stepZoom(-1)
	case c.Shortcut(ui.Cmd, ui.KeyEqual), c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual):
		d.stepZoom(1)
	case c.Shortcut(ui.Cmd, ui.Key0):
		d.setZoom(100)
	}
	if d.SessionRates.Open != "" && c.Shortcut(0, ui.KeyEscape) {
		d.SessionRates.Open = ""
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		d.openCommands()
	}
	if c.Shortcut(ui.Cmd, ui.KeyB) {
		w, _ := c.Size()
		d.toggleRail(w)
	}
	if d.Section == "Sessions" && d.Sub == "" {
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			d.FocusBookSearch = true
		}
		if c.Shortcut(0, ui.KeyF3) {
			d.ReaderList.StepMatch(1)
		}
		if c.Shortcut(ui.Shift, ui.KeyF3) {
			d.ReaderList.StepMatch(-1)
		}
	}
	if d.Focus.Active() || d.Inspected != nil {
		step := 0
		if c.Shortcut(0, ui.KeyLeft) {
			step = -1
		}
		if c.Shortcut(0, ui.KeyRight) {
			step = 1
		}
		if step != 0 {
			if d.Focus.Active() {
				d.StepContext(step)
			} else {
				d.MoveInspector(step)
			}
		}
	}
	if (d.Section == "01-Usage" || d.Section == "02-Requests" && d.Sub == "") && c.Shortcut(ui.Cmd, ui.KeyF) {
		switch d.usageTab() {
		case "额度":
			d.QuotaScroll.Y = 0
			d.FocusQuotaSearch = true
		case "请求":
			if d.Inspected != nil {
				d.LeaveRequest()
			}
			d.FocusLedgerSearch = true
		case "会话":
			d.FindActivity()
		case "上下文":
			if !d.Focus.Active() {
				d.ContextJump = "会话窗口"
				d.FocusContextSearch = true
			}
		}
	}
	if c.Shortcut(0, ui.KeyEscape) {
		if d.RouteContext {
			d.Back(false)
		} else if d.Inspected != nil {
			d.LeaveRequest()
		} else if d.Focus.Active() {
			d.CloseContextDetail()
		} else if d.Section == "02-Requests" && d.Sub == "" && d.Query.Search != "" {
			q := d.Query
			q.Search, q.Offset = "", 0
			d.FilterRequests(q)
		} else if d.Section == "02-Requests" && d.Sub == "" && d.Query.Pick.Active() {
			d.PickInterval(stats.Span{})
		} else if d.Section == "02-Requests" && d.Sub == "" && d.Query.Rank.By != "" {
			d.PickRank(stats.RankPick{})
		} else if d.Section == "Sessions" && d.Sub == "回收站" {
			d.LeaveTrash()
		} else if d.Section == "Sessions" && d.BookSelection != nil {
			d.BookSelection = nil
		} else if d.Section == "Sessions" && d.Phrase != "" {
			d.Phrase = ""
			d.EditBookSearch()
		} else if d.Section == "Sessions" && d.FromUsage() {
			d.Back(false)
		} else if d.Section == "02-Requests" && d.Sub == "" && d.RequestJump {
			d.Back(false)
		} else if d.Section == "01-Usage" {
			switch d.Tab {
			case "会话":
				if d.RecentKey != "" {
					d.CloseRecentDetail()
				} else if d.ActivitySearch != "" {
					d.ClearActivitySearch()
				} else if d.ActivityListMode {
					d.LeaveActivityList()
				} else if d.ActivityTopKey != "" {
					d.CloseTopSession()
				}
			case "上下文":
				if d.ContextExpanded != "" {
					d.ContextExpanded = ""
				} else if d.ContextQuery != "" {
					d.ContextQuery = ""
					d.ContextLimit = 0
				}
			case "额度":
				if d.ZoomCurve != "" {
					d.ZoomCurve = ""
				} else {
					d.QuotaQuery = ""
				}
			}
		}
	}
	if c.Shortcut(0, ui.KeyF5) {
		d.Reload()
	}
	if c.Shortcut(ui.Alt, ui.KeyLeft) {
		d.Back(false)
	}
	if c.Shortcut(ui.Alt, ui.KeyRight) {
		d.Back(true)
	}
}

func (d *desktop) overlays(c *ui.Context, h float32) {
	if d.ShowFilters {
		d.Drawer(c, h)
	}
	if d.Dialog != nil {
		d.renderDialog(c, h)
	}
	if time.Now().Before(d.Expires) {
		c.After(time.Until(d.Expires))
		ui.Overlay(c, func() {
			ui.Box(c).Absolute().Bottom(24).Right(28).Background(widgets.Ink).Padding(11, 19).Radius(4).Children(func() { widgets.Label(c, d.Notice, 14, widgets.Reverse) })
		})
	}
	if !d.commands {
		return
	}
	ui.DialogBase(c, &d.commands, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .25))
		panel.Width(555).Padding(18).Background(widgets.Paper).Border(1, widgets.Line).Radius(5)
		search := ui.TextInput(c.Key("find"), &d.find).FillWidth().Height(46).Placeholder("搜索页面、功能、模型或请求").FontSize(16)
		if d.focusSearch {
			search.Focus()
			d.focusSearch = false
		}
		ui.Box(c).Height(12)
		ui.Scroll(c.Key(d.find)).FillWidth().Height(min(h*.55, 430)).Children(func() {
			choices := append([]entry{}, navigation...)
			choices = append(choices,
				entry{"01-Usage", "额度", "Quota", "额度"}, entry{"01-Usage", "上下文", "Context", "上下文"},
				entry{"01-Usage", "会话用量", "Sessions", "会话"},
				entry{"Advanced", "测试脱敏", "Privacy", "脱敏"}, entry{"Advanced", "本机偏好", "Appearance", "本机偏好"},
				entry{"Advanced", "会话权限", "Permissions", "会话权限"}, entry{"Advanced", "备份与恢复", "Backup", "备份"},
				entry{"Advanced", "运行诊断", "Diagnostics", "诊断"},
				entry{"Library", "MCP 服务", "MCP", "MCP 服务"}, entry{"Library", "技能", "Skills", "技能"},
			)
			needle := strings.ToLower(strings.TrimSpace(d.find))
			first := true
			for _, v := range choices {
				if !strings.Contains(strings.ToLower(v.name+" "+v.subtitle), needle) {
					continue
				}
				jump := func() { d.openEntry(v) }
				if first {
					search.OnSubmit(jump)
					first = false
				}
				widgets.Action(c, "打开 "+v.name, jump).FillWidth().Height(43).PaddingX(14).Gap(13).Children(func() {
					widgets.Icon(c, v.icon(), 17, widgets.Ink)
					widgets.Label(c, v.name, 15, widgets.Ink)
					ui.Spacer(c)
					widgets.Label(c, v.subtitle, 12, widgets.Body)
				})
			}
			if needle != "" {
				run := func() { q := d.Base(); q.Search = strings.TrimSpace(d.find); d.Requests(q) }
				if first {
					search.OnSubmit(run)
				}
				widgets.Button(c, "在请求记录中搜索", true, run).FillWidth()
			}
		})
	})
}
