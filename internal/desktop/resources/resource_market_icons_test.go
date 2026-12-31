package resources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type marketIconTransport func(*http.Request) *http.Response

func (send marketIconTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return send(r), nil
}

func TestResourceMarketIconChoice(t *testing.T) {
	widgets.LoadDesign()
	rows := marketServerEntries("", []library.MarketServer{{Icon: "https://github.com/upstash.png?size=96"}})
	page, err := marketResponse(rows, nil)
	if err != nil || !page.hasAvatars || page.remoteIcons {
		t.Fatal("remote icons must start off", err)
	}
	details := marketDetails{
		"icon:missing": {Data: &marketDetail{}},
		"about:skill":  {Data: &marketDetail{description: "local"}},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { page.iconChoice(c, details) })
	}, 440, 120)
	const label = "仅为本次结果从 GitHub 补全头像"
	groupTestClick(t, view, label)
	if !page.remoteIcons || details["icon:missing"] != nil || details["about:skill"] == nil {
		t.Fatal("opt-in should retry icon misses only")
	}
	next, err := marketResponse(rows, nil)
	if err != nil || next.remoteIcons {
		t.Fatal("consent carried into another search", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	details["icon:pending"] = &core.Dataset[marketDetail]{Busy: true, Stop: cancel}
	groupTestClick(t, view, label)
	if page.remoteIcons || ctx.Err() == nil || details["icon:pending"] != nil {
		t.Fatal("opt-out left a remote request active")
	}
}

func TestResourceMarketIconCache(t *testing.T) {
	isolateResources(t)
	const avatar = "https://github.com/example-org.png?size=96"
	const cdn = "https://avatars.githubusercontent.com/u/42?s=96"
	const custom = "https://example.org/logo.png"
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewNRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	cache, err := appdir.SystemCache()
	if err != nil || cache != filepath.Join(os.Getenv("LOCALAPPDATA"), "magpie") {
		t.Fatal("expected isolated market cache", err)
	}
	dir := filepath.Join(cache, "market", "icons")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(custom))
	legacy := filepath.Join(dir, hex.EncodeToString(hash[:16]))
	if err := os.WriteFile(legacy, pngData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if loadMarketIcon(t.Context(), custom, nil) == nil || loadMarketIcon(t.Context(), avatar, nil) != nil {
		t.Fatal("expected a local hit and an offline fallback")
	}
	calls := 0
	tr := marketIconTransport(func(req *http.Request) *http.Response {
		calls++
		if req.Method != http.MethodGet || req.Referer() != "" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Fatal("unexpected request metadata")
		}
		switch req.URL.String() {
		case avatar:
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {cdn}}, Body: http.NoBody}
		case cdn:
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(pngData.Bytes()))}
		default:
			t.Fatal("requested an unexpected icon host")
			return nil
		}
	})
	for _, raw := range []string{avatar, avatar, custom} {
		if loadMarketIcon(t.Context(), raw, tr) == nil {
			t.Fatal("failed to load icon", raw)
		}
	}
	if calls != 2 || loadMarketIcon(t.Context(), avatar, nil) == nil {
		t.Fatal("a cache hit caused another request or the download was not cached", calls)
	}
}

func TestResourceMarketIconBoundaries(t *testing.T) {
	isolateResources(t)
	const avatar = "https://github.com/example.png?size=96"
	unexpected := marketIconTransport(func(*http.Request) *http.Response {
		t.Fatal("sent a private or untrusted URL")
		return nil
	})
	for _, raw := range []string{
		"https://usemagpie.ai/api/icon", "http://localhost/logo", "https://127.0.0.1/a",
		"https://github.com.evil.invalid/x.png?size=96", "https://user:secret@github.com/x.png?size=96",
		"https://github.com/a%2Fb.png?size=96", avatar + "&token=secret", avatar + "#private", "file:///x",
	} {
		if loadMarketIcon(t.Context(), raw, unexpected) != nil {
			t.Fatal("expected local fallback")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	loadMarketIcon(ctx, avatar, unexpected)
	for _, response := range []*http.Response{
		{StatusCode: 302, Header: http.Header{"Location": {"https://author.invalid/log"}}, Body: http.NoBody},
		{StatusCode: 302, Header: http.Header{"Location": {"http://avatars.githubusercontent.com/x"}}, Body: http.NoBody},
		{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<html>error</html>"))},
		{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", provider.MaxIcon+1)))},
	} {
		tr := marketIconTransport(func(req *http.Request) *http.Response {
			if req.URL.String() != avatar {
				t.Fatal("followed an unsafe redirect")
			}
			return response
		})
		if loadMarketIcon(t.Context(), avatar, tr) != nil {
			t.Fatal("accepted an invalid response")
		}
	}
}
