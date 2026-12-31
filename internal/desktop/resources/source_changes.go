package resources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type sourceStamp struct {
	Size     int64  `json:"size,omitempty"`
	Modified int64  `json:"modified,omitempty"`
	State    string `json:"state"`
	Digest   string `json:"digest,omitempty"`
}

type watchedSource struct {
	path, label string
	stamp       sourceStamp
	external    bool
}

type sourceChanges struct {
	catalog bool
	files   []watchedSource
}

// For an unannotated local skill, parse the bounded header from the same
// stream we hash. Never use a linked file as a description.
func sourceStatus(path string, content bool, note *string) sourceStamp {
	stat, err := os.Lstat(path)
	if err == nil && isLink(stat) {
		note = nil
		stat, err = os.Stat(path)
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return sourceStamp{State: "文件缺失"}
	case err != nil || !stat.Mode().IsRegular():
		return sourceStamp{State: "无法读取"}
	}
	stamp := sourceStamp{Size: stat.Size(), Modified: stat.ModTime().UnixNano(), State: "已修改"}
	if !content {
		return stamp
	}
	file, err := os.Open(path)
	if err != nil {
		return sourceStamp{State: "无法读取"}
	}
	defer file.Close()
	hash := sha256.New()
	var header []byte
	if note != nil {
		header = make([]byte, min(stat.Size(), 64<<10))
		if _, err := io.ReadFull(file, header); err != nil {
			return sourceStamp{State: "无法读取"}
		}
		hash.Write(header)
	}
	if remaining := stat.Size() - int64(len(header)); remaining > 0 {
		if n, err := io.Copy(hash, file); err != nil || n != remaining {
			return sourceStamp{State: "无法读取"}
		}
	}
	if note != nil {
		*note = skillDescription(header)
	}
	stamp.Digest = hex.EncodeToString(hash.Sum(nil))
	return stamp
}

func instructionPath(id string) string {
	if id == "default" {
		return filepath.Join(library.Dir(), "instructions.md")
	}
	return filepath.Join(library.Dir(), "instruction-sets", id+".md")
}

func catalogSources(saved *library.Library) []watchedSource {
	root := library.Dir()
	var sources []watchedSource
	add := func(source watchedSource) {
		if filepath.IsAbs(source.path) {
			source.path = filepath.Clean(source.path)
			sources = append(sources, source)
		}
	}
	for _, s := range saved.Instructions.Sets {
		if !simpleName(s.ID) {
			continue
		}
		name := widgets.Fallback(s.Name, "默认指令集")
		path := s.File
		if path == "" {
			path = instructionPath(s.ID)
		}
		add(watchedSource{path: path, label: "指令集「" + name + "」", external: s.File != ""})
		for _, sub := range s.Subs {
			if filepath.IsLocal(sub) {
				add(watchedSource{path: filepath.Join(root, "instruction-sets", s.ID, sub), label: "「" + name + "」的子规则「" + sub + "」"})
			}
		}
	}
	for _, s := range saved.Subagents {
		if s.Bundle != "" || !simpleName(s.Name) {
			continue
		}
		source := watchedSource{path: subagentPath(s), label: "子 Agent「" + s.Name + "」", external: s.File != ""}
		// Older libraries can already identify the last subagent file
		// Magpie wrote or imported, even before our first observation.
		if validSourceHash(s.FileHash) {
			source.stamp.Digest = s.FileHash
		}
		add(source)
	}
	for _, s := range saved.Skills {
		if simpleName(s.Name) {
			add(watchedSource{path: skillSourcePath(s.Name), label: "技能「" + s.Name + "」"})
		}
	}
	return sources
}

func subagentPath(s *library.Subagent) string {
	if s.File != "" {
		return s.File
	}
	return filepath.Join(library.Dir(), "subagents", s.Name+".md")
}

func skillSourcePath(name string) string {
	return filepath.Join(library.SkillPath(name), "SKILL.md")
}

func (changes *sourceChanges) compare(source watchedSource, now sourceStamp) {
	if now != source.stamp || now.State == "无法读取" || source.external && now.State == "文件缺失" {
		source.stamp = now
		changes.files = append(changes.files, source)
	}
}

func (lib *ResourceLibrary) sourceChanges(ctx context.Context) (*sourceChanges, error) {
	return lib.scanSources(ctx, true)
}

func (lib *ResourceLibrary) scanSources(ctx context.Context, content bool) (*sourceChanges, error) {
	data, err := libraryBytes()
	if err != nil {
		return nil, err
	}
	changes := &sourceChanges{catalog: settings.Dir() != lib.dir || sha256.Sum256(data) != lib.revision}
	if !changes.catalog {
		for _, source := range lib.sources {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			now := sourceStatus(source.path, content, nil)
			if !content {
				source.stamp.Digest = ""
			}
			changes.compare(source, now)
		}
	}
	return changes, ctx.Err()
}

func (d *Library) CheckResourceChanges() {
	lib := d.Shelf.Data
	if lib == nil || d.Saving || d.Shelf.Busy || lib.changes.Busy || d.Section != "Library" || d.Sub == trashKind {
		return
	}
	// Poll metadata on short refresh intervals. Recheck contents on slower
	// intervals and while a change is visible, so a fast poll cannot hide it.
	full := time.Since(lib.lastDigest) >= 30*time.Second || lib.changes.Data != nil && len(lib.changes.Data.files) > 0
	if full {
		lib.lastDigest = time.Now()
	}
	core.LoadData(d.Runtime, &lib.changes, true, func(ctx context.Context) (*sourceChanges, error) {
		return lib.scanSources(ctx, full)
	})
}

func (d *Library) changeNotice(c *ui.Context, lib *ResourceLibrary) {
	if lib.changes.Issue != "" {
		widgets.LinkRow(c, "无法核对资源文件", "重新检查", d.CheckResourceChanges)
		return
	}
	change := lib.changes.Data
	if change != nil && change.catalog {
		widgets.LinkRow(c, "资源库配置有变化", "重新加载", d.reloadCatalog)
		return
	}
	if lib.sourceIssue != "" {
		widgets.LinkRow(c, lib.sourceIssue, "查看并同步", d.SyncLibrary)
		return
	}
	if change != nil && len(change.files) > 0 {
		widgets.LinkRow(c, fmt.Sprintf("%d 个资源文件有变化", len(change.files)), "查看并同步", d.SyncLibrary)
		return
	}
	if len(d.lastBackground.issues) > 0 {
		widgets.LinkRow(c, "上次后台同步遇到问题", "查看详情", func() {
			d.Host.PromptSheet(&core.Sheet{Title: "后台同步", Body: func(c *ui.Context) {
				d.backgroundStatus(c)
				widgets.LinkRow(c, "同步分配", "查看当前范围和文件变化", d.SyncLibrary)
			}})
		})
	}
}

func (d *Library) reloadCatalog() {
	d.selection = nil
	core.LoadData(d.Runtime, &d.Shelf, true, ReadLibrary)
}

func (lib *ResourceLibrary) checkSyncSources(ctx context.Context, reviewed *sourceChanges) error {
	current, err := lib.sourceChanges(ctx)
	if err != nil {
		return err
	}
	if current.catalog {
		return core.ErrChanged
	}
	if reviewed == nil {
		reviewed = &sourceChanges{}
	}
	if !slices.Equal(reviewed.files, current.files) {
		return errors.New("文件在确认前有变化，请点击「重新检查」核对")
	}
	for _, source := range current.files {
		if source.stamp.State != "已修改" {
			return fmt.Errorf("%s的来源%s，请检查来源后重新加载", source.label, source.stamp.State)
		}
	}
	return ctx.Err()
}
