package magpieapi

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// PluginPage is an active Magpie page or panel. URLs are issued by
// Magpie for the current process and must never be persisted.
type PluginPage struct {
	Spec, Key, Title, URL, Slot   string
	Name, Icon, Replaces, Service string
	KeepAlive                     bool
	Titles                        map[string]string
	Reads, Providers              []string
	Actions                       []PageAction
}

type PageAction struct {
	ID, Menu, Title string
	Titles          map[string]string
}

func (p PluginPage) Label() string {
	if title := i18n.Localized(p.Titles, p.Title); title != "" {
		return title
	}
	return p.Name
}

func (p PluginPage) SupportsProvider(id string) bool {
	return id != "" && (len(p.Providers) == 0 || slices.Contains(p.Providers, id))
}

func (c Client) PluginPages(ctx context.Context) ([]PluginPage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	allowed, err := c.pageAccess()
	if err != nil {
		return nil, err
	}
	var pages, panels []PluginPage
	if err := c.Call(ctx, "plugin-pages", nil, nil, &pages); err != nil {
		return nil, err
	}
	if err = c.Call(ctx, "plugin-panels", nil, nil, &panels); err == nil {
		pages = append(pages, panels...)
	}
	if allowed != nil {
		pages = slices.DeleteFunc(pages, func(p PluginPage) bool { return !allowed[p.Spec] })
	}
	return pages, err
}

// Send the visible page keys together. Magpie retains the positions of
// absent pages, including plugins that are temporarily switched off.
func (c Client) ArrangePluginPages(ctx context.Context, order []string) error {
	return c.Call(ctx, "plugin-pages/arrange", nil, map[string][]string{"order": order}, nil)
}

// Magpie's display routes use Load, which can return a partially decoded
// list. Validate local access separately, including for already open pages.
func (c Client) pageAccess() (map[string]bool, error) {
	if c.Handler != nil {
		return nil, nil // injected handlers have their own catalog
	}
	list, err := plugin.LoadChecked()
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(list.Plugins))
	flagged := plugin.Flagged()
	for _, entry := range list.Plugins {
		_, blocked := flagged[entry.Spec]
		allowed[entry.Spec] = !entry.Off && !blocked
	}
	return allowed, nil
}

//go:embed plugin_page.html
var wrapperHTML string

// The host UI travels as escaped JSON. Never substitute translated text
// into the sandbox document's HTML, JavaScript source or policy.
type PluginLocale struct {
	Lang  string            `json:"lang"`
	Words map[string]string `json:"words"`
}

func PluginLanguage() PluginLocale {
	return PluginLocale{Lang: i18n.Lang(), Words: map[string]string{
		"title":         i18n.T("插件页面"),
		"opening":       i18n.T("正在打开插件…"),
		"dismiss":       i18n.T("继续查看"),
		"timeout":       i18n.T("插件未响应，请检查页面文件和本机服务。"),
		"report":        i18n.T("无法向宿主报告页面状态，请重新加载。"),
		"blocked":       i18n.T("插件尝试打开未授权的页面，请检查插件声明的服务地址。"),
		"openFirst":     i18n.T("请先打开插件页面"),
		"gesture":       i18n.T("请在当前插件页面点击相应操作"),
		"optionsLimit":  i18n.T("插件选项不能超过 1 MiB"),
		"requestFailed": i18n.T("插件请求失败"),
		"saveFailure":   i18n.T("未能保存插件选项"),
		"readDenied":    i18n.T("插件页面没有读取权限"),
		"rateLimit":     i18n.T("插件选项保存过于频繁，请稍后重试"),
		"folder":        i18n.T("只能读取本插件目录中的文件"),
		"file":          i18n.T("无法读取插件文件"),
		"service":       i18n.T("插件本机服务返回 HTTP"),
		"version":       i18n.T("请检查插件版本"),
		"runtime":       i18n.T("插件运行出错"),
		"badURL":        i18n.T("无效的网页地址"),
		"external":      i18n.T("仅支持打开外部网页"),
		"wait":          i18n.T("请稍后再打开链接"),
		"copy":          i18n.T("请复制 1 到 65536 个字符"),
		"png":           i18n.T("请提供 16 MB 以内的 PNG 图片"),
		"options":       i18n.T("选项应为对象"),
		"unsupported":   i18n.T("暂不支持此插件操作"),
	}}
}

// Only the wrapper reports load state. A timeout can recover when a slow
// document answers. A script or policy failure ends this document instead.
type PluginLoad struct {
	Ready   bool
	Timeout string
	Failure string
}

type PluginFrame struct {
	OpenURL       func(string) error
	OpenPlugin    func(string) error
	Busy          func(bool)
	LoadChanged   func()
	client        Client
	page          PluginPage
	folder        string
	nonce         string
	hosted        bool
	serviceOrigin string
	context       map[string]any

	mu                    sync.Mutex
	dark, visible, closed bool
	document              uint64
	load                  PluginLoad
	action                map[string]any
	lastOpen              time.Time
	previousPanel         <-chan struct{}
	panelSave             chan struct{}
	done                  chan struct{}
	writes                int
}

const pluginRoot = "/_magpie/plugin/"

func (c Client) Frame(ctx context.Context, old PluginPage, dark bool, subject map[string]any, action map[string]any) (*PluginFrame, error) {
	pages, err := c.PluginPages(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if p.Spec != old.Spec || p.Key != old.Key || p.URL != old.URL || p.Slot != old.Slot {
			continue
		}
		token, _, ok := strings.Cut(strings.TrimPrefix(p.URL, pluginRoot), "/")
		if _, err := hex.DecodeString(token); err != nil || !strings.HasPrefix(p.URL, pluginRoot) || !ok || len(token) != 32 || path.Clean(p.URL) != p.URL || strings.ContainsRune(p.URL, '\\') {
			break
		}
		f := &PluginFrame{
			client: c, page: p, folder: pluginRoot + token + "/", nonce: rand.Text(),
			dark: dark, visible: true, done: make(chan struct{}),
		}
		if p.Slot == "provider" {
			id, _ := subject["id"].(string)
			if !p.SupportsProvider(id) {
				return nil, errors.New("此供应商不支持该插件面板")
			}
			f.context = map[string]any{"provider": publicRow(subject)}
		}
		if action != nil {
			f.action = p.menuAction(action)
			if f.action == nil {
				return nil, errors.New("插件菜单已发生变化，请刷新后重试")
			}
		}
		if c.Handler == nil {
			window, only := plugin.Window(plugin.Target(p.Spec))
			if window == nil {
				break
			}
			// Window's second result concerns main/exports. A separate
			// magpie.hooks runs in Bun but cannot grant a service origin.
			f.hosted = !only || window.Hooks
			if !only && p.Slot == "" && window.Page != nil && window.Page.Service != nil {
				f.serviceOrigin = pageServiceOrigin(p.Spec, window.Page.Service)
			}
		}
		return f, nil
	}
	return nil, errors.New("插件页面已停用或发生变化，请刷新插件列表")
}

func publicRow(row map[string]any) map[string]any {
	id, _ := row["id"].(string)
	name, _ := row["name"].(string)
	return map[string]any{"id": id, "name": name}
}

func (p PluginPage) menuAction(action map[string]any) map[string]any {
	id, _ := action["id"].(string)
	for _, a := range p.Actions {
		row, _ := action[a.Menu].(map[string]any)
		rowID, _ := row["id"].(string)
		if p.Slot == "" && a.ID == id && rowID != "" && slices.Contains(plugin.ActionMenus, a.Menu) {
			return map[string]any{"id": id, a.Menu: publicRow(row)}
		}
	}
	return nil
}

// Use the same assigned port for the launcher, CSP and load observer.
// A page-only package has no service, even if its manifest names a port.
func pageServiceOrigin(spec string, service *plugin.ServiceSpec) string {
	list := plugin.Load()
	for _, e := range list.Plugins {
		if e.Spec == spec && !e.Off {
			options := plugin.MovedServices(list)[spec].Apply(e.Options)
			port := service.ServicePort(options)
			if port > 0 && strconv.Itoa(port) != gateway.Port() {
				return "http://127.0.0.1:" + strconv.Itoa(port)
			}
		}
	}
	return ""
}

func (f *PluginFrame) Page() PluginPage { return f.page }

func (f *PluginFrame) NeedsBun() bool { return f.hosted }

func (f *PluginFrame) HasLocalService() bool { return f.serviceOrigin != "" }

// The launcher's hello precedes its location.replace. Some services use
// bare postMessage calls and never load Magpie's bridge. Observe their
// own document, without exposing the wrapper nonce or granting origin access.
func (f *PluginFrame) ServicePreload() string {
	if f.serviceOrigin == "" {
		return ""
	}
	return `if (window !== top && parent === top && location.origin === new URL(` + strconv.Quote(f.serviceOrigin) + `).origin) {
		addEventListener("DOMContentLoaded", () => {
			const status = performance.getEntriesByType("navigation")[0]?.responseStatus || 0
			parent.postMessage({relayouterService: status}, "*")
		}, {once:true})
	}`
}

func (f *PluginFrame) LoadState() PluginLoad {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.load
}

func (f *PluginFrame) Reusable(next *PluginFrame) bool {
	f.mu.Lock()
	ready := !f.closed && f.load.Ready
	f.mu.Unlock()
	return ready && f.hosted == next.hosted && f.serviceOrigin == next.serviceOrigin &&
		reflect.DeepEqual(f.page, next.page) && reflect.DeepEqual(f.context, next.context)
}

// A newly prepared action belongs to one opening, including a return
// to an existing WebView. A browser reload must not replay the action.
func (f *PluginFrame) TakeAction() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.action
	f.action = nil
	return a
}

func (f *PluginFrame) SetState(visible, dark bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed && f.page.Slot != "" && f.visible != visible {
		if visible {
			// Reopening the same panel cancels this dismissal. A background
			// page waiting on it should not wait for the panel's next close.
			f.endPanelSave()
		} else {
			f.panelSave = make(chan struct{})
		}
	}
	f.visible, f.dark = visible, dark
}

func (f *PluginFrame) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.closed = true
	close(f.done)
	if f.writes == 0 {
		f.endPanelSave()
	}
}

// Called with f.mu held. An admitted write can outlive its WebView.
func (f *PluginFrame) endPanelSave() {
	if f.panelSave != nil {
		close(f.panelSave)
		f.panelSave = nil
	}
}

// Panels read and replace a whole options object, including values for
// other providers. Let a dismissed panel finish before the next one
// takes its snapshot. Only the protocol goroutine waits, never the UI.
func (f *PluginFrame) AfterPanel(panel *PluginFrame) {
	if panel == f || panel.page.Slot == "" || f.page.Spec != panel.page.Spec {
		return
	}
	panel.mu.Lock()
	pending := panel.panelSave
	panel.mu.Unlock()
	f.mu.Lock()
	f.previousPanel = pending
	f.mu.Unlock()
}

func (f *PluginFrame) awaitPanel(ctx context.Context, write bool) bool {
	f.mu.Lock()
	for f.previousPanel != nil && !f.closed {
		pending := f.previousPanel
		f.mu.Unlock()
		select {
		case <-pending:
		case <-ctx.Done():
			return false
		case <-f.done:
			return false
		}
		f.mu.Lock()
		if f.previousPanel == pending {
			f.previousPanel = nil
		}
	}
	defer f.mu.Unlock()
	if f.closed || ctx.Err() != nil {
		return false
	}
	if write {
		f.writes++
	}
	return true
}

func (f *PluginFrame) finishWrite() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes--
	if f.closed && f.writes == 0 {
		f.endPanelSave()
	}
}

func (f *PluginFrame) handler() http.Handler {
	if f.client.Handler != nil {
		return f.client.Handler
	}
	return localHandler()
}

// LastHostLoad reads the host's last report for this exact package. Asking
// Plugins here would start a host just to diagnose its last startup.
func (f *PluginFrame) LastHostLoad() plugin.Loaded {
	if !f.hosted {
		return plugin.Loaded{}
	}
	loaded, ok := plugin.LastLoaded()
	if !ok {
		return plugin.Loaded{}
	}
	for _, p := range loaded {
		if p.Spec == f.page.Spec {
			return p
		}
	}
	return plugin.Loaded{}
}

func (f *PluginFrame) beginDocument() uint64 {
	f.mu.Lock()
	f.document++
	id := f.document
	f.load = PluginLoad{}
	f.mu.Unlock()
	if id > 1 && f.LoadChanged != nil {
		f.LoadChanged()
	}
	return id
}

// The outer document alone holds the nonce. Keep these reports out of the
// plugin RPC vocabulary, and reject late reports from a browser reload.
func (f *PluginFrame) reportLoad(w http.ResponseWriter, r *http.Request) {
	var report struct {
		Document       uint64
		State, Message string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&report); err != nil {
		http.Error(w, "无效的页面状态", http.StatusBadRequest)
		return
	}
	var load PluginLoad
	switch report.State {
	case "ready":
		load.Ready = true
	case "timeout":
		load.Timeout = "插件页面未响应，请检查插件文件"
		if f.serviceOrigin != "" {
			load.Timeout = "未收到本机服务的页面响应，请检查插件服务和端口"
		}
	case "failed":
		load.Failure = strings.TrimSpace(report.Message)
		if load.Failure == "" {
			load.Failure = "插件页面加载失败"
		}
	default:
		http.Error(w, "无效的页面状态", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	if f.closed || report.Document == 0 || report.Document != f.document {
		f.mu.Unlock()
		http.Error(w, "插件页面已关闭", http.StatusGone)
		return
	}
	changed := f.load != load && f.load.Failure == "" && !(f.load.Ready && load.Timeout != "")
	if changed {
		f.load = load
	}
	f.mu.Unlock()
	if changed && f.LoadChanged != nil {
		f.LoadChanged()
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "{}")
}

// ServeHTTP runs inside MyGo's private protocol. Expose just this frame's
// assets and bridge calls. The iframe has an opaque origin. Only its
// parent holds the nonce, and the plugin spec always comes from Go.
func (f *PluginFrame) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Hold the document itself so a form cannot accept typing before its
	// initial options.get has seen the previous provider's final save.
	if r.Method == "GET" && r.URL.Path == "/" && !f.awaitPanel(r.Context(), false) {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	dark, visible, closed := f.dark, f.visible, f.closed
	f.mu.Unlock()
	if closed {
		http.NotFound(w, r)
		return
	}
	allowed, err := f.client.pageAccess()
	if err != nil || allowed != nil && !allowed[f.page.Spec] {
		http.NotFound(w, r)
		return
	}
	host := r.URL.Host + "." + r.URL.Scheme + ".localhost"
	origin := r.Header.Get("Origin")
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		frames := "'self'"
		service := f.page.Service
		if f.HasLocalService() {
			frames += " " + f.serviceOrigin
			// The native handler leaves service empty. Some launchers only
			// recognize Wails as local and otherwise require magpie.service.
			if service == "" {
				service = f.serviceOrigin + "/"
			}
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+f.nonce+"'; style-src 'unsafe-inline'; frame-src "+frames+"; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		// Only the nonce goes into an attribute. Keep json.Marshal's HTML
		// escaping so a name containing </script> stays inside the data.
		// Using a fixed script also avoids template execution's method lookup.
		initial, err := json.Marshal(map[string]any{
			"locale":       PluginLanguage(),
			"src":          (&url.URL{Path: f.page.URL}).EscapedPath(),
			"dark":         dark,
			"visible":      visible,
			"panel":        f.page.Slot != "",
			"context":      f.context,
			"action":       f.TakeAction(),
			"service":      service,
			"document":     f.beginDocument(),
			"localService": f.HasLocalService(),
		})
		if err != nil {
			http.Error(w, "无法生成插件页面", http.StatusInternalServerError)
			return
		}
		page := strings.NewReplacer("{{.Nonce}}", html.EscapeString(f.nonce), "{{.Initial}}", string(initial))
		_, _ = page.WriteString(w, wrapperHTML)
	case (r.Method == "GET" || r.Method == "HEAD") && strings.HasPrefix(r.URL.Path, f.folder) && path.Clean(r.URL.Path) == r.URL.Path && !strings.ContainsRune(r.URL.Path, '\\'):
		// WebView2 maps scheme://id/ to http://id.scheme.localhost/.
		// Magpie uses this host in the sandbox's Content-Security-Policy.
		r.Host = host
		r.URL.RawQuery = ""
		f.handler().ServeHTTP(w, r)
	case r.Method == "POST" && r.Header.Get("X-Relayouter-Frame") == f.nonce && (origin == "" || origin == "http://"+host):
		switch r.URL.Path {
		case "/load":
			f.reportLoad(w, r)
		case "/bridge":
			f.bridge(w, r)
		case "/image":
			if !visible {
				http.Error(w, "请先打开插件页面", http.StatusForbidden)
				return
			}
			f.shareImage(w, r)
		default:
			http.NotFound(w, r)
		}
	default:
		http.NotFound(w, r)
	}
}

// Keep the bitmap binary across WebView2. Magpie validates the image,
// limits the sharing rate and chooses a non-conflicting Downloads path.
func (f *PluginFrame) shareImage(w http.ResponseWriter, r *http.Request) {
	action := r.URL.Query().Get("action")
	name := r.URL.Query().Get("name")
	if (action != "copy" && action != "save") || len(name) > 512 || r.Header.Get("Content-Type") != "image/png" {
		http.Error(w, "无效的图片操作", http.StatusBadRequest)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	if err != nil || len(data) == 0 {
		http.Error(w, "请提供 16 MB 以内的 PNG 图片", http.StatusBadRequest)
		return
	}
	f.respond(w, r, "plugin-pages/image", map[string]any{
		"spec": f.page.Spec, "action": action, "name": name, "png": data,
	})
}

func (f *PluginFrame) bridge(w http.ResponseWriter, r *http.Request) {
	var call struct {
		Method string
		Params struct {
			Name, URL       string
			Params, Options map[string]any
			Busy            bool
		}
	}
	body := http.MaxBytesReader(w, r.Body, plugin.MaxOptions+(64<<10))
	if err := json.NewDecoder(body).Decode(&call); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = io.WriteString(w, `{"error":"插件选项不能超过 1 MiB","code":"options_too_large"}`)
			return
		}
		http.Error(w, "无法读取插件请求", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	visible, closed := f.visible, f.closed
	f.mu.Unlock()
	if closed || !visible && (call.Method == "plugin.open" || call.Method == PageOpenURL) {
		http.Error(w, "请先打开插件页面", http.StatusForbidden)
		return
	}
	input := map[string]any{"spec": f.page.Spec}
	endpoint := "plugin-pages/options"
	switch call.Method {
	case "busy":
		if f.page.Slot == "" && f.Busy != nil {
			f.Busy(call.Params.Busy)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
		return
	case "plugin.open":
		f.openPlugin(w, call.Params.Name)
		return
	case PageOpenURL:
		if !f.permits(PageOpenURL) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":"已禁止插件页面打开外部链接","code":"permission_denied"}`)
			return
		}
		raw := call.Params.URL
		u, err := url.Parse(raw)
		if err != nil || len(raw) > 4096 || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.EqualFold(u.Hostname(), r.URL.Host+"."+r.URL.Scheme+".localhost") || f.OpenURL == nil {
			http.Error(w, "仅支持打开外部网页", http.StatusBadRequest)
			return
		}
		if err := f.OpenURL(raw); err != nil {
			http.Error(w, "无法打开浏览器", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		return
	case "options.get", "options.set":
		write := call.Method == "options.set"
		if write && call.Params.Options == nil {
			http.Error(w, "选项应为对象", 400)
			return
		}
		if !f.awaitPanel(r.Context(), write) {
			http.Error(w, "插件页面已关闭", http.StatusGone)
			return
		}
		if write {
			defer f.finishWrite()
			input["options"] = call.Params.Options
		}
	case "read":
		if !slices.Contains(plugin.PageReads, call.Params.Name) || !slices.Contains(f.page.Reads, call.Params.Name) || !f.permits(call.Params.Name) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":"插件页面没有此读取权限","code":"permission_denied"}`)
			return
		}
		endpoint = "plugin-pages/read"
		input["read"], input["params"] = call.Params.Name, call.Params.Params
	default:
		http.Error(w, "暂不支持此插件操作", 400)
		return
	}
	f.respond(w, r, endpoint, input)
}

func (f *PluginFrame) openPlugin(w http.ResponseWriter, name string) {
	f.mu.Lock()
	allowed := time.Since(f.lastOpen) >= 1500*time.Millisecond
	if allowed {
		f.lastOpen = time.Now()
	}
	f.mu.Unlock()
	if !allowed {
		http.Error(w, "请稍后再打开插件详情", http.StatusTooManyRequests)
		return
	}
	if !plugin.LinkName(name) || f.OpenPlugin == nil {
		http.Error(w, "请指定 npm 包名或 github:owner/repo", http.StatusBadRequest)
		return
	}
	if err := f.OpenPlugin(name); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"opened":true}`)
}

// Forward exactly the Magpie routes selected above. Preserve their status
// and JSON error codes (in particular options_too_large), and never pass
// browser headers or any caller-supplied spec to the management handler.
func (f *PluginFrame) respond(w http.ResponseWriter, r *http.Request, endpoint string, input map[string]any) {
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(input); err != nil {
		http.Error(w, "插件请求格式错误", http.StatusBadRequest)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "/api/"+endpoint, &body)
	if err != nil || req.Context().Err() != nil {
		http.Error(w, "插件请求已取消", http.StatusBadRequest)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	f.handler().ServeHTTP(w, req)
}
