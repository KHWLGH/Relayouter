// Package datadir selects the engine data directory before any settings
// are loaded. The desktop and helpers only use the committed selection.
package datadir

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/steady"
)

const Shared = "shared"

type Profile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type State struct {
	Active   string    `json:"active"`
	Pending  string    `json:"pending,omitempty"`
	Profiles []Profile `json:"profiles,omitempty"`
	root     string
}

func (s State) path() string                { return filepath.Join(s.root, "storage.json") }
func (s State) ProfilesDir() string         { return filepath.Join(s.root, "profiles") }
func (s State) profileDir(id string) string { return filepath.Join(s.ProfilesDir(), id) }

func (s State) Name(id string) string {
	if id == Shared && !Portable() {
		return "共用 Magpie 目录"
	}
	for _, p := range s.Profiles {
		if p.ID == id {
			return p.Name
		}
	}
	return ""
}

func (s State) Dir(id string) string {
	if id == Shared {
		if Portable() {
			return magpieSource
		}
		return installedDir()
	}
	dir := s.profileDir(id)
	if Portable() {
		return filepath.Join(dir, appdir.DataName)
	}
	return dir
}

func (s State) valid() bool {
	seen := make(map[string]bool)
	for _, p := range s.Profiles {
		if len(p.ID) != 16 || p.Name == "" || seen[p.ID] {
			return false
		}
		if _, err := hex.DecodeString(p.ID); err != nil {
			return false
		}
		seen[p.ID] = true
	}
	return s.Name(s.Active) != "" && (s.Pending == "" || s.Pending != s.Active && s.Name(s.Pending) != "")
}

func Read() (State, error) {
	dir, err := ConfigDir()
	if err != nil {
		return State{}, err
	}
	s := State{root: dir}
	b, err := steady.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		if !Portable() {
			s.Active = Shared
		}
		return s, nil
	}
	if err != nil {
		return State{}, err
	}
	if json.Unmarshal(b, &s) != nil || !s.valid() {
		return State{}, fmt.Errorf("数据目录记录损坏，请检查 %s", s.path())
	}
	return s, nil
}

func (s State) check(id string) error {
	if s.Name(id) == "" {
		return errors.New("找不到所选数据目录，请重新选择")
	}
	if id == Shared {
		return nil
	}
	dirs := []string{s.ProfilesDir(), s.profileDir(id)}
	if Portable() {
		dirs = append(dirs, s.Dir(id))
	}
	for _, dir := range dirs {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("请恢复独立数据目录后重试，无法打开 %s", dir)
		}
	}
	return nil
}

// change serializes the short commit with startup and rejects stale dialogs.
// File copies happen outside this lock so helpers can start during an import.
func (s State) change(next State) error {
	unlock, ok := filelock.Lock(s.path()+".lock", filelock.Wait)
	if !ok {
		return errors.New("无法锁定数据目录记录")
	}
	defer unlock()
	now, err := Read()
	if err != nil {
		return err
	}
	if now.root != s.root || now.Active != s.Active || now.Pending != s.Pending || !slices.Equal(now.Profiles, s.Profiles) {
		return errors.New("数据目录已变更，请重新打开面板")
	}
	if !next.valid() {
		return errors.New("数据目录记录无效")
	}
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	return steady.WriteFile(s.path(), append(b, '\n'), 0600)
}

// Only the desktop holding the single-instance lock may consume Pending.
// A running window and its indexer therefore keep using the same profile.
func Start(desktop bool) (string, error) {
	s, err := Read()
	if err != nil {
		return "", err
	}
	if !Portable() && !supportsProfiles && (s.Active != Shared || s.Pending != "") {
		return "", errors.New("请使用 build.ps1 构建 Relayouter 以加载独立数据目录")
	}
	notice := ""
	if desktop && s.Pending != "" {
		next := s
		next.Pending = ""
		if err := s.check(s.Pending); err != nil {
			notice = "切换失败，已继续使用原目录。" + err.Error()
		} else {
			next.Active = s.Pending
			notice = "已切换至" + s.Name(s.Pending)
		}
		if err := s.change(next); err != nil {
			return "", err
		}
		s = next
	} else if len(s.Profiles) == 0 && fresh(s) {
		// A helper and the desktop can race on the first launch.
		if err := s.create(context.Background(), "初始独立目录", true, nil); err != nil {
			existing, readErr := Read()
			if readErr != nil || existing.Active == "" || existing.Active == Shared {
				return "", err
			}
			s = existing
		} else if s, err = Read(); err != nil {
			return "", err
		}
	}
	if err := s.check(s.Active); err != nil {
		return "", err
	}
	if Portable() {
		return notice, selectPortable(s.Dir(s.Active))
	}
	dir := ""
	if s.Active != Shared {
		dir = s.Dir(s.Active)
	}
	selectDir(dir)
	return notice, nil
}

func fresh(s State) bool {
	if Portable() {
		return true
	}
	if !supportsProfiles || os.Getenv("XDG_CONFIG_HOME") != "" {
		return false
	}
	for _, p := range []string{s.path(), installedDir(), filepath.Join(s.root, "window.json"), filepath.Join(s.root, "display.json")} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return true
}

// Select schedules a switch. Selecting the running profile cancels it.
func (s State) Select(id string) error {
	if err := s.check(id); err != nil {
		return err
	}
	next := s
	next.Pending = id
	if id == s.Active {
		next.Pending = ""
	}
	return s.change(next)
}

func (s State) Create(ctx context.Context) error {
	return s.create(ctx, "空白目录 "+time.Now().Format("2006-01-02 15:04:05"), false, nil)
}

func (s State) create(ctx context.Context, name string, initial bool, fill func(string) error) error {
	if s.Pending != "" {
		return errors.New("请先完成或取消待处理的切换")
	}
	if err := os.MkdirAll(s.ProfilesDir(), 0700); err != nil {
		return err
	}
	info, err := os.Lstat(s.ProfilesDir())
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("独立数据目录不可用")
	}
	var key [8]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	p := Profile{ID: hex.EncodeToString(key[:]), Name: name}
	profile := s.profileDir(p.ID)
	if err := os.Mkdir(profile, 0700); err != nil {
		return err
	}
	// Only storage.json publishes this new, unique directory.
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(profile)
		}
	}()
	dir := s.Dir(p.ID)
	if Portable() {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	if fill != nil {
		if err := fill(dir); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	next := s
	next.Profiles = append(slices.Clone(s.Profiles), p)
	if initial {
		next.Active = p.ID
	} else {
		next.Pending = p.ID
	}
	if err := s.change(next); err != nil {
		return err
	}
	committed = true
	return nil
}
