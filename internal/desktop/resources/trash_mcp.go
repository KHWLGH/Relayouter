package resources

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/steady"
)

// Hold the same file lock as mcpauth until both the sign-ins and the catalog
// are committed. Release it before Sync, which can itself read sign-ins.
func (e *trashRecord) commitChange(lib *ResourceLibrary, next []byte, restore bool) (err error) {
	var previous, updated map[string]json.RawMessage
	path := filepath.Join(lib.dir, "mcp-signins.json")
	if slices.ContainsFunc(e.Parts, func(p trashPart) bool { return p.Kind == "MCP 服务" }) {
		unlock, held := filelock.Lock(path+".lock", filelock.Wait)
		if !held {
			return errors.New("MCP 登录记录正忙，请稍后重试")
		}
		defer unlock()
		previous, updated, err = e.signInChanges(path, restore)
		if err != nil {
			return err
		}
		e.Detached = true
	}
	dir := filepath.Join(trashDir(), e.ID)
	var restoring *trashRecord
	keepJournal := restore
	if restore {
		restoring = e
	} else {
		if _, err := e.store(); err != nil {
			return fmt.Errorf("无法写入本机回收站。%w", err)
		}
		defer func() {
			if err == nil || keepJournal {
				return
			}
			// A failed inverse move can leave the only copy of a folder here.
			if entries, readErr := os.ReadDir(dir); readErr == nil && len(entries) == 1 && entries[0].Name() == pendingFile {
				err = errors.Join(err, discardRecord(dir, pendingFile))
			}
		}()
	}
	moves, err := e.moves(dir, restore)
	if err != nil {
		return err
	}
	if restore {
		for name, data := range e.Icons {
			if err := restoreServerIcon(name, data); err != nil {
				return err
			}
		}
	}
	if updated != nil {
		if _, err := lib.current(); err != nil {
			return err
		}
		if err := writeSignIns(path, updated); err != nil {
			return err
		}
		defer func() {
			if err != nil {
				if undo := writeSignIns(path, previous); undo != nil {
					keepJournal = true
					err = errors.Join(err, errors.New("登录记录回滚失败，请从回收站恢复"), undo)
				}
			}
		}()
		// A crash recovery from .bak must not resurrect a recycled account.
		if !restore {
			if err := lastgood.Keep(path, validSignIns, 0600); err != nil {
				return err
			}
		}
	}
	return lib.commit(next, moves, restoring)
}

func validSignIns(data []byte) bool {
	var accounts map[string]*mcpauth.Record
	return json.Unmarshal(data, &accounts) == nil && accounts != nil
}

func writeSignIns(path string, entries map[string]json.RawMessage) error {
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	defer clear(data)
	if err := lastgood.Keep(path, validSignIns, 0600); err != nil {
		return err
	}
	target, err := edit.Target(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	return steady.WriteFile(target, append(data, '\n'), 0600)
}

func readSignIns(path string) (map[string]json.RawMessage, error) {
	current := map[string]json.RawMessage{}
	data, err := lastgood.Read(path, validSignIns)
	if err == nil {
		defer clear(data)
		if err := json.Unmarshal(data, &current); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("无法读取 MCP 登录记录，请先检查本机配置")
	}
	return current, nil
}

// Keep the complete serialized account, including inactive accounts and
// fields from newer Magpie builds. Get only returns the active account.
func (e *trashRecord) signInChanges(path string, restore bool) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	current, err := readSignIns(path)
	if err != nil {
		return nil, nil, err
	}
	next := maps.Clone(current)
	changed := false
	for i := range e.Parts {
		p := &e.Parts[i]
		if p.Kind != "MCP 服务" {
			continue
		}
		var s library.Server
		if err := json.Unmarshal(p.Definition, &s); err != nil {
			return nil, nil, err
		}
		if restore {
			if len(p.SignIn) == 0 {
				continue
			}
			if existing := next[p.Key]; existing != nil {
				a, _ := json.Marshal(existing)
				b, _ := json.Marshal(p.SignIn)
				if bytes.Equal(a, b) {
					continue // retry after an interrupted write
				}
				return nil, nil, fmt.Errorf("「%s」已有其他登录，请先处理同名账号", p.Key)
			}
			next[p.Key] = p.SignIn
			changed = true
			continue
		}
		if err := e.captureServerIcon(s.OwnIcon); err != nil {
			return nil, nil, err
		}
		var account struct{ URL string }
		if raw := next[p.Key]; s.URL != "" && raw != nil && json.Unmarshal(raw, &account) == nil && account.URL == s.URL {
			p.SignIn = raw
			delete(next, p.Key)
			changed = true
		}
	}
	if !changed {
		next = nil
	}
	return current, next, nil
}

// Old recycle records predate detached logins. Only retire an orphan
// when every account demonstrably predates removal at that same URL.
func (lib *ResourceLibrary) purgeLegacySignIns(e *trashRecord) error {
	path := filepath.Join(lib.dir, "mcp-signins.json")
	unlock, held := filelock.Lock(path+".lock", filelock.Wait)
	if !held {
		return errors.New("MCP 登录记录正忙，请稍后重试")
	}
	defer unlock()
	raw, err := lib.current()
	if err != nil {
		return err
	}
	saved, err := decodeLibrary(raw)
	if err != nil {
		return err
	}
	current, err := readSignIns(path)
	if err != nil {
		return err
	}
	before := len(current)
	for _, p := range e.Parts {
		if p.Kind != "MCP 服务" || current[p.Key] == nil || slices.ContainsFunc(saved.MCP, func(s *library.Server) bool { return s.Name == p.Key }) {
			continue
		}
		var server library.Server
		var account mcpauth.Record
		if json.Unmarshal(p.Definition, &server) != nil || server.URL == "" || json.Unmarshal(current[p.Key], &account) != nil {
			continue
		}
		newer := func(r *mcpauth.Record) bool {
			return r == nil || r.URL != server.URL || r.At <= 0 || r.At >= e.Removed.UnixMilli()
		}
		if !newer(&account) && !slices.ContainsFunc(account.Spare, newer) {
			delete(current, p.Key)
		}
	}
	if len(current) == before {
		return nil
	}
	if _, err := lib.current(); err != nil {
		return err
	}
	if err := writeSignIns(path, current); err != nil {
		return err
	}
	return lastgood.Keep(path, validSignIns, 0600)
}

func checkedIcon(name string, data []byte) bool {
	sum := sha256.Sum256(data)
	ext := filepath.Ext(name)
	return len(data) > 0 && len(data) <= library.MaxServerIcon && (ext == ".png" || ext == ".svg") && name == fmt.Sprintf("%x%s", sum[:8], ext)
}

func (e *trashRecord) captureServerIcon(name string) error {
	if name == "" || e.Icons[name] != nil {
		return nil
	}
	path, _ := library.ServerIconFile(name)
	if path == "" {
		return nil // an older definition can already be missing its icon
	}
	if err := plainDir(filepath.Dir(path), false); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || edit.IsHardLink(path) || info.Size() > library.MaxServerIcon {
		return errors.New("服务图标文件已更改，请检查后重试")
	}
	data, err := os.ReadFile(path)
	if err != nil || !checkedIcon(name, data) {
		return errors.New("服务图标与原内容不符，请先更换或移除图标")
	}
	if e.Icons == nil {
		e.Icons = map[string][]byte{}
	}
	e.Icons[name] = data
	return nil
}

// Icons are content-addressed and can have other owners. Never move the
// active file into the trash or overwrite a competing file on restore.
func restoreServerIcon(name string, data []byte) error {
	if !checkedIcon(name, data) {
		return errors.New("回收站中的服务图标无效")
	}
	dir := library.ServerIconDir()
	if err := plainDir(dir, true); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if info, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) && !edit.IsHardLink(path) {
			if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
				return nil
			}
		}
		return errors.New("本机存在同名的其他图标，无法恢复")
	}
	f, err := os.CreateTemp(dir, ".restore-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return moveExclusive(f.Name(), path)
}
