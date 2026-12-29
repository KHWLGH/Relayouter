package inspector

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// A log row is stamped at completion. The gateway writes the start time,
// and the session file can be flushed after several calls in a tool loop.
func contentQuery(r stats.Request, src stats.RequestSource) url.Values {
	at := r.At.Add(time.Duration(r.Duration) * time.Millisecond)
	from, until := r.At.Add(-5*time.Second), at.Add(30*time.Second)
	if src.Log {
		at = r.At
		from, until = at.Add(-time.Millisecond), at.Add(time.Millisecond)
	}
	q := url.Values{
		"agent": {r.Agent}, "session": {src.Session}, "at": {at.UTC().Format(time.RFC3339Nano)},
		"from": {from.UTC().Format(time.RFC3339Nano)}, "to": {until.UTC().Format(time.RFC3339Nano)},
	}
	if src.Session == "" && !src.Log {
		q.Set("in", strconv.Itoa(r.Input))
		q.Set("out", strconv.Itoa(r.Output))
		q.Set("cache_read", strconv.Itoa(r.Read))
		q.Set("cache_write", strconv.Itoa(r.Write))
	}
	return q
}

type callContent struct {
	Found bool
	Why   string
	sessions.Content
}

func (d *Inspector) OpenRequestContent(r stats.Request) {
	d.Host.Prepare("本次输入与输出", func(ctx context.Context) (*core.Sheet, error) {
		if r.Remote {
			return nil, errors.New("请在产生请求的设备上查看本次内容")
		}
		if gateway.HidesRequestText() {
			return d.contentUnavailable(magpieapi.HiddenRequestIssue, "请求正文"), nil
		}
		if r.Session != "" && !sessions.Reads(r.Agent) {
			return d.contentUnavailable("此 Agent 的会话读取权限已关闭", "会话读取权限"), nil
		}
		src, err := stats.ResolveRequest(ctx, r)
		if err != nil {
			return nil, err
		}
		var result callContent
		if err := magpieapi.Local.Call(ctx, "usage/requests/content", contentQuery(r, src), nil, &result); err != nil {
			return nil, err
		}
		if gateway.HidesRequestText() {
			return d.contentUnavailable(magpieapi.HiddenRequestIssue, "请求正文"), nil
		}
		if !result.Found {
			switch result.Why {
			case "off":
				return d.contentUnavailable("此 Agent 的会话读取权限已关闭", "会话读取权限"), nil
			case "agent":
				return d.contentUnavailable("此来源的会话文件无法分辨单次请求，请查看完整会话。", ""), nil
			case "session":
				return d.contentUnavailable("缺少会话标识，无法唯一定位本次输入与输出。", ""), nil
			case "missing":
				return nil, errors.New("会话文件中没有这次调用，可能仍在写入或已被清理")
			default:
				return nil, errors.New("无法读取会话中的这次调用")
			}
		}
		return d.callContentSheet(r, result.Content), nil
	})
}

func (d *Inspector) contentUnavailable(message, setting string) *core.Sheet {
	return &core.Sheet{Title: "本次输入与输出", Body: func(c *ui.Context) {
		widgets.Paragraph(c, message)
		if setting != "" {
			d.privacyButton(c, setting)
		}
	}}
}

func (d *Inspector) privacyButton(c *ui.Context, setting string) {
	widgets.Button(c, "打开隐私设置", false, func() {
		d.Host.PromptSheet(nil)
		d.Host.FindSetting("隐私与安全", setting)
	})
}

func contentBlocks(parts []sessions.Part) []pieceBlock {
	pieces := make([]gateway.PromptPiece, 0, len(parts))
	for _, part := range parts {
		role := part.Role
		switch part.Kind {
		case "tool_use":
			role = "call"
		case "tool_result":
			role = "result"
		case "thinking", "image":
			role = part.Kind
		}
		name := part.Name
		if part.Cut > 0 {
			name += fmt.Sprintf("  ·  省略 %d 字", part.Cut)
		}
		pieces = append(pieces, gateway.PromptPiece{Role: role, Name: name, Text: part.Text})
	}
	return TextBlocks(pieces)
}

func (d *Inspector) callContentSheet(r stats.Request, content sessions.Content) *core.Sheet {
	parts := [2][]pieceBlock{contentBlocks(content.Input), contentBlocks(content.Output)}
	cut := content.Cut
	tabs := []string{"输入", "输出"}
	limits := [2]int{}
	selected := 0
	if len(parts[0]) == 0 && len(parts[1]) > 0 {
		selected = 1
	}
	return &core.Sheet{Title: "本次输入与输出", Width: 820, FullBody: func(c *ui.Context) {
		widgets.Row(c, 48).Gap(8).Children(func() {
			for i, name := range tabs {
				widgets.TabButton(c, name, selected == i, func() { selected = i })
			}
			ui.Spacer(c)
			widgets.Tip(c, widgets.Label(c, r.Model, 13, widgets.Body).MaxWidth(190), r.Model)
			widgets.Label(c, r.At.In(widgets.DisplayZone()).Format("01/02 15:04:05"), 13, widgets.Body)
		})
		widgets.Rule(c)
		widgets.ScrollPage(c, "content-"+tabs[selected], func() {
			if cut {
				widgets.Paragraph(c, "会话文件仅返回了部分内容。")
			}
			d.showBlocks(c, parts[selected], &limits[selected])
		})
	}, Dismiss: func() { parts = [2][]pieceBlock{} }}
}
