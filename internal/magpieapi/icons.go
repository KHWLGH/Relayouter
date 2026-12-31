package magpieapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
)

func bundledIcon(id string) bool {
	return len(id) > 0 && len(id) <= 72 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

func asset(path, contentType string) []byte {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	localHandler().ServeHTTP(w, req)
	if w.Code == http.StatusOK && strings.HasPrefix(w.Header().Get("Content-Type"), contentType) {
		return w.Body.Bytes()
	}
	return nil
}

// Magpie ships the additional vendor names as a JSON array in its picker
// module. Read just the data, from the same embedded assets as the marks.
var extraIcons = sync.OnceValue(func() []string {
	// Windows maps .js via the registry. The module is only parsed as data,
	// so rely on the named export rather than the host's JavaScript MIME type.
	data := asset("/providericons.js", "")
	_, list, ok := bytes.Cut(data, []byte("export const MORE_ICONS ="))
	var names []string
	if !ok || json.NewDecoder(bytes.NewReader(list)).Decode(&names) != nil {
		return nil
	}
	return names
})

func ProviderIcons(presets []provider.PresetDef) []string {
	names := slices.Clone(extraIcons())
	for _, p := range presets {
		names = append(names, p.Icon)
	}
	names = slices.DeleteFunc(names, func(id string) bool {
		return id == "generic" || !bundledIcon(id)
	})
	slices.SortFunc(names, func(a, b string) int {
		if order := strings.Compare(strings.TrimSuffix(a, "-color"), strings.TrimSuffix(b, "-color")); order != 0 {
			return order
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(names)
}

// Icon accepts a bundled name or Magpie's content-addressed file reference.
// Neither an extension nor a saved provider can supply a path or a URL.
func Icon(id string) []byte {
	if name, ok := strings.CutPrefix(id, "file:"); ok {
		return storedIcon(name)
	}
	if !bundledIcon(id) {
		return nil
	}
	for _, ext := range []string{".svg", ".png"} {
		if data := asset("/icons/"+id+ext, "image/"); data != nil {
			return data
		}
	}
	return nil
}

func storedIcon(name string) []byte {
	return readStoredIcon(provider.IconFile(name), name)
}

func ServerIcon(name string) []byte {
	path, _ := library.ServerIconFile(name)
	return readStoredIcon(path, name)
}

func readStoredIcon(path, name string) []byte {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	st, err := root.Lstat(name)
	if err != nil || !st.Mode().IsRegular() {
		return nil
	}
	f, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := ReadIconImage(f)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(data)
	if !strings.HasPrefix(name, hex.EncodeToString(sum[:8])+".") {
		return nil
	}
	return data
}

// ReadIconImage bounds both files selected in the native dialog and stored
// files, even when the file changes between Stat and Read.
func ReadIconImage(f *os.File) ([]byte, error) {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return nil, errors.New("请选择非空图片文件")
	}
	if st.Size() <= provider.MaxIcon {
		data, err := io.ReadAll(io.LimitReader(f, provider.MaxIcon+1))
		if err != nil {
			return nil, errors.New("无法读取图片")
		}
		if len(data) <= provider.MaxIcon {
			return data, nil
		}
	}
	return nil, errors.New("图片大小不能超过 1 MB")
}
