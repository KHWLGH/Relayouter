package stats

import (
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// Update travels only through the child process's pipe. The observer and
// its local paths never enter a page, the database or an exported file.
type Update struct {
	Stage string
	Page  *Page  `json:",omitempty"`
	Watch *Watch `json:",omitempty"`
}

type Watch struct {
	Sources []SourceFile
	Until   int64
	Clears  [32]byte
}

type SourceFile struct {
	Path           string
	Size, Modified int64
}

func fileState(path string) SourceFile {
	state := SourceFile{Path: path, Size: -1}
	if info, err := os.Stat(path); err == nil {
		state.Size = info.Size()
		state.Modified = info.ModTime().UnixNano()
	}
	return state
}

func watchSources(c Cache, now time.Time, digest [32]byte, listing *sessions.CallSourceList) *Watch {
	w := &Watch{Until: usage.Today.Until(now).UnixNano(), Clears: digest}
	seen := map[string]bool{}
	add := func(path string) {
		if !filepath.IsAbs(path) || seen[path] {
			return
		}
		seen[path] = true
		w.Sources = append(w.Sources, fileState(path))
	}
	add(usage.Path())
	add(filepath.Join(filepath.Dir(usage.Path()), "usage-archive"))
	add(usage.OthersDir())
	add(settings.Path())
	add(provider.Path())
	add(c.originalCatalog)
	// Magpie lists the newest session sources last. Check a bounded hot
	// set and their folders, so new siblings are noticed too. A full source
	// inventory still runs when refreshing or resuming after a long idle.
	for _, s := range listing.Sources[max(0, len(listing.Sources)-12):] {
		if filepath.IsAbs(s.Path) {
			add(s.Path)
			add(filepath.Dir(s.Path))
		}
	}
	return w
}

func (w *Watch) Check(now time.Time) (changed, invalid bool) {
	if w.Clears != clearDigest() || now.UnixNano() >= w.Until {
		return true, true
	}
	for _, old := range w.Sources {
		if fileState(old.Path) != old {
			return true, false
		}
	}
	return false, false
}
