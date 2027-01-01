// Package clientprefs stores display choices shared by this copy's profiles.
package clientprefs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/fonts"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/relayouter/internal/datadir"
)

// Keep the file limited to the choices the desktop actually uses. In
// particular, never serialize a complete Magpie settings snapshot here.
type Display struct {
	Lang             string              `json:"lang"`
	Theme            string              `json:"theme"`
	Contrast         string              `json:"contrast,omitempty"`
	ReduceMotion     bool                `json:"reduceMotion,omitempty"`
	UIFont           *fonts.Face         `json:"uiFont,omitempty"`
	CodeFont         *fonts.Face         `json:"codeFont,omitempty"`
	OnTop            bool                `json:"onTop,omitempty"`
	OpenInTray       bool                `json:"openInTray,omitempty"`
	Tray             string              `json:"tray"`
	TrayUsageEvery   int                 `json:"trayUsageEvery"`
	TrayNoNumber     bool                `json:"trayNoNumber,omitempty"`
	TrayPace         bool                `json:"trayPace,omitempty"`
	TrayNoCost       bool                `json:"trayNoCost,omitempty"`
	TrayCurrency     string              `json:"trayCurrency,omitempty"`
	TrayUsages       []string            `json:"trayUsages"`
	TrayWindows      map[string][]string `json:"trayWindows"`
	PanelUsageHidden []string            `json:"panelUsageHidden"`
}

// FromSettings projects a legacy snapshot onto just the local choices.
func FromSettings(s *settings.Settings) *Display {
	p := &Display{
		Lang: s.Lang, Theme: s.Theme, Contrast: s.Contrast, ReduceMotion: s.ReduceMotion,
		UIFont: s.UIFont, CodeFont: s.CodeFont, OnTop: s.OnTop, OpenInTray: s.OpenInTray,
		Tray: s.Tray, TrayUsageEvery: s.TrayUsageEvery, TrayNoNumber: s.TrayNoNumber,
		TrayPace: s.TrayPace, TrayNoCost: s.TrayNoCost, TrayCurrency: s.TrayCurrency,
		TrayUsages: s.TrayUsages, TrayWindows: s.TrayWindows, PanelUsageHidden: s.PanelUsageHidden,
	}
	if !slices.Contains(settings.Langs, p.Lang) {
		p.Lang = "system"
	}
	// An explicit empty list was an unpin, even in a file with the alias.
	if p.TrayUsages == nil && s.TrayUsage != "" {
		p.TrayUsages = []string{s.TrayUsage}
	}
	return p
}

func (p *Display) validate() error {
	if p.Lang != "" && !slices.Contains(settings.Langs, p.Lang) || !slices.Contains(settings.Themes, p.Theme) ||
		p.Contrast != "" && p.Contrast != settings.ContrastNormal && p.Contrast != settings.ContrastMore ||
		!slices.Contains(settings.Trays, p.Tray) || !slices.Contains(settings.TrayEvery, p.TrayUsageEvery) ||
		p.TrayCurrency != "" && !slices.Contains(settings.TotalCurrencies, p.TrayCurrency) {
		return errors.New("外观或托盘选项无效")
	}
	return errors.Join(fonts.Validate(p.UIFont), fonts.Validate(p.CodeFont))
}

func path() (string, error) {
	dir, err := datadir.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "display.json"), nil
}

// Load is read-only. Callers checking an existing installation can
// distinguish a missing migration from a successful one.
func Load() (*Display, error) {
	name, err := path()
	if err != nil {
		return nil, err
	}
	p, err := read(name)
	if p != nil && p.Lang == "" {
		p.Lang = "system"
	}
	return p, err
}

func read(name string) (*Display, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	var p Display
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("无法读取本机外观和托盘偏好：%w", err)
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

func save(name string, p *Display) error {
	if p.Lang == "" {
		return errors.New("请选择界面语言")
	}
	if err := p.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return steady.WriteFile(name, append(data, '\n'), 0600)
}

// LoadOrMigrate imports even when window.json already exists. A failed
// read of either configuration must leave the migration retryable.
func LoadOrMigrate(legacyNight bool) (*Display, error) {
	name, err := path()
	if err != nil {
		return nil, err
	}
	if p, err := read(name); p != nil && p.Lang != "" || err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	unlock, held := filelock.Lock(name+".lock", filelock.Wait)
	if !held {
		return nil, errors.New("无法锁定本机外观和托盘偏好")
	}
	defer unlock()
	if p, err := read(name); err == nil {
		if p.Lang != "" {
			return p, nil
		}
		// Pre-0.2.0 profiles need only the language. A damaged Magpie
		// file must not disable an existing local profile.
		p.Lang = "system"
		if legacy, err := legacyDisplay(false); err == nil {
			p.Lang = legacy.Lang
		}
		return p, save(name, p)
	} else if !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	p, err := legacyDisplay(legacyNight)
	if err != nil {
		return nil, err
	}
	return p, save(name, p)
}

func legacyDisplay(night bool) (*Display, error) {
	// A partial file, null, or an empty file must not permanently turn a
	// failed first read into a new user's defaults.
	var legacy settings.Settings
	data, err := os.ReadFile(settings.Path())
	if err == nil {
		data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
		if len(data) == 0 || data[0] != '{' || json.Unmarshal(data, &legacy) != nil {
			return nil, errors.New("无法读取旧版外观和托盘偏好，请检查 Magpie 设置")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	p := FromSettings(&legacy)
	defaults := settings.Defaults()
	if p.Theme == "" {
		p.Theme = defaults.Theme
	}
	if night && p.Theme == "system" {
		p.Theme = "dark"
	}
	if p.Tray == "" {
		p.Tray = defaults.Tray
	}
	if p.TrayUsageEvery == 0 {
		p.TrayUsageEvery = defaults.TrayUsageEvery
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	return p, nil
}

// Edit re-reads under the same lock as migration, including for the pin
// button. A damaged or missing file cannot be replaced by a stale view.
func Edit(change func(*Display) error) error {
	name, err := path()
	if err != nil {
		return err
	}
	unlock, held := filelock.Lock(name+".lock", filelock.Wait)
	if !held {
		return errors.New("无法锁定本机外观和托盘偏好")
	}
	defer unlock()
	p, err := read(name)
	if err != nil {
		return err
	}
	if p.Lang == "" {
		p.Lang = "system"
	}
	if err := change(p); err != nil {
		return err
	}
	return save(name, p)
}
