package connections

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderIconCatalog(t *testing.T) {
	testenv.IsolateAccounts(t)
	presets := append(provider.Presets(), provider.PresetDef{Icon: "../api/providers"})
	names := magpieapi.ProviderIcons(presets)
	if !slices.Contains(names, "openai") || !slices.Contains(names, "ai21") || !slices.Contains(names, "zeroone") {
		t.Fatalf("expected both preset and extra marks, got %d choices", len(names))
	}
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] || name == "generic" || strings.ContainsAny(name, "/:") {
			t.Fatalf("invalid picker entry %q", name)
		}
		seen[name] = true
		if _, err := widgets.DecodeBrand(magpieapi.Icon(name)); err != nil {
			t.Errorf("cannot display %s: %v", name, err)
		}
	}
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	editor := newProviderEditor(&provider.Provider{ID: "custom"})
	v := &editor.icon
	s := &core.Sheet{}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.providerIconField(c, s, editor) })
	}, 508, 260)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	click("内置图标")
	click("搜索内置图标")
	tt.Type("zeroone")
	tt.Frame()
	click("选择图标 zeroone")
	if v.icon != "zeroone" || v.open {
		t.Fatal("picker did not commit the filtered choice to the draft")
	}
	click("重置")
	if v.icon != "generic" {
		t.Fatal("did not restore the default mark")
	}
}

func TestProviderIconFiles(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	src.Set(0, 0, color.Black)
	var pngData, jpgData, gifData bytes.Buffer
	if err := png.Encode(&pngData, src); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpgData, src, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gifData, src, nil); err != nil {
		t.Fatal(err)
	}
	ico := make([]byte, 22)
	ico[2], ico[4], ico[6], ico[7] = 1, 1, 3, 2
	binary.LittleEndian.PutUint32(ico[14:], uint32(pngData.Len()))
	ico[18] = 22
	ico = append(ico, pngData.Bytes()...)
	dib := make([]byte, 22+40+8)
	dib[2], dib[4], dib[6], dib[7], dib[14], dib[18] = 1, 1, 1, 1, 48, 22
	dib[22], dib[26], dib[30], dib[34], dib[36], dib[65] = 40, 1, 2, 1, 32, 255
	svg := []byte(`<svg viewBox="0 0 12 12"><path d="M0 0L6 8L9 1Z"/></svg>`)
	p := provider.Provider{ID: "local", Icon: "openai"}
	for _, data := range [][]byte{pngData.Bytes(), jpgData.Bytes(), gifData.Bytes(), ico, dib, svg} {
		path := filepath.Join(root, "picked.img")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		draft := newProviderIcon(&p)
		var err error
		draft.data, draft.preview, err = readProviderImage(path)
		if err != nil || draft.preview == nil {
			t.Fatalf("cannot preview selected image (%d bytes): %v", len(data), err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		p.IconFrom = "https://source.test/icon"
		old := p.Icon
		if err := draft.apply(&p); err != nil || p.Icon == old || !strings.HasPrefix(p.Icon, "file:") || p.IconFrom != "" {
			t.Fatalf("image replacement failed: %v", err)
		}
		if !bytes.Equal(magpieapi.Icon(p.Icon), data) {
			t.Fatal("stored image did not round trip")
		}
	}
	for _, id := range []string{"file:../icons/0000000000000000.svg", "file:" + root, "file:/api/providers", "file:..\\providers.json", "file:" + p.Icon, "https://other.test/icon", "../api/providers"} {
		if magpieapi.Icon(id) != nil {
			t.Fatalf("read unsafe icon %q", id)
		}
	}
	path := provider.IconFile(strings.TrimPrefix(p.Icon, "file:"))
	if err := os.WriteFile(path, pngData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if magpieapi.Icon(p.Icon) != nil {
		t.Fatal("accepted a stored file with different contents")
	}
	if err := os.WriteFile(path, make([]byte, provider.MaxIcon+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readProviderImage(path); err == nil || magpieapi.Icon(p.Icon) != nil {
		t.Fatal("accepted oversized image")
	}
	if _, err := widgets.DecodeBrand(ico[:25]); err == nil {
		t.Fatal("truncated ICO was accepted")
	}
}
