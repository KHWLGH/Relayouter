package resources

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/library"
)

// InstallServer picks a free name even when another, unrelated server
// already uses the market name. The second write must target that new row.
func marketServerName(lib *ResourceLibrary, base string) string {
	name := base
	for n := 2; slices.ContainsFunc(lib.Categories["MCP 服务"], func(r Resource) bool { return r.Name == name }); n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	return name
}

func checkProjectServer(p *library.Project, name, transport string, ids []string) error {
	if err := projectAssignment(p, "MCP 服务", name).checkAgents(name, ids); err != nil {
		return err
	}
	for _, id := range ids {
		if transport == "sse" && library.ProjectNoSSE(id) {
			return fmt.Errorf("%s 的项目配置不支持 SSE，请重新选择", id)
		}
	}
	return nil
}

func installServer(ctx context.Context, lib *ResourceLibrary, dir, name, transport string, ids []string,
	save func([]string) (*library.Result, error)) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := bundleCurrent(ctx, lib); err != nil {
		return "", err
	}
	if err := checkInstallTargets(lib, "MCP 服务", dir, ids); err != nil {
		return "", err
	}
	if slices.ContainsFunc(lib.Categories["MCP 服务"], func(r Resource) bool { return r.Name == name }) {
		return "", errors.New("资源库已有同名 MCP 服务，请修改名称")
	}
	// nil asks the market to assign every compatible agent.
	global := []string{}
	if dir == "" {
		global = append(global, ids...)
	} else {
		project, err := installProject(lib.projects, dir)
		if err != nil {
			return "", err
		}
		if err := checkProjectServer(project, name, transport, ids); err != nil {
			return "", err
		}
	}
	result, err := save(global)
	if result == nil {
		return "", errors.New("添加失败，请检查服务配置、必填项和同名服务")
	}
	if err != nil {
		return "服务已入库，请核对 " + name + " 的分配和同步结果", nil
	}
	if dir == "" {
		message := "已添加 " + name + "（仅入库）"
		if len(global) > 0 {
			message = "已添加 " + name + " 全局分配给 " + strings.Join(global, "、")
		}
		return changeResult(message, libraryResult(result, nil))
	}
	// A failed follow-up must close the form and refresh the catalog.
	// Retrying the original add would duplicate an already committed service.
	incomplete := "服务已入库，请在项目分配中核对 " + name
	saved, err := storedLibrary()
	if err != nil || !slices.ContainsFunc(saved.MCP, func(s *library.Server) bool {
		return s.Name == name && s.Transport == transport && len(s.Agents) == 0 && !s.Hidden
	}) {
		return incomplete, nil
	}
	project, err := installProject(saved.Projects, dir)
	if err != nil || checkProjectServer(project, name, transport, ids) != nil {
		return incomplete, nil
	}
	targets := withInstallAgents(project.Servers[name], ids)
	assigned, err := library.ProjectServer(dir, name, targets)
	if err != nil || assigned == nil {
		return incomplete, nil
	}
	if len(result.Problems)+len(assigned.Problems) > 0 {
		return "项目分配已保存，部分同步未完成，请检查「同步分配」", nil
	}
	return "已添加 " + name + " 分配给项目 " + strings.Join(targets, "、"), nil
}
