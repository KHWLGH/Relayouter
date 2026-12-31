package resources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Keep the review independent of library.json. Magpie rewrites its assignment
// ledger even for unrelated changes. Neither paths nor labels belong here.
const sourceBaselineFile = "relayouter-resource-sources-v1.json"

type sourceBaseline map[string]sourceStamp

func sourceKey(path string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(path))))
	return hex.EncodeToString(sum[:])
}

func validSourceHash(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func readSourceBaseline(dir string) (sourceBaseline, error) {
	data, err := os.ReadFile(filepath.Join(dir, sourceBaselineFile))
	if errors.Is(err, os.ErrNotExist) {
		return sourceBaseline{}, nil
	}
	if err != nil {
		return nil, errors.New("无法读取资源文件核对记录")
	}
	invalid := errors.New("资源文件核对记录损坏")
	var saved sourceBaseline
	// An empty object is a valid baseline after the last source is removed.
	// JSON null cannot hold newly observed entries.
	if json.Unmarshal(edit.TrimBOM(data), &saved) != nil || saved == nil {
		return nil, invalid
	}
	for key, stamp := range saved {
		if !validSourceHash(key) {
			return nil, invalid
		}
		switch stamp.State {
		case "已修改":
			if !validSourceHash(stamp.Digest) {
				return nil, invalid
			}
		case "文件缺失", "无法读取":
			if stamp.Digest != "" {
				return nil, invalid
			}
		default:
			return nil, invalid
		}
	}
	return saved, nil
}

func (b sourceBaseline) write(dir string) error {
	if settings.Dir() != dir {
		return core.ErrChanged
	}
	if b == nil {
		b = sourceBaseline{}
	}
	path := filepath.Join(dir, sourceBaselineFile)
	data, err := json.Marshal(b)
	if err != nil || edit.IsLink(path) || edit.IsHardLink(path) || edit.WritePrivate(path, data) != nil {
		return errors.New("无法保存资源文件核对记录")
	}
	return nil
}

// Called under trashMu for both the first background tick and UI loads.
// Only new paths get an initial stamp. Reloading must carry an older stamp
// forward until that exact file is saved or the preview is confirmed.
func (lib *ResourceLibrary) watchSources(ctx context.Context, saved *library.Library, background bool) error {
	previous, err := readSourceBaseline(lib.dir)
	if err != nil {
		if background {
			return err
		}
		// Keep the catalog usable. A manual sync can rebuild the record
		// only after all readable files have been shown and rechecked.
		lib.sourceIssue = core.ErrorText(err)
	}
	notes := make(map[string]*string)
	for i := range lib.Categories["技能"] {
		row := &lib.Categories["技能"][i]
		if row.Note == "" && !row.external && simpleName(row.Name) {
			notes[skillSourcePath(row.Name)] = &row.Note
		}
	}
	normalizeSets(&saved.Instructions)
	lib.sources = catalogSources(saved)
	next := make(sourceBaseline, len(lib.sources))
	changes := &sourceChanges{}
	for i, source := range lib.sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Do not probe UNC paths (including sleeping WSL distributions)
		// or let a partial scan authorize a whole-library sync.
		if background && len(filepath.VolumeName(source.path)) != 2 {
			return errors.New("资源库包含网络路径，请在资源库中手动核对并同步")
		}
		now := sourceStatus(source.path, true, notes[source.path])
		key := sourceKey(source.path)
		base, known := previous[key]
		switch {
		case previous == nil && now.State != "文件缺失":
			base = sourceStamp{}
		case source.stamp.Digest != "" && (!known || base.State == "文件缺失" && !source.external):
			base = now
			base.State, base.Digest = "已修改", source.stamp.Digest
		case !known:
			base = now
		}
		next[key] = base
		lib.sources[i].stamp = base
		changes.compare(lib.sources[i], now)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	lib.changes.Data = changes
	if previous != nil && !maps.Equal(previous, next) {
		if err := next.write(lib.dir); err != nil {
			if background {
				return err
			}
			lib.sourceIssue = core.ErrorText(err)
		}
	}
	return nil
}

// Commit only the stamps shown in the preview, never a fresh sample taken
// after sync. A second edit during sync must still be visible on reload.
func (lib *ResourceLibrary) acceptSources(files []watchedSource) error {
	if len(files) == 0 && lib.sourceIssue == "" {
		return nil
	}
	baseline := make(sourceBaseline, len(lib.sources))
	for _, source := range lib.sources {
		baseline[sourceKey(source.path)] = source.stamp
	}
	for _, source := range files {
		baseline[sourceKey(source.path)] = source.stamp
	}
	return baseline.write(lib.dir)
}

// A successful editor save acknowledges its own outputs, even when Magpie
// reports a problem writing one of the recipients. An assignment-only save
// must not acknowledge any files.
func saveSourceFiles(save func() (*library.Result, error), paths ...string) (*library.Result, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	dir := settings.Dir()
	res, err := save()
	if err != nil || len(paths) == 0 {
		return res, err
	}
	baseline, err := readSourceBaseline(dir)
	if err != nil {
		return res, committedIssue("已保存，" + core.ErrorText(err) + "，请重新核对资源文件")
	}
	for _, path := range paths {
		stamp := sourceStatus(path, true, nil)
		if stamp.State == "无法读取" {
			return res, committedIssue("已保存，请重新核对资源文件")
		}
		baseline[sourceKey(path)] = stamp
	}
	if err := baseline.write(dir); err != nil {
		return res, committedIssue("已保存，" + core.ErrorText(err) + "，请重新核对资源文件")
	}
	return res, nil
}
