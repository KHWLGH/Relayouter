package widgets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// The stable key includes the provider or direct account, never a display label.
type modelPreferences struct {
	Favorites map[string]bool `json:"favorites,omitempty"`
	Recent    []string        `json:"recent,omitempty"`
	GroupBy   string          `json:"groupBy,omitempty"`
}

func ModelPreferencesPath() string {
	return filepath.Join(settings.Dir(), "relayouter-model-picker.json")
}

func InvalidateModelPreferences() { filememo.Look(ModelPreferencesPath()) }

func parseModelPreferences(data []byte) (*modelPreferences, error) {
	var p *modelPreferences
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errors.New("无法读取模型收藏和最近使用记录")
	}
	return p, nil
}

func readModelPreferences(path string) (*modelPreferences, error) {
	data, err := steady.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &modelPreferences{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parseModelPreferences(data)
}

var emptyPreferences modelPreferences

// Cache immutable snapshots by file metadata. The tray and another process
// can both modify this file while an existing picker stays open.
func pickerPreferences(path string) *modelPreferences {
	p, err := filememo.ReadNow("relayouter.model-picker", path, parseModelPreferences)
	if err != nil {
		return &emptyPreferences
	}
	return p
}

func changeModelPreferences(path string, change func(*modelPreferences)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	unlock, ok := filelock.Lock(path+".lock", time.Second)
	if !ok {
		return errors.New("模型收藏和最近使用记录正在更新，请稍后重试")
	}
	defer unlock()
	// Read a fresh value under the lock. Retain fields introduced by a
	// newer build, but never publish an edit based on a corrupt file.
	fields := map[string]json.RawMessage{}
	p := &modelPreferences{}
	data, err := steady.ReadFile(path)
	if err == nil {
		p, err = parseModelPreferences(data)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &fields); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	change(p)
	delete(fields, "favorites")
	delete(fields, "recent")
	delete(fields, "groupBy")
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if len(fields) > 0 {
		if err = json.Unmarshal(b, &fields); err != nil {
			return err
		}
		if b, err = json.Marshal(fields); err != nil {
			return err
		}
	}
	if err = steady.WriteFile(path, b, 0600); err != nil {
		return err
	}
	filememo.Look(path)
	return nil
}

func setModelFavorite(path, key string, on bool) error {
	if key == "" {
		return nil
	}
	return changeModelPreferences(path, func(p *modelPreferences) {
		if !on {
			delete(p.Favorites, key)
			return
		}
		if p.Favorites == nil {
			p.Favorites = map[string]bool{}
		}
		p.Favorites[key] = true
	})
}

func editModelPreferences(path, key string, favorite bool) error {
	if key == "" {
		return nil
	}
	if favorite {
		return setModelFavorite(path, key, !pickerPreferences(path).Favorites[key])
	}
	return changeModelPreferences(path, func(p *modelPreferences) {
		p.Recent = slices.DeleteFunc(p.Recent, func(id string) bool { return id == key })
		p.Recent = append([]string{key}, p.Recent[:min(len(p.Recent), 19)]...)
	})
}

func AgentModelGrouping() string {
	if pickerPreferences(ModelPreferencesPath()).GroupBy == "maker" {
		return "maker"
	}
	return ""
}

func SetAgentModelGrouping(by string) error {
	return changeModelPreferences(ModelPreferencesPath(), func(p *modelPreferences) { p.GroupBy = by })
}

// RememberModel is called after a successful write. History is optional.
func RememberModel(key string) { _ = editModelPreferences(ModelPreferencesPath(), key, false) }
