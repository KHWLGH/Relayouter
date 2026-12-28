package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const captionHeight = 34

type location struct {
	section, tab, sub string
	query             stats.Query
	requestJump       bool
	selected          int
	firstRow, lastRow int
	routeID           int64
	routeContext      bool
	routeDate         time.Time
	live              bool
	inspected         *stats.Request
	focus             contextTarget
	detailY           float32
	inputOffset       int
}

type shell struct {
	contentWidth            float32
	sub                     string
	previous, next          []location
	commands, focusSearch   bool
	find                    string
	notice                  string
	expires                 time.Time
	selectedOnRead          int
	prefFile                string
	prefError               string
	savedWidth, savedHeight int
	expandRail              bool
}

type prefs struct {
	Night, Compact bool
	Width, Height  int
	Usage          usagePreferences
}

func (d *desktop) loadPreferences() {
	d.options.Lines = true
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	d.prefFile = filepath.Join(dir, "Relayouter", "window.json")
	data, err := os.ReadFile(d.prefFile)
	var p prefs
	// Earlier versions always persisted QuotaUsed. Keep that choice on upgrade.
	p.Usage.QuotaBasisChosen = true
	if err == nil && json.Unmarshal(data, &p) == nil {
		d.night = p.Night
		d.options = p.Usage
		d.activityListMode = d.options.SessionList
		if p.Usage.QuotaTable {
			d.options.QuotaModeChosen = true
		}
		d.compact = p.Compact
		d.savedWidth, d.savedHeight = p.Width, p.Height
		theme(d.night)
	}
}

func (d *desktop) savePreferences() {
	if d.prefFile == "" {
		return
	}
	data, err := json.Marshal(prefs{Night: d.night, Compact: d.compact, Width: d.savedWidth, Height: d.savedHeight, Usage: d.options})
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
	if d.night {
		return tokens.Color.Night.Paper
	}
	return tokens.Color.Day.Paper
}

func (d *desktop) here() location {
	first, last := d.requestList.Visible()
	if d.inspected != nil {
		first, last = d.inspectFirst, d.inspectLast
	}
	return location{section: d.section, tab: d.tab, sub: d.sub, query: d.query, requestJump: d.requestJump, selected: d.selected, firstRow: first, lastRow: last, inspected: d.inspected, focus: d.focus,
		routeID: d.routeID, routeDate: d.traceDate, live: d.live, routeContext: d.routeContext, detailY: max(d.detailScroll.Y, d.detailRestoreY), inputOffset: d.contextInputOffset}
}

func (d *desktop) rememberRequests(cur location) {
	if cur.section == "02-Requests" && cur.sub == "" && !cur.requestJump {
		if cur.query.Pick.Active() || cur.query.Rank.By != "" {
			cur.query.Pick = stats.Span{}
			cur.query.Rank = stats.RankPick{}
			cur.query.Offset, cur.firstRow, cur.lastRow, cur.selected = 0, 0, 0, 0
		}
		d.lastRequests = cur
		d.lastRequests.inspected = nil
	}
}

func (d *desktop) navigate(to location) {
	cur := d.here()
	d.rememberRequests(cur)
	if cur.section != to.section || cur.tab != to.tab || cur.sub != to.sub || cur.query != to.query || cur.focus != to.focus ||
		to.sub == "请求路由" && (cur.live != to.live || cur.routeID != to.routeID || cur.routeContext != to.routeContext || !cur.routeDate.Equal(to.routeDate)) {
		d.previous = append(d.previous, cur)
		if len(d.previous) > 60 {
			d.previous = d.previous[len(d.previous)-60:]
		}
		d.next = nil
	}
	d.arrive(to)
}

func (d *desktop) arrive(to location) {
	wasWatchingContext := d.watchingContext()
	if to.section != "Sessions" || to.sub != "" {
		d.sessionRates = sessionSpeeds{}
	}
	d.menuPointKey = ""
	d.picker, d.focusLedgerSearch = usagePicker{}, false
	d.tokenDetailsOpen = false
	traceChanged := to.sub == "请求路由" && (d.sub != to.sub || d.live != to.live || d.routeID != to.routeID || d.routeContext != to.routeContext || !d.traceDate.Equal(to.routeDate))
	d.routeContext = to.sub == "请求路由" && to.routeContext
	d.showFilters = false
	d.commands = false
	if d.focus != to.focus {
		d.resetContextFocus()
		d.detailRestoreY = to.detailY
		d.contextInputOffset = to.inputOffset
	}
	d.section, d.tab, d.sub = to.section, to.tab, to.sub
	d.requestJump = to.requestJump
	d.selected = to.selected
	d.inspected = to.inspected
	d.focus = to.focus
	if d.section == "02-Requests" && d.sub == "" {
		d.inspectFirst, d.inspectLast = to.firstRow, to.lastRow
		d.requestList = ui.ListState{}
		d.requestList.ScrollTo(max(to.firstRow, 0), ui.Start)
	}
	if d.sub == "请求路由" {
		d.live, d.traceDate, d.routeID = to.live, to.routeDate, to.routeID
		if traceChanged {
			d.routeMenu = collection{}
			if d.routeID != 0 {
				d.routeMenu.selected = routeKey(d.routeID)
			}
		}
	}
	if d.query != to.query {
		d.query = to.query
		d.selectedOnRead = to.selected
		d.read()
	}
	d.fetchSection(traceChanged)
	if wasWatchingContext != d.watchingContext() {
		d.startMonitor(false)
	}
}
func (d *desktop) visit(section, sub string) {
	d.navigate(location{section: section, sub: sub, tab: "概览", query: d.base(), live: sub == "请求路由"})
}

func (d *desktop) back(forward bool) {
	if !forward && d.inspected != nil {
		d.leaveRequest()
		return
	}
	from, to := &d.previous, &d.next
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
	d.arrive(loc)
}

func (d *desktop) tell(msg string) {
	d.notice = msg
	d.expires = time.Now().Add(3500 * time.Millisecond)
}
func (d *desktop) copyText(s string) {
	if s == "" {
		return
	}
	mygo.Clipboard.WriteText(s)
	d.tell("已复制到剪贴板")
}

var searchIcon = symbol("M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0 M15 15l6 6")
var closeIcon = symbol("M5 5L19 19M5 19L19 5")
var restoreIcon = symbol("M5 8H16V19H5Z M8 8V5H19V16H16")
var maximizeIcon = symbol("M5 5H19V19H5Z")
var minimizeIcon = symbol("M4 12H20")

func (d *desktop) railCollapsed(width float32) bool {
	return d.compact || width < 860 && !d.expandRail
}

func (d *desktop) toggleRail(width float32) {
	wasCollapsed := d.railCollapsed(width)
	d.expandRail = width < 860 && wasCollapsed
	d.compact = !wasCollapsed
	d.savePreferences()
}

func (d *desktop) historyControls(c *ui.Context) {
	for i, name := range []string{"后退", "前进"} {
		enabled := len(d.previous) > 0 || d.inspected != nil
		if i == 1 {
			enabled = len(d.next) > 0
		}
		action(c, name, func() { d.back(i == 1) }).Size(33, 26).Disabled(!enabled).Tooltip(name).Children(func() {
			icon(c, []string{"prev", "next"}[i], 16, body)
		})
	}
}

func (d *desktop) caption(c *ui.Context, sidebar float32) {
	w, _ := c.Size()
	width := w * c.Zoom()
	// Leave the gutters and the space between controls to native hit testing.
	row(c, captionHeight).Children(func() {
		ui.Row(c).Width(sidebar).FillHeight().Background(rail).AlignItems(ui.Center).Children(func() {
			if sidebar > 90 {
				ui.Box(c).Size(17, captionHeight).DragWindow()
				d.historyControls(c)
			}
			flex(ui.Box(c)).FillHeight().DragWindow()
			action(c, "切换侧栏", func() { d.toggleRail(width) }).Size(34, 26).MarginRight(14).Tooltip("切换侧栏   Ctrl + B").Children(func() { icon(c, "collapse", 18, body) })
			ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(1).Background(line)
		})
		if sidebar <= 90 {
			ui.Box(c).Size(8, captionHeight).DragWindow()
			d.historyControls(c)
		}
		flex(ui.Box(c)).FillHeight().DragWindow()
		if d.section == "01-Usage" || d.section == "02-Requests" && d.sub == "" {
			d.refreshControls(c)
		}
		action(c, "快速查找", d.openCommands).Gap(7).Height(26).PaddingX(10).Tooltip("快速查找   Ctrl + K").Children(func() {
			ui.Icon(c, searchIcon).Size(16, 16).TextColor(body)
			label(c, "查找", 13, body)
			label(c, "Ctrl K", 11, body).Font(tokens.Font.Mo)
		})
		ui.Box(c).Size(18, captionHeight).DragWindow()
		maxed := d.win != nil && d.win.IsMaximized()
		controls := []struct {
			label string
			icon  *ui.SVG
			run   func()
		}{
			{"最小化", minimizeIcon, func() { d.win.Minimize() }},
			{"最大化", maximizeIcon, func() { d.win.ToggleMaximize() }},
			{"关闭窗口", closeIcon, func() { d.win.Close() }},
		}
		if maxed {
			controls[1].label = "还原窗口"
			controls[1].icon = restoreIcon
		}
		for i, item := range controls {
			b := action(c, item.label, item.run).Size(46, captionHeight).Radius(0)
			if i == 1 {
				b.MaximizeButton()
			}
			color := ink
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
	if d.showFilters || d.dialog != nil || d.commands || d.picker.open || d.tokenDetailsOpen {
		return
	}
	if d.sessionRates.open != "" && c.Shortcut(0, ui.KeyEscape) {
		d.sessionRates.open = ""
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		d.openCommands()
	}
	if c.Shortcut(ui.Cmd, ui.KeyB) {
		w, _ := c.Size()
		d.toggleRail(w * c.Zoom())
	}
	if d.section == "Sessions" && d.sub == "" {
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			d.focusBookSearch = true
		}
		if c.Shortcut(0, ui.KeyF3) {
			d.readerList.stepMatch(1)
		}
		if c.Shortcut(ui.Shift, ui.KeyF3) {
			d.readerList.stepMatch(-1)
		}
	}
	if d.focus.active() || d.inspected != nil {
		step := 0
		if c.Shortcut(0, ui.KeyLeft) {
			step = -1
		}
		if c.Shortcut(0, ui.KeyRight) {
			step = 1
		}
		if step != 0 {
			if d.focus.active() {
				d.stepContext(step)
			} else {
				d.moveInspector(step)
			}
		}
	}
	if (d.section == "01-Usage" || d.section == "02-Requests" && d.sub == "") && c.Shortcut(ui.Cmd, ui.KeyF) {
		switch d.usageTab() {
		case "额度":
			d.quotaScroll.Y = 0
			d.focusQuotaSearch = true
		case "请求":
			if d.inspected != nil {
				d.leaveRequest()
			}
			d.focusLedgerSearch = true
		case "会话":
			d.findActivity()
		case "上下文":
			if !d.focus.active() {
				d.contextJump = "会话窗口"
				d.focusContextSearch = true
			}
		}
	}
	if c.Shortcut(0, ui.KeyEscape) {
		if d.routeContext {
			d.back(false)
		} else if d.inspected != nil {
			d.leaveRequest()
		} else if d.focus.active() {
			d.closeContextDetail()
		} else if d.section == "02-Requests" && d.sub == "" && d.query.Search != "" {
			q := d.query
			q.Search, q.Offset = "", 0
			d.filterRequests(q)
		} else if d.section == "02-Requests" && d.sub == "" && d.query.Pick.Active() {
			d.pickInterval(stats.Span{})
		} else if d.section == "02-Requests" && d.sub == "" && d.query.Rank.By != "" {
			d.pickRank(stats.RankPick{})
		} else if d.section == "Sessions" && d.sub == "回收站" {
			d.leaveTrash()
		} else if d.section == "Sessions" && d.bookSelection != nil {
			d.bookSelection = nil
		} else if d.section == "Sessions" && d.phrase != "" {
			d.phrase = ""
			d.editBookSearch()
		} else if d.section == "Sessions" && d.fromUsage() {
			d.back(false)
		} else if d.section == "02-Requests" && d.sub == "" && d.requestJump {
			d.back(false)
		} else if d.section == "01-Usage" {
			switch d.tab {
			case "会话":
				if d.recentKey != "" {
					d.closeRecentDetail()
				} else if d.activitySearch != "" {
					d.clearActivitySearch()
				} else if d.activityListMode {
					d.leaveActivityList()
				} else if d.activityTopKey != "" {
					d.closeTopSession()
				}
			case "上下文":
				if d.contextExpanded != "" {
					d.contextExpanded = ""
				} else if d.contextQuery != "" {
					d.contextQuery = ""
					d.contextLimit = 0
				}
			case "额度":
				if d.zoomCurve != "" {
					d.zoomCurve = ""
				} else {
					d.quotaQuery = ""
				}
			}
		}
	}
	if c.Shortcut(0, ui.KeyF5) {
		d.reload()
	}
	if c.Shortcut(ui.Alt, ui.KeyLeft) {
		d.back(false)
	}
	if c.Shortcut(ui.Alt, ui.KeyRight) {
		d.back(true)
	}
}
func (d *desktop) overlays(c *ui.Context, h float32) {
	if d.showFilters {
		d.drawer(c, h)
	}
	if d.dialog != nil {
		d.renderDialog(c, h)
	}
	if time.Now().Before(d.expires) {
		c.After(time.Until(d.expires))
		ui.Overlay(c, func() {
			ui.Box(c).Absolute().Bottom(24).Right(28).Background(ink).Padding(11, 19).Radius(4).Children(func() { label(c, d.notice, 14, reverse) })
		})
	}
	if !d.commands {
		return
	}
	ui.DialogBase(c, &d.commands, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .25))
		panel.Width(555).Padding(18).Background(paper).Border(1, line).Radius(5)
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
				action(c, "打开 "+v.name, jump).FillWidth().Height(43).PaddingX(14).Gap(13).Children(func() {
					icon(c, v.icon(), 17, ink)
					label(c, v.name, 15, ink)
					ui.Spacer(c)
					label(c, v.subtitle, 12, body)
				})
			}
			if needle != "" {
				run := func() { q := d.base(); q.Search = strings.TrimSpace(d.find); d.requests(q) }
				if first {
					search.OnSubmit(run)
				}
				button(c, "在请求记录中搜索", true, run).FillWidth()
			}
		})
	})
}
