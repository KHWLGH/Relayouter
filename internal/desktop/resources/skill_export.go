package resources

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// ExportSkill opens a searchable picker even when invoked outside Library.
func (d *Library) ExportSkill() { d.exportSkill("") }

func (d *Library) exportSkill(selected string) {
	d.Host.Prepare("导出技能", func(ctx context.Context) (*core.Sheet, error) {
		dir := library.Dir()
		saved, err := storedLibrary()
		if err != nil {
			return nil, err
		}
		var options []widgets.NamedValue
		for _, s := range saved.Skills {
			if selected != "" && s.Name != selected {
				continue
			}
			if simpleName(s.Name) && !linkedSkill(s.Name) {
				options = append(options, widgets.NamedValue{Value: s.Name, Name: s.Name})
			}
		}
		if len(options) == 0 {
			return nil, errors.New("没有可导出的本地技能。外部链接请在源目录管理")
		}
		name := options[0].Value
		return &core.Sheet{Title: "导出技能", Submit: "选择保存位置", Transient: true, Body: func(c *ui.Context) {
			widgets.SelectValue(c, "选择技能", name, options, func(v string) { name = v }).FillWidth().MarginBottom(14)
			widgets.Paragraph(c, "把技能目录中的 SKILL.md、脚本和资源打包为 ZIP。跳过链接、隐藏项、依赖目录和常见凭据文件。文件内容按原样导出。")
		}, Apply: func(ctx context.Context) (string, error) {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.Win, Title: "导出技能", DefaultPath: name + ".zip", Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}}})
			if err != nil {
				return "", err
			}
			if path == "" {
				return "", core.ErrPickerCanceled
			}
			if dir != library.Dir() {
				return "", core.ErrChanged
			}
			if filepath.Ext(path) == "" {
				path += ".zip"
			}
			return exportSkillZip(ctx, name, path)
		}, Success: func(msg string) {
			if msg != "" {
				d.Tell(msg)
			}
		}}, ctx.Err()
	})
}

func skipExport(name string) bool {
	lower := strings.ToLower(name)
	if library.SkipInSkill(lower) || strings.HasPrefix(lower, ".") {
		return true
	}
	switch lower {
	case "node_modules", "venv", "__pycache__", "id_rsa", "id_ed25519":
		return true
	}
	switch filepath.Ext(lower) {
	case ".pyc", ".pyo", ".pem", ".pfx", ".p12", ".key":
		return true
	case "", ".json", ".yaml", ".yml", ".toml", ".ini", ".txt", ".csv", ".config":
		return skillscan.SecretName(strings.TrimSuffix(lower, filepath.Ext(lower)))
	}
	return false
}

// Stage outside the skill, then publish the closed ZIP without replacement.
// An interrupted write leaves neither a partial export nor a changed skill.
func exportSkillZip(ctx context.Context, name, path string) (string, error) {
	if !simpleName(name) || !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".zip") {
		return "", errors.New("请选择完整的 ZIP 文件路径")
	}
	dir := library.SkillPath(name)
	if err := plainDir(dir, false); err != nil {
		return "", err
	}
	src, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(src, parent); err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return "", errors.New("请选择技能目录以外的位置")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return "", err
		}
		return "", errors.New("文件已存在，请选择新的文件名")
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return "", err
	}
	defer root.Close()
	f, err := os.CreateTemp(parent, ".relayouter-skill-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	z := zip.NewWriter(f)
	written, skipped := 0, 0
	haveMain := false
	err = fs.WalkDir(root.FS(), ".", func(rel string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skipExport(e.Name()) || e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			skipped++
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() {
			skipped++
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		in, err := root.Open(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		defer in.Close()
		current, err := in.Stat()
		if err != nil {
			return err
		}
		if !current.Mode().IsRegular() || !os.SameFile(info, current) {
			return core.ErrChanged
		}
		h, err := zip.FileInfoHeader(current)
		if err != nil {
			return err
		}
		h.Name, h.Method = name+"/"+rel, zip.Deflate
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		n, err := io.Copy(w, in)
		if err != nil {
			return err
		}
		if n != current.Size() {
			return core.ErrChanged
		}
		written++
		haveMain = haveMain || strings.EqualFold(rel, "SKILL.md")
		return nil
	})
	if err != nil {
		return "", err
	}
	if !haveMain {
		return "", errors.New("技能缺少可导出的 SKILL.md")
	}
	if err = z.Close(); err != nil {
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = moveExclusive(f.Name(), path); err != nil {
		return "", err
	}
	return i18n.F("已导出 %s，共 %d 个文件，跳过 %d 项", filepath.Base(path), written, skipped), nil
}
