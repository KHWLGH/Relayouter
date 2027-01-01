package resources

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Magpie prunes its own backups. Keep the undo journal outside both the
// backup rotation and the directories scanned for new skills and plugins.
const (
	recordFile  = "resource.bin"
	pendingFile = "pending.bin"
	purgingFile = "purging.bin"
)

var trashMu sync.Mutex

type trashInfo struct {
	ID, Kind string
	Removed  time.Time
	Hash     [32]byte
	Parts    int
	Purging  bool
	Pending  bool
}

func trashDir() string {
	return filepath.Join(settings.Dir(), "relayouter-resource-trash")
}

func validID(id string) bool {
	return len(id) >= 26 && len(id) <= 64 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func (e *trashRecord) store() (string, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	defer clear(b)
	sealed, err := protectRecord(b, e.ID, true)
	if err != nil {
		return "", err
	}
	if err := plainDir(trashDir(), true); err != nil {
		return "", err
	}
	dir := filepath.Join(trashDir(), e.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	if err := edit.WritePrivate(filepath.Join(dir, pendingFile), sealed); err != nil {
		_ = os.Remove(dir)
		return "", err
	}
	return dir, nil
}

func loadRecord(id string) (*trashRecord, [32]byte, error) {
	var hash [32]byte
	if !validID(id) {
		return nil, hash, core.ErrChanged
	}
	dir := filepath.Join(trashDir(), id)
	for _, parent := range []string{trashDir(), dir} {
		if err := plainDir(parent, false); err != nil {
			return nil, hash, err
		}
	}
	var path string
	for _, name := range []string{recordFile, pendingFile, purgingFile} {
		path = filepath.Join(dir, name)
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() || edit.IsHardLink(path) {
		return nil, hash, core.ErrChanged
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, hash, err
	}
	data, err := protectRecord(sealed, id, false)
	if err != nil {
		return nil, hash, err
	}
	defer clear(data)
	var e trashRecord
	if err := json.Unmarshal(data, &e); err != nil || e.ID != id || len(e.Parts) == 0 || e.Removed.IsZero() {
		return nil, hash, errors.New("回收站记录已损坏")
	}
	e.filename = filepath.Base(path)
	return &e, sha256.Sum256(sealed), nil
}

// Only this display projection is retained in the UI or used for searches.
// In particular, never use a command, URL, prompt or value as a row note.
func (e *trashRecord) row(hash [32]byte) (Resource, error) {
	info := &trashInfo{ID: e.ID, Kind: e.Parts[0].Kind, Removed: e.Removed, Hash: hash, Parts: len(e.Parts), Purging: e.filename == purgingFile}
	r := Resource{Note: info.Kind, trash: info}
	if info.Kind == "插件" {
		r.bundleKind = e.BundleKind
		if !isBundleKind(r.bundleKind) {
			// Older recycle records stored only the Magpie definition. Its
			// first file is the package folder, moved with its manifests.
			var p library.Plugin
			if err := json.Unmarshal(e.Parts[0].Definition, &p); err != nil {
				return Resource{}, err
			}
			r.bundleKind = bundleFormat(filepath.Join(trashDir(), e.ID, "file-0"), len(p.Extensions), len(p.Commands))
		}
		r.Note = r.bundleKind
	}
	for i, p := range e.Parts {
		var header struct {
			Name, File, Bundle               string
			Agents, Paused, Subs             []string
			Off, Hidden, OffHere, On, Picked bool
		}
		if err := json.Unmarshal(p.Definition, &header); err != nil {
			return Resource{}, err
		}
		if i == 0 {
			r.Name = header.Name
			r.bundle = header.Bundle
			r.disabled = header.Off || header.Hidden || header.OffHere || p.Kind == "指令集" && !header.On
			r.subRules = len(header.Subs)
			r.external = header.File != ""
		}
		if p.Kind == "指令集" && !header.Picked && len(header.Agents) == 0 {
			header.Agents = p.Inherited
		}
		r.Agents = append(r.Agents, header.Agents...)
		r.Agents = append(r.Agents, header.Paused...)
		r.projects = append(r.projects, p.Projects...)
	}
	slices.Sort(r.Agents)
	r.Agents = slices.Compact(r.Agents)
	r.external = r.external || slices.ContainsFunc(e.Files, func(f trashFile) bool { return f.Link != "" })
	return r, nil
}

func (lib *ResourceLibrary) readTrash(ctx context.Context) {
	if err := plainDir(trashDir(), false); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			lib.trashError = "无法访问本机回收站"
		}
		return
	}
	dirs, err := os.ReadDir(trashDir())
	if err != nil {
		lib.trashError = "无法读取本机回收站"
		return
	}
	var rows []Resource
	for _, dir := range dirs {
		if ctx.Err() != nil {
			return
		}
		if !dir.IsDir() || !validID(dir.Name()) {
			continue
		}
		e, hash, err := loadRecord(dir.Name())
		if err != nil {
			lib.trashError = "部分记录无法读取，请检查本机回收站和 Windows 用户"
			continue
		}
		r, err := e.row(hash)
		if err != nil {
			lib.trashError = "部分回收站记录已损坏"
			continue
		}
		r.trash.Pending = e.filename == pendingFile && e.Before == lib.revision
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b Resource) int { return b.trash.Removed.Compare(a.trash.Removed) })
	lib.Categories[trashKind] = rows
}

func (lib *ResourceLibrary) current() ([]byte, error) {
	if settings.Dir() != lib.dir {
		return nil, core.ErrChanged
	}
	data, err := libraryBytes()
	if err != nil {
		return nil, err
	}
	if sha256.Sum256(data) != lib.revision {
		return nil, core.ErrChanged
	}
	return data, nil
}

func (lib *ResourceLibrary) record(r Resource) (*trashRecord, error) {
	if r.trash == nil || settings.Dir() != lib.dir {
		return nil, core.ErrChanged
	}
	e, hash, err := loadRecord(r.trash.ID)
	if err != nil {
		return nil, err
	}
	if hash != r.trash.Hash {
		return nil, core.ErrChanged
	}
	entries, err := os.ReadDir(filepath.Join(trashDir(), e.ID))
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{e.filename: true}
	for i, f := range e.Files {
		allowed[fmt.Sprintf("file-%d", i)] = f.Present
	}
	for _, item := range entries {
		if !allowed[item.Name()] {
			return nil, errors.New("回收目录中存在清单外文件，请先检查目录")
		}
	}
	for i, f := range e.Files {
		if !f.Present {
			continue
		}
		id, err := entryID(filepath.Join(trashDir(), e.ID, fmt.Sprintf("file-%d", i)))
		if !errors.Is(err, os.ErrNotExist) && (err != nil || id != f.Identity) {
			return nil, errors.New("回收文件已被替换或无法读取")
		}
	}
	return e, nil
}

// A resource's folder, the definition and all its project assignments
// share one commit point. Do not rewind a successful commit if a later
// Agent write fails: Magpie's Applied ledger is what retries reconcile.
func (lib *ResourceLibrary) commit(data []byte, moves []fileMove, restoring *trashRecord) error {
	path := filepath.Join(lib.dir, "library.json")
	if edit.IsLink(path) || edit.IsHardLink(path) {
		return errors.New("资源库配置为链接，无法安全地原子更新")
	}
	return moveAndSave(moves, func() error {
		if restoring != nil {
			if err := restoring.checkLinks(); err != nil {
				return err
			}
		}
		if _, err := lib.current(); err != nil {
			return err
		}
		return edit.WritePrivate(path, data)
	})
}

func discardRecord(dir, record string) error {
	if err := os.Remove(filepath.Join(dir, record)); err != nil {
		return err
	}
	return os.Remove(dir)
}

func (lib *ResourceLibrary) remove(kind string, r Resource) error {
	trashMu.Lock()
	defer trashMu.Unlock()
	if kind == "项目" {
		if _, err := lib.current(); err != nil {
			return err
		}
		return libraryResult(library.RemoveProject(r.Note, true))
	}
	cursor := &ResourceLibrary{dir: lib.dir, revision: lib.revision}
	err := cursor.recycleOne(kind, r)
	var issue committedIssue
	if err == nil || errors.As(err, &issue) {
		if syncErr := syncCommitted(kind, "已移入回收站"); syncErr != nil {
			return syncErr
		}
	}
	return err
}

// Called with trashMu held on a private cursor. Advance to exactly the
// bytes we wrote, never a competing writer's version between two items.
func (lib *ResourceLibrary) recycleOne(kind string, r Resource) error {
	raw, err := lib.current()
	if err != nil {
		return err
	}
	saved, err := decodeLibrary(raw)
	if err != nil {
		return err
	}
	e := &trashRecord{ID: rand.Text(), Removed: time.Now(), Before: lib.revision, BundleKind: r.bundleKind, Parts: selectedParts(saved, kind, r)}
	next, err := e.apply(saved, raw, false, true)
	if err != nil {
		return err
	}
	if err := e.inspectFiles(); err != nil {
		return err
	}
	dir := filepath.Join(trashDir(), e.ID)
	if err := e.commitChange(lib, next, false); err != nil {
		return err
	}
	lib.revision = sha256.Sum256(next)
	if err := moveExclusive(filepath.Join(dir, pendingFile), filepath.Join(dir, recordFile)); err != nil {
		return committedIssue("资源已移入回收站，记录仍处于待确认状态，可恢复")
	}
	return nil
}

func (lib *ResourceLibrary) restore(r Resource, withProjects bool) error {
	trashMu.Lock()
	defer trashMu.Unlock()
	cursor := &ResourceLibrary{dir: lib.dir, revision: lib.revision}
	e, err := cursor.restoreOne(r, withProjects)
	if err != nil {
		return err
	}
	syncErr := syncCommitted(e.Parts[0].Kind, "已恢复")
	if err := cursor.finishRestore(r, e); err != nil {
		return err
	}
	return syncErr
}

// Like recycleOne, this works on a private revision cursor with trashMu held.
// Sync only after the last commit so Magpie can reconcile all assignments once.
func (lib *ResourceLibrary) restoreOne(r Resource, withProjects bool) (*trashRecord, error) {
	raw, err := lib.current()
	if err != nil {
		return nil, err
	}
	e, err := lib.record(r)
	if err != nil {
		return nil, err
	}
	if e.filename == purgingFile {
		return nil, errors.New("彻底删除已开始，部分文件可能已清理，请继续彻底删除")
	}
	saved, err := decodeLibrary(raw)
	if err != nil {
		return nil, err
	}
	next := raw
	// An interrupted removal may have moved only some files and left the
	// original catalog intact. Only that exact revision can skip insertion.
	if e.filename != pendingFile || e.Before != lib.revision {
		next, err = e.apply(saved, raw, true, withProjects)
		if err != nil {
			return nil, err
		}
	}
	if err := e.commitChange(lib, next, true); err != nil {
		return nil, err
	}
	lib.revision = sha256.Sum256(next)
	return e, nil
}

func (lib *ResourceLibrary) finishRestore(r Resource, e *trashRecord) error {
	// Native sync can withdraw a service whose providing plugin or remote
	// hub is gone. In that case keep its only recoverable definition.
	if e.Parts[0].Kind == "MCP 服务" {
		if _, err := storedServer(e.Parts[0].Key); err != nil {
			return committedIssue("同步后未找到该服务，已保留回收站记录。请检查关联插件或远程服务")
		}
	}
	current, err := lib.record(r)
	if err != nil || current.filename != e.filename {
		return committedIssue("资源已恢复，回收站记录发生变化，已保留")
	}
	if err := discardRecord(filepath.Join(trashDir(), e.ID), e.filename); err != nil {
		return committedIssue("资源已恢复，回收站记录清理失败")
	}
	return nil
}

func (lib *ResourceLibrary) purge(r Resource) error {
	trashMu.Lock()
	defer trashMu.Unlock()
	e, err := lib.record(r)
	if err != nil {
		return err
	}
	dir := filepath.Join(trashDir(), e.ID)
	// Persist the intent before deleting the first file. If the operation is
	// interrupted, a retry may finish it but never restore a partial folder.
	if e.filename == pendingFile && e.Before == lib.revision {
		return errors.New("移入回收站的操作尚未完成，请先恢复原文件")
	}
	if e.filename != purgingFile {
		if err := moveExclusive(filepath.Join(dir, e.filename), filepath.Join(dir, purgingFile)); err != nil {
			return err
		}
	}
	if !e.Detached && slices.ContainsFunc(e.Parts, func(p trashPart) bool { return p.Kind == "MCP 服务" }) {
		if err := lib.purgeLegacySignIns(e); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	for i, f := range e.Files {
		if !f.Present {
			continue
		}
		name := fmt.Sprintf("file-%d", i)
		if err := root.RemoveAll(name); err != nil {
			root.Close()
			return fmt.Errorf("清理未完成，可重试彻底删除。%w", err)
		}
	}
	// A Windows Root holds the directory open against removal.
	if err := root.Close(); err != nil {
		return err
	}
	return discardRecord(dir, purgingFile)
}
