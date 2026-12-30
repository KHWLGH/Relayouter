package resources

import (
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/library"
)

// Magpie v0.1.7906's callViews is private. Glance can repair links and
// synchronize the library, and omits calls already covered globally (even
// when a project needs them). Read the current SKILL.md using the same two
// forms as skill_calls.go. A saved SkillCall alone is only a source hint.
var (
	dependencyTool      = regexp.MustCompile(`(?i)\bskill tool\b`)
	dependencyLead      = regexp.MustCompile(`(?i)^(?:\s|,|with\b|twice\b|thrice\b|for\b)*`)
	dependencyJoin      = regexp.MustCompile(`(?i)^\s*,?\s*(?:(?:and|or|then)\s+)?`)
	dependencyRequired  = regexp.MustCompile(`(?i)\bREQUIRED (?:SUB-SKILL|BACKGROUND)\b`)
	dependencyQualified = regexp.MustCompile(`([A-Za-z0-9][A-Za-z0-9_.-]*):([A-Za-z0-9][A-Za-z0-9_-]*)`)
	dependencyQuotes    = map[rune]string{'"': "\"", '\'': "'", '`': "`", '“': "”", '‘': "’"}
)

func dependencyNames(md string, namespaces []string) []string {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	if rest, ok := strings.CutPrefix(md, "---\n"); ok {
		if _, body, ok := strings.Cut(rest, "\n---"); ok {
			md = body
		}
	}
	var names []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" && !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) }) {
			names = append(names, name)
		}
	}
	fence := ""
	for line := range strings.SplitSeq(md, "\n") {
		trimmed := strings.TrimLeft(line, " \t>")
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		for _, match := range dependencyTool.FindAllStringIndex(line, -1) {
			rest := line[match[1]:]
			for lead := dependencyLead; ; lead = dependencyJoin {
				rest = rest[len(lead.FindString(rest)):]
				if rest == "" {
					break
				}
				open, size := utf8.DecodeRuneInString(rest)
				close, ok := dependencyQuotes[open]
				if !ok {
					break
				}
				name, tail, ok := strings.Cut(rest[size:], close)
				if !ok || name == "" || strings.ContainsAny(name, " \t") {
					break
				}
				add(name)
				rest = tail
			}
		}
		if match := dependencyRequired.FindStringIndex(line); match != nil {
			for _, pair := range dependencyQualified.FindAllStringSubmatch(line[match[1]:], -1) {
				if slices.ContainsFunc(namespaces, func(ns string) bool { return strings.EqualFold(ns, pair[1]) }) {
					add(pair[2])
				}
			}
		}
	}
	return names
}

func validDependencyPath(path string) bool {
	// The skill at a repository's root has an empty candidate path.
	return path == "" || path != "." && fs.ValidPath(path) && !strings.ContainsAny(path, "\\:") && filepath.IsLocal(filepath.FromSlash(path))
}

func dependencyFolderPath(root, dir string) (string, bool) {
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	if rel == "." {
		return "", true
	}
	return filepath.ToSlash(rel), true
}

// A candidate may be a junction even when its relative path is valid.
// Only the library entry itself may link to the imported directory.
func dependencyFolder(root, path string) bool {
	dir := root
	for part := range strings.SplitSeq(path, "/") {
		dir = filepath.Join(dir, part)
		if plainDir(dir, false) != nil {
			return false
		}
	}
	return true
}

// A repository may have been installed once over SSH and once over HTTPS.
func dependencyRepo(src *library.Source) string {
	repo := strings.TrimRight(src.Repo, "/")
	if u, err := url.Parse(repo); err == nil && u.Host != "" {
		repo = u.Hostname() + "/" + strings.Trim(u.Path, "/")
	} else if host, path, ok := strings.Cut(repo, ":"); ok {
		repo = host[strings.LastIndex(host, "@")+1:] + "/" + path
	}
	repo = strings.TrimPrefix(strings.ToLower(repo), "www.")
	return strings.TrimSuffix(strings.TrimPrefix(repo, "github.com/"), ".git")
}

func dependencySource(saved *library.Library, caller *library.Skill) (library.Source, []string, bool) {
	if caller.Source == nil {
		return library.Source{}, nil, false
	}
	src := *caller.Source
	if validSkillSource(caller) && validDependencyPath(src.Path) && !filepath.IsAbs(src.Repo) && !strings.HasPrefix(src.Repo, "~") && !bundleSourceCredentials(src.Repo) {
		src.Path = ""
		repo := strings.TrimSuffix(strings.TrimRight(src.Repo, "/"), ".git")
		return src, []string{repo[strings.LastIndexAny(repo, "/:")+1:]}, true
	}
	if src.Kind != "folder" || !filepath.IsAbs(src.Dir) {
		return library.Source{}, nil, false
	}
	// Folder call paths are relative to the original import, not to the
	// skill. Never guess an ancestor or pick between overlapping imports.
	var root string
	for key := range saved.SeenSkills {
		dir, ok := strings.CutPrefix(key, "folder:")
		if !ok || !filepath.IsAbs(dir) {
			continue
		}
		if rel, inside := dependencyFolderPath(dir, src.Dir); inside {
			if root != "" || !dependencyFolder(dir, rel) {
				return library.Source{}, nil, false
			}
			root = dir
		}
	}
	if root == "" {
		return library.Source{}, nil, false
	}
	folder, err := os.OpenRoot(root)
	if err != nil {
		return library.Source{}, nil, false
	}
	defer folder.Close()
	names := []string{filepath.Base(root)}
	var plugin struct{ Name string }
	if b, err := folder.ReadFile(filepath.Join(".claude-plugin", "plugin.json")); err == nil && json.Unmarshal(b, &plugin) == nil {
		names = append(names, plugin.Name)
	}
	return library.Source{Kind: "folder", Dir: root}, names, true
}

func dependencyPath(source library.Source, s *library.Skill) (string, bool) {
	if source.Kind == "folder" {
		if s.Source == nil || s.Source.Kind != "folder" {
			return "", false
		}
		return dependencyFolderPath(source.Dir, s.Source.Dir)
	}
	if !validSkillSource(s) || dependencyRepo(s.Source) != dependencyRepo(&source) {
		return "", false
	}
	return s.Source.Path, true
}

func dependencyUnavailable(s *library.Skill) string {
	switch {
	case s.OffHere:
		return "本机已禁用"
	case s.Pending:
		return "等待同步"
	case s.Gone != "":
		return "来源已移除"
	case s.Dangling || len(s.Missing) > 0:
		return "本机文件不完整"
	}
	dir := library.SkillPath(s.Name)
	if linkedSkill(s.Name) {
		actual, err := filepath.EvalSymlinks(dir)
		if err != nil || s.Source == nil || s.Source.Kind != "folder" {
			return "请核对技能链接"
		}
		expected, err := filepath.EvalSymlinks(s.Source.Dir)
		if err != nil || !strings.EqualFold(actual, expected) {
			return "请核对技能链接"
		}
	}
	if info, err := os.Lstat(filepath.Join(dir, "SKILL.md")); err != nil || !info.Mode().IsRegular() {
		return "无法读取 SKILL.md"
	}
	return ""
}

type skillDependency struct {
	library.SkillCall
	have    *library.Skill
	blocked string
}

// Resolve a recorded path before looking at names. For older catalogs
// without Calls, only an unambiguous installed sibling is evidence.
func resolveDependency(saved *library.Library, caller *library.Skill, source library.Source, name string) skillDependency {
	var dep skillDependency
	for _, c := range caller.Calls {
		if strings.EqualFold(c.Name, name) || c.Path != "" && strings.EqualFold(filepath.Base(c.Path), name) {
			dep.SkillCall = c
			break
		}
	}
	collision := false
	for _, s := range saved.Skills {
		if strings.EqualFold(s.Name, dep.Name) {
			collision = true
		}
		path, beside := dependencyPath(source, s)
		if !beside {
			continue
		}
		if dep.Name != "" {
			if path != dep.Path {
				continue
			}
		} else if !strings.EqualFold(s.Name, name) && !strings.EqualFold(s.Called, name) && !strings.EqualFold(filepath.Base(path), name) {
			continue
		}
		if s == caller || dep.have != nil {
			return skillDependency{}
		}
		dep.have = s
		dep.Path = path
	}
	if dep.Name == "" && dep.have == nil {
		return skillDependency{}
	}
	if dep.have != nil {
		dep.Name = dep.have.Name
	}
	switch {
	case collision && dep.have == nil:
		dep.blocked = "同名技能来自其他位置"
	case source.Kind == "folder" && !dependencyFolder(source.Dir, dep.Path):
		dep.blocked = "请核对来源目录"
	case dep.have != nil:
		dep.blocked = dependencyUnavailable(dep.have)
	case source.Kind == "folder":
		dir := filepath.Join(source.Dir, filepath.FromSlash(dep.Path))
		info, err := os.Lstat(filepath.Join(dir, "SKILL.md"))
		if err != nil || !info.Mode().IsRegular() {
			dep.blocked = "原目录中找不到技能"
		}
	}
	return dep
}
