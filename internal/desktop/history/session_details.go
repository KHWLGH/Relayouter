package history

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
)

// Keep the detail alive beneath the label editor and export dialog. Neither
// closing a child nor retrying a read should lose the selected conversation.
func (d *Browser) sessionDetails(s sessions.Session, tags []string) {
	var detail core.Dataset[sessionstats.LocalConversation]
	var work core.Dataset[sessions.Work]
	key := s.Agent + ":" + s.ID
	source := clientOf(&s).name()
	kind := "本机会话"
	if s.Gateway {
		kind = "网关记录"
	}
	d.Host.PromptSheet(&core.Sheet{
		Title:  "会话详情",
		Opened: func() { d.loadSessionDetails(&detail, d.Activity.Data, key) },
		Dismiss: func() {
			core.DiscardData(&detail)
			core.DiscardData(&work)
		},
		Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "Sessions", widgets.SessionName(s), source, kind)
			widgets.Row(c, 50).Gap(6).Children(func() {
				d.resumeButton(c, s, true)
				widgets.Flex(ui.Box(c))
				widgets.Tip(c, widgets.Button(c, "复制 ID", false, func() { d.CopyText(s.ID) }), s.ID)
				widgets.Button(c, "导出 Markdown", false, func() { d.reviewSessionExport(s) }).Disabled(d.SessionWorking)
			})
			widgets.SheetLink(c, "会话标签", widgets.Fallback(strings.Join(tags, "、"), "添加标签"), func() {
				d.editLabels([]sessions.Session{s}, "", func(names []string) { tags = names })
			}).Disabled(d.Saving)
			if detail.Issue != "" {
				widgets.LinkRow(c, "重新读取会话详情", detail.Issue, func() {
					core.DiscardData(&detail)
					core.DiscardData(&work)
					d.loadSessionDetails(&detail, nil, key)
				})
			}
			info := detail.Data
			if info == nil {
				info = &sessionstats.LocalConversation{Session: s}
			}
			// WorkOf uses the gateway request count returned by sessions/one.
			// Do not cache a result based on a provisional count of zero.
			if detail.Busy {
				d.sessionUsageDetails(c, info, 0, nil)
				widgets.Pending(c, "正在读取请求与工具调用…")
			} else {
				d.sessionUsageDetails(c, info, 0, &work)
			}
			if s.Cwd != "" || s.Path != "" {
				widgets.Row(c, 46).Gap(8).Children(func() {
					if s.Cwd != "" {
						widgets.Button(c, "复制项目路径", false, func() { d.CopyText(s.Cwd) })
					}
					if s.Path != "" {
						widgets.Button(c, "复制文件路径", false, func() { d.CopyText(s.Path) })
					}
				})
			}
		},
	})
}

func sessionMetric(c *ui.Context, name, value string) {
	ui.Text(c, i18n.T(name)).FillWidth().Font(c.Theme().Font).FontSize(14).FontWeight(610).TextColor(widgets.Ink).Selectable().MarginTop(9)
	ui.Text(c, value).FillWidth().Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).Selectable().MarginTop(3).MarginBottom(8)
	widgets.Rule(c)
}

// Fixed-height key/value rows truncate long model names, paths and tools.
// These values need to stay readable and selectable in narrow sheets too.
func sessionFact(c *ui.Context, key, value string) {
	ui.Row(c).FillWidth().AlignItems(ui.Start).PaddingY(7).Gap(12).Children(func() {
		ui.Text(c, i18n.T(key)).Width(98).Shrink(0).Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body).Selectable()
		widgets.Flex(ui.Text(c, widgets.Display(value))).Font(c.Theme().Font).FontSize(14).TextColor(widgets.Ink).Selectable()
	})
}
