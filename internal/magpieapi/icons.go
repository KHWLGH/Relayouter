package magpieapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
)

// Icon reads a bundled Magpie asset. IDs supplied by extensions may only
// select a file name, never a URL, directory or management endpoint.
func Icon(id string) []byte {
	if len(id) == 0 || len(id) > 72 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		return nil
	}
	for _, ext := range []string{".svg", ".png"} {
		req := httptest.NewRequest(http.MethodGet, "/icons/"+id+ext, nil)
		w := httptest.NewRecorder()
		localHandler().ServeHTTP(w, req)
		if w.Code == http.StatusOK && strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
			return w.Body.Bytes()
		}
	}
	return nil
}
