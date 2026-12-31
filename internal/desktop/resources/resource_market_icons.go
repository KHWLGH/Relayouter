package resources

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Only the public owner avatar format produced by the market is eligible.
// An MCP listing can otherwise choose any URL, including a tracking pixel.
var marketAvatar = regexp.MustCompile(`^https://github\.com/[a-zA-Z0-9][a-zA-Z0-9-]{0,38}\.png\?size=96$`)

func loadMarketIcon(ctx context.Context, address string, remote http.RoundTripper) ui.ImageSource {
	// Match library.Icon's cache key without invoking its proxy on a miss.
	sum := sha256.Sum256([]byte(address))
	key := hex.EncodeToString(sum[:16])
	if icon := cachedMarketIcon(key); icon != nil {
		return icon
	}
	if remote == nil || ctx.Err() != nil || !marketAvatar.MatchString(address) {
		return nil
	}
	client := http.Client{
		Transport: remote,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			u := req.URL
			if len(via) > 2 || u.Scheme != "https" || u.Host != "avatars.githubusercontent.com" || u.User != nil {
				return http.ErrUseLastResponse
			}
			req.Header.Del("Referer")
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > provider.MaxIcon {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, provider.MaxIcon+1))
	if err != nil || len(data) > provider.MaxIcon || ctx.Err() != nil {
		return nil
	}
	switch http.DetectContentType(data) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return nil
	}
	icon, err := widgets.DecodeBrand(data)
	if err != nil || ctx.Err() != nil {
		return nil
	}
	saveMarketAvatar(key, data)
	return icon
}

func marketIconDir(create bool) *os.Root {
	base, err := appdir.SystemCache()
	if err != nil || !filepath.IsAbs(base) || strings.HasPrefix(base, `\\`) {
		return nil
	}
	if create && os.MkdirAll(base, 0700) != nil {
		return nil
	}
	if st, err := os.Lstat(base); err != nil || !st.IsDir() {
		return nil
	}
	cache, err := os.OpenRoot(base)
	if err != nil {
		return nil
	}
	defer cache.Close()
	dir := filepath.Join("market", "icons")
	if create && cache.MkdirAll(dir, 0700) != nil {
		return nil
	}
	icons, _ := cache.OpenRoot(dir)
	return icons
}

func cachedMarketIcon(key string) ui.ImageSource {
	dir := marketIconDir(false)
	if dir == nil {
		return nil
	}
	defer dir.Close()
	// Leave Magpie's image and .type pair to its writer.
	for _, name := range []string{key + ".avatar", key} {
		if st, err := dir.Lstat(name); err != nil || !st.Mode().IsRegular() {
			continue
		}
		file, err := dir.Open(name)
		if err != nil {
			continue
		}
		data, err := magpieapi.ReadIconImage(file)
		file.Close()
		if err == nil {
			if icon, err := widgets.DecodeBrand(data); err == nil {
				return icon
			}
		}
	}
	return nil
}

func saveMarketAvatar(key string, data []byte) {
	dir := marketIconDir(true)
	if dir == nil {
		return
	}
	defer dir.Close()
	tmp := rand.Text() + ".tmp"
	file, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err != nil || closeErr != nil || dir.Rename(tmp, key+".avatar") != nil {
		_ = dir.Remove(tmp)
	}
}
