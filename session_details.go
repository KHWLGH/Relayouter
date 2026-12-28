package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
)

func (d *desktop) sessionDetails(s sessions.Session, tags []string) {
	var detail dataset[localConversation]
	var work dataset[sessions.Work]
	d.promptSheet(&sheet{
		title: "会话详情",
		opened: func() {
			d.loadSessionDetails(&detail, d.activity.data, s.Agent+":"+s.ID)
		},
		dismiss: func() {
			discardData(&detail)
			discardData(&work)
		},
		body: func(c *ui.Context) {
			heading(c, sessionName(s)).Tooltip(sessionName(s))
			row(c, 52).Gap(10).Children(func() {
				d.resumeButton(c, s, true)
				ui.Spacer(c)
				button(c, "复制 ID", false, func() { d.copyText(s.ID) }).Tooltip(s.ID)
			})
			rule(c)
			source := contextAgentName(fallback(s.App, s.Agent))
			if s.Gateway {
				source += "   ·   网关记录"
			} else {
				source += "   ·   本机会话"
			}
			keyValue(c, "来源", source)
			if len(tags) > 0 {
				keyValue(c, "标签", strings.Join(tags, " · "))
			}
			info := detail.data
			if info == nil {
				info = &localConversation{Session: s}
			}
			d.sessionUsageDetails(c, info, 0, &work)
			if detail.issue != "" {
				paragraph(c, detail.issue)
			}
			row(c, 54).Gap(10).Children(func() {
				button(c, "添加标签", false, func() { d.editLabels([]sessions.Session{s}, "") })
				if s.Cwd != "" {
					button(c, "复制项目路径", false, func() { d.copyText(s.Cwd) })
				}
				if s.Path != "" {
					button(c, "复制文件路径", false, func() { d.copyText(s.Path) })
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

func labelTargets(list []sessions.Session) []labelTarget {
	targets := make([]labelTarget, 0, len(list))
	for _, s := range list {
		targets = append(targets, labelTarget{Agent: s.Agent, ID: s.ID, Keys: sessions.GatewayKeys(s)[1:]})
	}
	return targets
}

func (d *desktop) editLabels(list []sessions.Session, tag string) {
	if len(list) == 0 {
		return
	}
	on := tag == ""
	title, verb := "添加会话标签", "添加"
	if !on {
		title, verb = "移除会话标签", "移除"
	}
	name := sessionName(list[0])
	if len(list) > 1 {
		name = fmt.Sprintf("已选 %d 个会话", len(list))
		title, verb = "批量编辑标签", "应用"
	}
	var existing []labels.Count
	if d.section == "Sessions" && d.books.data != nil {
		existing = d.books.data.marked.Counts()
	} else if x := d.activity.data; x != nil && x.list != nil {
		existing = x.list.Labels
	}
	d.promptSheet(&sheet{title: title, submit: verb, transient: true, body: func(c *ui.Context) {
		paragraph(c, name)
		if len(list) > 1 {
			row(c, 51).Gap(6).Children(func() {
				segment(c, "批量添加", "添加", on, func() { on = true })
				segment(c, "批量移除", "移除", !on, func() { on = false })
			})
		}
		if on || len(list) > 1 {
			input(c, "标签", "输入标签名称", &tag)
			if len(existing) > 0 {
				row(c, 48).Gap(8).Children(func() {
					label(c, "已有标签", 14, body)
					d.picker.field(c, "标签", tag, fallback(tag, "选择标签"), false, func() []item {
						rows := make([]item, 0, len(existing))
						for _, e := range existing {
							rows = append(rows, item{e.Name, e.Name, number(e.N) + " 个会话"})
						}
						return rows
					}, func(id string) { tag = id })
				})
			}
		} else {
			keyValue(c, "标签", tag)
		}
	}, apply: func(ctx context.Context) (string, error) {
		if labels.Name(tag) == "" {
			return "", errors.New("请输入标签名称")
		}
		payload := map[string]any{"sessions": labelTargets(list), "label": strings.TrimSpace(tag), "on": on}
		var result struct {
			Label  string
			Labels []labels.Count
		}
		if err := management.Call(ctx, "sessions/labels", nil, payload, &result); err != nil {
			return "", err
		}
		for _, v := range result.Labels {
			if v.Name == result.Label {
				return "", nil
			}
		}
		return result.Label, nil
	}, success: func(gone string) {
		if gone != "" && d.activityFilter.label == gone {
			d.activityFilter.label = ""
		}
		if gone != "" && d.sessionLabel == gone {
			d.sessionLabel = ""
		}
		d.books.stale, d.activity.stale = true, true
		d.bookSelection = nil
		if d.section == "Sessions" {
			d.loadConversations(true)
		} else if d.tab == "会话" {
			d.loadActivity(true)
		}
		d.tell("会话标签已更新")
	}})
}
