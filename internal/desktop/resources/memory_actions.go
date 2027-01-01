package resources

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (b *memoryBook) checkDigest(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if memory.Dir() != b.dir {
		return core.ErrChanged
	}
	on, ids, err := library.MemoryInInstructions()
	if err != nil {
		return err
	}
	omit, err := memory.DigestOmitWhy()
	if err != nil {
		return err
	}
	if on == b.digestOff || omit != b.omitWhy || !sameAgents(ids, b.digestAgents) {
		return core.ErrChanged
	}
	return ctx.Err()
}

func (d *Library) confirmDigest(b *memoryBook, publishing, on bool) {
	title, text := "隐藏原因", "从指令摘要中移除原因，记忆详情仍保留原文。"
	if publishing {
		title, text = "停止写入摘要", "从已分配的 Agent 指令中撤下记忆摘要，保留所有记忆。"
		if on {
			title, text = "写入记忆摘要", "启用后，已分配的 Agent 可以在自己的指令文件中读取适用的记忆。"
		}
	} else if on {
		title, text = "包含原因", "写入指令时，Agent 也能读取摘要中每条记忆的原因。"
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Submit: "确认更改", Body: func(c *ui.Context) {
		widgets.Paragraph(c, text)
		widgets.Paragraph(c, "指令分配　"+widgets.Fallback(strings.Join(b.digestAgents, "、"), "暂未分配"))
	}, Apply: func(ctx context.Context) (string, error) {
		memoryMu.Lock()
		defer memoryMu.Unlock()
		if err := b.checkDigest(ctx); err != nil {
			return "", err
		}
		if publishing {
			return changeResult("已更新摘要写入设置", libraryResult(library.SetMemoryInInstructions(on)))
		}
		return changeResult("已更新摘要内容设置", libraryResult(library.SetMemoryDigestOmitWhy(!on)))
	}, Success: d.Tell})
}

// Match Magpie's skillAgentsOf, including the fallback to all capable
// clients. Never restrict the preview to visible agents or a project.
func (b *memoryBook) skillRecipients() []string {
	var assigned, all []string
	for _, target := range library.Targets() {
		if target.Skills != "" {
			id := target.Agent.ID
			all = append(all, id)
			if slices.Contains(b.digestAgents, id) {
				assigned = append(assigned, id)
			}
		}
	}
	if len(assigned) > 0 {
		return assigned
	}
	return all
}

func (d *Library) memorySkill(b *memoryBook, m *memory.Memory) {
	d.Host.Prepare("转为技能", func(ctx context.Context) (*core.Sheet, error) {
		if err := b.checkDigest(ctx); err != nil {
			return nil, err
		}
		ids := b.skillRecipients()
		return &core.Sheet{Back: true, Title: "转为技能", Submit: "创建技能并归档", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "将流程和原因写入 SKILL.md，并归档原记忆。新技能按全局范围分配，其他项目也能使用。")
			widgets.Paragraph(c, "优先分配给接收指令的 Agent。没有匹配项时，会分配给所有支持技能的 Agent。")
			widgets.Paragraph(c, "全局分配　"+widgets.Fallback(strings.Join(ids, "、"), "仅入库"))
			widgets.KeyValue(c, "原适用范围", b.names[m.Scope])
			widgets.RawParagraph(c, m.Text)
			if m.Why != "" {
				widgets.Paragraph(c, "原因　"+m.Why)
			}
		}, Apply: func(ctx context.Context) (string, error) {
			return b.change(ctx, m, func() (string, error) {
				if err := b.checkDigest(ctx); err != nil {
					return "", err
				}
				if !sameAgents(ids, b.skillRecipients()) {
					return "", core.ErrChanged
				}
				res, name, err := library.MemorySkill(m.ID)
				if err != nil && name != "" {
					return "已创建技能「" + name + "」，原记忆归档失败，请检查记忆状态", nil
				}
				return changeResult("已创建技能「"+name+"」并归档原记忆", libraryResult(res, err))
			})
		}, Success: d.Tell}, ctx.Err()
	})
}
