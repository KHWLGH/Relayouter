package history

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

type projectNode struct {
	Key, Name, Path string
	Children        []*projectNode
	Items           []widgets.Item
	Count           int
	heading         widgets.Item
	distro          string
}

// As in Magpie's sessions/client.js, a synthetic group cannot be a cwd.
// An unrecorded cwd keeps its old empty key, distinct from gateway rows.
const (
	projectChats   = "\x00chats"
	projectDrafts  = "\x00drafts"
	projectGateway = "\x00gateway"
	projectScratch = "\x00scratch"
)

var (
	buddyFolder = regexp.MustCompile(`(?i)/WorkBuddy/\d{4}(-\d{2}){5}$`)
	codexFolder = regexp.MustCompile(`(?i)/Documents/Codex/\d{4}-\d{2}-\d{2}/`)
	zcodeFolder = regexp.MustCompile(`(?i)^(?:~|/root|(?:[a-z]:|/mnt/[a-z])?/(?:users|home)/[^/]+)/\.zcode/workspace(?:/|$)`)
	// Skip the home and the folders above it as parents. A session run
	// inside one still gets a folder row of its own.
	projectFrame = regexp.MustCompile(`(?i)^(?:~|/root|[a-z]:|/mnt(?:/[a-z])?|//[^/]+(?:/[^/]+)?|(?:[a-z]:|/mnt/[a-z]|//[^/]+/[^/]+)?/(?:users|home)(?:/[^/]+)?)$`)
	systemFolder = regexp.MustCompile(`^/(?:private/)?(?:tmp|var/tmp|var/folders)(?:/|$)|(?i:/AppData/Local/Temp(?:/|$)|^(?:~|/root|(?:[a-z]:|/mnt/[a-z])?/(?:users|home)/[^/]+)/\.[^/])`)
)

type projectLocation struct {
	cwd, agent, distro string
	gateway            bool
}

// Session paths may come from another OS. Only compare a Windows drive
// or network share case-insensitively. WSL UNC aliases name Linux paths
// in the indicated distro, not a case-insensitive Windows share.
func (loc projectLocation) directory() (dir, distro string, windows bool) {
	dir, distro = strings.ReplaceAll(loc.cwd, "\\", "/"), loc.distro
	if strings.HasPrefix(dir, "//?/") {
		dir = dir[4:]
		if len(dir) >= 4 && strings.EqualFold(dir[:4], "UNC/") {
			dir = "//" + dir[4:]
		}
	}
	if strings.HasPrefix(dir, "//") && !strings.HasPrefix(dir, "///") {
		host, rest, _ := strings.Cut(dir[2:], "/")
		share, tail, _ := strings.Cut(rest, "/")
		if share != "" && (strings.EqualFold(host, "wsl$") || strings.EqualFold(host, "wsl.localhost")) {
			return path.Clean("/" + tail), share, false
		}
		return "//" + strings.TrimRight(host+"/"+share, "/") + strings.TrimSuffix(path.Clean("/"+tail), "/"), distro, true
	}
	if len(dir) >= 2 && dir[1] == ':' && (len(dir) == 2 || dir[2] == '/') {
		return dir[:2] + strings.TrimSuffix(path.Clean("/"+dir[2:]), "/"), distro, true
	}
	return path.Clean(dir), distro, false
}

// A temporary trie preserves first-seen order. Only the compact rows,
// not these indexes or copies of every descendant, survive construction.
type projectBranch struct {
	row      projectNode
	distro   string
	scratch  bool
	lookup   map[string]*projectBranch
	children []*projectBranch
}

func (b *projectBranch) child(key, name string) *projectBranch {
	if n := b.lookup[key]; n != nil {
		return n
	}
	if b.lookup == nil {
		b.lookup = make(map[string]*projectBranch)
	}
	n := &projectBranch{row: projectNode{Key: key, Name: name}, scratch: b.scratch}
	b.lookup[key] = n
	b.children = append(b.children, n)
	return n
}

func (root *projectBranch) folder(loc projectLocation, dir, distro string, windows bool) *projectBranch {
	// Preserve separators and a UNC prefix for copying a virtual parent,
	// unless cleaning the path also changed its components.
	raw := strings.TrimRight(loc.cwd, "/\\")
	if !strings.HasSuffix(strings.ReplaceAll(raw, "\\", "/"), dir) {
		raw = dir
	}
	n, end := root, -1
	for part := range strings.SplitSeq(dir, "/") {
		end += len(part) + 1
		last := end == len(dir)
		if n == root && !last && (part == "" || projectFrame.MatchString(dir[:end])) {
			continue
		}
		full := dir[:end]
		// Only the first visible component needs its complete ancestry.
		// Comparing each full prefix would be quadratic on a deep path.
		key := part
		if n == root {
			key = full
		}
		if windows {
			key = strings.ToLower(key)
		}
		if n == root && distro != "" {
			key = "\x00wsl/" + strings.ToLower(distro) + ":" + key
		}
		n = n.child(key, widgets.Fallback(part, "/"))
		if n.row.Path == "" {
			n.distro = distro
			n.row.Key = full
			n.row.Path = raw[:len(raw)-len(dir)+end]
		}
	}
	if len(n.row.Items) == 0 {
		// Retain the real spelling of the newest direct session even if a
		// child first introduced its parent with different separators.
		n.row.Path = loc.cwd
		n.row.Name = path.Base(dir)
		if distro == "" {
			n.row.Key = loc.cwd
		}
	}
	return n
}

func (b *projectBranch) compact(top bool) *projectNode {
	var parts []string
	for len(b.row.Items) == 0 && len(b.children) == 1 {
		if !top {
			parts = append(parts, b.row.Name)
		}
		b = b.children[0]
	}
	row := b.row
	if b.distro != "" {
		row.Key = "\x00wsl/" + strings.ToLower(b.distro) + ":" + row.Key
	}
	if b.scratch && len(row.Items) == 0 {
		// /private may also be a real project outside the scratch tree.
		row.Key = projectScratch + ":" + row.Key
	}
	if len(parts) != 0 {
		row.Name = strings.Join(append(parts, row.Name), "/")
	}
	row.Count = len(row.Items)
	for _, child := range b.children {
		n := child.compact(false)
		row.Children = append(row.Children, n)
		row.Count += n.Count
	}
	return &row
}

func (root *projectBranch) tops() []*projectNode {
	// A sole common ancestor with no sessions of its own adds a click
	// without separating any projects. Promote all its children instead.
	if len(root.children) == 1 {
		n := root.children[0]
		for len(n.row.Items) == 0 && len(n.children) == 1 {
			n = n.children[0]
		}
		if len(n.row.Items) == 0 {
			root = n
		}
	}
	out := make([]*projectNode, 0, len(root.children))
	for _, child := range root.children {
		n := child.compact(true)
		if child.distro != "" {
			n.distro = child.distro
			n.Name = child.distro + "  " + n.Name
		}
		out = append(out, n)
	}
	// Home directories, drive letters and UNC shares are not visible
	// parents. Supply context when two top-level names would be identical.
	disambiguateProjects(out)
	return out
}

// Extend only colliding labels, one path segment at a time. Using the
// whole path immediately can bury the distinguishing tail in a narrow pane.
func disambiguateProjects(nodes []*projectNode) {
	type suffix struct{ prefix, parent string }
	parents := make(map[*projectNode]suffix)
	for {
		frequency := make(map[string]int, len(nodes))
		for _, n := range nodes {
			frequency[n.Name]++
		}
		changed := false
		for _, n := range nodes {
			if frequency[n.Name] < 2 || n.Path == "" {
				continue
			}
			info, exists := parents[n]
			if !exists {
				dir, _, _ := (projectLocation{cwd: n.Path}).directory()
				info.parent, _ = path.Split(dir)
				if n.distro != "" {
					info.prefix = n.distro + "  "
				}
			}
			if info.parent == "" {
				continue
			}
			up, part := path.Split(strings.TrimSuffix(info.parent, "/"))
			n.Name = info.prefix + part + "/" + strings.TrimPrefix(n.Name, info.prefix)
			info.parent = up
			parents[n] = info
			changed = true
		}
		if !changed {
			return
		}
	}
}

// buildProjectTree takes only the filtered roots. Session discovery and
// MergeExternal already sort by Last, so the normal case is a linear walk.
// Build once per catalog/filter change, independent of the current folds.
func buildProjectTree(book *Conversations, rows []widgets.Item) []*projectNode {
	if len(rows) == 0 {
		return nil
	}
	recent := func(a, b widgets.Item) int {
		return book.ByID[b.ID].Last.Compare(book.ByID[a.ID].Last)
	}
	if !slices.IsSortedFunc(rows, recent) {
		rows = slices.Clone(rows)
		slices.SortStableFunc(rows, recent)
	}
	var projects projectBranch
	scratch := projectBranch{scratch: true}
	chats := projectBranch{row: projectNode{Key: projectChats, Name: "无项目对话"}}
	drafts := projectBranch{row: projectNode{Key: projectDrafts, Name: "草稿会话"}}
	places := make(map[projectLocation]*projectBranch)
	for _, item := range rows {
		s := book.ByID[item.ID]
		loc := projectLocation{s.Cwd, s.Agent, s.WSL, s.Gateway}
		n := places[loc]
		if n == nil {
			dir, distro, windows := loc.directory()
			temp := dir == "/" || windows && len(dir) == 2 && dir[1] == ':' || systemFolder.MatchString(dir)
			switch {
			case s.Cwd == "" && s.Gateway:
				n = projects.child(projectGateway, "仅网关记录")
			case s.Cwd == "":
				n = projects.child("", sessionstats.PlaceName(""))
			case (s.Agent == "workbuddy" || s.Agent == "workbuddy-ai") && buddyFolder.MatchString(dir):
				n = &chats
			case s.Agent == "codex" && (temp || codexFolder.MatchString(dir)), s.Agent == "zcode" && zcodeFolder.MatchString(dir):
				n = &drafts
			case temp:
				n = scratch.folder(loc, dir, distro, windows)
			default:
				n = projects.folder(loc, dir, distro, windows)
			}
			places[loc] = n
		}
		n.row.Items = append(n.row.Items, item)
	}
	var out []*projectNode
	if len(chats.row.Items) != 0 {
		out = append(out, chats.compact(true))
	}
	out = append(out, projects.tops()...)
	if len(drafts.row.Items) != 0 {
		out = append(out, drafts.compact(true))
	}
	if len(scratch.children) != 0 {
		group := &projectNode{Key: projectScratch, Name: "临时及系统目录", Children: scratch.tops()}
		for _, n := range group.Children {
			group.Count += n.Count
		}
		out = append(out, group)
	}
	return out
}
