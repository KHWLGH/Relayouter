package resources

import (
	"cmp"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type subagentProject struct {
	id, name string
}

const unknownSubagentProject = "unknown"

func (p subagentProject) filterID() string {
	return cmp.Or(p.id, unknownSubagentProject)
}

var subagentFolderName = regexp.MustCompile(`^[\pL\pN\pM ._()+-]{1,80}$`)

// Only a working directory from the matched session or call is evidence.
// Normalize lexically: the directory may have moved or no longer exist.
func subagentProjectAt(cwd string) subagentProject {
	if cwd == "" || !utf8.ValidString(cwd) || strings.IndexFunc(cwd, unicode.IsControl) >= 0 {
		return subagentProject{}
	}
	var dir, key string
	if strings.HasPrefix(cwd, "/") && !strings.HasPrefix(cwd, "//") {
		if strings.Contains(cwd, "\\") || strings.Contains(cwd, "://") {
			return subagentProject{}
		}
		dir = path.Clean(cwd)
		key = dir
	} else {
		cwd = strings.TrimPrefix(filepath.FromSlash(cwd), "\\\\?\\")
		if !filepath.IsAbs(cwd) || len(filepath.VolumeName(cwd)) != 2 || strings.ContainsAny(cwd[2:], ":*?\"<>|") {
			return subagentProject{}
		}
		dir = filepath.ToSlash(filepath.Clean(cwd))
		key = strings.ToLower(dir)
	}
	if dir == "/" || strings.HasSuffix(dir, ":/") {
		return subagentProject{}
	}
	// The picker also exposes its option IDs to search and accessibility.
	// Keep only a digest and a detached, sanitized leaf in the report.
	name := strings.TrimSpace(path.Base(dir))
	parent := path.Base(path.Dir(dir))
	if strings.EqualFold(parent, "Users") || strings.EqualFold(parent, "home") ||
		!subagentFolderName.MatchString(name) || redact.SecretName(name) || bundleText(name) != name ||
		name == "全部项目" || name == "未知项目" || name == "." || name == ".." {
		name = "名称已隐藏"
	}
	return subagentProject{id: stats.SessionID("subagent-project", key), name: strings.Clone(name)}
}

// Requests arrive newest first. Use one spelling per directory across
// clients and put the distinguishing prefix before a potentially clipped name.
func (report subagentReport) projectOptions(current string) ([]widgets.NamedValue, map[string]string) {
	options := []widgets.NamedValue{{Name: "全部项目"}}
	labels := map[string]string{"": "全部项目"}
	count := make(map[string]int)
	for _, r := range report.requests {
		p := r.project
		if p.id == "" {
			labels[unknownSubagentProject] = "未知项目"
			continue
		}
		if labels[p.id] != "" {
			continue
		}
		labels[p.id] = p.name
		count[strings.ToLower(p.name)]++
		options = append(options, widgets.NamedValue{Value: p.id, Name: p.name})
	}
	for i := 1; i < len(options); i++ {
		item := &options[i]
		if count[strings.ToLower(item.Name)] > 1 || item.Name == "名称已隐藏" || utf8.RuneCountInString(item.Name) > 12 {
			item.Name = item.Value[:6] + "  " + item.Name
		}
		if item.Value == current {
			item.Name = "当前项目 " + item.Name
		}
		labels[item.Value] = item.Name
	}
	if name := labels[unknownSubagentProject]; name != "" {
		options = append(options, widgets.NamedValue{Value: unknownSubagentProject, Name: name})
	}
	return options, labels
}
