package resources

import (
	"crypto/sha256"
	"errors"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func (d *Library) confirmRemove(lib *ResourceLibrary, kind string, r Resource) {
	verb, note := "删除", "从资源库和已分配的 Agent 中移除「"+r.Name+"」。"
	switch kind {
	case "项目":
		verb, note = "移除", "将 "+r.Note+" 移出项目列表，保留项目目录和已写入的配置。"
	case "技能":
		note += " 技能目录会按 Magpie 的规则备份，外部链接指向的文件会保留。"
	case "指令集":
		note += " 此指令集的子规则也将移除。"
	case "插件":
		note += " 该操作只处理资源库分配的 Agent 插件。"
	}
	d.Host.Confirm(verb+kind, note, verb, func() error { return lib.remove(kind, r) })
}

func (lib *ResourceLibrary) remove(kind string, r Resource) error {
	// Many Magpie removal operations address a resource by name alone.
	// A new resource can reuse a deleted one's name while a dialog is open.
	data, err := libraryBytes()
	if err != nil {
		return err
	}
	if sha256.Sum256(data) != lib.revision {
		return core.ErrChanged
	}
	switch kind {
	case "技能":
		return libraryResult(library.DeleteSkill(r.Name, true))
	case "MCP 服务":
		return libraryResult(library.RemoveServer(r.Name))
	case "指令集":
		if r.Note == "" || r.Note == "default" {
			return errors.New("默认指令集可在编辑器中清空")
		}
		return libraryResult(library.SaveInstructions(library.InstructionsChange{Remove: r.Note}))
	case "项目":
		return libraryResult(library.RemoveProject(r.Note, true))
	case "子 Agent":
		return libraryResult(library.RemoveSubagents([]string{r.Name}))
	case "命令":
		return libraryResult(library.RemoveCommands([]string{r.Name}))
	case "规则":
		return libraryResult(library.RemoveRules([]string{r.Name}))
	case "Hooks":
		return libraryResult(library.RemoveHooks([]string{r.Name}))
	case "环境变量":
		return libraryResult(library.RemoveEnv(r.Name))
	case "插件":
		return libraryResult(library.RemovePlugin(r.Name))
	default:
		return errors.New("此资源没有删除操作")
	}
}
