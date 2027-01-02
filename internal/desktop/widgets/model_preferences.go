package widgets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// Favorites and recents are private to the current data profile. A model's
// identity includes its source. Display labels are deliberately not stored.
type modelPreferences struct {
	Favorites map[string]bool `json:"favorites,omitempty"`
	Recent    []string        `json:"recent,omitempty"`
}

var modelHistory struct {
	sync.Mutex
	path    string
	current *modelPreferences
}

func ModelPreferencesPath() string {
	return filepath.Join(settings.Dir(), "relayouter-model-picker.json")
}

// InvalidateModelPreferences drops the snapshot after a profile restore
// or a migration that rewrites model references outside the picker.
func InvalidateModelPreferences() {
	modelHistory.Lock()
	defer modelHistory.Unlock()
	modelHistory.path, modelHistory.current = "", nil
}

func readModelPreferences(path string) (*modelPreferences, error) {
	p := &modelPreferences{}
	b, err := steady.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, p); err != nil {
		return &modelPreferences{}, err
	}
	return p, nil
}

// Snapshots are immutable. A successful agent change can be reported by a
// worker while one of the two windows is using the previous snapshot.
func pickerPreferences(path string) *modelPreferences {
	modelHistory.Lock()
	defer modelHistory.Unlock()
	if modelHistory.path != path || modelHistory.current == nil {
		modelHistory.current, _ = readModelPreferences(path)
		modelHistory.path = path
	}
	return modelHistory.current
}

func editModelPreferences(path, key string, favorite bool) error {
	if key == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	unlock, ok := filelock.Lock(path+".lock", time.Second)
	if !ok {
		return errors.New("模型收藏和最近使用记录正在更新，请稍后重试")
	}
	defer unlock()
	modelHistory.Lock()
	defer modelHistory.Unlock()
	// Reread on edits, never replace an unreadable preferences file.
	p, err := readModelPreferences(path)
	if err != nil {
		return err
	}
	if favorite {
		if p.Favorites[key] {
			delete(p.Favorites, key)
		} else {
			if p.Favorites == nil {
				p.Favorites = make(map[string]bool)
			}
			p.Favorites[key] = true
		}
	} else {
		p.Recent = slices.DeleteFunc(p.Recent, func(id string) bool { return id == key })
		p.Recent = append([]string{key}, p.Recent[:min(len(p.Recent), 19)]...)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := steady.WriteFile(path, b, 0600); err != nil {
		return err
	}
	modelHistory.path, modelHistory.current = path, p
	return nil
}

// RememberModel is called after a successful write. Failing to save local
// history must never report the agent change itself as failed.
func RememberModel(key string) {
	_ = editModelPreferences(ModelPreferencesPath(), key, false)
}
