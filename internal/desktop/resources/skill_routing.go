package resources

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) skillPolicy(lib *ResourceLibrary, title string, body func(*ui.Context), apply func() (*library.Result, error)) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Submit: "应用", Body: body, Apply: func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		return changeResult("已更新技能设置", libraryResult(apply()))
	}, Success: d.Tell})
}

func (d *Library) skillRouting(lib *ResourceLibrary, saved *library.Library) {
	how := library.HowLink
	if saved.CopySkills {
		how = library.HowCopy
	}
	options := []widgets.NamedValue{{Value: library.HowLink, Name: "链接到资源库"}, {Value: library.HowCopy, Name: "独立副本"}}
	way := widgets.Fallback(saved.SkillOwnWay, library.OwnAsk)
	conflicts := []widgets.NamedValue{{Value: library.OwnAsk, Name: "逐项处理"}, {Value: library.OwnKeep, Name: "保留 Agent 版本"}, {Value: library.OwnLibrary, Name: "使用资源库版本"}}
	router := widgets.Fallback(saved.SkillRouterName, library.RouterSkill)
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "技能同步与路由", Body: func(c *ui.Context) {
		widgets.SheetLink(c, "默认同步方式", widgets.NameOf(options, how), func() {
			next := how
			d.skillPolicy(lib, "默认同步方式", func(c *ui.Context) {
				widgets.Paragraph(c, "重新同步使用全局设置的 Agent。部分 Agent 或 WSL 环境只支持副本。")
				widgets.NamedChoice(c, "同步方式", &next, options)
			}, func() (*library.Result, error) { return library.SetSkillHow("", next) })
		})
		widgets.SheetLink(c, "按 Agent 设置", "为单个 Agent 指定同步方式", func() {
			d.agentSkillHow(lib, saved, options, how)
		})
		widgets.SheetLink(c, "同名技能冲突", widgets.NameOf(conflicts, way), func() {
			next := way
			d.skillPolicy(lib, "同名技能冲突", func(c *ui.Context) {
				widgets.NamedChoice(c, "冲突处理", &next, conflicts)
				switch next {
				case library.OwnKeep:
					widgets.Paragraph(c, "保留各 Agent 自有的同名技能，跳过资源库版本。")
				case library.OwnLibrary:
					widgets.Paragraph(c, "从本次同步开始，先备份可替换的 Agent 自有技能，再写入资源库版本。")
				default:
					widgets.Paragraph(c, "同步时列出冲突，逐项选择保留的版本。")
				}
			}, func() (*library.Result, error) { return library.SetSkillOwnWay(next) })
		})
		widgets.SheetSwitch(c, "同步至共享技能目录", saved.SharedSkills, false, func(on bool) {
			where, note := library.SkillsInAgents, "撤下资源库写入共享目录的入口，按各 Agent 的分配同步。"
			if on {
				where, note = library.SkillsInShared, "将符合条件的技能链接到 ~/.agents/skills。所有读取此目录的工具都能发现这些技能。"
			}
			d.skillPolicy(lib, "共享技能目录", func(c *ui.Context) { widgets.Paragraph(c, note) }, func() (*library.Result, error) { return library.SetSkillsWhere(where) })
		})
		widgets.Rule(c)
		widgets.SectionLabel(c, "技能路由")
		widgets.SheetLink(c, "查看 Agent 路由", "同步方式与独立入口原因", func() { d.agentRoutes(lib, true, "") })
		widgets.SheetSwitch(c, "使用统一技能入口", saved.SkillRouter, false, func(on bool) {
			note := "恢复符合条件的 Agent 目录中的单独技能入口。"
			if on {
				note = "对支持路由的 Agent，用 " + router + " 汇总技能说明与路径，按需读取。设置为独立入口的技能继续单独分配。"
			}
			d.skillPolicy(lib, "技能路由", func(c *ui.Context) { widgets.Paragraph(c, note) }, func() (*library.Result, error) { return library.SetSkillRouter(on) })
		})
		widgets.Rule(c)
		widgets.SheetLink(c, "入口名称", router, func() {
			next := saved.SkillRouterName
			d.skillPolicy(lib, "入口名称", func(c *ui.Context) {
				widgets.Input(c, "技能路由名称", library.RouterSkill, &next)
				widgets.Paragraph(c, "使用小写字母、数字和短横线。留空恢复默认名称。")
			}, func() (*library.Result, error) { return library.SetSkillRouterName(next) })
		})
	}})
}

func (d *Library) agentSkillHow(lib *ResourceLibrary, saved *library.Library, options []widgets.NamedValue, how string) {
	choices := append([]widgets.NamedValue{{Name: "跟随默认  " + widgets.NameOf(options, how)}}, options...)
	targets := lib.agentsFor("技能")
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "按 Agent 设置", Body: func(c *ui.Context) {
		if len(targets) == 0 {
			widgets.Empty(c, "暂无可分配技能的 Agent")
		}
		for _, a := range targets {
			current := saved.SkillHow[a.ID]
			widgets.SheetLink(c.Key(a.ID), a.Name, widgets.NameOf(choices, current), func() {
				next := current
				d.skillPolicy(lib, a.Name, func(c *ui.Context) {
					widgets.NamedChoice(c, "技能同步方式", &next, choices)
					widgets.Paragraph(c, "应用后会重新同步此 Agent 的技能分配。")
				}, func() (*library.Result, error) { return library.SetSkillHow(a.ID, next) })
			})
		}
	}})
}

func (d *Library) skillSettings(lib *ResourceLibrary, name string) {
	d.Host.Prepare("技能设置", func(ctx context.Context) (*core.Sheet, error) {
		return d.skillSettingsSheet(ctx, lib, name)
	})
}

func (d *Library) skillSettingsSheet(ctx context.Context, lib *ResourceLibrary, name string) (*core.Sheet, error) {
	saved, err := lib.skillCatalog(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(saved.Skills, func(s *library.Skill) bool { return s.Name == name })
	if i < 0 {
		return nil, core.ErrChanged
	}
	s := saved.Skills[i]
	return &core.Sheet{Back: true, Title: name, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "技能", "技能设置", skillAssignmentNote(s), widgets.EnabledText(!s.OffHere))
		widgets.SheetLink(c, "个人备注", widgets.Fallback(s.Note, "添加备注"), func() {
			d.editSkillNote(lib, s)
		})
		widgets.FormSection(c, "本机检查", "")
		widgets.SheetLink(c, "本机扫描", "检查本机技能文件", func() { d.scanResource(lib, "技能", name) })
		widgets.SheetLink(c, "技能依赖", "查看同源调用，补全缺失的技能和分配", func() {
			d.OpenSkillDependencies(lib, name)
		})
		widgets.SheetLink(c, "同名技能副本", "扫描 Agent 目录，比较并选择保留的版本", func() { d.openSkillCopies(lib, name) })
		widgets.FormSection(c, "技能入口", "")
		widgets.SheetSwitch(c, "始终使用独立入口", s.Router == library.SkillDirect, false, func(on bool) {
			note := "跟随全局技能路由设置，允许将此技能放入统一入口。"
			if on {
				note = "即使开启了技能路由，也为 " + name + " 保留单独入口。"
			}
			d.skillPolicy(lib, "独立技能入口", func(c *ui.Context) { widgets.Paragraph(c, note) }, func() (*library.Result, error) { return library.SkillRouterHow(name, on) })
		})
		widgets.Rule(c)
		widgets.SheetLink(c, "同步与路由", widgets.EnabledText(saved.SkillRouter), func() { d.skillRouting(lib, saved) })
	}}, nil
}

func (d *Library) editSkillNote(lib *ResourceLibrary, skill *library.Skill) {
	note := skill.Note
	validate := func() string {
		if skillDescriptionSize(note) > 200 {
			return "个人备注最多 200 字"
		}
		return ""
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "个人备注", Submit: "应用", Validate: validate,
		Dirty: func() bool { return note != skill.Note },
		Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "技能", skill.Name, "备注只用于资源库展示，保留 SKILL.md 中的说明。", "")
			widgets.Input(c, "备注", "留空使用技能描述", &note)
			widgets.Label(c, fmt.Sprintf("%d / 200 字", skillDescriptionSize(note)), 13, widgets.Body).FillWidth().TextAlign(ui.End).MarginTop(5)
		}, Apply: func(ctx context.Context) (string, error) {
			if issue := validate(); issue != "" {
				return "", errors.New(issue)
			}
			if err := bundleCurrent(ctx, lib); err != nil {
				return "", err
			}
			return changeResult("已更新技能备注", libraryResult(library.SkillNote(skill.Name, strings.TrimSpace(note))))
		}, Success: d.reopen(lib, skill.Name, func(ctx context.Context, fresh *ResourceLibrary) (*core.Sheet, error) {
			return d.skillSettingsSheet(ctx, fresh, skill.Name)
		})})
}
