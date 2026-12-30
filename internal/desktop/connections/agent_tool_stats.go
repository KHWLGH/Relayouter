package connections

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func rtkStats(v *library.RTKView) *core.Sheet {
	return &core.Sheet{Title: "RTK · 统计", Back: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "RTK 的本机累计记录，包含当前用户的所有 Agent 和终端。")
		widgets.KeyValue(c, "程序路径", v.Path)
		if v.CodexSandbox != "" {
			widgets.Paragraph(c, "Windows 上的 Codex 沙箱（"+v.CodexSandbox+"）命令未计入此统计。")
		}
		switch g := v.Gain; {
		case v.GainErr != "":
			widgets.Paragraph(c, "无法读取统计。"+core.ErrorText(errors.New(v.GainErr)))
		case g == nil || g.Commands == 0:
			widgets.Paragraph(c, "暂无命令记录。")
		default:
			widgets.KeyValue(c, "命令次数", widgets.Number(g.Commands))
			widgets.KeyValue(c, "输入 Token", widgets.Number(int(g.Input)))
			widgets.KeyValue(c, "节省 Token", widgets.Number(int(g.Saved)))
			widgets.KeyValue(c, "平均节省比例", fmt.Sprintf("%.1f%%", g.Pct))
			if len(v.Days) > 0 {
				widgets.Heading(c, "近期节省 Token").MarginTop(16)
				for _, day := range slices.Backward(v.Days[max(0, len(v.Days)-7):]) {
					widgets.KeyValue(c, day.Date, widgets.Number(int(day.Saved)))
				}
			}
		}
	}}
}

func ctxModeStats(id string, v *library.CtxModeView) *core.Sheet {
	// Only statistics use the Agent kind. Profiles share one count.
	kind, _, _ := strings.Cut(id, "#")
	kind, _, _ = strings.Cut(kind, "@")
	tokens := func(bytes int64) string { return widgets.Number(int((bytes + 2) / 4)) }
	return &core.Sheet{Title: "Context Mode · 统计", Back: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "本机所有项目的累计记录。节省量按每 4 字节约 1 Token 估算。")
		s := v.Stats
		if v.StatsErr != "" {
			widgets.Paragraph(c, "无法读取统计。"+core.ErrorText(errors.New(v.StatsErr)))
			return
		}
		if s == nil || s.Calls == 0 {
			widgets.Paragraph(c, "暂无工具调用记录。")
			return
		}
		if use, ok := s.Agents[kind]; ok {
			widgets.Heading(c, kind+" · 同类 Agent 合计")
			widgets.KeyValue(c, "工具调用", widgets.Number(int(use.Calls)))
			widgets.KeyValue(c, "约节省 Token", tokens(use.Saved))
			if use.Last > 0 {
				widgets.KeyValue(c, "最后调用", widgets.SessionLast(time.UnixMilli(use.Last)))
			}
		}
		widgets.Heading(c, "全部 Agent").MarginTop(16)
		widgets.KeyValue(c, "项目数量", widgets.Number(s.Projects))
		widgets.KeyValue(c, "工具调用", widgets.Number(int(s.Calls)))
		widgets.KeyValue(c, "工具输出", widgets.ByteLabel(s.Produced))
		widgets.KeyValue(c, "返回模型", widgets.ByteLabel(s.Returned))
		widgets.KeyValue(c, "约节省 Token", tokens(s.Saved))
		if len(s.Days) > 0 {
			widgets.Heading(c, "近期节省 Token（估算）").MarginTop(16)
			for _, day := range slices.Backward(s.Days[max(0, len(s.Days)-7):]) {
				widgets.KeyValue(c, day.Date, tokens(day.Saved))
			}
		}
	}}
}
