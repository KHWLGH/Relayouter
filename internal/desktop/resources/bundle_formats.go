package resources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
)

const (
	claudeKind      = "Claude 插件"
	piKind          = "Pi 包"
	codexKind       = "Codex 插件"
	agyKind         = "Antigravity 插件"
	otherBundleKind = "其他扩展"
)

var libraryKinds = []string{"技能", "指令集", "MCP 服务", memoryKind, claudeKind, piKind, codexKind, agyKind, otherBundleKind, "项目", "子 Agent", "命令", "规则", "Hooks", "环境变量"}

func isBundleKind(kind string) bool {
	switch kind {
	case claudeKind, piKind, codexKind, agyKind, otherBundleKind:
		return true
	}
	return false
}

// Magpie stores all formats in Plugins. Assignment targets can be changed
// independently of the format and are never used to identify it.
func (r Resource) kindLabel(kind string) string {
	if kind == "插件" {
		if r.bundleKind == "" {
			return otherBundleKind
		}
		return r.bundleKind
	}
	return kind
}

func installedBundleKind(p *library.Plugin) string {
	dir := ""
	parent := filepath.Join(library.Dir(), "plugins")
	if simpleName(p.Name) && plainDir(parent, false) == nil {
		dir = filepath.Join(parent, p.Name)
	}
	return bundleFormat(dir, len(p.Extensions), len(p.Commands))
}

func bundleFormat(dir string, extensions, commands int) string {
	if dir != "" && plainDir(dir, false) == nil {
		// Use the same precedence as Magpie for multi-format packages. A
		// package and its files must have a single owner in the trash.
		for _, m := range []struct{ folder, kind string }{
			{".claude-plugin", claudeKind}, {".codex-plugin", codexKind}, {".antigravity-plugin", agyKind},
		} {
			folder := filepath.Join(dir, m.folder)
			if plainDir(folder, false) != nil {
				continue
			}
			if fi, err := os.Lstat(filepath.Join(folder, "plugin.json")); err == nil && fi.Mode().IsRegular() {
				return m.kind
			}
		}
		path := filepath.Join(dir, "package.json")
		if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Size() <= 4<<20 {
			var pkg struct{ Pi map[string]json.RawMessage }
			if data, err := os.ReadFile(path); err == nil && json.Unmarshal(edit.TrimBOM(data), &pkg) == nil && pkg.Pi != nil {
				return piKind
			}
		}
	}
	if extensions > 0 {
		return piKind
	}
	if commands > 0 {
		return claudeKind
	}
	return otherBundleKind
}

func candidateFormat(source string, item library.PluginCandidate) string {
	dir := ""
	if filepath.IsAbs(source) && !item.Remote {
		dir = source
		if strings.HasSuffix(strings.ToLower(source), ".json") {
			dir = filepath.Dir(source)
			if strings.HasSuffix(filepath.Base(dir), "-plugin") {
				dir = filepath.Dir(dir)
			}
		}
	}
	return bundleFormat(dir, item.Extensions, item.Commands+len(item.ClaudeOnly))
}
