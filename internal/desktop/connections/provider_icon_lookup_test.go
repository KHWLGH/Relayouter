package connections

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func providerIconFixture(t *testing.T) (provider.Provider, string) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	id, err := provider.StoreIcon([]byte(`<svg viewBox="0 0 24 24"><path d="M12 1L23 20H1Z" fill="#235a91"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	return provider.Provider{
		ID: "icon-demo", Name: "Demo", Icon: "openai", Chat: "https://api.example.test/v1",
		Key: "synthetic-icon-key", NoBalanceProbe: true,
	}, id
}

func waitProviderIcon(t *testing.T, job *providerIconJob) {
	t.Helper()
	if job == nil {
		t.Fatal("lookup did not start")
	}
	select {
	case <-job.done:
	case <-time.After(3 * time.Second):
		t.Fatal("synthetic icon lookup did not complete")
	}
}

// Exercise Magpie's real HTML discovery, image validation and storage.
// The test transport only connects to this isolated HTTPS server, even if
// a regression tries to request a different site.
func TestProviderIconSite(t *testing.T) {
	p, _ := providerIconFixture(t)
	p.Chat = "https://example.com/tenant/unused/v1"
	p.Headers = map[string]string{"X-Api-Key": "unused-inference-header"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Host != "example.com" || r.URL.RawQuery != "" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Error("unexpected request or inference credentials at icon site")
		}
		switch r.URL.Path {
		case "/api/status":
			http.NotFound(w, r)
		case "/", "/home":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><head><link rel="icon" href="/brand.svg"></head>`)
		case "/brand.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			fmt.Fprint(w, `<svg viewBox="0 0 24 24"><rect x="2" y="2" width="20" height="20" fill="#123456"/></svg>`)
		default:
			t.Error("icon request leaked an API path or missed the declared link")
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	dialer := &tls.Dialer{Config: site.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
	http.DefaultTransport = &http.Transport{
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != "example.com:443" {
				return nil, errors.New("unknown test site")
			}
			return dialer.DialContext(ctx, network, site.Listener.Addr().String())
		},
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("unexpected non-TLS connection")
		},
	}
	var icon string
	for _, raw := range []string{"", "example.com/home", "https://example.com/brand.svg"} {
		current, err := provider.Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		e := newProviderEditor(current)
		e.icon.extract, e.icon.address = true, raw
		e.startIcon(t.Context(), ui.Services{})
		waitProviderIcon(t, e.icon.pending)
		e.pollIcon()
		if e.icon.issue != nil || e.icon.preview == nil || e.icon.icon == p.Icon {
			t.Fatalf("website discovery failed for %q: %v", raw, e.icon.issue)
		}
		if icon != "" && e.icon.icon != icon {
			t.Fatal("icon differs between API, site and image lookup")
		}
		icon = e.icon.icon
		if err := e.save(); err != nil {
			t.Fatal(err)
		}
		saved, err := provider.Find(p.ID)
		if err != nil || saved.Icon != icon || saved.IconFrom != raw || saved.Chat != p.Chat || saved.Key != p.Key {
			t.Fatal("reopened provider lost the icon, provenance or API settings")
		}
	}
}

func TestProviderIconSourcePrivacy(t *testing.T) {
	p, _ := providerIconFixture(t)
	p.Headers = map[string]string{"Authorization": "header-secret"}
	p.Keys = []provider.KeyAccount{{Key: "backup-secret"}}
	p.Responses = "https://saved.example.test/v1"
	e := newProviderEditor(&p)
	e.baseAPI = "responses"
	e.key = "draft-secret"
	e.name = "New name"
	e.options.secret.text = "cloud-secret"
	e.fields[1].text = "api.changed.test:8443/tenant/private-path/v1"
	target, err := e.iconTarget("")
	if err != nil || target.source != (providerIconSource{base: "https://api.changed.test:8443", name: e.name}) {
		t.Fatal("lookup did not use just the draft primary API origin and name")
	}
	e.name = "Demo " + e.key
	for _, raw := range []string{"www.example.test", "img.example.test/mark.svg", "https://static.example.test/logo.png"} {
		target, err := e.iconTarget(raw)
		if err != nil || target.source != (providerIconSource{address: raw}) {
			t.Fatal("explicit address included a private name or API endpoint")
		}
	}
	for _, raw := range []string{
		"file:///tmp/image", "http://plain.test", "https://localhost/icon", "server.local",
		"127.0.0.1", "https://[::1]/icon", "https://192.168.1.1/logo", "https://server.internal/img",
		"https://user:pass@host.test/logo", "example.test/icon?token=x", "example.test/logo#fragment",
		"host.test/%64raft-secret", "host.test/%2564raft-secret", "host.test/" + p.Key, "host.test/backup-secret",
		"host.test/header-secret", "host.test/cloud-secret", "draft-secret.example.test", "https://singlelabel",
	} {
		if _, err := e.iconTarget(raw); !errors.Is(err, errIconAddress) {
			t.Errorf("unsafe synthetic address accepted: %s", raw)
		}
	}
	e.fields[1].text = "https://draft-secret.example.test/v1"
	if _, err := e.iconTarget(""); !errors.Is(err, errIconBase) {
		t.Fatal("unsafe API host was sent")
	}
	e.fields[1].private, e.fields[1].text = true, ""
	if _, err := e.iconTarget(""); !errors.Is(err, errIconBase) {
		t.Fatal("private primary address selected a different site's icon")
	}
}

func TestProviderIconSaveAndMetadata(t *testing.T) {
	p, id := providerIconFixture(t)
	p.Icon, p.IconFrom = id, "https://saved.example.test/old.svg"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	load := func() *providerEditor {
		t.Helper()
		saved, err := provider.Find(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return newProviderEditor(saved)
	}
	saved := func(e *providerEditor, icon, from string) {
		t.Helper()
		if err := e.save(); err != nil {
			t.Fatal(err)
		}
		if next := load().before; next.Icon != icon || next.IconFrom != from {
			t.Fatal("saved image and its source disagree")
		}
	}
	e := load()
	var calls []providerIconSource
	fetch := func(_ context.Context, src providerIconSource) (string, string, error) {
		calls = append(calls, src)
		return id, "", nil
	}
	e.icon.fetch = fetch
	e.name = "Edited"
	saved(e, id, p.IconFrom)
	if len(calls) != 0 {
		t.Fatal("ordinary save contacted an icon site")
	}

	// Save a pasted URL without pressing Enter, including a new provenance
	// for exactly the same picture. Reopening it must not fetch it again.
	const address = "static.example.test/new.svg"
	e = load()
	e.icon.fetch, e.icon.extract, e.icon.address = fetch, true, "  "+address+"  "
	saved(e, id, address)
	if len(calls) != 1 || calls[0].address != address || e.icon.preview == nil {
		t.Fatal("save skipped the typed address or fetched it more than once")
	}
	e = load()
	e.icon.fetch, e.icon.extract, e.icon.address = fetch, true, address
	saved(e, id, address)
	if len(calls) != 1 {
		t.Fatal("opening a saved address triggered a network request")
	}
	reset := *e.before
	e.icon.choose(e.icon.defaultIcon)
	if err := e.icon.apply(&reset); err != nil || reset.Icon != e.icon.defaultIcon || reset.IconFrom != "" {
		t.Fatal("reset retained the previous URL")
	}

	e = load()
	e.icon.fetch, e.icon.extract = fetch, true
	e.fields[0].text = "https://new.example.test/v1"
	e.startIcon(t.Context(), ui.Services{})
	saved(e, id, "")
	if len(calls) != 2 || calls[1].base != "https://new.example.test" || e.icon.pending != nil {
		t.Fatal("save did not reuse the pending API preview")
	}
	e.icon.undo()
	if e.icon.icon != id || e.icon.from != address {
		t.Fatal("undo lost the previous source for an identical image")
	}
	e = load()
	e.icon.choose(e.icon.defaultIcon)
	saved(e, e.icon.defaultIcon, "")
}

func TestProviderIconPrivateAddressInForm(t *testing.T) {
	p, id := providerIconFixture(t)
	p.Icon, p.IconFrom = id, "https://saved.example.test/icon?token=synthetic-private"
	e := newProviderEditor(&p)
	e.icon.fetch = func(context.Context, providerIconSource) (string, string, error) {
		t.Error("private or previously saved address reached the fetcher")
		return "", "", errIconLookup
	}
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	sheet := &core.Sheet{}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.providerIconField(c, sheet, e) })
	}, 508, 260)
	for _, label := range []string{"提取图标", "网站或图片地址"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if e.icon.address != "" || tt.HasText("synthetic-private") {
		t.Fatal("showed the old private source")
	}
	tt.Type("https://example.test/" + p.Key)
	tt.Key(0, ui.KeyEnter)
	if e.icon.issue != errIconAddress || tt.HasText(p.Key) {
		t.Fatal("did not mask and reject an embedded key")
	}
	if err := tt.Click("放弃提取"); err != nil {
		t.Fatal(err)
	}
	next := p
	if err := e.apply(&next); err != nil || next.Icon != p.Icon || next.IconFrom != p.IconFrom {
		t.Fatal("canceling changed the saved picture or its metadata")
	}
	e.icon.replace(providerIconChoice{icon: id, from: "https://new.example.test/draft-credential"})
	next.Key = "draft-credential"
	if err := e.icon.apply(&next); err != errIconAddress || next.IconFrom != p.IconFrom {
		t.Fatal("save missed a key entered after preview")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e.icon.parent, e.icon.extract, e.icon.address = ctx, true, "static.example.test"
	if err := e.icon.apply(&next); err != errIconLookup || next.IconFrom != p.IconFrom {
		t.Fatal("a canceled form started a new lookup")
	}
}

func TestProviderIconLookupFailuresAndUndo(t *testing.T) {
	p, id := providerIconFixture(t)
	e := newProviderEditor(&p)
	draft := &e.icon
	draft.extract, draft.address = true, "example.test"
	draft.fetch = func(context.Context, providerIconSource) (string, string, error) {
		return id, "private-url-in-fallback", nil
	}
	e.startIcon(t.Context(), ui.Services{})
	waitProviderIcon(t, draft.pending)
	e.pollIcon()
	if draft.issue != errIconLookup || draft.icon != p.Icon || draft.from != "" || draft.preview != nil {
		t.Fatal("a letter fallback replaced the existing picture")
	}
	if err := draft.apply(&p); err != errIconLookup {
		t.Fatal("saving a failed preview silently retried or accepted a fallback")
	}
	draft.fetch = func(context.Context, providerIconSource) (string, string, error) {
		return "", "", errors.New("private-url-in-error")
	}
	e.startIcon(t.Context(), ui.Services{})
	waitProviderIcon(t, draft.pending)
	e.pollIcon()
	if draft.issue != errIconLookup || draft.icon != p.Icon {
		t.Fatal("exposed an upstream error or changed the current image")
	}
	draft.fetch = func(context.Context, providerIconSource) (string, string, error) {
		return "file:0000000000000000.svg", "", nil
	}
	e.startIcon(t.Context(), ui.Services{})
	waitProviderIcon(t, draft.pending)
	e.pollIcon()
	if draft.issue != errIconLookup || draft.icon != p.Icon {
		t.Fatal("an unreadable picture was accepted")
	}
	draft.fetch = func(context.Context, providerIconSource) (string, string, error) {
		return id, "", nil
	}
	e.startIcon(t.Context(), ui.Services{})
	waitProviderIcon(t, draft.pending)
	e.pollIcon()
	if draft.issue != nil || draft.preview == nil || draft.icon != id || draft.from != "example.test" {
		t.Fatal("retry did not produce a usable preview")
	}
	draft.undo()
	if draft.icon != p.Icon || draft.preview != nil || draft.from != "" || draft.address != "" {
		t.Fatal("undo did not restore the original image")
	}
}

func TestProviderIconOutdatedResults(t *testing.T) {
	p, id := providerIconFixture(t)
	for _, action := range []string{"manual", "upload", "reset", "name", "path", "url", "dismiss", "save"} {
		t.Run(action, func(t *testing.T) {
			e := newProviderEditor(&p)
			v := &e.icon
			v.extract = true
			v.fetch = func(context.Context, providerIconSource) (string, string, error) { return id, "", nil }
			e.startIcon(t.Context(), ui.Services{})
			job := v.pending
			waitProviderIcon(t, job)
			switch action {
			case "manual":
				v.choose("deepseek-color")
			case "upload":
				v.closePicker()
				v.replace(providerIconChoice{data: []byte("synthetic selection")})
			case "reset":
				v.choose(v.defaultIcon)
			case "name":
				e.name += " edited"
			case "path":
				e.fields[0].text += "/other"
			case "url":
				v.address = "other.test"
			case "dismiss":
				owner := providerIconOwner{sheet: &core.Sheet{}, draft: v}
				_ = owner.Close()
			case "save":
				next := p
				next.Chat += "/other"
				if err := v.apply(&next); !errors.Is(err, errIconChanged) || next.Icon != p.Icon {
					t.Fatal("stale preview applied during submission")
				}
			}
			before := v.icon
			e.pollIcon()
			if v.pending != nil || v.icon != before || v.icon == id || v.from != "" {
				t.Fatal("a completed stale request overwrote a newer choice")
			}
		})
	}
}

func TestProviderIconCancelPending(t *testing.T) {
	p, id := providerIconFixture(t)
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	sheet := &core.Sheet{}
	e := newProviderEditor(&p)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.providerIconField(c, sheet, e) })
	}, 508, 260)
	for _, action := range []string{"取消提取", "重置", "内置图标", "切换预设"} {
		original := e
		original.icon.fetch = func(ctx context.Context, src providerIconSource) (string, string, error) {
			<-ctx.Done()
			return id, "", nil
		}
		for _, label := range []string{"提取图标", "从 API 提取"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(label, err)
			}
		}
		job := original.icon.pending
		if job == nil || !tt.HasText("正在提取图标") {
			t.Fatal("missing active API lookup")
		}
		if action == "切换预设" {
			e = newProviderEditor(&p)
		} else if err := tt.Click(action); err != nil {
			t.Fatal(action, err)
		}
		tt.Frame()
		waitProviderIcon(t, job)
		tt.Frame()
		if original.icon.pending != nil || original.icon.icon == id || e.icon.icon == id || e.icon.extract {
			t.Fatal("a canceled request changed the selected picture")
		}
	}
}

func TestProviderIconLayout(t *testing.T) {
	p, id := providerIconFixture(t)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		for _, night := range []bool{false, true} {
			widgets.Theme(night)
			e := newProviderEditor(&p)
			e.icon.fetch = func(context.Context, providerIconSource) (string, string, error) {
				return id, "private-details", nil
			}
			sheet := &core.Sheet{}
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Width(float32(min(580, size.w))).FillHeight().Background(widgets.Paper).PaddingX(26).Children(func() {
					widgets.ScrollPage(c, "form", func() {
						e.tabs(c)
						e.basicFields(c, sheet)
						d.providerIconField(c, sheet, e)
					})
				})
			}, size.w, size.h)
			tt.SetDark(night)
			tt.SetScale(size.scale)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(label, err)
				}
				tt.Frame()
			}
			click("提取图标")
			click("网站或图片地址")
			tt.Type("example.test")
			tt.Key(0, ui.KeyEnter)
			if job := e.icon.pending; job != nil {
				waitProviderIcon(t, job)
			}
			tt.Frame()
			if !tt.HasText("重试") || tt.HasText("private-details") || e.icon.issue != errIconLookup {
				t.Fatal("missing safe retry after failed lookup")
			}
			e.icon.fetch = func(context.Context, providerIconSource) (string, string, error) { return id, "", nil }
			click("重试")
			if job := e.icon.pending; job != nil {
				waitProviderIcon(t, job)
			}
			tt.Frame()
			if e.icon.preview == nil || e.icon.from != "example.test" || !tt.HasText("已提取图标") {
				t.Fatal("image preview missing")
			}
			for _, label := range []string{"提取图标", "内置图标", "更换图片", "撤销", "重置", "从 API 提取", "网站或图片地址", "重新提取"} {
				box, ok := tt.Find(label)
				if !ok || box.X < 26 || box.X+box.W > float32(min(size.w, 580))-25 || box.Y < 0 || box.Y+box.H > float32(size.h) || box.W < 22 {
					t.Fatalf("%dx%d, scale %v, dark %v: clipped %s %v", size.w, size.h, size.scale, night, label, box)
				}
			}
			if folder := os.Getenv("RELAYOUTER_PREVIEWS"); folder != "" {
				name := fmt.Sprintf("provider-icon-%dx%d-dark-%t.png", size.w, size.h, night)
				if err := os.MkdirAll(folder, 0700); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(folder, name))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, tt.Image())
				if closeErr := file.Close(); closeErr != nil || err != nil {
					t.Fatal("could not encode icon preview")
				}
			}
			click("撤销")
			if _, visible := tt.Find("网站或图片地址"); e.icon.icon != p.Icon || visible {
				t.Fatal("undo left the previous lookup visible")
			}
		}
	}
}
