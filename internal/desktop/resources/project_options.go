package resources

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) projectOptions(c *ui.Context, lib *ResourceLibrary, p *library.Project, done func(string)) {
	widgets.LinkRow(c, "项目配置迁移", "导入或导出 Magpie 项目文件", func() { d.projectTransfer(lib, p) })
	option := func(title, current, verb, effect string, change func(string, bool) (*library.Result, error), value bool) {
		widgets.LinkRow(c, title, current, func() {
			confirm := core.Confirmation(verb, p.Dir+"\n\n"+effect, verb, func() error {
				if _, err := lib.current(); err != nil {
					return err
				}
				return libraryResult(change(p.Dir, value))
			})
			confirm.Success = func(string) { done("已更新" + title) }
			d.Host.PromptSheet(confirm)
		})
	}
	if p.Copy {
		option("技能同步方式", "独立副本", "改用链接", "已分配的技能将重新建立为指向资源库的链接。", library.ProjectCopy, false)
	} else {
		option("技能同步方式", "链接到资源库", "改用副本", "已分配的技能将重新写入为项目中的独立副本。", library.ProjectCopy, true)
	}
	if p.MainOnly {
		option("工作树范围", "仅当前工作区", "同步到关联工作树", "此项目的分配将同步到仓库的其他工作树。", library.ProjectMainOnly, false)
	} else {
		option("工作树范围", "跟随关联工作树", "仅当前工作区", "将从仓库的其他工作树撤下资源库写入的项目配置。", library.ProjectMainOnly, true)
	}
}

func (d *Library) projectClaude(lib *ResourceLibrary, project *library.Project) {
	d.Host.Prepare("项目 Claude 插件", func(ctx context.Context) (*core.Sheet, error) {
		items := nativeClaudePackages(lib.projects)
		return &core.Sheet{Back: true, Title: "项目 Claude 插件", Body: func(c *ui.Context) {
			widgets.Paragraph(c, project.Dir)
			count := 0
			for _, p := range items {
				verb := "在项目中启用"
				if p.assigned(project) != "" {
					verb = "撤下分配"
				} else if p.missing {
					continue
				}
				count++
				nativeActionRow(c.Key(count), claudeKind, p.name, verb, func() { d.confirmClaude(lib, p, project, verb) })
			}
			if count == 0 {
				widgets.Empty(c, "暂无可分配的 Claude Code 本机插件")
			}
		}}, ctx.Err()
	})
}
