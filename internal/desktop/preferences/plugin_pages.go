package preferences

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

const pluginScheme = "relaypage"
const pluginIdle = 10 * time.Minute

// Leave time for a 1200 ms input debounce and one rate-limited save.
const panelSaveGrace = 2700 * time.Millisecond

// The protocol handler runs concurrently with the UI. Only the issuing
// WebView can load this origin, even if another page learns its URL.
type pluginBinding struct {
	page  *mygo.Page
	frame *magpieapi.PluginFrame
}

var pluginFrames sync.Map

func RegisterPluginProtocol() error {
	return mygo.Protocol.HandleFunc(pluginScheme, servePluginFrame)
}

func servePluginFrame(w http.ResponseWriter, r *http.Request) {
	value, ok := pluginFrames.Load(r.URL.Host)
	if !ok || value.(pluginBinding).page != mygo.CallerPage(r.Context()) {
		http.NotFound(w, r)
		return
	}
	value.(pluginBinding).frame.ServeHTTP(w, r)
}

func disabledPages(runtime *pluginrt.Runtime) core.DisabledPages {
	var off core.DisabledPages
	if runtime != nil {
		for _, status := range runtime.Statuses() {
			switch status.ID {
			case "sessions":
				off.Sessions = status.State != pluginrt.Active
			case "library":
				off.Library = status.State != pluginrt.Active
			case "groups":
				off.Groups = status.State != pluginrt.Active
			}
		}
	}
	return off
}

func (d *Editor) LoadPluginPages(force bool) {
	core.LoadData(d.Runtime, &d.PluginPages, force, func(ctx context.Context) (*[]magpieapi.PluginPage, error) {
		pages, err := magpieapi.Local.PluginPages(ctx)
		var owners map[string]string
		if err == nil && ctx.Err() == nil {
			owners = pluginOptionOwners()
		}
		off := disabledPages(pluginrt.Running())
		d.Win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			d.SetDisabledPages(off)
			if off.Hides(d.Section, d.Sub) {
				d.Host.Visit("01-Usage", "")
			}
			if err == nil {
				d.pluginOptionOwners = owners
				d.reconcilePluginViews(pages)
			} else if errors.Is(err, plugin.ErrListUnreadable) {
				// LoadData normally keeps the previous catalog on failure.
				// Here its routes and keepAlive views may have been revoked.
				d.PluginPages.Data = nil
				d.pluginOptionOwners = nil
				d.reconcilePluginViews(nil)
			}
		})
		return &pages, err
	})
}

// PluginReplacement looks up a built-in page by Magpie's name (usage,
// routing, sessions or library). Panels and row actions are separate.
func (d *Editor) PluginReplacement(kind string) (magpieapi.PluginPage, bool) {
	if d.PluginPages.Data != nil && slices.Contains(plugin.Replaceable, kind) {
		for _, p := range *d.PluginPages.Data {
			if p.Replaces == kind && p.Slot == "" && p.Spec != "" && p.Key != "" && p.URL != "" {
				return p, true
			}
		}
	}
	return magpieapi.PluginPage{}, false
}

// OpenPluginReplacement handles a primary navigation click. Visit and
// history must still be able to open the original native page directly.
func (d *Editor) OpenPluginReplacement(kind string) bool {
	page, ok := d.PluginReplacement(kind)
	if ok {
		d.OpenPlugin(page, nil, nil)
	}
	return ok
}

type pluginUpdate struct {
	Locale  *magpieapi.PluginLocale `json:"locale,omitempty"`
	Dark    bool                    `json:"dark"`
	Visible bool                    `json:"visible"`
	Action  map[string]any          `json:"action,omitempty"`
}

var pluginUpdates = mygo.NewEvent[pluginUpdate]("relayouter-plugin")

// A view is owned by the UI thread. Only the active sheet draws one.
// Pages keep their JavaScript state while away. During the short save
// grace period only the very same panel and context may resume a view.
type pluginView struct {
	frame               *magpieapi.PluginFrame
	id                  string
	web                 *mygo.WebView
	issue, warning      string
	dark, visible, busy bool
	retiring            bool
	opening, idle       *time.Timer
	detail              *pluginDetail
}

// Two providers use the same panel URL. Key their WebViews by their
// private origins so that retiring one never removes the other's binding.
func (v *pluginView) key() string {
	if p := v.frame.Page(); p.Slot == "" {
		return p.URL
	}
	return v.id
}

func (d *Editor) OpenPlugin(p magpieapi.PluginPage, subject, action map[string]any) {
	if p.Slot == "provider" && subject == nil {
		d.choosePanelProvider(p)
		return
	}
	d.openPluginPage(p, subject, action, false)
}

func (d *Editor) openPluginPage(p magpieapi.PluginPage, subject, action map[string]any, direct bool) {
	night := d.Night
	d.Host.Prepare(p.Label(), func(ctx context.Context) (*core.Sheet, error) {
		frame, err := magpieapi.Local.Frame(ctx, p, night, subject, action)
		if err != nil {
			return nil, err
		}
		// Magpie's page warm-up never downloads a first Bun. Offer it
		// before navigating to a service that the host cannot start.
		// Hooks alone must not block a static page or a provider panel.
		if !direct && frame.HasLocalService() && !plugin.Running() {
			if issue := pluginBunIssue(); issue != "" {
				frame.Close()
				return d.pluginServiceSetup(frame.Page(), issue, func() {
					d.openPluginPage(p, subject, action, true)
				}), nil
			}
		}
		// Reused pages have no new load event after a host retry. Read
		// the latest diagnostic off the UI thread while preparing them.
		hostWarning := pluginHostWarning(frame)
		var v *pluginView
		s := &core.Sheet{Title: frame.Page().Label(), Width: 1280}
		s.Opened = func() {
			v = d.showPlugin(frame)
			if v.frame != frame {
				v.warning = hostWarning
			}
		}
		s.Dismiss = func() {
			if v == nil {
				frame.Close()
				return
			}
			if d.pluginActive == v {
				d.leavePlugin(v)
			}
		}
		s.FullBody = func(c *ui.Context) {
			d.pluginPageBody(c, v, subject)
		}
		return s, nil
	})
}

func (d *Editor) pluginServiceSetup(p magpieapi.PluginPage, issue string, open func()) *core.Sheet {
	// An invalid MAGPIE_BUN takes precedence even over a cached download.
	download := !plugin.HasBun()
	s := &core.Sheet{Title: p.Label(), Transient: true}
	s.Body = func(c *ui.Context) {
		if download {
			widgets.Paragraph(c, "此插件需要 Bun 才能启动本机服务。下载完成后，Relayouter 会打开页面并启动插件宿主。宿主可以联网并运行已启用的插件。")
			widgets.Paragraph(c, "已有 Bun 时，可将 MAGPIE_BUN 设为可执行文件的完整路径，然后重启 Relayouter。")
		} else {
			widgets.Paragraph(c, issue)
		}
		widgets.Button(c, "权限与恢复", false, func() {
			d.openPluginPermissions(plugin.WithoutUser(p.Spec))
		}).Disabled(d.Saving)
		// A separately started service can still be used without Bun.
		widgets.Button(c, "服务已启动，直接打开", false, open).MarginTop(12).Disabled(d.Saving)
	}
	if download {
		s.Submit = "下载 Bun 并打开"
		s.Progress = func(c *ui.Context) { widgets.Pending(c, "正在下载 Bun…") }
		s.Apply = func(ctx context.Context) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			_, err := plugin.Bun(ctx)
			return "", err
		}
		s.Success = func(string) { open() }
	}
	return s
}

func (d *Editor) pluginPageBody(c *ui.Context, v *pluginView, subject map[string]any) {
	if v.detail != nil && v.issue == "" {
		d.pluginDetailBody(c, v)
		return
	}
	p := v.frame.Page()
	if v.issue == "" && v.web != nil {
		v.update(!d.pluginHidden, d.Night, nil)
	}
	status := p.Name
	switch {
	case v.issue != "":
		status = "无法打开插件页面"
	case v.warning != "":
		status = v.warning
	case v.opening != nil:
		status = "正在打开插件页面…"
	case v.busy:
		status = "插件运行中"
	}
	// Keep the recovery action outside the WebView, including when the
	// service has navigated to a blank document or its renderer is gone.
	widgets.Row(c, 44).Gap(10).Children(func() {
		if v.issue != "" {
			widgets.Flex(widgets.Heading(c, status))
		} else {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, status, 13, widgets.Body)), status)
		}
		if v.issue != "" || v.warning != "" {
			widgets.Button(c, "权限与恢复", false, func() {
				d.openPluginPermissions(plugin.WithoutUser(p.Spec))
			}).Shrink(0).Disabled(d.Saving)
		}
		widgets.IconButton(c, "refresh", "重新加载", false, func() {
			// A healthy panel still gets its save interval. Its replacement
			// waits for those writes instead of resuming the old document.
			v.retiring = true
			d.OpenPlugin(p, subject, nil)
		}).Shrink(0).Disabled(d.Saving)
	})
	if v.issue != "" {
		widgets.ScrollPage(c, "插件加载错误", func() {
			widgets.Paragraph(c, v.issue)
			if v.warning != "" {
				widgets.Paragraph(c, v.warning)
			}
		})
	} else if v.web != nil {
		ui.WebView(c, v.web).Label(i18n.T("插件页面 ") + p.Label()).FillWidth().Grow(1).Basis(0).MinHeight(0)
	}
}

func (d *Editor) showPlugin(frame *magpieapi.PluginFrame) *pluginView {
	p := frame.Page()
	previous := d.pluginViews[p.URL]
	for _, panel := range d.pluginViews {
		from := panel.frame.Page()
		if from.Spec != p.Spec || from.Slot == "" || panel.idle == nil {
			continue
		}
		if !panel.retiring && panel.frame.Reusable(frame) {
			previous = panel
		} else {
			frame.AfterPanel(panel.frame)
		}
	}
	if v := previous; v != nil {
		if !v.retiring && v.issue == "" && v.web != nil && !v.web.IsDestroyed() && v.frame.Reusable(frame) {
			d.pluginActive = v
			v.stopIdle()
			v.update(!d.pluginHidden, d.Night, frame.TakeAction())
			frame.Close()
			return v
		}
		d.releasePlugin(v)
	}
	v := &pluginView{frame: frame, id: strings.ToLower(rand.Text()), visible: !d.pluginHidden, dark: d.Night}
	d.pluginActive = v
	if d.pluginViews == nil {
		d.pluginViews = make(map[string]*pluginView)
	}
	key := v.key()
	d.pluginViews[key] = v
	frame.SetState(v.visible, v.dark)
	frame.OpenURL = mygo.Shell.OpenExternal
	frame.OpenPlugin = func(name string) error {
		err := errors.New("请在当前插件页面打开详情")
		mygo.RunOnMain(func() {
			if d.pluginActive != v || !v.visible || v.detail != nil || d.Saving || !d.Win.IsVisible() || d.Win.IsMinimized() {
				return
			}
			d.showPluginDetail(v, name)
			err = nil
		})
		return err
	}
	frame.Busy = func(busy bool) {
		d.Win.Update(func() {
			if d.pluginViews[key] == v && v.busy != busy {
				v.busy = busy
				d.schedulePluginRelease(v)
			}
		})
	}
	frame.LoadChanged = func() {
		hostIssue := pluginHostWarning(frame)
		d.Win.Update(func() { d.pluginLoadChanged(v, hostIssue) })
	}
	opts := mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession()}
	if script := frame.ServicePreload(); script != "" {
		opts.PreloadScript, opts.PreloadAllFrames = script, true
	}
	if p.KeepAlive || p.Slot != "" {
		opts.BackgroundThrottling = mygo.ThrottlingOff
	}
	web, err := d.Win.NewWebView(mygo.WebViewOptions{Page: opts})
	if err != nil {
		d.failPlugin(v, "无法启动 WebView2　"+core.ErrorText(err))
		return v
	}
	v.web = web
	page := web.Page()
	d.watchPluginLoad(v)
	fail := func(message string) {
		// Revoke the origin before the queued UI cleanup. A rapid reopen
		// must not adopt a renderer that has already reported failure.
		frame.Close()
		d.Win.Update(func() { d.failPlugin(v, message) })
	}
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		fail("WebView2 加载失败（" + strconv.Itoa(e.Code) + "）" + core.ErrorText(errors.New(e.Description)))
	})
	page.OnRenderProcessGone(func(string) { fail("浏览器进程已退出") })
	pluginFrames.Store(v.id, pluginBinding{page: page, frame: frame})
	if err := page.LoadURL(pluginScheme + "://" + v.id + "/"); err != nil {
		d.failPlugin(v, core.ErrorText(err))
	}
	return v
}

func (d *Editor) failPlugin(v *pluginView, message string) {
	if d.pluginViews[v.key()] == v {
		d.releasePlugin(v)
		v.issue = message
	}
}

// Top-level navigation only commits the wrapper. Keep a native deadline
// until the sandbox answers, even if WebView2 never executes the wrapper.
func (d *Editor) watchPluginLoad(v *pluginView) {
	v.stopOpening()
	var timer *time.Timer
	timer = time.AfterFunc(15*time.Second, func() {
		d.Win.Update(func() {
			if v.opening == timer {
				d.failPlugin(v, "等待 WebView2 加载插件页面超时，请重新加载")
			}
		})
	})
	v.opening = timer
}

func pluginHostWarning(frame *magpieapi.PluginFrame) string {
	if !frame.NeedsBun() {
		return ""
	}
	if issue := pluginBunIssue(); issue != "" {
		return issue
	}
	if issue := pluginLoadError(frame.LastHostLoad()); issue != "" {
		return "上次宿主报告　" + issue
	}
	return ""
}

func (d *Editor) pluginLoadChanged(v *pluginView, hostIssue string) {
	if d.pluginViews[v.key()] != v {
		return
	}
	load := v.frame.LoadState()
	v.warning = load.Timeout
	if hostIssue != "" {
		v.warning = strings.TrimSpace(v.warning + "　" + hostIssue)
	}
	switch {
	case load.Failure != "":
		d.failPlugin(v, core.ErrorText(errors.New(load.Failure)))
	case load.Ready || load.Timeout != "":
		v.stopOpening()
		if !load.Ready {
			v.busy = false
			if d.pluginActive != v {
				d.releasePlugin(v)
			}
		}
	default:
		v.busy = false
		d.watchPluginLoad(v)
	}
}

func (v *pluginView) update(visible, dark bool, action map[string]any) {
	if v.visible == visible && v.dark == dark && action == nil {
		return
	}
	v.visible, v.dark = visible, dark
	v.frame.SetState(visible, dark)
	if v.web != nil {
		if err := pluginUpdates.EmitPage(v.web.Page(), pluginUpdate{Visible: visible, Dark: dark, Action: action}); err != nil {
			v.issue = core.ErrorText(err)
		}
	}
}

func (d *Editor) SetPluginVisibility(visible bool) {
	d.pluginHidden = !visible
	if v := d.pluginActive; v != nil {
		v.update(visible && v.detail == nil, d.Night, nil)
	}
}

// A suspended page can resume without navigation. Send the same theme
// language as a newly opened page, keeping its document and grants intact.
func (d *Editor) UpdatePluginLanguage() {
	if len(d.pluginViews) == 0 {
		return
	}
	locale := magpieapi.PluginLanguage()
	for _, v := range d.pluginViews {
		if v.web == nil || v.retiring || v.web.IsDestroyed() {
			continue
		}
		state := pluginUpdate{Locale: &locale, Visible: v.visible, Dark: v.dark}
		if err := pluginUpdates.EmitPage(v.web.Page(), state); err != nil {
			v.issue = core.ErrorText(err)
		}
	}
}

func (d *Editor) leavePlugin(v *pluginView) {
	d.pluginActive = nil
	v.closeDetail()
	panel := v.frame.Page().Slot != ""
	// Neither a failed service nor a page still waiting for its launcher
	// should be kept as a busy or keepAlive page on the next visit.
	load := v.frame.LoadState()
	incomplete := !load.Ready && (v.opening != nil || load.Timeout != "" || load.Failure != "")
	if v.issue != "" || incomplete || v.retiring && !panel {
		d.releasePlugin(v)
		return
	}
	v.update(false, d.Night, nil)
	if v.issue != "" {
		d.releasePlugin(v)
		return
	}
	if panel {
		for _, other := range d.pluginViews {
			if other.frame.Page().Slot == "" {
				other.frame.AfterPanel(v.frame)
			}
		}
	}
	d.schedulePluginRelease(v)
}

func (v *pluginView) stopIdle() {
	if v.idle != nil {
		v.idle.Stop()
		v.idle = nil
	}
}

func (v *pluginView) stopOpening() {
	if v.opening != nil {
		v.opening.Stop()
		v.opening = nil
	}
}

func (d *Editor) schedulePluginRelease(v *pluginView) {
	v.stopIdle()
	p := v.frame.Page()
	if d.pluginActive == v || p.Slot == "" && (v.busy || p.KeepAlive) {
		return
	}
	delay := pluginIdle
	if p.Slot != "" {
		delay = panelSaveGrace
	}
	// A timer already queued when the user returned must not retire
	// this page on its next visit.
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		d.Win.Update(func() {
			if v.idle == timer && d.pluginViews[v.key()] == v {
				d.releasePlugin(v)
			}
		})
	})
	v.idle = timer
}

func (d *Editor) releasePlugin(v *pluginView) {
	v.stopOpening()
	v.stopIdle()
	v.closeDetail()
	v.frame.Close()
	pluginFrames.Delete(v.id)
	if key := v.key(); d.pluginViews[key] == v {
		delete(d.pluginViews, key)
	}
	if d.pluginActive == v {
		d.pluginActive = nil
		v.issue = "插件已停用或页面发生变化"
	}
	if v.web != nil {
		v.web.Destroy()
		v.web = nil
	}
}

func (d *Editor) reconcilePluginViews(pages []magpieapi.PluginPage) {
	for _, v := range d.pluginViews {
		if !slices.ContainsFunc(pages, func(p magpieapi.PluginPage) bool { return reflect.DeepEqual(p, v.frame.Page()) }) {
			d.releasePlugin(v)
		}
	}
}

func (d *Editor) ClosePluginPages() {
	core.DiscardData(&d.PluginPages)
	d.pluginOptionOwners = nil
	for _, v := range d.pluginViews {
		d.releasePlugin(v)
	}
}

// BusyPlugins draws a single header control in catalog order. Returning
// through OpenPlugin revalidates the page before reusing its WebView.
func (d *Editor) BusyPlugins(c *ui.Context) {
	if len(d.pluginViews) == 0 || d.PluginPages.Data == nil {
		return
	}
	var pages []magpieapi.PluginPage
	for _, p := range *d.PluginPages.Data {
		v := d.pluginViews[p.URL]
		if p.Slot != "" || v == nil || !v.busy || v == d.pluginActive || v.visible || v.issue != "" {
			continue
		}
		if v.web != nil && !v.web.IsDestroyed() && v.frame.LoadState().Ready && reflect.DeepEqual(p, v.frame.Page()) {
			pages = append(pages, p)
		}
	}
	switch len(pages) {
	case 0:
		return
	case 1:
		p := pages[0]
		widgets.Quick(c, "test", "返回运行中的插件 "+p.Label(), func() {
			d.OpenPlugin(p, nil, nil)
		}).Disabled(d.Saving)
	default:
		title := "后台运行的插件（" + widgets.Number(len(pages)) + "）"
		button := ui.ButtonBase(c.Key("后台插件")).Label(i18n.T(title)).Size(28, 28).Shrink(0).Cursor(ui.CursorPointer).Disabled(d.Saving)
		widgets.Tip(c, button, title).PopoverMenuButton(func(m *ui.Menu) {
			for _, p := range pages {
				if m.Item(p.Label()).ID(p.URL).Chosen() {
					d.OpenPlugin(p, nil, nil)
				}
			}
		}).Children(func() { widgets.Icon(c, "test", 16, widgets.Ink) })
	}
}

// A provider panel can be restricted to the providers installed by its
// plugin. Row actions carry the public ID and display name alone.
func (d *Editor) PluginActions(c *ui.Context, kind, id, name string) {
	if d.PluginPages.Data == nil || kind == "" {
		return
	}
	type option struct {
		title string
		open  func()
	}
	var list []option
	if spec := d.pluginOptionOwners[id]; kind == "provider" && spec != "" {
		list = append(list, option{"供应商插件选项", func() { d.openProviderOptions(spec, id) }})
	}
	var subject map[string]any
	if id != "" {
		subject = map[string]any{"id": id, "name": name}
	}
	for _, p := range *d.PluginPages.Data {
		if p.Replaces == kind || p.Slot == kind && (kind != "provider" || p.SupportsProvider(id)) {
			list = append(list, option{p.Label(), func() { d.OpenPlugin(p, subject, nil) }})
		}
		for _, a := range p.Actions {
			if a.Menu != kind || id == "" {
				continue
			}
			label := i18n.Localized(a.Titles, a.Title)
			list = append(list, option{label, func() { d.OpenPlugin(p, nil, map[string]any{"id": a.ID, kind: subject}) }})
		}
	}
	if len(list) == 0 {
		return
	}
	if len(list) == 1 {
		widgets.Quick(c.Key(kind), "插件", list[0].title, list[0].open)
		return
	}
	widgets.Tip(c, ui.ButtonBase(c.Key(kind+" 插件操作")).Label(i18n.T("插件操作")).Size(28, 28).Cursor(ui.CursorPointer), "插件操作").PopoverMenuButton(func(m *ui.Menu) {
		for i, opt := range list {
			if m.Item(opt.title).ID(widgets.Number(i)).Chosen() {
				opt.open()
			}
		}
	}).Children(func() { widgets.Icon(c, "插件", 16, widgets.Body) })
}
