package resources

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func installProject(projects []*library.Project, dir string) (*library.Project, error) {
	if dir == "" {
		return nil, nil
	}
	for _, project := range projects {
		if project.Dir == dir {
			return project, nil
		}
	}
	return nil, errors.New("项目已移除，请刷新并重新选择项目")
}

// Project paths can be shared even when the user-wide configurations
// are separate. CodeBuddy prefers an existing mcp.json in that case.
func installTargets(lib *ResourceLibrary, kind, dir string) []assignment {
	if dir == "" || kind != "MCP 服务" && kind != "子 Agent" {
		return lib.resourceAssignments(kind, nil, dir != "")
	}
	options := assignments(lib.projectTargets(kind), nil)
	readers := make(map[string][]int)
	for i, option := range options {
		id := option.agent.ID
		path := library.ProjectSubagentsDir(id)
		if kind == "MCP 服务" {
			path = projectServerFile(dir, id)
		}
		for _, j := range readers[path] {
			options[i].shared = append(options[i].shared, options[j].agent.ID)
			options[j].shared = append(options[j].shared, id)
		}
		readers[path] = append(readers[path], i)
	}
	return options
}

func projectServerFile(dir, id string) string {
	file := library.ProjectMCPFile(id)
	if id == "codebuddy" {
		_, err := os.Stat(filepath.Join(dir, file))
		if os.IsNotExist(err) {
			if _, err := os.Stat(filepath.Join(dir, "mcp.json")); err == nil {
				return "mcp.json"
			}
		}
	}
	return file
}

func installScope(c *ui.Context, dir string, ids []string) {
	switch {
	case dir != "":
		widgets.KeyValue(c, "分配给项目", dir)
		if len(ids) == 0 {
			widgets.Paragraph(c, "请选择项目 Agent")
		}
	case len(ids) > 0:
		widgets.KeyValue(c, "全局分配", strings.Join(ids, "、"))
	default:
		widgets.Paragraph(c, "仅入库")
	}
}

func checkInstallTargets(lib *ResourceLibrary, kind, dir string, ids []string) error {
	if _, err := installProject(lib.projects, dir); err != nil {
		return err
	}
	if dir != "" && len(ids) == 0 {
		return errors.New("请选择项目 Agent")
	}
	options := make(map[string][]string)
	for _, a := range installTargets(lib, kind, dir) {
		options[a.agent.ID] = a.shared
	}
	for _, id := range ids {
		peers, ok := options[id]
		if !ok {
			return fmt.Errorf("%s 无法接收%s，请重新选择", id, kind)
		}
		for _, peer := range peers {
			if _, visible := options[peer]; visible && !slices.Contains(ids, peer) {
				return core.ErrChanged
			}
		}
	}
	return nil
}

func withInstallAgents(existing, selected []string) []string {
	ids := slices.Concat(existing, selected)
	slices.Sort(ids)
	return slices.Compact(ids)
}
