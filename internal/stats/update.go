package stats

import (
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/catalog"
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

// Keep the observer and the incremental comparison on the same bounded
// set. Magpie lists session sources in modification order, newest last.
func recentSources(listing *sessions.CallSourceList) []*sessions.CallSource {
	return listing.Sources[max(0, len(listing.Sources)-12):]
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
	add(catalog.CachePath())
	// Magpie lists the newest session sources last. Check a bounded hot
	// set and their folders, so new siblings are noticed too. A full source
	// inventory still runs when refreshing or resuming after a long idle.
	for _, s := range recentSources(listing) {
		if filepath.IsAbs(s.Path) {
			add(s.Path)
			add(filepath.Dir(s.Path))
			// Magpie's agyCallStat counts the companion database and
			// its WAL too. Models and timing can arrive after the text.
			if s.Agent == "agy" && s.WSL == "" && filepath.Base(s.Path) == "transcript_full.jsonl" {
				conversation := filepath.Dir(filepath.Dir(filepath.Dir(s.Path)))
				brain := filepath.Dir(conversation)
				if filepath.Base(brain) == "brain" {
					db := filepath.Join(filepath.Dir(brain), "conversations", filepath.Base(conversation)+".db")
					add(db)
					add(db + "-wal")
				}
			}
		}
	}
	return w
}

func (w *Watch) Check(now time.Time) (changed, invalid bool) {
	change, invalid := w.Change(now)
	return change.Path != "" || invalid, invalid
}

// Change identifies the first changed source so the foreground monitor
// can distinguish a quiet tail from writes that are still arriving.
func (w *Watch) Change(now time.Time) (SourceFile, bool) {
	if w.Clears != clearDigest() || now.UnixNano() >= w.Until {
		return SourceFile{}, true
	}
	for _, old := range w.Sources {
		if current := fileState(old.Path); current != old {
			return current, false
		}
	}
	return SourceFile{}, false
}
