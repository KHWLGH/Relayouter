package resources

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var skillOrders = []widgets.NamedValue{
	{Name: "默认顺序"},
	{Value: "source", Name: "按来源"},
	{Value: "name", Name: "名称 A–Z"},
	{Value: "reverse", Name: "名称 Z–A"},
}

var skillRepoSlug = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// Magpie also traces imported skills to a repository via From. Only
// index a repository slug, never credentials, clone URLs or local paths.
func skillOrigin(s *library.Skill) (string, int) {
	if s.Bundle != "" {
		return s.Bundle, 1
	}
	if src := s.Source; src != nil && remoteSkill(s) {
		if skillRepoSlug.MatchString(src.Repo) {
			return src.Repo, 0
		}
		return "Git 仓库", 0
	}
	if skillRepoSlug.MatchString(s.From) {
		return s.From, 0
	}
	if s.Source != nil && s.Source.Kind == "folder" {
		return "本机目录", 2
	}
	return "本机技能", 3
}

// Each catalog is a snapshot. Sort a private copy only when changing
// order, before filtering so exact search matches retain their priority.
func (lib *ResourceLibrary) orderedSkills(order string) []Resource {
	if order == "" {
		return lib.Categories["技能"]
	}
	if order == lib.skillOrder {
		return lib.skillRows
	}
	rows := slices.Clone(lib.Categories["技能"])
	slices.SortStableFunc(rows, func(a, b Resource) int {
		if order == "source" {
			// User groups precede repositories in Magpie's saved order.
			if n := cmp.Compare(a.originRank, b.originRank); n != 0 {
				return n
			}
			if a.group == "" {
				if n := strings.Compare(strings.ToLower(a.origin), strings.ToLower(b.origin)); n != 0 {
					return n
				}
			}
		}
		n := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		if order == "reverse" {
			return -n
		}
		return n
	})
	lib.skillOrder, lib.skillRows = order, rows
	return rows
}
