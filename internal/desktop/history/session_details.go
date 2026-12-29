package history

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

func (d *Browser) sessionDetails(s sessions.Session, tags []string) {
	var detail core.Dataset[sessionstats.LocalConversation]
	var work core.Dataset[sessions.Work]
	d.Host.PromptSheet(&core.Sheet{
		Title: "会话详情",
		Opened: func() {
			d.loadSessionDetails(&detail, d.Activity.Data, s.Agent+":"+s.ID)
		},
		Dismiss: func() {
			core.DiscardData(&detail)
			core.DiscardData(&work)
		},
		Body: func(c *ui.Context) {
			widgets.Tip(c, widgets.Heading(c, widgets.SessionName(s)), widgets.SessionName(s))
			widgets.Row(c, 52).Gap(10).Children(func() {
				d.resumeButton(c, s, true)
				ui.Spacer(c)
				widgets.Tip(c, widgets.Button(c, "复制 ID", false, func() { d.CopyText(s.ID) }), s.ID)
			})
			widgets.Rule(c)
			source := widgets.ContextAgentName(widgets.Fallback(s.App, s.Agent))
			if s.Gateway {
				source += "   ·   网关记录"
			} else {
				source += "   ·   本机会话"
			}
			widgets.KeyValue(c, "来源", source)
			if len(tags) > 0 {
				widgets.KeyValue(c, "标签", strings.Join(tags, " · "))
			}
			info := detail.Data
			if info == nil {
				info = &sessionstats.LocalConversation{Session: s}
			}
			d.sessionUsageDetails(c, info, 0, &work)
			if detail.Issue != "" {
				widgets.Paragraph(c, detail.Issue)
			}
			widgets.Row(c, 54).Gap(10).Children(func() {
				widgets.Button(c, "添加标签", false, func() { d.EditLabels([]sessions.Session{s}, "") })
				if s.Cwd != "" {
					widgets.Button(c, "复制项目路径", false, func() { d.CopyText(s.Cwd) })
				}
				if s.Path != "" {
					widgets.Button(c, "复制文件路径", false, func() { d.CopyText(s.Path) })
				}
			})
		},
	})
}

type labelTarget struct {
	Agent string   `json:"agent"`
	ID    string   `json:"id"`
	Keys  []string `json:"keys,omitempty"`
}

func LabelTargets(list []sessions.Session) []labelTarget {
	targets := make([]labelTarget, 0, len(list))
	for _, s := range list {
		targets = append(targets, labelTarget{Agent: s.Agent, ID: s.ID, Keys: sessions.GatewayKeys(s)[1:]})
	}
	return targets
}

func (d *Browser) EditLabels(list []sessions.Session, tag string) {
	if len(list) == 0 {
		return
	}
	on := tag == ""
	title, verb := "添加会话标签", "添加"
	if !on {
		title, verb = "移除会话标签", "移除"
	}
	name := widgets.SessionName(list[0])
	if len(list) > 1 {
		name = fmt.Sprintf("已选 %d 个会话", len(list))
		title, verb = "批量编辑标签", "应用"
	}
	var existing []labels.Count
	if d.Section == "Sessions" && d.Books.Data != nil {
		existing = d.Books.Data.Marked.Counts()
	} else if x := d.Activity.Data; x != nil && x.List != nil {
		existing = x.List.Labels
	}
	d.Host.PromptSheet(&core.Sheet{Title: title, Submit: verb, Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, name)
		if len(list) > 1 {
			widgets.Row(c, 51).Gap(6).Children(func() {
				widgets.Segment(c, "批量添加", "添加", on, func() { on = true })
				widgets.Segment(c, "批量移除", "移除", !on, func() { on = false })
			})
		}
		if on || len(list) > 1 {
			widgets.Input(c, "标签", "输入标签名称", &tag)
			if len(existing) > 0 {
				widgets.Row(c, 48).Gap(8).Children(func() {
					widgets.Label(c, "已有标签", 14, widgets.Body)
					d.Picker.Field(c, "标签", tag, widgets.Fallback(tag, "选择标签"), false, func() []widgets.Item {
						rows := make([]widgets.Item, 0, len(existing))
						for _, e := range existing {
							rows = append(rows, widgets.Item{ID: e.Name, Name: e.Name, Note: widgets.Number(e.N) + " 个会话"})
						}
						return rows
					}, func(id string) { tag = id })
				})
			}
		} else {
			widgets.KeyValue(c, "标签", tag)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if labels.Name(tag) == "" {
			return "", errors.New("请输入标签名称")
		}
		payload := map[string]any{"sessions": LabelTargets(list), "label": strings.TrimSpace(tag), "on": on}
		var result struct {
			Label  string
			Labels []labels.Count
		}
		if err := magpieapi.Local.Call(ctx, "sessions/labels", nil, payload, &result); err != nil {
			return "", err
		}
		for _, v := range result.Labels {
			if v.Name == result.Label {
				return "", nil
			}
		}
		return result.Label, nil
	}, Success: func(gone string) {
		if gone != "" && d.ActivityFilter.Label == gone {
			d.ActivityFilter.Label = ""
		}
		if gone != "" && d.sessionLabel == gone {
			d.sessionLabel = ""
		}
		d.Books.Stale, d.Activity.Stale = true, true
		d.BookSelection = nil
		if d.Section == "Sessions" {
			d.LoadConversations(true)
		} else if d.Tab == "会话" {
			d.LoadActivity(true)
		}
		d.Tell("会话标签已更新")
	}})
}
