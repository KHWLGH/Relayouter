package preferences

import (
	"context"
	"crypto/rand"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

const pluginScheme = "relaypage"

var pluginFrames sync.Map

func RegisterPluginProtocol() error {
	return mygo.Protocol.HandleFunc(pluginScheme, func(w http.ResponseWriter, r *http.Request) {
		frame, ok := pluginFrames.Load(r.URL.Host)
		if !ok {
			http.NotFound(w, r)
			return
		}
		frame.(*magpieapi.PluginFrame).ServeHTTP(w, r)
	})
}

func (d *Editor) LoadPluginPages(force bool) {
	core.LoadData(d.Runtime, &d.PluginPages, force, func(ctx context.Context) (*[]magpieapi.PluginPage, error) {
		pages, err := magpieapi.Local.PluginPages(ctx)
		return &pages, err
	})
}

// The WebView is created on the UI thread only when the prepared sheet
// still owns the dialog. Closing the sheet revokes the origin and view.
func (d *Editor) OpenPlugin(p magpieapi.PluginPage, subject, action map[string]any) {
	night := d.Night
	d.Host.Prepare(p.Label(), func(ctx context.Context) (*core.Sheet, error) {
		frame, err := magpieapi.Local.Frame(ctx, p, night, subject, action)
		if err != nil {
			return nil, err
		}
		frame.OpenURL = mygo.Shell.OpenExternal
		id := strings.ToLower(rand.Text())
		var view *mygo.WebView
		var issue string
		s := &core.Sheet{Title: p.Label(), Width: 1280}
		s.Opened = func() {
			pluginFrames.Store(id, frame)
			view, err = d.Win.NewWebView(mygo.WebViewOptions{URL: pluginScheme + "://" + id + "/", Page: mygo.PageOptions{Untrusted: true}})
			if err != nil {
				issue = core.ErrorText(err)
				return
			}
			view.Page().OnDidFailLoad(func(e *mygo.LoadError) {
				issue = core.ErrorText(e)
				d.Win.Invalidate()
			})
		}
		s.Dismiss = func() {
			pluginFrames.Delete(id)
			if view != nil {
				view.Destroy()
			}
		}
		s.FullBody = func(c *ui.Context) {
			if issue != "" {
				widgets.Paragraph(c, "无法打开插件页面　"+issue)
				widgets.Button(c, "重新加载", false, func() { d.OpenPlugin(p, subject, action) })
				return
			}
			if view != nil {
				ui.WebView(c, view).Label("插件页面 " + p.Label()).FillWidth().Grow(1).Basis(0).MinHeight(0)
			}
		}
		return s, nil
	})
}

// A provider panel can be restricted to the providers installed by its
// plugin. Row actions carry the public ID and display name alone.
func (d *Editor) PluginActions(c *ui.Context, kind, id, name string) {
	if d.PluginPages.Data == nil {
		return
	}
	type option struct {
		title string
		open  func()
	}
	var list []option
	for _, p := range *d.PluginPages.Data {
		var subject map[string]any
		if id != "" {
			subject = map[string]any{"id": id, "name": name}
		}
		if p.Replaces == kind || p.Slot == kind && (len(p.Providers) == 0 || slices.Contains(p.Providers, id)) {
			list = append(list, option{p.Label(), func() { d.OpenPlugin(p, subject, nil) }})
		}
		for _, a := range p.Actions {
			if a.Menu != kind {
				continue
			}
			label := widgets.Fallback(a.Titles["zh"], a.Title)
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
	widgets.Tip(c, ui.ButtonBase(c.Key(kind+" 插件操作")).Label("插件操作").Size(28, 28).Cursor(ui.CursorPointer), "插件操作").PopoverMenuButton(func(m *ui.Menu) {
		for i, opt := range list {
			if m.Item(opt.title).ID(widgets.Number(i)).Chosen() {
				opt.open()
			}
		}
	}).Children(func() { widgets.Icon(c, "插件", 16, widgets.Body) })
}
