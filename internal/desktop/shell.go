package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) loadPreferences() {
	d.Options.Lines = true
	dir, err := datadir.ConfigDir()
	if err != nil {
		d.unreadablePreferences()
		return
	}
	d.prefFile = filepath.Join(dir, "window.json")
	data, err := os.ReadFile(d.prefFile)
	if errors.Is(err, os.ErrNotExist) {
		d.migrateGateway()
		return
	}
	if err != nil {
		d.unreadablePreferences()
		return
	}
	p := &core.Prefs{}
	// Earlier versions always persisted QuotaUsed. Keep that choice on upgrade.
	p.Usage.QuotaBasisChosen = true
	if json.Unmarshal(data, &p) != nil || p == nil {
		d.recoverPreferences(data)
		return
	}
	d.LegacyNight = p.Night
	d.Updates.Options = p.Updates
	d.network = p.Network
	d.quitOnClose, d.manualGateway = p.QuitOnClose, p.ManualGateway
	d.allowCodexRestart = p.AllowCodexRestart
	d.PauseResourceSync.Store(p.PauseResourceSync)
	d.Options = p.Usage
	d.ActivityListMode = d.Options.SessionList
	if p.Usage.QuotaTable {
		d.Options.QuotaModeChosen = true
	}
	d.preferTopNav = p.Compact && !p.ExpandRail
	d.zoomPercent = validZoom(p.Zoom)
	d.savedWidth, d.savedHeight = p.Width, p.Height
	if !p.GatewayMigrated {
		d.migrateGateway()
	}
}

func (d *desktop) migrateGateway() {
	d.manualGateway = d.manualGateway || datadir.ImportedGatewayPaused() || !backend.AutoStartAllowed()
	d.SavePreferences()
}

// A damaged profile may have explicitly opted out of both background jobs.
// Never overwrite it unless we can first keep a byte-for-byte copy.
func (d *desktop) unreadablePreferences() {
	d.manualGateway = true
	d.Updates.Options.Manual = true
	d.network.DisableFX = true
	d.PauseResourceSync.Store(true)
	d.prefFile = ""
	d.prefError = "无法读取本机偏好，本次修改仅临时生效。请检查配置目录权限后重启。"
	d.Tell("本机偏好读取失败，已暂停网关自启和资源同步")
}

func (d *desktop) recoverPreferences(data []byte) {
	path := d.prefFile
	d.unreadablePreferences()
	f, err := os.CreateTemp(filepath.Dir(path), "window.damaged-*.json")
	if err != nil {
		return
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(f.Name())
		return
	}
	d.prefFile = path
	d.recoveredFile = filepath.Base(f.Name())
	d.SavePreferences()
}

func (d *desktop) SavePreferences() {
	if d.prefFile == "" {
		return
	}
	data, err := json.Marshal(core.Prefs{
		Updates:         d.Updates.Options,
		GatewayMigrated: true,
		Network:         d.network,
		Night:           d.LegacyNight, QuitOnClose: d.quitOnClose, ManualGateway: d.manualGateway,
		AllowCodexRestart: d.allowCodexRestart, Compact: d.preferTopNav,
		PauseResourceSync: d.PauseResourceSync.Load(),
		Zoom:              d.zoomPercent, Width: d.savedWidth, Height: d.savedHeight, Usage: d.Options,
	})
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
	loc := core.Location{Section: d.Section, Tab: d.Tab, Sub: d.Sub, Query: d.Query, RequestJump: d.RequestJump, RequestPeek: d.RequestPeek, Selected: d.Selected, FirstRow: first, LastRow: last, Inspected: d.Inspected, Focus: d.Focus,
		RouteID: d.RouteID, RouteDate: d.TraceDate, Live: d.Live, RouteContext: d.RouteContext, RouteFilter: d.RouteFilter, RouteSearch: d.RouteMenu.Search,
		DetailY: max(d.DetailScroll.Y, d.DetailRestoreY), InputOffset: d.ContextInputOffset}
	if d.Section == "Library" {
		loc.ResourceAgent, loc.ResourceQuery = d.AgentFilter, d.ResourceQuery
		loc.ResourceProject, loc.ResourceStatus = d.ResourceFilters()
		loc.ResourceCategory = d.ResourceMenu.Search
		if loc.Sub == "" {
			loc.Sub = widgets.Fallback(d.ResourceMenu.Selected, "技能")
		}
	}
	if d.Section == "Advanced" && d.Sub != "插件" {
		loc.SettingsGroup, loc.SettingsFilter = d.SettingsSelection()
	}
	if d.Sub == "脱敏记录" {
		loc.MaskTarget = d.MaskTarget
	}
	return loc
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
		d.LastRequests.RequestPeek = false
	}
}

func (d *desktop) Navigate(to core.Location) {
	if to.Section == "Library" && to.Sub == "插件" {
		to.Sub = "Claude 插件"
		if strings.HasPrefix(to.ResourceAgent, "pi@") || to.ResourceAgent == "pi" {
			to.Sub = "Pi 包"
		}
	}
	if d.DisabledPages.Hides(to.Section, to.Sub) {
		d.Tell("此页面已停用，可在「插件」中重新启用")
		return
	}
	cur := d.here()
	if d.DisabledPages.Hides(cur.Section, cur.Sub) {
		d.Arrive(to)
		return
	}
	d.rememberRequests(cur)
	if cur.Section != to.Section || cur.Tab != to.Tab || cur.Sub != to.Sub || cur.Query != to.Query || cur.Focus != to.Focus || cur.ResourceAgent != to.ResourceAgent ||
		cur.SettingsGroup != to.SettingsGroup || cur.SettingsFilter != to.SettingsFilter || cur.MaskTarget != to.MaskTarget ||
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
	d.HideKeyValues()
	if d.Section == "Sessions" && d.Sub == "回收站" {
		d.ResetSessionTrash()
	}
	wasWatchingContext := d.watchingContext()
	wasLibrary := d.Section == "Library"
	if wasLibrary && d.Sub == "回收站" {
		d.ResetResourceTrash()
	}
	if to.Section != "Sessions" || to.Sub != "" {
		d.SessionRates = history.SessionSpeeds{}
		d.CloseReaderSearch()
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
	if d.Sub == "脱敏记录" && d.MaskTarget != to.MaskTarget {
		d.MaskTarget = to.MaskTarget
		core.DiscardData(&d.Masks)
	}
	if d.Section == "Advanced" && d.Sub != "插件" {
		d.RestoreSettings(to.SettingsGroup, to.SettingsFilter)
	}
	d.RequestJump = to.RequestJump
	d.RequestPeek = to.RequestPeek
	d.Selected = to.Selected
	d.Inspected = to.Inspected
	d.Focus = to.Focus
	if d.Section == "02-Requests" && d.Sub == "" {
		d.InspectFirst, d.InspectLast = to.FirstRow, to.LastRow
		d.RequestList = ui.ListState{}
		d.FocusRequestList = to.Inspected == nil
		d.RequestList.ScrollTo(max(to.FirstRow, 0), ui.Start)
	}
	if d.Sub == "请求路由" {
		d.Live, d.TraceDate, d.RouteID = to.Live, to.RouteDate, to.RouteID
		if traceChanged || d.RouteFilter != to.RouteFilter || d.RouteMenu.Search != to.RouteSearch {
			if traceChanged && d.Win != nil {
				core.DiscardData(&d.Trace)
			}
			d.TracePaused = false
			d.RouteFilter = to.RouteFilter
			d.RouteMenu = core.Collection{Search: to.RouteSearch}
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
	if to.Section == "Library" {
		d.SetAgentFilter(to.ResourceAgent)
		d.SetResourceFilters(to.ResourceProject, to.ResourceStatus)
		d.ResourceQuery = to.ResourceQuery
		d.ResourceMenu.Search = to.ResourceCategory
	}
	if wasWatchingContext != d.watchingContext() || wasLibrary != (d.Section == "Library") {
		d.startMonitor(false)
	}
}

func (d *desktop) Visit(section, sub string) {
	to := core.Location{Section: section, Sub: sub, Tab: "概览", Query: d.Base(), Live: sub == "请求路由"}
	if section == "Advanced" {
		switch sub {
		case "脱敏":
			to.Section, to.Sub = "02-Requests", "测试脱敏"
		case "会话权限":
			to.SettingsGroup = "隐私与安全"
		case "备份":
			to.Sub, to.SettingsGroup = "Magpie 设置", "备份与恢复"
		case "诊断":
			to.Sub, to.SettingsGroup = "Magpie 设置", "运行诊断"
		case "本机偏好", "Magpie 设置", "":
			to.Sub, to.SettingsGroup = "Magpie 设置", "通用"
		}
	}
	d.Navigate(to)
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
		widgets.Tip(c, widgets.Action(c, name, func() { d.Back(i == 1) }).Size(28, 26).Disabled(!enabled), name).Children(func() {
			widgets.Icon(c, []string{"prev", "next"}[i], 16, widgets.Body)
		})
	}
}

func (d *desktop) caption(c *ui.Context, sidebar float32) {
	w, _ := c.Size()
	bar := widgets.Row(c, widgets.CaptionHeight)
	searchFill := widgets.Soft
	if sidebar == 0 {
		bar.Background(widgets.Rail)
		searchFill = widgets.Paper
	}
	// Leave the gutters and the space between controls to native hit testing.
	bar.Children(func() {
		ui.Row(c).FillHeight().AlignItems(ui.Center).PaddingRight(6).Children(func() {
			slot := ui.Row(c).Width(42).FillHeight().Center()
			toggleTip, symbol := "切换至侧栏   Ctrl + B", "expand"
			if sidebar > 0 {
				slot.Width(sidebar).Background(widgets.Rail).MarginRight(6)
				toggleTip, symbol = "切换至顶部导航   Ctrl + B", "collapse"
			}
			slot.Children(func() {
				toggle := widgets.Action(c, "切换侧栏", func() { d.toggleRail(w) }).Size(30, 26)
				widgets.Tip(c, toggle, toggleTip).Children(func() {
					widgets.Icon(c, symbol, 17, widgets.Body)
				})
			})
			d.historyControls(c)
			refresh, tip, glyph := d.ledgerAction()
			widgets.Tip(c, widgets.Action(c, "刷新本机账本", refresh).Size(26, 26), tip).PopoverMenu(d.refreshMenu).Children(func() {
				if glyph == "" {
					ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body)
				} else {
					widgets.Icon(c, "账本", 16, widgets.Body)
				}
			})
		})
		// Anchor search to the navigation side so changing pages or refresh
		// intervals cannot move it under the pointer.
		gutter := 12 + max(0, w-sidebar-minWidth)/2
		ui.Box(c).Width(gutter).MinWidth(0).Shrink(1).FillHeight().DragWindow()
		searchWidth := min(268, (w-sidebar)*.28)
		search := widgets.Action(c, "快速查找", d.openCommands).Size(searchWidth, 25).MinWidth(134).Shrink(1).Gap(7).PaddingX(9)
		if !search.Hovered() {
			search.Background(searchFill)
		}
		search.Children(func() {
			ui.Icon(c, widgets.SearchIcon).Size(15, 15).TextColor(widgets.Body)
			widgets.Flex(widgets.Label(c, "快速查找", 12, widgets.Body))
			widgets.Label(c, "Ctrl K", 11, widgets.Body).Font(widgets.Tokens.Font.Mo)
		})
		widgets.Flex(ui.Box(c)).FillHeight().DragWindow()
		d.BusyPlugins(c)
		if d.primarySection() == "01-Usage" {
			d.refreshControls(c)
		}
		d.pinButton(c)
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
			if i == 2 && d.closeToTray() {
				widgets.Tip(c, b, "隐藏到托盘，Ctrl+Q 退出")
			}
			// Windows hit-tests this native child above MyGo's dialog layer.
			// Withdraw it while an overlay owns input, including over Close.
			if i == 1 && !d.overlayOpen() {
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

func (d *desktop) overlayOpen() bool {
	return d.ShowFilters || d.Dialog != nil || d.commands || d.Picker.Open || d.TokenDetailsOpen
}

func (d *desktop) shortcuts(c *ui.Context) {
	if d.overlayOpen() {
		return
	}
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyQ):
		d.Win.Update(mygo.App.Quit)
		return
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
	if d.Section == "03-Providers" || d.Section == "Agents" || d.Section == "Gateway" {
		d.ConnectionShortcuts(c)
	}
	if d.Sub == "回收站" {
		if d.Section == "Sessions" && d.TrashKeys(c) || d.Section == "Library" && d.ResourceTrashKeys(c) {
			return
		}
	}
	if d.Section == "Library" {
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			d.FocusResource = true
		}
		if c.Shortcut(0, ui.KeyEscape) {
			switch {
			case d.ResourceQuery != "":
				d.ResourceQuery = ""
			case d.Sub == "回收站":
				d.leaveResourceTrash()
			default:
				d.ResourceMenu.Search = ""
			}
			return
		}
	}
	if d.Section == "Artifacts" {
		d.ArtifactShortcuts(c)
	}
	if d.Section == "Sessions" && d.Sub == "" {
		switch {
		case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyF):
			d.OpenReaderSearch()
		case c.Shortcut(ui.Cmd, ui.KeyF):
			d.CloseReaderSearch()
			d.FocusBookSearch = true
		case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyF3):
			d.StepSessionHit(-1)
		case c.Shortcut(ui.Cmd, ui.KeyF3):
			d.StepSessionHit(1)
		case c.Shortcut(ui.Shift, ui.KeyF3):
			d.StepMessage(-1)
		case c.Shortcut(0, ui.KeyF3):
			d.StepMessage(1)
		}
	}
	if d.Section == "02-Requests" && d.Sub == "" && d.Inspected == nil {
		if c.Shortcut(ui.Cmd, ui.KeyG) {
			d.GoToRequestPage()
			return
		}
		if !c.FocusTakesText() && c.Shortcut(0, ui.KeySpace) && !c.ShortcutRepeated() {
			d.TogglePeek()
		}
		if !c.FocusTakesText() && c.Shortcut(0, ui.KeyF) {
			d.OpenFilters()
		}
	}
	if d.Sub == "请求路由" && !d.RouteContext && c.Shortcut(ui.Cmd, ui.KeyF) {
		d.RouteMenu.FocusSearch = true
	}
	if d.Sub == "脱敏记录" {
		d.MaskShortcuts(c)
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
	if d.primarySection() == "01-Usage" && c.Shortcut(ui.Cmd, ui.KeyF) {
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
	// The plugin search consumes Escape when its view is rendered.
	if d.Sub != "插件" && c.Shortcut(0, ui.KeyEscape) {
		if d.Section == "Advanced" {
			if _, query := d.SettingsSelection(); query != "" {
				d.ClearSettingsSearch()
				return
			}
		}
		if d.RouteContext || d.Section == "Advanced" && d.Sub == "会话权限" {
			d.Back(false)
		} else if d.Sub == "请求路由" && (d.RouteMenu.Search != "" || d.RouteFilter != "") {
			d.ClearTraceSearch()
		} else if d.Inspected != nil {
			d.LeaveRequest()
		} else if d.RequestPeek {
			d.RequestPeek = false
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
		} else if d.Section == "Sessions" && d.CloseReaderSearch() {
			return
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
				if d.ContextQuery != "" {
					d.ContextQuery = ""
					d.ContextJump = "会话窗口"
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

func (d *desktop) renderNotice(c *ui.Context) {
	text, icon := d.Notice, d.NoticeIcon
	pending := d.Saving && !d.WriteStarted.IsZero()
	if pending {
		if delay := 350*time.Millisecond - time.Since(d.WriteStarted); delay > 0 {
			c.After(delay)
			return
		}
		text, icon = "正在处理…", ""
	} else if left := time.Until(d.Expires); left > 0 && text != "" {
		c.After(left)
	} else {
		return
	}
	ui.Overlay(c, func() {
		bottom := float32(24)
		if d.Dialog != nil || d.ShowFilters {
			bottom = 78
		}
		width, _ := c.Size()
		failed := icon == "alert"
		ui.Row(c).Absolute().Bottom(bottom).Right(24).IgnoreInput(!failed).Background(widgets.Ink).
			Padding(10, 14).Gap(9).AlignItems(ui.Center).Radius(8).Children(func() {
			if pending {
				ui.Spinner(c).Size(16, 16).TextColor(widgets.Reverse)
			} else if icon != "" {
				widgets.Icon(c, icon, 17, widgets.Reverse)
			}
			message := ui.Text(c, i18n.T(text)).Font(c.Theme().Font).FontSize(14).TextColor(widgets.Reverse).MaxWidth(min(440, width-144))
			if failed {
				message.Selectable()
				ui.ButtonBase(c.Key("dismiss-error")).Label(i18n.T("关闭错误提示")).Size(26, 26).Cursor(ui.CursorPointer).
					OnClick(func() { d.Expires = time.Time{} }).Children(func() { widgets.Icon(c, "close", 16, widgets.Reverse) })
			} else {
				message.MaxLines(3)
			}
		})
	})
}

func (d *desktop) overlays(c *ui.Context, h float32) {
	if d.ShowFilters {
		d.Drawer(c, h)
	}
	if d.Dialog != nil {
		d.renderDialog(c, h)
	} else if d.discard == leaveApp {
		d.discardDialog(c)
	}
	d.renderNotice(c)
	if d.commands {
		d.commandPalette(c, h)
	} else if d.matches != nil {
		core.DiscardData(&d.hits)
		core.DiscardData(&d.keyNames)
		d.commandState = commandState{}
	}
}
