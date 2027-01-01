package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) previewInstructions(v *library.InstructionsView, global []string, a library.AgentInstructions, change library.InstructionsChange) {
	d.Host.Prepare("预览写入内容", func(ctx context.Context) (*core.Sheet, error) {
		if err := checkInstructions(v, global); err != nil {
			return nil, err
		}
		out, err := library.PreviewInstructions(a.Agent, change.Texts, change.SubTexts)
		if err != nil {
			return nil, err
		}
		status := func(key string) string {
			return widgets.Fallback(map[string]string{"new": "新增", "update": "更新", "same": "内容一致", "remove": "移除", "none": "无需写入", "theirs": "保留原文件"}[key], key)
		}
		return &core.Sheet{Back: true, Title: "预览写入内容", Width: 740, Body: func(c *ui.Context) {
			widgets.KeyValue(c, a.Name, status(out.Status))
			widgets.RawParagraph(c, out.Path)
			if a.Edited {
				widgets.Paragraph(c, "文件中的托管段有外部修改，请先核对。")
			}
			if out.Inline {
				widgets.Paragraph(c, "子规则将合并到正文。")
			}
			if out.Part != "" {
				widgets.SectionLabel(c, "托管段")
				widgets.RawParagraph(c, out.Part)
			}
			for _, file := range out.Files {
				widgets.KeyValue(c, file.Path, status(file.Status))
				if file.Text != "" {
					widgets.RawParagraph(c, file.Text)
				}
			}
			if len(out.Links) > 0 {
				widgets.SectionLabel(c, "相对链接")
			}
			for _, link := range out.Links {
				widgets.Paragraph(c, widgets.Fallback(link.File, "正文")+"  "+link.From+" → "+link.To)
			}
		}}, ctx.Err()
	})
}

// The page records the number of external lines only. Bind the import
// confirmation to the source bytes, including edits with the same line count.
func (d *Library) importInstructions(v *library.InstructionsView, global []string, a library.AgentInstructions) {
	d.Host.Prepare("导入已有指令", func(ctx context.Context) (*core.Sheet, error) {
		if a.Profile || a.Own == 0 || a.Asleep != "" || a.Unseen || len(a.Elsewhere) > 0 {
			return nil, core.ErrChanged
		}
		if err := checkInstructions(v, global); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(a.Path)
		if err != nil {
			return nil, errors.New("无法读取 Agent 指令文件")
		}
		stamp := sha256.Sum256(data)
		choices := []widgets.NamedValue{{Name: "新建专用指令集"}}
		for _, set := range v.Sets {
			if !set.Managed {
				choices = append(choices, widgets.NamedValue{Name: widgets.Fallback(set.Name, "默认指令集"), Value: set.ID})
			}
		}
		to, name := "", a.Name+" 指令"
		return &core.Sheet{Back: true, Title: "导入已有指令", Submit: "确认导入", Body: func(c *ui.Context) {
			widgets.RawParagraph(c, a.Path)
			widgets.Paragraph(c, fmt.Sprintf("将 %d 行自有内容移入指令集，备份源文件并改由资源库写入。", a.Own))
			widgets.NamedChoice(c, "导入到", &to, choices)
			if to == "" {
				widgets.Input(c, "新指令集名称", "", &name)
				widgets.Paragraph(c, "新指令集将启用并分配给 "+a.Name+"。")
			} else {
				widgets.Paragraph(c, "内容会追加到已有指令集。该指令集将启用，其他接收此指令集的 Agent 也会读到这些内容。")
			}
		}, Apply: func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			fresh := ""
			if to == "" {
				fresh = strings.TrimSpace(name)
				if fresh == "" {
					return "", errors.New("请填写新指令集名称")
				}
				for _, set := range v.Sets {
					if strings.EqualFold(set.Name, fresh) {
						return "", errors.New("已有同名指令集，请改名或选择已有指令集")
					}
				}
			}
			if err := checkInstructions(v, global); err != nil {
				return "", err
			}
			latest, err := os.ReadFile(a.Path)
			if err != nil || sha256.Sum256(latest) != stamp {
				return "", core.ErrChanged
			}
			save := func() (*library.Result, error) {
				return library.ImportInstructionsInto(a.Agent, to, fresh)
			}
			if to != "" {
				return changeResult("已导入已有指令", libraryResult(saveSourceFiles(save, instructionPath(to))))
			}
			return changeResult("已导入已有指令", libraryResult(save()))
		}, Success: d.Tell}, ctx.Err()
	})
}

func (d *Library) subruleAction(v *library.InstructionsView, global []string, set library.SetView, index, delta int, action string) {
	sub := library.SubChange{Set: set.ID, Name: set.Subs[index].Name, To: set.Subs[index].Name}
	var order []string
	if delta != 0 {
		for _, s := range set.Subs {
			order = append(order, s.Name)
		}
		order[index], order[index+delta] = order[index+delta], order[index]
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: action + "子规则", Submit: action, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "子规则", sub.Name)
		switch action {
		case "移动或改名":
			widgets.Input(c, "新的相对路径", "例如 guides/style.md", &sub.To)
			widgets.Paragraph(c, "同步更新指令集内指向此文件的相对链接。")
		case "删除":
			widgets.Paragraph(c, "将备份并移除此文件，同步到接收该指令集的 Agent。请检查正文中对它的引用。")
		case "调整顺序":
			for i, n := range order {
				widgets.KeyValue(c, fmt.Sprintf("第 %d 项", i+1), n)
			}
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if err := checkInstructions(v, global); err != nil {
			return "", err
		}
		var change library.InstructionsChange
		switch action {
		case "移动或改名":
			if sub.To == sub.Name || strings.TrimSpace(sub.To) == "" {
				return "", errors.New("请输入不同的相对路径")
			}
			change.SubMove = &sub
		case "删除":
			change.SubRemove = &sub
		case "调整顺序":
			change.SubOrder = &library.SubOrderChange{Set: set.ID, Order: order}
		}
		return changeResult("", libraryResult(library.SaveInstructionsAPI(change)))
	}, Success: func(issue string) {
		if issue != "" {
			d.Tell(issue)
			return
		}
		d.editInstructions(set.ID)
	}})
}
