package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/sessions"
)

type workspace struct {
	monitor
	saving          bool
	sessionWorking  bool
	linkedSession   *sessions.Session
	sessionSub      string
	focusBookSearch bool
	readerList      transcriptList
	bookNavigation
	sessionManagement
	privacyLog
	agents                                                                          dataset[agentCatalog]
	providers                                                                       dataset[providerCatalog]
	gate                                                                            dataset[gatewayView]
	running                                                                         *localGateway
	gatewayFailure                                                                  string
	shelf                                                                           dataset[resourceLibrary]
	books                                                                           dataset[conversations]
	reader                                                                          dataset[transcript]
	works                                                                           dataset[artCollection]
	settings                                                                        dataset[configuration]
	agentMenu, providerMenu, groupMenu, sessionMenu, artMenu, keyMenu, resourceMenu collection
	providerTab, modelQuery                                                         string
	resourceQuery                                                                   string
	artifactTab, readingID                                                          string
	requestedSession                                                                string
	dialog                                                                          *sheet
	sample, masked                                                                  string
	settingsFilter, settingsGroup                                                   string
	previewBusy                                                                     bool
	quotaLoading                                                                    bool
}

type dataset[T any] struct {
	data        *T
	busy, stale bool
	issue       string
	stop        context.CancelFunc
}

// A tab keeps its last good view during a refresh. Interrupting a different
// selection drops its callback even when the underlying reader can't cancel.
func loadData[T any](d *desktop, target *dataset[T], force bool, read func(context.Context) (*T, error)) {
	if d.win == nil {
		return
	}
	if !force && (target.busy || target.data != nil && !target.stale) {
		return
	}
	target.stale = false
	if target.stop != nil {
		target.stop()
	}
	ctx, cancel := context.WithCancel(d.ctx)
	target.stop = cancel
	target.busy = true
	target.issue = ""
	go func() {
		data, err := read(ctx)
		if ctx.Err() != nil {
			return
		}
		d.win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			target.busy = false
			if err != nil {
				target.issue = errorText(err)
				return
			}
			target.data = data
		})
	}()
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	s := []rune(strings.Join(strings.Fields(redact.Scrub(err.Error())), " "))
	if len(s) > 210 {
		return string(s[:210]) + "…"
	}
	return string(s)
}

// A provider, route or permission change can affect lists on other pages.
func (d *desktop) invalidateRelated() {
	d.agents.stale = true
	d.providers.stale = true
	d.gate.stale = true
	d.shelf.stale = true
	d.books.stale = true
	d.works.stale = true
	d.settings.stale = true
	d.keyChoices.stale = true
	d.rankings = nil
	discardData(&d.budgets)
	d.quotaEpoch++
	discardData(&d.quotaHistory)
	d.quotas = nil
	d.quotaDisplay = quotaPresentation{}
	d.quotaReadAt = time.Time{}
}
func (d *desktop) reload() {
	if d.section == "02-Requests" && d.sub != "" {
		d.fetchSection(true)
		return
	}
	if d.section == "01-Usage" || d.section == "02-Requests" {
		switch d.usageTab() {
		case "额度", "概览":
			d.fetchQuota(true, nil)
		case "会话", "上下文":
			d.loadAnalysis(true)
		}
		if d.section == "02-Requests" || d.tab == "概览" {
			d.refresh()
		}
		return
	}
	d.fetchSection(true)
}
func (d *desktop) loadSection() { d.fetchSection(false) }
func (d *desktop) fetchSection(force bool) {
	if (d.section != "02-Requests" || d.sub != "请求路由") && d.trace.stop != nil {
		d.trace.stop()
		d.trace = dataset[traceView]{}
	}
	switch d.section {
	case "02-Requests":
		switch d.sub {
		case "":
			d.readQuota(force)
			d.loadRequestPlot()
		case "请求路由":
			d.loadTrace(force)
		case "脱敏记录":
			d.loadMasks(force)
		}
	case "Agents":
		loadData(d, &d.agents, force, readAgents)
	case "03-Providers":
		loadData(d, &d.providers, force, readProviders)
		loadData(d, &d.agents, force, readAgents)
	case "Gateway":
		loadData(d, &d.gate, force, readGateway)
	case "Library":
		if d.sub != "" && d.resourceMenu.selected != d.sub {
			d.resourceMenu = collection{selected: d.sub}
			d.resourceQuery = ""
		}
		loadData(d, &d.shelf, force, readLibrary)
	case "Sessions":
		if d.sub == "回收站" {
			d.loadTrash()
		} else {
			d.loadConversations(force)
		}
	case "Artifacts":
		loadData(d, &d.works, force, readWorks)
	case "Advanced":
		if d.sub != "本机偏好" {
			loadData(d, &d.settings, force, readSettings)
		}
	case "01-Usage":
		d.loadAnalysis(force)
	}
}

func (d *desktop) workspaceActions(c *ui.Context) {
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		switch d.section {
		case "02-Requests":
			if d.sub == "请求路由" {
				if d.routeContext {
					button(c, "查看回复", false, func() {
						d.openPromptReply(contextPoint{ID: d.routeID, Time: d.traceDate})
					})
					button(c, "返回上下文", false, func() { d.back(false) }).Tooltip("返回之前的会话窗口   Esc")
					return
				}
				for _, live := range []bool{true, false} {
					name := "历史"
					if live {
						name = "实时"
					}
					tabButton(c, name, d.live == live, func() { d.live = live; d.routeMenu = collection{}; d.routeID = 0; d.loadTrace(true) })
				}
				if !d.live {
					ui.DateInput(c.Key("路由日期"), &d.traceDate).Label("路由日期").Width(148).Height(33).OnChange(func() { d.routeMenu = collection{}; d.routeID = 0; d.loadTrace(true) })
				}
				button(c, "路由组", false, func() { d.visit("03-Providers", "路由组") })
			} else {
				button(c, "脱敏规则", false, d.editRules)
				button(c, "测试脱敏", true, func() { d.visit("Advanced", "脱敏") })
			}
		case "Agents":
			button(c, "路由组", false, func() { d.visit("03-Providers", "路由组") })
			button(c, "供应商", false, func() { d.visit("03-Providers", "") })
		case "03-Providers":
			if d.sub == "路由组" {
				button(c, "＋  新建路由组", true, func() { d.editGroup("") }).Disabled(d.providers.data == nil)
			} else {
				button(c, "登录订阅", false, d.chooseLogin)
				button(c, "＋  添加供应商", true, d.addProvider).Disabled(d.providers.data == nil)
			}
		case "Gateway":
			if d.sub == "网关密钥" {
				button(c, "＋  新建密钥", true, d.createKey)
			} else {
				button(c, "接入说明", false, d.connectGuide).Disabled(d.gate.data == nil)
				button(c, "＋  新建密钥", true, d.createKey)
			}
		case "Sessions":
			d.bookActions(c)
		case "Library":
			button(c, "扫描本机资源", false, d.discover).Disabled(d.shelf.busy)
			button(c, "同步分配", true, d.syncLibrary).Disabled(d.shelf.data == nil)
		case "Artifacts":
			for _, name := range []string{"当前作品", "已归档"} {
				tabButton(c, name, (d.artifactTab == "已归档") == (name == "已归档"), func() { d.artifactTab = name })
			}
		case "Advanced":
			for _, v := range []namedValue{{"Magpie 设置", "设置"}, {"本机偏好", "本机偏好"}, {"备份", "备份恢复"}, {"诊断", "诊断"}} {
				if d.sub != v.value {
					button(c, v.name, false, func() { d.visit("Advanced", v.value) })
				}
			}
		}
		action(c, "刷新当前页面", d.reload).Size(38, 38).Tooltip("刷新   F5").Children(func() { icon(c, "refresh", 18, body) })
	})
}

func showData[T any](d *desktop, c *ui.Context, target *dataset[T], render func(*ui.Context, *T)) {
	if target.issue != "" {
		action(c, "重试", d.reload).FillWidth().Height(48).Background(shade).Children(func() {
			label(c, target.issue+"   ·   点击重试", 14, ink)
		})
	}
	if target.busy && target.data == nil {
		row(c, 32).Children(func() { label(c, "正在读取本机数据…", 13, body) })
	}
	if target.data != nil {
		render(c, target.data)
	}
}
func (d *desktop) workView(c *ui.Context) {
	switch d.section {
	case "02-Requests":
		if d.sub == "请求路由" {
			showData(d, c, &d.trace, d.tracePage)
		} else {
			showData(d, c, &d.masks, d.maskPage)
		}
	case "Agents":
		showData(d, c, &d.agents, d.agentView)
	case "03-Providers":
		showData(d, c, &d.providers, d.providerView)
	case "Gateway":
		showData(d, c, &d.gate, d.gatewayPage)
	case "Sessions":
		if d.sub == "回收站" {
			showData(d, c, &d.trash, d.trashView)
		} else if d.books.busy && d.books.data == nil {
			indexProgress(c, "正在读取会话…")
		} else {
			showData(d, c, &d.books, d.sessionView)
		}
	case "Library":
		showData(d, c, &d.shelf, d.libraryView)
	case "Artifacts":
		showData(d, c, &d.works, d.artifacts)
	case "Advanced":
		if d.sub == "本机偏好" {
			scrollPage(c, "preferences", func() { d.preferencePage(c) })
		} else {
			showData(d, c, &d.settings, d.settingView)
		}
	}
}

func scrollPage(c *ui.Context, id string, fn func()) {
	ui.Scroll(c.Key(id)).FillWidth().MinHeight(0).Basis(0).Grow(1).Children(func() {
		ui.Column(c).FillWidth().PaddingBottom(28).Shrink(0).Children(fn)
	})
}

type item struct{ id, name, note string }
type collection struct {
	selected, search string
	lists            ui.ListState
	revealed         string
}

func searchField(c *ui.Context, key string, value *string, hint string) ui.Element {
	return ui.TextInput(c.Key(key), value).Height(35).FontSize(14).FillWidth().Background(soft).Border(1, line).Radius(4).Placeholder(hint)
}
func matches(query string, values ...string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, s := range values {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}
func (d *desktop) split(c *ui.Context, menu *collection, title string, items []item, selectRow func(string), detail func(string)) {
	w, _ := c.Size()
	d.splitPane(c, menu, title, min(258, max(164, w*.19)), func() []item {
		searchField(c, "搜索"+title, &menu.search, "搜索"+title)
		if menu.search == "" {
			return items
		}
		var filtered []item
		for _, e := range items {
			if matches(menu.search, e.name, e.note, e.id) {
				filtered = append(filtered, e)
			}
		}
		if len(items) > 0 && len(filtered) == 0 {
			empty(c, "暂无匹配的"+title)
		}
		return filtered
	}, selectRow, func(id string) {
		if id != "" {
			detail(id)
		} else if len(items) == 0 {
			empty(c, "尚未添加"+title)
		}
	})
}

func (d *desktop) splitPane(c *ui.Context, menu *collection, title string, width float32, filters func() []item, selectRow func(string), detail func(string)) {
	ui.Row(c.Key(title)).FillWidth().MinHeight(0).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
		chosen := ""
		ui.Column(c).Width(width).PaddingY(15).Gap(11).Children(func() {
			filtered := filters()
			if len(filtered) == 0 {
				return
			}
			chosen = filtered[0].id
			if menu.selected != "" {
				for i, e := range filtered {
					if e.id != menu.selected {
						continue
					}
					chosen = e.id
					if menu.revealed != e.id {
						menu.lists.ScrollIntoView(i)
						menu.revealed = e.id
					}
					break
				}
			}
			ui.List(c.Key(menu.search), &menu.lists, len(filtered), func(i int) {
				e := filtered[i]
				active := chosen == e.id
				b := action(c, "选择 "+e.id, func() {
					menu.selected = e.id
					if selectRow != nil {
						selectRow(e.id)
					}
				}).FillWidth().Height(60).PaddingX(11).Gap(6)
				col, sub := ink, body
				if active {
					b.Background(ink)
					col, sub = reverse, reverse
				}
				b.Children(func() {
					flex(ui.Column(c)).Gap(4).Children(func() {
						label(c, e.name, 15, col).FontWeight(650).Tooltip(e.name)
						if e.note != "" {
							label(c, e.note, 12, sub).Tooltip(e.note)
						}
					})
					if active {
						label(c, "///", 17, col).LetterSpacing(-1)
					}
				})
				rule(c)
			}).Grow(1).Basis(0).FillWidth().MinHeight(0)
			label(c, fmt.Sprintf("%d 项", len(filtered)), 13, body)
		})
		ui.Box(c).Width(1).Background(line).MarginLeft(14).MarginRight(16)
		flex(ui.Column(c.Key(chosen))).PaddingTop(9).Children(func() {
			detail(chosen)
		})
	})
}
func titleRow(c *ui.Context, title, sub string, buttons func()) {
	row(c, 57).Gap(8).Children(func() {
		flex(ui.Column(c)).Gap(5).Children(func() {
			label(c, title, 20, ink).LetterSpacing(-.6).FontWeight(700).Tooltip(title)
			if sub != "" {
				label(c, sub, 14, body).Tooltip(sub)
			}
		})
		if buttons != nil {
			buttons()
		}
	})
}
func linkRow(c *ui.Context, title, note string, fn func()) {
	action(c, title, fn).FillWidth().Height(46).PaddingX(6).Gap(12).Children(func() {
		label(c, title, 14, ink).Width(144).Tooltip(title)
		flex(label(c, note, 14, body)).Tooltip(note)
		icon(c, "next", 17, ink)
	})
	rule(c)
}

// Direct controls issue one write at a time. A fresh read after the
// operation also picks up any dependent changes made by Magpie.
func (d *desktop) change(message string, apply func() error) {
	d.changeAfter(message, apply, nil)
}

func (d *desktop) changeAfter(message string, apply func() error, after func()) {
	if d.saving || d.win == nil {
		return
	}
	d.saving = true
	go func() {
		err := apply()
		if d.ctx.Err() != nil {
			return
		}
		d.win.Update(func() {
			d.saving = false
			if err != nil {
				d.tell(errorText(err))
			} else {
				d.tell(message)
				d.invalidateRelated()
				if after != nil {
					after()
				}
			}
			d.fetchSection(true)
		})
	}()
}

func (d *desktop) toggle(c *ui.Context, title string, on bool, apply func() error) {
	row(c, 46).PaddingX(6).Children(func() {
		flex(label(c, title, 14, ink))
		ui.Switch(c.Key(title), &on).Label(title).Disabled(d.saving || d.gate.busy && d.section == "Gateway" || d.settings.busy && d.section == "Advanced").OnChange(func() { d.change("已更新"+title, apply) })
	})
	rule(c)
}

func selectValue(c *ui.Context, key, current string, values []namedValue, change func(string)) ui.Element {
	labels := make([]string, 0, len(values))
	for _, v := range values {
		labels = append(labels, v.name)
	}
	shown := fallback(nameOf(values, current), "默认")
	return ui.Select(c.Key(key), &shown, labels).Label(key).Height(32).FontSize(14).Border(1, line).Background(soft).Radius(4).OnChange(func() {
		for _, v := range values {
			if v.name == shown && v.value != current {
				change(v.value)
				return
			}
		}
	})
}

type sheet struct {
	title, submit, issue string
	body                 func(*ui.Context)
	fullBody             func(*ui.Context)
	apply                func(context.Context) (string, error)
	submitLocal          func()
	success              func(string)
	working              bool
	dismiss              func()
	opened               func()
	transient            bool
	width                float32
}

func (d *desktop) promptSheet(s *sheet) {
	d.picker = usagePicker{}
	if prev := d.dialog; prev != nil && prev.dismiss != nil {
		prev.dismiss()
	}
	d.dialog = s
	if s != nil && s.opened != nil {
		s.opened()
	}
}

// Read a single editor's choices only when it opens. Closing it revokes
// ownership of the result, even if another editor is opened immediately.
func (d *desktop) prepare(title string, read func(context.Context) (*sheet, error)) {
	pending := &sheet{title: title, body: func(c *ui.Context) { empty(c, "正在读取…") }}
	d.promptSheet(pending)
	if d.win == nil {
		return
	}
	go func() {
		form, err := read(d.ctx)
		release := func() {
			if form != nil && form.dismiss != nil {
				form.dismiss()
			}
		}
		if d.ctx.Err() != nil {
			release()
			return
		}
		d.win.Update(func() {
			if d.dialog != pending {
				release()
				return
			}
			if err != nil {
				pending.body = func(c *ui.Context) { paragraph(c, errorText(err)) }
				return
			}
			d.promptSheet(form)
		})
	}()
}
func (d *desktop) confirm(title, explanation, verb string, apply func() error) {
	d.promptSheet(&sheet{title: title, submit: verb, body: func(c *ui.Context) {
		paragraph(c, explanation)
	}, apply: func(context.Context) (string, error) { return "", apply() }})
}
func (d *desktop) submitSheet(s *sheet) {
	if d.saving || d.win == nil || s.working || s.apply == nil || d.dialog != s {
		return
	}
	d.saving = true
	s.working = true
	s.issue = ""
	go func() {
		value, err := s.apply(d.ctx)
		if d.ctx.Err() != nil {
			return
		}
		d.win.Update(func() {
			d.saving = false
			s.working = false
			if d.dialog != s {
				return
			}
			if err != nil {
				s.issue = errorText(err)
				return
			}
			d.promptSheet(nil)
			if s.success != nil {
				s.success(value)
			} else {
				d.tell("已保存")
			}
			if !s.transient {
				d.invalidateRelated()
				d.fetchSection(true)
			}
		})
	}()
}
func (d *desktop) renderDialog(c *ui.Context, h float32) {
	s := d.dialog
	open := true
	ui.DialogBase(c.Key(s.title), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .32))
		width := s.width
		if width == 0 {
			width = 510
		}
		available, _ := c.Size()
		panel.Absolute().Right(0).Top(0).Height(h).Width(min(width, available)).PaddingX(26).Background(paper).Font(tokens.Font.En)
		row(c, 66).Children(func() {
			flex(label(c, s.title, 24, ink)).FontWeight(700)
			action(c, "关闭面板", func() { d.promptSheet(nil) }).Size(38, 38).Disabled(s.working).Children(func() {
				ui.Icon(c, closeIcon).Size(20, 20).TextColor(ink)
			})
		})
		rule(c)
		if s.fullBody != nil {
			s.fullBody(c)
			return
		}
		scrollPage(c, "form", func() {
			ui.Box(c).Height(20)
			if s.working {
				empty(c, "正在处理…")
				return
			}
			s.body(c)
		})
		if s.issue != "" {
			paragraph(c, s.issue)
		}
		rule(c)
		row(c, 66).Gap(12).Justify(ui.End).Children(func() {
			name := "取消"
			if s.apply == nil && s.submitLocal == nil && s.dismiss == nil {
				name = "完成"
			}
			button(c, name, false, func() { d.promptSheet(nil) }).Disabled(s.working)
			if s.submitLocal != nil {
				button(c, s.submit, true, s.submitLocal)
			} else if s.apply != nil {
				button(c, fallback(s.submit, "保存"), true, func() { d.submitSheet(s) }).Disabled(d.saving || s.working)
			}
		})
	})
	if !open && !s.working && d.dialog == s {
		d.promptSheet(nil)
	}
}
func paragraph(c *ui.Context, text string) {
	ui.Text(c, text).FillWidth().Font("Noto Sans SC").FontSize(15).LineHeight(1.6).TextColor(ink).MarginBottom(14).Selectable()
}
func input(c *ui.Context, title, hint string, value *string) ui.Element {
	label(c, title, 14, body).MarginTop(14).MarginBottom(8)
	return ui.TextInput(c.Key(title), value).Placeholder(hint).FillWidth().Height(38).PaddingX(10).Border(1, line).Background(soft).Radius(4)
}
func area(c *ui.Context, title string, value *string, height float32) {
	label(c, title, 14, body).MarginTop(16).MarginBottom(8)
	ui.TextArea(c.Key(title), value).FillWidth().Height(height).Padding(12).Border(1, line).Background(soft).Radius(4).FontSize(14)
}
func sectionLabel(c *ui.Context, title string) {
	row(c, 49).PaddingTop(6).Children(func() { heading(c, title) })
	rule(c)
}

func checked(c *ui.Context, title string, value *bool) ui.Element {
	return ui.Checkbox(c.Key(title), value, title).MarginTop(16).MarginBottom(6)
}

func enabledText(on bool) string {
	if on {
		return "已启用"
	}
	return "已停用"
}

func switchText(on bool) string {
	if on {
		return "停用"
	}
	return "启用"
}

func splitList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ',' || r == '，' || r == '\r' }) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}

var errChanged = errors.New("配置已在其他窗口更新，请刷新后重试")
