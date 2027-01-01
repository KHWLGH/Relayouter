package magpieapi

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPluginPageLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.Set("zh") })
	frame := &PluginFrame{
		client: Client{Handler: http.NotFoundHandler()}, nonce: "test-nonce",
		page: PluginPage{
			Name: "example", URL: "/example/index.html",
			Titles: map[string]string{"zh": "样本", "en": "Example", "de-DE": "Beispiel"},
		},
		context: map[string]any{"label": "</script><script>untrusted()</script>"},
	}
	for _, test := range []struct{ lang, title, opening string }{
		{"de", "Beispiel", "Plugin wird geöffnet…"},
		{"en", "Example", "Opening plugin…"},
		{"ja", "Example", "プラグインを開いています…"},
		{"zh", "样本", "正在打开插件…"},
	} {
		i18n.Set(test.lang)
		out := httptest.NewRecorder()
		frame.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/", nil))
		page := out.Body.String()
		if out.Code != http.StatusOK || frame.page.Label() != test.title ||
			!strings.Contains(page, `"lang":"`+test.lang+`"`) || !strings.Contains(page, test.opening) {
			t.Fatalf("plugin host used the wrong locale for %s", test.lang)
		}
		if !strings.Contains(out.Header().Get("Content-Security-Policy"), "script-src 'nonce-test-nonce'") ||
			!strings.Contains(page, `<script nonce="test-nonce">`) || !strings.Contains(page, `sandbox="allow-scripts"`) ||
			strings.Contains(page, "</script><script>") || strings.Contains(page, "{{.Initial}}") {
			t.Fatalf("plugin host did not preserve script isolation in %s", test.lang)
		}
	}
}

func TestPluginImageExport(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	downloads := filepath.Join(root, "Downloads")
	if appdir.Downloads() != downloads {
		t.Fatal("expected an isolated Downloads folder")
	}
	if err := os.MkdirAll(downloads, 0700); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	list, err := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(plugin.ListPath()), 0700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		filepath.Join(dir, "package.json"): `{"name":"test-page","magpie":{"page":{"file":"index.html"}}}`,
		filepath.Join(dir, "index.html"):   "<h1>Export</h1>",
		plugin.ListPath():                  string(list),
	} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pages, err := Local.PluginPages(t.Context())
	if err != nil || len(pages) != 1 {
		t.Fatal("export page not found", err)
	}
	frame, err := Local.Frame(t.Context(), pages[0], false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var bitmap bytes.Buffer
	if err := png.Encode(&bitmap, image.NewRGBA(image.Rect(0, 0, 10, 20))); err != nil {
		t.Fatal(err)
	}
	post := func(token, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/image?action=save&name=card", bytes.NewReader(bitmap.Bytes()))
		req.Header.Set("Content-Type", "image/png")
		req.Header.Set("X-Relayouter-Frame", token)
		req.Header.Set("Origin", origin)
		out := httptest.NewRecorder()
		frame.ServeHTTP(out, req)
		return out
	}
	if post("", "").Code != http.StatusNotFound || post(frame.nonce, "null").Code != http.StatusNotFound {
		t.Fatal("untrusted request reached export")
	}
	if out := post(frame.nonce, ""); out.Code != http.StatusOK {
		t.Fatalf("save image: %d %s", out.Code, out.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(downloads, "card.png"))
	if err != nil || !bytes.Equal(got, bitmap.Bytes()) {
		t.Fatal("export changed the PNG or saved in the wrong location", err)
	}
}
