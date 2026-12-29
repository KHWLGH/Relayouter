package resources

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Paths are relative to the library and derived only from resource IDs.
// A symlink or junction is moved as an entry, never walked or copied.
type trashFile struct {
	Rel       string
	Present   bool
	Link      string
	Directory bool
	Identity  [3]uint32
}

func simpleName(s string) bool {
	return filepath.IsLocal(s) && !strings.ContainsAny(s, "/\\:*?\"<>|") && strings.IndexFunc(s, unicode.IsControl) < 0 && !strings.HasPrefix(s, ".") &&
		!strings.HasSuffix(s, ".") && strings.TrimSpace(s) == s
}

func isLink(fi fs.FileInfo) bool {
	return fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

func linkedSkill(name string) bool {
	if !simpleName(name) {
		return false
	}
	fi, err := os.Lstat(library.SkillPath(name))
	return err == nil && isLink(fi)
}

// Reject redirected storage parents. Only a resource itself may be a link.
func plainDir(path string, create bool) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && create {
		if err = os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		fi, err = os.Lstat(path)
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() || isLink(fi) {
		return errors.New("资源存储目录被替换或指向了其他位置")
	}
	return nil
}

func (e *trashRecord) planFiles() error {
	for _, part := range e.Parts {
		name := part.Key
		switch part.Kind {
		case "技能", "指令集", "子 Agent", "插件":
			if !simpleName(name) {
				return errors.New("资源文件名无效")
			}
		default:
			continue
		}
		var meta struct {
			File, Bundle string
			Subs         []string
		}
		if err := json.Unmarshal(part.Definition, &meta); err != nil {
			return err
		}
		switch part.Kind {
		case "技能":
			e.Files = append(e.Files, trashFile{Rel: filepath.Join("skills", name), Directory: true})
		case "插件":
			e.Files = append(e.Files, trashFile{Rel: filepath.Join("plugins", name), Directory: true})
		case "指令集":
			if meta.File == "" {
				e.Files = append(e.Files, trashFile{Rel: filepath.Join("instruction-sets", name+".md")})
			}
			for _, sub := range meta.Subs {
				if sub == "." || !fs.ValidPath(sub) || !filepath.IsLocal(sub) || strings.ContainsAny(sub, "\\:") {
					return errors.New("指令集包含无效子规则路径")
				}
			}
			e.Files = append(e.Files, trashFile{Rel: filepath.Join("instruction-sets", name), Directory: true})
		case "子 Agent":
			if meta.Bundle == "" && meta.File == "" {
				e.Files = append(e.Files, trashFile{Rel: filepath.Join("subagents", name+".md")})
			}
		}
	}
	return nil
}

func (e *trashRecord) inspectFiles() error {
	if err := e.planFiles(); err != nil {
		return err
	}
	if len(e.Files) == 0 {
		return nil
	}
	if err := plainDir(library.Dir(), false); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for i := range e.Files {
		f := &e.Files[i]
		path := filepath.Join(library.Dir(), f.Rel)
		if err := plainDir(filepath.Dir(path), false); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fi, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		f.Present = true
		f.Identity, err = entryID(path)
		if err != nil {
			return err
		}
		if isLink(fi) {
			f.Link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		} else if fi.IsDir() != f.Directory {
			return errors.New("资源路径已被其他文件或目录占用")
		}
		if filepath.Dir(f.Rel) == "subagents" {
			var s library.Subagent
			if err := json.Unmarshal(e.Parts[0].Definition, &s); err != nil {
				return err
			}
			if f.Link != "" || edit.IsHardLink(path) {
				return errors.New("子 Agent 文件由外部链接管理，请先解除链接")
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if fmt.Sprintf("%x", sha256.Sum256(b)) != s.FileHash {
				return errors.New("子 Agent 文件有外部更改，请先同步分配")
			}
		}
	}
	return nil
}

func (e *trashRecord) checkRestoreFiles() error {
	expected := &trashRecord{Parts: e.Parts}
	if err := expected.planFiles(); err != nil {
		return err
	}
	if !slices.EqualFunc(expected.Files, e.Files, func(a, b trashFile) bool { return a.Rel == b.Rel && a.Directory == b.Directory }) {
		return errors.New("回收站文件清单无效")
	}
	for _, p := range e.Parts {
		if p.Kind != "指令集" && p.Kind != "子 Agent" {
			continue
		}
		var meta struct{ File string }
		if err := json.Unmarshal(p.Definition, &meta); err != nil {
			return err
		}
		if meta.File != "" {
			if fi, err := os.Stat(meta.File); err != nil || !fi.Mode().IsRegular() {
				return errors.New("原外部文件不可用，请先恢复该文件")
			}
		}
	}
	return nil
}

// Resolve relative links only after the entire bundle is back in its
// original location. A missing target rolls every move back to the trash.
func (e *trashRecord) checkLinks() error {
	for _, f := range e.Files {
		if f.Link == "" {
			continue
		}
		fi, err := os.Stat(filepath.Join(library.Dir(), f.Rel))
		if err != nil || fi.IsDir() != f.Directory {
			return errors.New("原链接目标不可用，请先恢复外部文件或目录")
		}
	}
	return nil
}

type fileMove struct{ from, to string }

func (e *trashRecord) moves(dir string, restore bool) ([]fileMove, error) {
	if restore {
		if err := e.checkRestoreFiles(); err != nil {
			return nil, err
		}
	}
	var moves []fileMove
	for i, f := range e.Files {
		active := filepath.Join(library.Dir(), f.Rel)
		for _, parent := range []string{library.Dir(), filepath.Dir(active)} {
			if err := plainDir(parent, restore && f.Present); err != nil && !(errors.Is(err, os.ErrNotExist) && !f.Present) {
				return nil, err
			}
		}
		from, to := active, filepath.Join(dir, fmt.Sprintf("file-%d", i))
		if restore {
			from, to = to, from
		}
		_, targetErr := os.Lstat(to)
		fi, err := os.Lstat(from)
		if restore && f.Present && errors.Is(err, os.ErrNotExist) && targetErr == nil {
			// A previous move can have finished before the catalog commit.
			// Accept only the original object, never a new file by that name.
			if id, idErr := entryID(to); idErr == nil && id == f.Identity && id != [3]uint32{} {
				continue
			}
		}
		if !errors.Is(targetErr, os.ErrNotExist) {
			return nil, fmt.Errorf("目标路径已存在或无法访问。%s", f.Rel)
		}
		if !f.Present && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("原文件不可用。%s", f.Rel)
		}
		if !f.Present || isLink(fi) != (f.Link != "") || f.Link == "" && fi.IsDir() != f.Directory {
			return nil, core.ErrChanged
		}
		if id, err := entryID(from); err != nil || id != f.Identity {
			return nil, core.ErrChanged
		}
		if f.Link != "" {
			if target, err := os.Readlink(from); err != nil || target != f.Link {
				return nil, errors.New("资源链接已更改")
			}
		}
		moves = append(moves, fileMove{from, to})
	}
	return moves, nil
}

// Undo only moves made by this invocation. A file created meanwhile is
// never overwritten. Keep the journal if an inverse move fails.
func moveAndSave(moves []fileMove, save func() error) (err error) {
	done := 0
	defer func() {
		if err == nil {
			return
		}
		for i := done - 1; i >= 0; i-- {
			m := moves[i]
			if moveErr := moveExclusive(m.to, m.from); moveErr != nil {
				err = errors.Join(err, fmt.Errorf("文件回退失败，已保留回收站记录。%w", moveErr))
			}
		}
	}()
	for _, m := range moves {
		if err = moveExclusive(m.from, m.to); err != nil {
			return fmt.Errorf("移动资源文件失败。%w", err)
		}
		done++
	}
	return save()
}
