package magpieapi

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
)

// PluginPage is an active Magpie page or panel. URLs are issued by
// Magpie for the current process and must never be persisted.
type PluginPage struct {
	Spec, Key, Title, URL, Slot string
	Replaces                    string
	Titles                      map[string]string
	Reads, Providers            []string
	Actions                     []PageAction
}

type PageAction struct {
	ID, Menu, Title string
	Titles          map[string]string
}

func (p PluginPage) Label() string {
	if title := p.Titles["zh"]; title != "" {
		return title
	}
	return p.Title
}

func (c Client) PluginPages(ctx context.Context) ([]PluginPage, error) {
	var pages, panels []PluginPage
	if err := c.Call(ctx, "plugin-pages", nil, nil, &pages); err != nil {
		return nil, err
	}
	if err := c.Call(ctx, "plugin-panels", nil, nil, &panels); err != nil {
		return pages, err
	}
	return append(pages, panels...), nil
}

//go:embed plugin_page.html
var wrapperHTML string
var wrapper = template.Must(template.New("plugin").Parse(wrapperHTML))

type PluginFrame struct {
	OpenURL func(string) error
	client  Client
	page    PluginPage
	folder  string
	nonce   string
	dark    bool
	context map[string]any
	action  map[string]any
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
		if p.Slot == "provider" {
			id, _ := subject["id"].(string)
			if id == "" || len(p.Providers) > 0 && !slices.Contains(p.Providers, id) {
				return nil, errors.New("此供应商不支持该插件面板")
			}
			subject = map[string]any{"provider": subject}
		}
		token, _, ok := strings.Cut(strings.TrimPrefix(p.URL, pluginRoot), "/")
		if !strings.HasPrefix(p.URL, pluginRoot) || !ok || len(token) != 32 || path.Clean(p.URL) != p.URL {
			break
		}
		return &PluginFrame{client: c, page: p, folder: pluginRoot + token + "/", nonce: rand.Text(), dark: dark, context: subject, action: action}, nil
	}
	return nil, errors.New("插件页面已停用或发生变化，请刷新插件列表")
}

// ServeHTTP runs inside MyGo's private protocol. Expose just this frame's
// assets and bridge calls. The iframe has an opaque origin. Only its
// parent holds the nonce, and the plugin spec always comes from Go.
func (f *PluginFrame) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+f.nonce+"'; style-src 'unsafe-inline'; frame-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		src := (&url.URL{Path: f.page.URL}).EscapedPath()
		_ = wrapper.Execute(w, map[string]any{"Nonce": f.nonce, "Src": src, "Dark": f.dark, "Panel": f.page.Slot != "", "Context": f.context, "Action": f.action})
	case (r.Method == "GET" || r.Method == "HEAD") && strings.HasPrefix(r.URL.Path, f.folder) && path.Clean(r.URL.Path) == r.URL.Path && !strings.ContainsRune(r.URL.Path, '\\'):
		// WebView2 maps scheme://id/ to http://id.scheme.localhost/.
		// Magpie uses this host in the sandbox's Content-Security-Policy.
		r.Host = r.URL.Host + "." + r.URL.Scheme + ".localhost"
		r.URL.RawQuery = ""
		handler := f.client.Handler
		if handler == nil {
			handler = localHandler()
		}
		handler.ServeHTTP(w, r)
	case r.Method == "POST" && r.Header.Get("X-Relayouter-Frame") == f.nonce && r.Header.Get("Origin") != "null":
		switch r.URL.Path {
		case "/bridge":
			f.bridge(w, r)
		case "/image":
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
		}
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, (1<<20)+4096)).Decode(&call); err != nil {
		http.Error(w, "无法读取插件请求", http.StatusBadRequest)
		return
	}
	input := map[string]any{"spec": f.page.Spec}
	endpoint := "plugin-pages/options"
	switch call.Method {
	case "url.open":
		raw := call.Params.URL
		u, err := url.Parse(raw)
		if err != nil || len(raw) > 4096 || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || f.OpenURL == nil {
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
	case "options.get":
	case "options.set":
		if call.Params.Options == nil {
			http.Error(w, "选项应为对象", 400)
			return
		}
		input["options"] = call.Params.Options
	case "read":
		if !slices.Contains(f.page.Reads, call.Params.Name) {
			http.Error(w, "插件未声明此读取权限", 403)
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

func (f *PluginFrame) respond(w http.ResponseWriter, r *http.Request, endpoint string, input map[string]any) {
	var result json.RawMessage
	if err := f.client.Call(r.Context(), endpoint, nil, input, &result); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result)
}
