package stats

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/sessions"
	"golang.org/x/sync/errgroup"
)

type Cache struct {
	dir, originalCatalog string
}

// Open runs once before queries. A portable profile already has its own
// engine cache, including its session permission history and price catalog.
func Open() (Cache, error) {
	if appdir.Portable() != "" {
		sessions.SettleReads()
		// The profile already separates ledgers. Keep the index for the same
		// Agent homes when the portable folder moves.
		return Cache{dir: filepath.Join(appdir.Cache(), indexKey())}, nil
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return Cache{}, err
	}
	// Magpie may persist the initial session permissions on first access.
	// Resolve them against its original cache before fingerprinting the ledger.
	sessions.SettleReads()
	dir := filepath.Join(root, "Relayouter", indexKey(appdir.Config()))
	c := Cache{dir: dir, originalCatalog: catalog.CachePath()}
	if err := os.Setenv("XDG_CACHE_HOME", dir); err != nil {
		return Cache{}, err
	}
	return c, nil
}

func indexKey(paths ...string) string {
	paths = append(paths, appdir.CodexHome(), appdir.ClaudeDir())
	key := sha256.Sum256([]byte(strings.Join(paths, "\x00")))
	return fmt.Sprintf("%x", key[:10])
}

// Import a valid installed catalog only on first use. A subsequent local
// refresh must never be overwritten by another client's price cache.
func (c Cache) UpdatePrices() error {
	path := catalog.CachePath()
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if c.originalCatalog == "" {
		catalog.Seed()
		return nil
	}
	data, err := os.ReadFile(c.originalCatalog)
	if err != nil || !json.Valid(data) {
		catalog.Seed()
		return nil
	}
	if err := writeAtomic(path, data); err != nil {
		return err
	}
	catalog.Reset()
	return nil
}

// Start with Magpie's packed log and the call frames of readable sessions.
// Its log reader validates the parser version, source path and hash of the
// log prefix before using any blocks. Sessions validate their own frames.
func (c Cache) seedCalls(ctx context.Context, files []*sessions.CallSource, report func(Update)) {
	if c.originalCatalog == "" || ctx.Err() != nil {
		return
	}
	from := filepath.Dir(c.originalCatalog)
	to := filepath.Dir(sessions.CachePath())
	rel, err := filepath.Rel(c.dir, to)
	if err != nil || !filepath.IsLocal(rel) || from == to || os.MkdirAll(to, 0700) != nil {
		return
	}
	const logName = "log-v1.bin"
	if _, err := os.Lstat(filepath.Join(to, logName)); errors.Is(err, os.ErrNotExist) {
		if root, err := os.OpenRoot(from); err == nil {
			copyFrame(root, to, logName)
			root.Close()
		}
	}
	if len(files) == 0 {
		return
	}
	version, _, _ := strings.Cut(sessions.CallCacheVersion(), ",")
	from, to = filepath.Join(from, version), filepath.Join(to, version)
	original, _ := os.OpenRoot(from)
	if original != nil {
		defer original.Close()
	}
	if os.MkdirAll(to, 0700) != nil {
		return
	}
	var saved atomic.Int32
	var copies errgroup.Group
	copies.SetLimit(min(4, runtime.GOMAXPROCS(0)))
	allowed := map[string]bool{}
	// Newest first. The ledger can reuse a seeded file on retry even
	// if a previous window was closed halfway through its first scan.
	for i := len(files) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			break
		}
		s := files[i]
		if _, ok := allowed[s.Agent]; !ok {
			allowed[s.Agent] = sessions.Reads(s.Agent)
		}
		if strings.HasPrefix(s.Key, "kept:") || !allowed[s.Agent] {
			continue
		}
		name := fmt.Sprintf("%x", sha256.Sum256([]byte(s.Path)))
		copies.Go(func() error {
			if _, err := os.Lstat(filepath.Join(to, name+".gob")); !errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if original != nil && copyFrame(original, to, name+".gob") {
				saved.Add(1)
				copyFrame(original, to, name+".rev")
			}
			// Have Magpie validate and catch up stale frames concurrently.
			// The ledger still owns ordering, deduplication and pricing.
			if localTranscript(s) && ctx.Err() == nil {
				sessions.ReadCallSource(*s)
			}
			return nil
		})
	}
	_ = copies.Wait()
	if n := saved.Load(); n > 0 && report != nil && ctx.Err() == nil {
		report(Update{Stage: fmt.Sprintf("已复用 %d 个会话索引，正在核对新增记录", n)})
	}
}

// Keep the new file independent: Magpie appends to active frames in place.
func copyFrame(source *os.Root, to, name string) bool {
	file, err := source.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return false
	}
	dst, err := os.CreateTemp(to, "calls-*.tmp")
	if err != nil {
		return false
	}
	defer os.Remove(dst.Name())
	_, err = io.CopyN(dst, file, info.Size())
	if closeErr := dst.Close(); err != nil || closeErr != nil {
		return false
	}
	return os.Rename(dst.Name(), filepath.Join(to, name)) == nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
